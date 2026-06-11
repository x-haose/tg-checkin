// avtest 是一个独立的头像下载排障脚本: 复用 TG Checkin 现有 session/代理/API 凭据,
// 单线程、不限并发、开 Debug、给足超时, 逐个尝试下载"尚无清晰版"的会话头像,
// 打印每一步的拨号地址/鉴权迁移/拉块耗时, 用于 100% 定位次级 DC(DC1) 清晰头像为何超时。
//
// 用法: go run ./cmd/avtest            (默认试 8 个)
//
//	go run ./cmd/avtest 20         (试 20 个)
//	go run ./cmd/avtest 20 1530903403   (只试指定 peerID)
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/gotd/contrib/middleware/floodwait"
	"github.com/gotd/contrib/middleware/ratelimit"
	tdtelegram "github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/dcs"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"golang.org/x/net/proxy"
	"golang.org/x/time/rate"
)

type proxyConf struct {
	Enabled  bool   `json:"enabled"`
	Type     string `json:"type"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type apiConf struct {
	AppID   int    `json:"appId"`
	AppHash string `json:"appHash"`
}

type storedPeer struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"`
	AccessHash int64  `json:"accessHash"`
	PhotoID    int64  `json:"photoId,omitempty"`
}

func (sp storedPeer) inputPeer() tg.InputPeerClass {
	switch sp.Kind {
	case "chat":
		return &tg.InputPeerChat{ChatID: sp.ID}
	case "channel":
		return &tg.InputPeerChannel{ChannelID: sp.ID, AccessHash: sp.AccessHash}
	case "user":
		return &tg.InputPeerUser{UserID: sp.ID, AccessHash: sp.AccessHash}
	}
	return nil
}

func rootDir() string {
	d, err := os.UserConfigDir()
	if err != nil {
		log.Fatalf("UserConfigDir: %v", err)
	}
	return filepath.Join(d, "TG Checkin")
}

func dataDir() string {
	root := rootDir()
	// 多账号布局: session/peers/avatars 在 accounts/<id>/ 下, 取第一个账号目录。
	entries, err := os.ReadDir(filepath.Join(root, "accounts"))
	if err == nil {
		for _, e := range entries {
			if e.IsDir() {
				return filepath.Join(root, "accounts", e.Name())
			}
		}
	}
	return root // 旧布局兜底
}

func mustRead[T any](path string) T {
	var v T
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatalf("读取 %s: %v", path, err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		log.Fatalf("解析 %s: %v", path, err)
	}
	return v
}

// loggingDial 包裹代理拨号, 打印每次拨的目标地址(可看出是 DC1 的 149.154.x 还是 DC5 的 91.108.x)与耗时。
func loggingDial(base dcs.DialFunc) dcs.DialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		start := time.Now()
		conn, err := base(ctx, network, addr)
		took := time.Since(start).Round(time.Millisecond)
		if err != nil {
			log.Printf(">>> 拨号失败 %s (%s): %v", addr, took, err)
		} else {
			log.Printf(">>> 拨号成功 %s (%s)", addr, took)
		}
		return conn, err
	}
}

func main() {
	limit := 8
	var only int64
	if len(os.Args) > 1 {
		if n, err := strconv.Atoi(os.Args[1]); err == nil {
			limit = n
		}
	}
	if len(os.Args) > 2 {
		only, _ = strconv.ParseInt(os.Args[2], 10, 64)
	}

	// 多账号布局: 代理/API 凭据是应用级 (根目录), session/peers/avatars 是账号级 (账号目录)。
	root, dir := rootDir(), dataDir()
	px := mustRead[proxyConf](filepath.Join(root, "proxy.json"))
	api := mustRead[apiConf](filepath.Join(root, "apicreds.json"))
	peers := mustRead[[]storedPeer](filepath.Join(dir, "peers.json"))
	avatarsDir := filepath.Join(dir, "avatars")
	sessionPath := filepath.Join(dir, "session.json")

	log.Printf("数据目录: %s", dir)
	log.Printf("代理: %s://%s:%d (enabled=%t)", px.Type, px.Host, px.Port, px.Enabled)
	log.Printf("API: app_id=%d", api.AppID)
	log.Printf("peers: %d 个", len(peers))

	// socks5 拨号器 (与主程序一致)。
	var dial dcs.DialFunc
	if px.Enabled && px.Type == "socks5" {
		var auth *proxy.Auth
		if px.Username != "" {
			auth = &proxy.Auth{User: px.Username, Password: px.Password}
		}
		d, err := proxy.SOCKS5("tcp", fmt.Sprintf("%s:%d", px.Host, px.Port), auth, proxy.Direct)
		if err != nil {
			log.Fatalf("建 socks5: %v", err)
		}
		cd := d.(proxy.ContextDialer)
		dial = loggingDial(cd.DialContext)
	}

	// Debug 日志器: 看 gotd 协议层(DC 迁移/池创建/鉴权迁移/getFile)。
	logCfg := zap.NewDevelopmentConfig()
	logCfg.Level = zap.NewAtomicLevelAt(zapcore.DebugLevel)
	logCfg.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	logCfg.DisableStacktrace = true
	zl, _ := logCfg.Build()

	// 中间件: ratelimit(50ms,20) + floodwait。
	// AVTEST_SIMPLE=1 用 SimpleWaiter(每调用独立重试, 无全局串行 goroutine);
	// 否则用 scheduler Waiter(单 goroutine 串行, 嵌套迁移 RPC 会自死锁——复现 app bug)。
	simple := os.Getenv("AVTEST_SIMPLE") != ""
	mws := []tdtelegram.Middleware{ratelimit.New(rate.Every(50*time.Millisecond), 20)}
	var waiter *floodwait.Waiter
	if simple {
		log.Printf("【中间件】SimpleWaiter (每调用独立重试)")
		mws = append([]tdtelegram.Middleware{floodwait.NewSimpleWaiter()}, mws...)
	} else {
		log.Printf("【中间件】scheduler Waiter (单 goroutine 串行)")
		waiter = floodwait.NewWaiter().WithCallback(func(ctx context.Context, w floodwait.FloodWait) {
			log.Printf(">>> ⚠ FLOOD_WAIT %s", w.Duration)
		})
		mws = append([]tdtelegram.Middleware{waiter}, mws...)
	}
	opts := tdtelegram.Options{
		SessionStorage: &tdtelegram.FileSessionStorage{Path: sessionPath},
		Logger:         zl.Named("gotd"),
		Device: tdtelegram.DeviceConfig{
			DeviceModel: "Desktop", SystemVersion: "Windows 10", AppVersion: "6.8.2 x64",
			LangCode: "en", SystemLangCode: "en-US", LangPack: "tdesktop",
		},
		Middlewares: mws,
	}
	if dial != nil {
		opts.Resolver = dcs.Plain(dcs.PlainOptions{Dial: dial})
	}

	client := tdtelegram.NewClient(api.AppID, api.AppHash, opts)

	ctx := context.Background()
	// 核心运行逻辑 (连接 + 并发 getDialogs 负载 + 串行下载)。
	run := func(ctx context.Context) error {
		return client.Run(ctx, func(ctx context.Context) error {
			st, err := client.Auth().Status(ctx)
			if err != nil {
				return fmt.Errorf("auth status: %w", err)
			}
			if !st.Authorized {
				return fmt.Errorf("session 未授权 (请先在主程序登录)")
			}
			log.Printf("✓ 已用现有 session 连上 (authorized)")
			dl := downloader.NewDownloader()

			// 复刻 app 的并发负载: 后台持续 getDialogs (app 启动会做 stale 刷新), 与下载抢同一 DC5 连接。
			var wg sync.WaitGroup
			loadCtx, loadCancel := context.WithCancel(ctx)
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					select {
					case <-loadCtx.Done():
						return
					default:
					}
					t0 := time.Now()
					_, e := client.API().MessagesGetDialogs(loadCtx, &tg.MessagesGetDialogsRequest{
						OffsetPeer: &tg.InputPeerEmpty{}, Limit: 100,
					})
					if loadCtx.Err() != nil {
						return
					}
					if e != nil {
						log.Printf("~~~ 并发 getDialogs 失败 (耗时 %s): %v", time.Since(t0).Round(time.Millisecond), e)
					} else {
						log.Printf("~~~ 并发 getDialogs 成功 (耗时 %s)", time.Since(t0).Round(time.Millisecond))
					}
					time.Sleep(2 * time.Second)
				}
			}()
			defer func() { loadCancel(); wg.Wait() }()

			tried := 0
			for _, sp := range peers {
				if only != 0 && sp.ID != only {
					continue
				}
				if sp.PhotoID == 0 {
					continue
				}
				// 只试"尚无清晰版"的 (有清晰版的说明那个 peer 的 DC1 路径通)。
				clearPath := filepath.Join(avatarsDir, fmt.Sprintf("%d.jpg", sp.ID))
				if only == 0 {
					if _, err := os.Stat(clearPath); err == nil {
						continue
					}
				}
				ip := sp.inputPeer()
				if ip == nil {
					continue
				}
				tried++
				log.Printf("──────── [%d/%d] peer=%d kind=%s photoId=%d 开始下载清晰头像 ────────", tried, limit, sp.ID, sp.Kind, sp.PhotoID)
				loc := &tg.InputPeerPhotoFileLocation{Peer: ip, PhotoID: sp.PhotoID}
				dctx, cancel := context.WithTimeout(ctx, 90*time.Second)
				t0 := time.Now()
				var buf bytes.Buffer
				_, derr := dl.Download(client.API(), loc).Stream(dctx, &buf)
				took := time.Since(t0).Round(time.Millisecond)
				cancel()
				if derr != nil {
					log.Printf("✗ peer=%d 失败 (耗时 %s): %v", sp.ID, took, derr)
				} else {
					log.Printf("✓ peer=%d 成功 (耗时 %s, %d 字节)", sp.ID, took, buf.Len())
				}
				if tried >= limit {
					break
				}
			}
			log.Printf("──────── 完成: 共试 %d 个 ────────", tried)
			return nil
		})
	}

	var err error
	if waiter != nil {
		// scheduler Waiter 必须用 waiter.Run 包裹处理等待队列。
		err = waiter.Run(ctx, run)
	} else {
		err = run(ctx)
	}
	if err != nil {
		log.Fatalf("运行失败: %v", err)
	}
}
