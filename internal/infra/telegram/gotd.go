package telegram

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"log"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	backoff "github.com/cenkalti/backoff/v4"
	"github.com/gotd/contrib/middleware/floodwait"
	"github.com/gotd/contrib/middleware/ratelimit"
	tdtelegram "github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/dcs"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/thumbnail"
	"github.com/gotd/td/tg"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/net/proxy"
	"golang.org/x/time/rate"

	"github.com/x-haose/tg-checkin/internal/core"
)

const (
	// Telegram Desktop 官方公开凭据 (与 tdl 同源)。单一真相在 core, 这里别名引用。
	DefaultAppID   = core.DefaultAppID
	DefaultAppHash = core.DefaultAppHash
)

// tgLogger 构造 gotd 内部使用的 zap 日志器, 输出到 stderr (控制台)。
// 默认 Warn (只报真问题): gotd 的自动重连/拆连接/会话事件都是 INFO 且带多行 errorVerbose,
// 日常跑无需刷屏 (代理偶发断连→gotd 秒级自愈, 我们自己的简洁 [tg] 拨号/已连接 日志仍保留)。
// TGCHECKIN_TG_INFO=1 升 Info 看重连/会话事件; TGCHECKIN_TG_DEBUG=1 升 Debug 看每个 RPC。
// 构造失败则返回 nil (gotd 退化为无日志)。
func tgLogger() *zap.Logger {
	level := zapcore.WarnLevel // 默认只看真问题; 自动重连等 INFO 噪音不刷屏
	if os.Getenv("TGCHECKIN_TG_DEBUG") != "" {
		level = zapcore.DebugLevel
	} else if os.Getenv("TGCHECKIN_TG_INFO") != "" {
		level = zapcore.InfoLevel
	}
	cfg := zap.NewDevelopmentConfig()
	cfg.Level = zap.NewAtomicLevelAt(level)
	cfg.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	cfg.DisableStacktrace = true // 排障日志, 不需要每条 warn 都带堆栈
	l, err := cfg.Build()
	if err != nil {
		log.Printf("[tg] 构造 gotd 日志器失败 (将无内部日志): %v", err)
		return nil
	}
	return l.Named("gotd")
}

// tgDevice 把客户端伪装成 Telegram Desktop —— 使用 2040 这个 app_id 时,
// 设备信息必须与桌面端一致, 否则 Telegram 可能拒绝登录。
var tgDevice = tdtelegram.DeviceConfig{
	DeviceModel:    "Desktop",
	SystemVersion:  "Windows 10",
	AppVersion:     "6.8.2 x64",
	LangCode:       "en",
	SystemLangCode: "en-US",
	LangPack:       "tdesktop",
}

// GoTD 是基于 gotd/td 的真实 Telegram 客户端, 实现 core.TgClient。
//
// 客户端在后台 goroutine 长期运行 (gotd 内部自动重连)。切换代理时整体重连
// (rebuild 内部客户端)。登录用低层 SendCode→SignIn→(Password), session 由
// FileStorage 持久化, 重启免登。
type GoTD struct {
	appCtx      context.Context
	appID       int
	appHash     string
	sessionPath string
	peersPath   string        // peer access_hash 持久化文件 (重启免重建, 见 loadPeers/savePeers)
	dialogsPath string        // 会话列表持久化文件 (选择器重启后秒开, 限流时也可用)
	avatarsDir  string        // 清晰头像磁盘缓存目录 (<peerID>.jpg, 按需下载, 重启秒载)
	warmSem     chan struct{} // 保证同一时刻只有一个"头像预热"会话拉取在进行 (cap 1)
	clearQueue  chan int64    // 清晰头像下载队列: 单 worker 串行消费, 保持次级 DC 子连接常热
	clearQueued sync.Map      // peerID -> 已在队列中 (去重)
	clearFailed sync.Map      // peerID -> clearFailState{失败次数, 下次可重试时间}: 退避重试, 绝不永久拉黑

	mu           sync.Mutex
	proxyURL     string
	client       *tdtelegram.Client
	api          *tg.Client
	sender       *message.Sender
	stage        core.LoginStage
	phone        string
	codeHash     string
	self         *tg.User
	peers        map[int64]tg.InputPeerClass
	photoIDs     map[int64]int64 // peerID -> 头像 photo_id (下载清晰头像用)
	dialogsCache []core.Dialog   // 会话列表缓存 (选择器秒开)
	foldersCache []core.Folder   // 文件夹缓存
	dialogsAt    time.Time
	fetchMu      sync.Mutex // 串行化会话拉取, 避免并发重复请求
	runErr       error
	ready        chan struct{}
	runCancel    context.CancelFunc
	runDone      chan struct{}

	// emit 把后台事件 (如清晰头像下载完成) 推送给前端。由 main 注入, 可为 nil。
	emit func(name string, data ...any)
	// onMessage 收到会话新消息时回调 (回执验证)。由调度器经 SubscribeMessages 注入, 可为 nil。
	onMessage func(core.IncomingMessage)
}

// SetEmitter 注入事件推送器 (Wails 事件), 供后台头像下载完成后通知前端原地替换。
func (g *GoTD) SetEmitter(fn func(name string, data ...any)) {
	g.mu.Lock()
	g.emit = fn
	g.mu.Unlock()
}

// emitEvent 安全推送事件 (nil 时跳过)。
func (g *GoTD) emitEvent(name string, data ...any) {
	g.mu.Lock()
	fn := g.emit
	g.mu.Unlock()
	if fn != nil {
		fn(name, data...)
	}
}

// NewGoTD 创建客户端并在后台启动 (不阻塞)。proxyURL 为空表示直连。
func NewGoTD(ctx context.Context, appID int, appHash, sessionPath, proxyURL string) *GoTD {
	avatarsDir := filepath.Join(filepath.Dir(sessionPath), "avatars")
	_ = os.MkdirAll(avatarsDir, 0o700)
	g := &GoTD{
		appCtx:      ctx,
		appID:       appID,
		appHash:     appHash,
		sessionPath: sessionPath,
		peersPath:   filepath.Join(filepath.Dir(sessionPath), "peers.json"),
		dialogsPath: filepath.Join(filepath.Dir(sessionPath), "dialogs.json"),
		avatarsDir:  avatarsDir,
		warmSem:     make(chan struct{}, 1), // 头像预热拉取互斥
		clearQueue:  make(chan int64, 512),  // 清晰头像下载队列
		proxyURL:    proxyURL,
		peers:       map[int64]tg.InputPeerClass{},
		photoIDs:    map[int64]int64{},
		stage:       core.StageLoggedOut,
	}
	// 从磁盘载入持久化的 peer access_hash 与会话列表, 使重启后无需先拉会话即可
	// 签到, 且选择器秒开 (限流时也能用上次的列表)。
	g.loadPeers()
	g.loadDialogsCache()
	go g.clearWorker() // 单 worker 串行下载清晰头像, 保持次级 DC 子连接常热
	g.startRun()
	return g
}

// storedPeer 是可序列化的 peer 形态 (持久化 access_hash + 头像 photo_id)。
// 持久化 photoID 使重启后无需先拉会话即可直接下载头像 (解耦头像与易受限流的会话拉取)。
type storedPeer struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"` // chat / channel / user
	AccessHash int64  `json:"accessHash"`
	PhotoID    int64  `json:"photoId,omitempty"`
}

func toStoredPeer(p tg.InputPeerClass) *storedPeer {
	switch v := p.(type) {
	case *tg.InputPeerChat:
		return &storedPeer{ID: v.ChatID, Kind: "chat"}
	case *tg.InputPeerChannel:
		return &storedPeer{ID: v.ChannelID, Kind: "channel", AccessHash: v.AccessHash}
	case *tg.InputPeerUser:
		return &storedPeer{ID: v.UserID, Kind: "user", AccessHash: v.AccessHash}
	}
	return nil
}

func (sp storedPeer) toInputPeer() tg.InputPeerClass {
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

// loadPeers 从磁盘载入持久化的 peer access_hash 到内存映射。
// 失败不致命 (退化到首次拉会话时重建), 但除"文件不存在"(首次运行)外都记日志。
func (g *GoTD) loadPeers() {
	if g.peersPath == "" {
		return
	}
	b, err := os.ReadFile(g.peersPath)
	if errors.Is(err, os.ErrNotExist) {
		return // 首次运行尚无缓存文件, 正常
	}
	if err != nil {
		log.Printf("[tg] 读取 peer 缓存失败: %v", err)
		return
	}
	var stored []storedPeer
	if err := json.Unmarshal(b, &stored); err != nil {
		log.Printf("[tg] 解析 peer 缓存失败 (将在拉取会话时重建): %v", err)
		return
	}
	g.mu.Lock()
	for _, sp := range stored {
		if ip := sp.toInputPeer(); ip != nil {
			g.peers[sp.ID] = ip
		}
		if sp.PhotoID != 0 {
			g.photoIDs[sp.ID] = sp.PhotoID
		}
	}
	g.mu.Unlock()
}

// savePeers 把内存里的 peer access_hash 持久化到磁盘 (拉会话/解析 peer 后调用)。
// 失败不致命 (下次启动重建) 但必记日志。
func (g *GoTD) savePeers() {
	if g.peersPath == "" {
		return
	}
	g.mu.Lock()
	stored := make([]storedPeer, 0, len(g.peers))
	for id, p := range g.peers {
		if sp := toStoredPeer(p); sp != nil {
			sp.PhotoID = g.photoIDs[id]
			stored = append(stored, *sp)
		}
	}
	g.mu.Unlock()
	b, err := json.Marshal(stored)
	if err != nil {
		log.Printf("[tg] 序列化 peer 缓存失败: %v", err)
		return
	}
	if err := os.WriteFile(g.peersPath, b, 0o600); err != nil {
		log.Printf("[tg] 写入 peer 缓存失败: %v", err)
	}
}

// dialogsSnapshot 是会话列表 + 文件夹的持久化形态 (供选择器重启后秒开)。
type dialogsSnapshot struct {
	Dialogs []core.Dialog `json:"dialogs"`
	Folders []core.Folder `json:"folders"`
}

// loadDialogsCache 从磁盘载入上次的会话列表到内存缓存 (dialogsAt 保持零值 → 视为过期,
// 下次 Dialogs() 会先返回这份缓存再后台刷新)。失败不致命但除"文件不存在"外都记日志。
func (g *GoTD) loadDialogsCache() {
	if g.dialogsPath == "" {
		return
	}
	b, err := os.ReadFile(g.dialogsPath)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		log.Printf("[tg] 读取会话缓存失败: %v", err)
		return
	}
	var snap dialogsSnapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		log.Printf("[tg] 解析会话缓存失败 (将重新拉取): %v", err)
		return
	}
	g.mu.Lock()
	if len(snap.Dialogs) > 0 {
		g.dialogsCache = snap.Dialogs
	}
	if len(snap.Folders) > 0 {
		g.foldersCache = snap.Folders
	}
	g.mu.Unlock()
}

// saveDialogsCache 把当前会话列表 + 文件夹持久化到磁盘 (拉会话成功后调用)。失败记日志。
func (g *GoTD) saveDialogsCache() {
	if g.dialogsPath == "" {
		return
	}
	g.mu.Lock()
	snap := dialogsSnapshot{Dialogs: g.dialogsCache, Folders: g.foldersCache}
	g.mu.Unlock()
	b, err := json.Marshal(snap)
	if err != nil {
		log.Printf("[tg] 序列化会话缓存失败: %v", err)
		return
	}
	if err := os.WriteFile(g.dialogsPath, b, 0o600); err != nil {
		log.Printf("[tg] 写入会话缓存失败: %v", err)
	}
}

// errNoAvatar 表示该会话没有头像 (调用方据此回退到 emoji 占位, HTTP 端点返回 404)。
var errNoAvatar = errors.New("该会话无头像")

// warmDialogs 后台拉一次会话以补全 peer/photoID (供头像下载用), 不阻塞调用方。
// 同一时刻只允许一个预热 (warmSem cap 1), 避免重复请求; 失败记日志。
func (g *GoTD) warmDialogs() {
	select {
	case g.warmSem <- struct{}{}:
	default:
		return // 已有预热在进行
	}
	go func() {
		defer func() { <-g.warmSem }()
		// 挂在应用上下文: app 退出时取消, 不让预热 RPC 拖到 120s 超时。
		if _, err := g.Dialogs(g.appCtx); err != nil {
			log.Printf("[tg] 头像预热拉取会话失败: %v", err)
		}
	}()
}

// chatPhoto 取群组/频道头像的 (photo_id, 内联缩略图原始字节)。
func chatPhoto(p tg.ChatPhotoClass) (int64, []byte) {
	if cp, ok := p.(*tg.ChatPhoto); ok {
		return cp.PhotoID, cp.StrippedThumb
	}
	return 0, nil
}

// userPhoto 取用户/机器人头像的 (photo_id, 内联缩略图原始字节)。
func userPhoto(p tg.UserProfilePhotoClass) (int64, []byte) {
	if up, ok := p.(*tg.UserProfilePhoto); ok {
		return up.PhotoID, up.StrippedThumb
	}
	return 0, nil
}

// writeThumbCache 展开会话自带的内联缩略图 (StrippedThumb) 并写盘 (<id>.thumb.jpg)。
// 已有缓存或无缩略图则跳过。关键: 缩略图随会话列表从主 DC 一次性返回, 写盘是纯本地操作、
// 零额外 RPC —— 不再为每个头像单独打 getChannels (那会在单连接 + 限流下排队超时)。
func (g *GoTD) writeThumbCache(peerID int64, thumb []byte) {
	if len(thumb) == 0 {
		return
	}
	path := g.thumbAvatarPath(peerID)
	if _, err := os.Stat(path); err == nil {
		return // 已有缩略图缓存
	}
	jpg, err := thumbnail.Expand(thumb)
	if err != nil || len(jpg) == 0 {
		return
	}
	if werr := os.WriteFile(path, jpg, 0o600); werr != nil {
		log.Printf("[tg] 写入缩略图缓存失败 peer=%d: %v", peerID, werr)
	}
}

func (g *GoTD) clearAvatarPath(peerID int64) string {
	return filepath.Join(g.avatarsDir, fmt.Sprintf("%d.jpg", peerID))
}
func (g *GoTD) thumbAvatarPath(peerID int64) string {
	return filepath.Join(g.avatarsDir, fmt.Sprintf("%d.thumb.jpg", peerID))
}

// AvatarBytes 返回会话头像 JPEG 字节; 第二返回值表示是否为清晰版。
//
// 策略 (仿 Telegram 官方客户端, 对"头像文件所在的次级 DC 经代理不可达"健壮):
//   - 清晰版磁盘缓存命中 → 直接返回 (isClear=true)。
//   - 否则用内联缩略图 (StrippedThumb, 随会话对象从主 DC 取得, 不依赖次级 DC) 即时返回
//     (isClear=false), 并在后台尝试下载清晰版升级磁盘缓存, 下次即清晰。
//   - 连缩略图都没有 (无头像) → errNoAvatar (端点 404 → 前端 emoji 占位)。
func (g *GoTD) AvatarBytes(ctx context.Context, peerID int64) ([]byte, bool, error) {
	if g.avatarsDir == "" || peerID == 0 {
		return nil, false, errNoAvatar
	}
	if b, err := os.ReadFile(g.clearAvatarPath(peerID)); err == nil {
		return b, true, nil // 清晰版缓存命中
	}
	if b, err := os.ReadFile(g.thumbAvatarPath(peerID)); err == nil {
		g.ensureClearDownload(peerID) // 缩略图命中: 即时返回 + 后台升级清晰版
		return b, false, nil
	}

	// 缩略图缺失 (无论 peer 是否已知): 缩略图只能随会话列表从主 DC 取得, 触发一次后台预热拉取
	// (单个 getDialogs RPC, 日志已证实稳定可用) —— 它会把所有会话的内联缩略图写盘并发
	// dialogs:changed。本次先 404 (前端 emoji 占位), 拉取完成后前端重取即得缩略图。
	g.warmDialogs()
	return nil, false, errNoAvatar
}

// downloadClearAvatar 从头像文件所在 DC 下载清晰头像并缩放到 160px。
func (g *GoTD) downloadClearAvatar(ctx context.Context, peerID, photoID int64) ([]byte, error) {
	g.mu.Lock()
	peer := g.peers[peerID]
	api := g.api
	g.mu.Unlock()
	if peer == nil || photoID == 0 || api == nil {
		return nil, errNoAvatar
	}
	var buf bytes.Buffer
	loc := &tg.InputPeerPhotoFileLocation{Peer: peer, PhotoID: photoID}
	if _, err := downloader.NewDownloader().Download(api, loc).Stream(ctx, &buf); err != nil {
		return nil, fmt.Errorf("下载头像失败: %w", err)
	}
	data := buf.Bytes()
	if small := downscaleJPEG(data, 160); small != nil {
		data = small
	}
	return data, nil
}

// clearFailState 记录某 peer 清晰头像下载的失败状态: 连续失败次数与下次可重试时间。
// 用退避冷却替代"一次失败即永久拉黑"—— 一次偶发网络抖动不应让该 peer 永久停在缩略图。
type clearFailState struct {
	count     int       // 连续失败次数 (成功后清零/删除)
	nextRetry time.Time // 在此之前不重试; 到期后前端再次请求该头像即重排
}

// clearRetryBackoff 按失败次数计算冷却时长: 30s 起翻倍, 封顶 30 分钟; 防移位溢出。
func clearRetryBackoff(count int) time.Duration {
	const maxBackoff = 30 * time.Minute
	if count < 1 {
		count = 1
	}
	if count > 10 {
		count = 10 // 第 7 次起已封顶, 钳制次数仅为防 <<(count-1) 溢出回绕
	}
	d := 30 * time.Second << (count - 1)
	if d > maxBackoff {
		return maxBackoff
	}
	return d
}

// clearRetryReady 判断某 peer 是否可重试清晰头像下载: 无失败记录、记录无法识别(保守放行)、
// 或冷却已到期 → 可重试; 冷却中 → 否。
func clearRetryReady(record any, now time.Time) bool {
	if record == nil {
		return true
	}
	st, ok := record.(clearFailState)
	if !ok {
		return true
	}
	return !now.Before(st.nextRetry)
}

// ensureClearDownload 把某 peer 排入清晰头像下载队列 (非阻塞, 去重)。
// 关键: 清晰头像文件在次级 DC (FILE_MIGRATE), gotd 建该 DC 子连接需在主 DC 上做
// auth.export/importAuthorization (约 5s 冷启动), 且该建连全程持有 subConnsMux 锁 ——
// 若并发涌入, 第一个建连一卡, 其余全堵在锁后一起超时。故改为单 worker 串行消费队列:
// 子连接只建一次、之后复用 (每个头像约 0.3s), 不撞冷启动锁, 也不与主 DC 前台流量争抢。
func (g *GoTD) ensureClearDownload(peerID int64) {
	if _, err := os.Stat(g.clearAvatarPath(peerID)); err == nil {
		return // 已有清晰版
	}
	if v, ok := g.clearFailed.Load(peerID); ok && !clearRetryReady(v, time.Now()) {
		return // 上次下载失败, 冷却中; 冷却到期后允许重排重试 (不永久卡缩略图)
	}
	g.mu.Lock()
	photoID := g.photoIDs[peerID]
	g.mu.Unlock()
	if photoID == 0 {
		return
	}
	if _, queued := g.clearQueued.LoadOrStore(peerID, true); queued {
		return // 已在队列中
	}
	select {
	case g.clearQueue <- peerID:
	default:
		g.clearQueued.Delete(peerID) // 队列满: 撤销标记, 下次再排
	}
}

// clearWorker 单 goroutine 串行下载清晰头像 (随 NewGoTD 启动, 整个客户端生命周期常驻)。
// 串行保证次级 DC 子连接只冷启动一次后持续复用, 避免并发建连撞 subConnsMux 锁导致雪崩超时。
func (g *GoTD) clearWorker() {
	for {
		var peerID int64
		select {
		case <-g.appCtx.Done():
			return
		case peerID = <-g.clearQueue:
		}
		g.clearQueued.Delete(peerID)

		if _, err := os.Stat(g.clearAvatarPath(peerID)); err == nil {
			continue // 期间已被下到 (理论上不会, 防御)
		}
		g.mu.Lock()
		photoID := g.photoIDs[peerID]
		g.mu.Unlock()
		if photoID == 0 {
			continue
		}

		ctx, cancel := context.WithTimeout(g.appCtx, 60*time.Second)
		data, err := g.downloadClearAvatar(ctx, peerID, photoID)
		cancel()
		if err != nil {
			// 任何失败都只是"暂时"的: 累加失败次数并按退避设冷却时间, 到期后前端再次请求
			// 该头像时会重排重试 —— 绝不永久拉黑 (一次偶发抖动/次级 DC 冷启动超时, 不应让
			// 该 peer 永久停在缩略图; avtest 已证实重试通常即成)。
			count := 1
			if v, ok := g.clearFailed.Load(peerID); ok {
				if st, ok := v.(clearFailState); ok {
					count = st.count + 1
				}
			}
			backoff := clearRetryBackoff(count)
			g.clearFailed.Store(peerID, clearFailState{count: count, nextRetry: time.Now().Add(backoff)})
			kind := "失败"
			if isTransientSendErr(err) {
				kind = "瞬断"
			}
			log.Printf("[tg] 清晰头像下载%s peer=%d (第%d次, %s 后可重试): %v", kind, peerID, count, backoff, err)
			continue
		}
		if err := os.WriteFile(g.clearAvatarPath(peerID), data, 0o600); err != nil {
			log.Printf("[tg] 写入清晰头像缓存失败 peer=%d: %v", peerID, err)
			continue
		}
		g.clearFailed.Delete(peerID) // 成功: 清除失败记录, 以后该 peer 命中清晰版缓存直接返回
		// 通知前端该 peer 清晰版已就位 → Avatar 组件重取, 原地把缩略图换成清晰版。
		// 只对实际下过的(=可见的)头像发, 非 327 个全发, 量可控; 前端按 peerID 精确匹配。
		g.emitEvent("avatar:ready", peerID)
	}
}

// startRun 用当前代理设置构建一个新的内部客户端并在后台运行。
func (g *GoTD) startRun() {
	g.mu.Lock()
	ready := make(chan struct{})
	done := make(chan struct{})
	runCtx, cancel := context.WithCancel(g.appCtx)
	g.ready, g.runDone, g.runCancel = ready, done, cancel
	g.stage, g.self, g.api, g.sender, g.runErr = core.StageLoggedOut, nil, nil, nil, nil
	proxyURL := g.proxyURL
	g.mu.Unlock()

	var once sync.Once
	markReady := func() { once.Do(func() { close(ready) }) }

	// 更新流分发器: 持续接收会话新消息, 用于签到回执验证 (事件监听)。
	// 用裸 dispatcher (不上重型 updates.Manager): 实时收消息足够, app 关闭期间漏的由
	// 调度器启动补查 (RecentIncoming) 兜底。私聊/机器人走 OnNewMessage, 群/频道走 OnNewChannelMessage。
	dispatcher := tg.NewUpdateDispatcher()
	dispatcher.OnNewMessage(func(_ context.Context, _ tg.Entities, u *tg.UpdateNewMessage) error {
		if m, ok := u.Message.(*tg.Message); ok {
			g.dispatchIncoming(m)
		}
		return nil
	})
	dispatcher.OnNewChannelMessage(func(_ context.Context, _ tg.Entities, u *tg.UpdateNewChannelMessage) error {
		if m, ok := u.Message.(*tg.Message); ok {
			g.dispatchIncoming(m)
		}
		return nil
	})

	opts := tdtelegram.Options{
		SessionStorage: &tdtelegram.FileSessionStorage{Path: g.sessionPath},
		Device:         tgDevice,
		UpdateHandler:  dispatcher,
		// 接上 gotd 内部日志 (连接/重连/RPC/FLOOD_WAIT/DC 迁移), 让协议层真相可见,
		// 排障不靠猜。默认 Info; TGCHECKIN_TG_DEBUG=1 升到 Debug (每个 RPC 收发)。
		Logger: tgLogger(),
		Middlewares: []tdtelegram.Middleware{
			// 必须用 SimpleWaiter (每调用各自重试), 不能用 scheduler 版 floodwait.Waiter:
			// 后者把所有 RPC 串到单 goroutine 同步 Invoke, 而头像下载触发 FILE_MIGRATE 时
			// gotd 要在该调用内部嵌套发 auth.export/importAuthorization 建次级 DC 子连接 ——
			// 嵌套 RPC 排不进已被外层占死的 goroutine → 自死锁, 直到 ctx 超时(实测每个冷启动卡
			// 满 90s 且拖垮同连接的 getDialogs)。SimpleWaiter 无全局串行, 嵌套迁移不阻塞。
			floodwait.NewSimpleWaiter(),
			// 自有 app_id 下放宽限流 (头像等会一次性多请求); SimpleWaiter 仍兜底真限流。
			ratelimit.New(rate.Every(50*time.Millisecond), 20),
		},
		RetryInterval: 5 * time.Second,
		MaxRetries:    5,
		DialTimeout:   10 * time.Second,
		ReconnectionBackoff: func() backoff.BackOff {
			b := backoff.NewExponentialBackOff()
			b.Multiplier = 1.1
			b.MaxInterval = 10 * time.Second
			b.MaxElapsedTime = 0 // 桌面应用: 一直重试
			return b
		},
	}
	if dial := buildDial(proxyURL); dial != nil {
		opts.Resolver = dcs.Plain(dcs.PlainOptions{Dial: dial})
	}

	client := tdtelegram.NewClient(g.appID, g.appHash, opts)
	g.mu.Lock()
	g.client = client
	g.mu.Unlock()

	go func() {
		defer close(done)
		// 直接 client.Run (SimpleWaiter 是普通中间件, 无需 waiter.Run 包裹)。
		err := client.Run(runCtx, func(rctx context.Context) error {
			g.mu.Lock()
			g.api = client.API()
			g.sender = message.NewSender(g.api)
			g.mu.Unlock()
			authed := false
			if st, e := client.Auth().Status(rctx); e == nil && st.Authorized {
				g.setAuthorized(rctx)
				authed = true
			}
			log.Printf("[tg] 已连接 (authorized=%t)", authed)
			markReady()
			// 不在启动时预拉会话: 每次启动都拉全部会话会反复触发 FLOOD_WAIT。
			// 会话改为打开选择器时懒加载; 签到所需 peer 与头像所需 photoID 均已
			// 持久化 (peers.json), 重启后无需拉会话即可工作。
			<-rctx.Done()
			return rctx.Err()
		})
		if err != nil && g.appCtx.Err() == nil {
			log.Printf("[tg] 连接断开/失败: %v", err)
		}
		g.mu.Lock()
		g.runErr = err
		g.mu.Unlock()
		markReady()
	}()
}

// Close 停止该客户端的连接循环并等待退出 (移除账号时用)。
// 与 app 退出 (appCtx 取消) 不同, Close 只终结这一个客户端实例。
func (g *GoTD) Close() {
	g.mu.Lock()
	cancel, done := g.runCancel, g.runDone
	g.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			log.Printf("[tg] Close: 等待连接循环退出超时 (继续)")
		}
	}
}

// SetProxy 切换代理并重连 (空串 = 直连), 阻塞等待连接结果并返回。
// 返回 nil 表示已连上 Telegram; 否则为连接失败/超时, 供前端反馈。
func (g *GoTD) SetProxy(ctx context.Context, proxyURL string) error {
	g.mu.Lock()
	changed := g.proxyURL != proxyURL || g.client == nil
	g.proxyURL = proxyURL
	cancel, done := g.runCancel, g.runDone
	g.mu.Unlock()

	if changed {
		if cancel != nil {
			cancel()
		}
		if done != nil {
			<-done // 等旧连接完全停止, 释放 session 文件
		}
		g.startRun()
	}
	return g.waitReady(ctx, 20*time.Second)
}

// SetCredentials 切换 app_id/api_hash 并用新凭据重连 (与 SetProxy 同构, 复用 startRun)。
// 复用现有 session 存储: 若 Telegram 仍认旧 session, 保持登录; 否则连上后判定未登录,
// 由前端登录门禁引导用新凭据重新登录 —— 全程无需重启应用。
func (g *GoTD) SetCredentials(ctx context.Context, appID int, appHash string) error {
	g.mu.Lock()
	changed := g.appID != appID || g.appHash != appHash || g.client == nil
	g.appID, g.appHash = appID, appHash
	cancel, done := g.runCancel, g.runDone
	g.mu.Unlock()

	if changed {
		if cancel != nil {
			cancel()
		}
		if done != nil {
			<-done
		}
		g.startRun()
	}
	return g.waitReady(ctx, 20*time.Second)
}

func (g *GoTD) waitReady(ctx context.Context, timeout time.Duration) error {
	g.mu.Lock()
	ready := g.ready
	g.mu.Unlock()
	select {
	case <-ready:
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.runErr
	case <-time.After(timeout):
		return fmt.Errorf("连接 Telegram 超时, 请检查网络或代理设置")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g *GoTD) setAuthorized(ctx context.Context) {
	self, err := g.client.Self(ctx)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stage = core.StageAuthorized
	if err == nil {
		g.self = self
	}
}

func (g *GoTD) Account(ctx context.Context) (core.Account, error) {
	// 等首次连接就绪再回报状态, 避免启动时客户端尚未连上 (会话已存在却被误判未登录)。
	// 连上后 ready 已关闭, 此调用立即返回。
	_ = g.waitReady(ctx, 15*time.Second)

	g.mu.Lock()
	defer g.mu.Unlock()
	acc := core.Account{Stage: g.stage, Phone: g.phone}
	if g.self != nil {
		acc.UserID = g.self.ID
		acc.Phone = g.self.Phone
		acc.DisplayName = strings.TrimSpace(g.self.FirstName + " " + g.self.LastName)
		if acc.DisplayName == "" {
			acc.DisplayName = g.self.Username
		}
	}
	return acc, nil
}

func (g *GoTD) StartLogin(ctx context.Context, phone string) error {
	if err := g.waitReady(ctx, 30*time.Second); err != nil {
		return err
	}
	sent, err := g.client.Auth().SendCode(ctx, phone, auth.SendCodeOptions{})
	if err != nil {
		return fmt.Errorf("发送验证码失败: %w", err)
	}
	code, ok := sent.(*tg.AuthSentCode)
	if !ok {
		return fmt.Errorf("意外的发码响应类型 %T", sent)
	}
	g.mu.Lock()
	g.phone = phone
	g.codeHash = code.PhoneCodeHash
	g.stage = core.StageNeedCode
	g.mu.Unlock()
	return nil
}

func (g *GoTD) SubmitCode(ctx context.Context, code string) (core.Account, error) {
	g.mu.Lock()
	phone, hash := g.phone, g.codeHash
	g.mu.Unlock()

	_, err := g.client.Auth().SignIn(ctx, phone, code, hash)
	if errors.Is(err, auth.ErrPasswordAuthNeeded) {
		g.mu.Lock()
		g.stage = core.StageNeedPassword
		g.mu.Unlock()
		return g.Account(ctx)
	}
	if err != nil {
		return core.Account{}, fmt.Errorf("验证码登录失败: %w", err)
	}
	g.setAuthorized(ctx)
	return g.Account(ctx)
}

func (g *GoTD) SubmitPassword(ctx context.Context, password string) (core.Account, error) {
	if _, err := g.client.Auth().Password(ctx, password); err != nil {
		return core.Account{}, fmt.Errorf("两步验证失败: %w", err)
	}
	g.setAuthorized(ctx)
	return g.Account(ctx)
}

func (g *GoTD) Logout(ctx context.Context) error {
	g.mu.Lock()
	api := g.api
	g.mu.Unlock()
	if api != nil {
		// 远端登出失败不阻塞本地清理 (用户仍视为已登出), 但记录原因。
		if _, err := api.AuthLogOut(ctx); err != nil {
			log.Printf("[tg] 远端登出失败 (本地仍清理): %v", err)
		}
	}
	g.mu.Lock()
	g.stage = core.StageLoggedOut
	g.self = nil
	g.phone = ""
	g.codeHash = ""
	g.peers = map[int64]tg.InputPeerClass{}
	g.photoIDs = map[int64]int64{}
	g.dialogsCache = nil
	g.mu.Unlock()
	_ = os.Remove(g.sessionPath)
	_ = os.Remove(g.peersPath)     // peer 缓存属于该账号, 退出登录一并清除
	_ = os.Remove(g.dialogsPath)   // 会话列表缓存同理
	_ = os.RemoveAll(g.avatarsDir) // 头像磁盘缓存同理
	return nil
}

// dialogsTTL 是会话列表缓存有效期; 期内直接命中缓存, 过期后台静默刷新。
const dialogsTTL = 5 * time.Minute

// Dialogs 返回会话列表 (stale-while-revalidate)。
// 有缓存就立即返回 (秒开); 过期则后台静默刷新; 仅冷启动阻塞拉取。
func (g *GoTD) Dialogs(ctx context.Context) ([]core.Dialog, error) {
	g.mu.Lock()
	cache := g.dialogsCache
	stale := cache == nil || time.Since(g.dialogsAt) >= dialogsTTL
	g.mu.Unlock()
	if cache != nil {
		if stale {
			go func() {
				// 挂在应用上下文: app 退出时取消后台刷新。
				if _, err := g.fetchDialogs(g.appCtx); err != nil {
					log.Printf("[tg] 后台刷新会话失败: %v", err)
				}
			}()
		}
		return cache, nil
	}
	return g.fetchDialogs(ctx)
}

// RefreshDialogs 强制绕过缓存重新拉取会话列表, 返回最新结果。
// 用于用户中途建群/进群/退群后主动同步 (缓存的 stale-while-revalidate 不够实时)。
func (g *GoTD) RefreshDialogs(ctx context.Context) ([]core.Dialog, error) {
	g.mu.Lock()
	g.dialogsAt = time.Time{} // 标记缓存过期, 使 fetchDialogs 真正重新拉取
	g.mu.Unlock()
	return g.fetchDialogs(ctx)
}

// fetchDialogs 向 Telegram 拉取会话并刷新缓存 (串行化, 避免并发重复请求)。
func (g *GoTD) fetchDialogs(ctx context.Context) ([]core.Dialog, error) {
	g.fetchMu.Lock()
	defer g.fetchMu.Unlock()
	// 等锁期间可能已被其它调用刷新。
	g.mu.Lock()
	if g.dialogsCache != nil && time.Since(g.dialogsAt) < dialogsTTL {
		c := g.dialogsCache
		g.mu.Unlock()
		return c, nil
	}
	api := g.api
	g.mu.Unlock()
	if api == nil {
		return nil, fmt.Errorf("客户端尚未就绪")
	}

	// 限时, 避免代理慢时无限阻塞。给足窗口让 FLOOD_WAIT 的等待跑完再返回 ——
	// 关键: 超时若比限流等待还短, floodwait waiter 会在 sleep 途中被 cancel、
	// 永远等不完, 每次重试又重新触发限流形成死循环。故设得足够长 (2 分钟);
	// 选择器已用持久化缓存秒开、刷新在后台, 长超时不卡交互。
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()

	// 分页拉全部会话: MessagesGetDialogs 单次最多约 100 条, 机器人不如群组活跃,
	// 常被挤出最近 100 个会话 → 必须翻页, 否则选择器里看不到、选不了机器人。
	// 同时拉 主文件夹(0) + 归档文件夹(1): 归档里的群/机器人仍是有效签到目标, 不拉
	// 就拿不到其 peer (access_hash), 重启后定时签到会报 "找不到会话对应的 peer"。
	var allDialogs []tg.DialogClass
	chatByID := map[int64]tg.ChatClass{}
	userByID := map[int64]*tg.User{}
	const dialogPageSize = 100
	const maxPagesPerFolder = 10 // 每文件夹上限 ~1000 会话, 兜底防异常翻页

	for _, folderID := range []int{0, 1} {
		var offsetDate, offsetID int
		var offsetPeer tg.InputPeerClass = &tg.InputPeerEmpty{}
	pages:
		for range maxPagesPerFolder {
			req := &tg.MessagesGetDialogsRequest{
				OffsetDate: offsetDate,
				OffsetID:   offsetID,
				OffsetPeer: offsetPeer,
				Limit:      dialogPageSize,
			}
			if folderID != 0 {
				req.SetFolderID(folderID) // 0 = 主文件夹(默认, 不显式设); 1 = 归档
			}
			res, err := api.MessagesGetDialogs(ctx, req)
			if err != nil {
				if folderID == 0 {
					return nil, fmt.Errorf("拉取会话失败: %w", err) // 主文件夹失败才致命
				}
				break pages // 归档拉取失败不致命, 跳过
			}
			var pageDialogs []tg.DialogClass
			var pageChats []tg.ChatClass
			var pageUsers []tg.UserClass
			var pageMessages []tg.MessageClass
			complete := false
			switch d := res.(type) {
			case *tg.MessagesDialogs:
				pageDialogs, pageChats, pageUsers, pageMessages = d.Dialogs, d.Chats, d.Users, d.Messages
				complete = true // 一次返回全部, 无更多页
			case *tg.MessagesDialogsSlice:
				pageDialogs, pageChats, pageUsers, pageMessages = d.Dialogs, d.Chats, d.Users, d.Messages
			default:
				return nil, fmt.Errorf("意外的会话响应类型 %T", res)
			}
			for _, c := range pageChats {
				switch ch := c.(type) {
				case *tg.Chat:
					chatByID[ch.ID] = ch
				case *tg.Channel:
					chatByID[ch.ID] = ch
				}
			}
			for _, u := range pageUsers {
				if usr, ok := u.(*tg.User); ok {
					userByID[usr.ID] = usr
				}
			}
			allDialogs = append(allDialogs, pageDialogs...)
			if complete || len(pageDialogs) < dialogPageSize {
				break // 一次返回全部, 或不足一页 = 该文件夹已到末尾
			}
			// 以本页最后一个会话推导下一页偏移 (date/id/peer)。
			last, ok := pageDialogs[len(pageDialogs)-1].(*tg.Dialog)
			if !ok {
				break
			}
			offsetID = last.TopMessage
			offsetDate = topMessageDate(pageMessages, last.TopMessage)
			offsetPeer = offsetInputPeer(last.Peer, chatByID, userByID)
			if offsetPeer == nil {
				break
			}
		}
	}

	// 拉文件夹规则 (失败不致命, 仅表示无文件夹)。
	rules, folders := fetchFilters(ctx, api)

	// 遍历真实会话列表 (而非实体数组), 每个会话一条, 按 peerID 去重 (翻页可能重叠),
	// 不混入被引用的非会话实体。
	out := make([]core.Dialog, 0, len(allDialogs))
	seen := map[int64]bool{}
	// 内联缩略图随会话对象一并返回, 先在锁内连同 peer 收集, 解锁后再写盘 (避免持锁做文件 IO)。
	type peerThumb struct {
		id    int64
		thumb []byte
	}
	var thumbs []peerThumb
	g.mu.Lock()
	for _, dc := range allDialogs {
		dlg, ok := dc.(*tg.Dialog)
		if !ok {
			continue
		}
		switch p := dlg.Peer.(type) {
		case *tg.PeerChat:
			ch, ok := chatByID[p.ChatID].(*tg.Chat)
			if !ok || seen[ch.ID] {
				continue
			}
			seen[ch.ID] = true
			g.peers[ch.ID] = &tg.InputPeerChat{ChatID: ch.ID}
			pid, thumb := chatPhoto(ch.Photo)
			g.photoIDs[ch.ID] = pid
			thumbs = append(thumbs, peerThumb{ch.ID, thumb})
			out = append(out, core.Dialog{
				PeerID: ch.ID, Title: ch.Title, Kind: core.KindGroup, Members: ch.ParticipantsCount,
				FolderIDs: foldersForPeer(rules, ch.ID, core.KindGroup),
			})
		case *tg.PeerChannel:
			ch, ok := chatByID[p.ChannelID].(*tg.Channel)
			if !ok || seen[ch.ID] {
				continue
			}
			seen[ch.ID] = true
			g.peers[ch.ID] = &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}
			pid, thumb := chatPhoto(ch.Photo)
			g.photoIDs[ch.ID] = pid
			thumbs = append(thumbs, peerThumb{ch.ID, thumb})
			kind := core.KindGroup
			if ch.Broadcast {
				kind = core.KindChannel
			}
			out = append(out, core.Dialog{
				PeerID: ch.ID, Title: ch.Title, Username: at(ch.Username), Kind: kind, Members: ch.ParticipantsCount,
				IsForum: ch.Forum, FolderIDs: foldersForPeer(rules, ch.ID, kind),
			})
		case *tg.PeerUser:
			usr, ok := userByID[p.UserID]
			if !ok || !usr.Bot || seen[usr.ID] { // 只收机器人
				continue
			}
			seen[usr.ID] = true
			g.peers[usr.ID] = &tg.InputPeerUser{UserID: usr.ID, AccessHash: usr.AccessHash}
			pid, thumb := userPhoto(usr.Photo)
			g.photoIDs[usr.ID] = pid
			thumbs = append(thumbs, peerThumb{usr.ID, thumb})
			out = append(out, core.Dialog{
				PeerID: usr.ID, Title: strings.TrimSpace(usr.FirstName + " " + usr.LastName),
				Username: at(usr.Username), Kind: core.KindBot,
				FolderIDs: foldersForPeer(rules, usr.ID, core.KindBot),
			})
		}
	}
	g.dialogsCache = out
	g.foldersCache = folders
	g.dialogsAt = time.Now()
	g.mu.Unlock()

	// 把会话自带的内联缩略图写盘 —— 零额外 RPC, 头像随会话列表即时可用 (解锁后做文件 IO)。
	for _, t := range thumbs {
		g.writeThumbCache(t.id, t.thumb)
	}

	// 持久化最新 peer access_hash 与会话列表, 使下次重启无需先拉会话即可签到, 选择器秒开。
	g.savePeers()
	g.saveDialogsCache()

	// 通知前端会话列表已更新 (后台 stale 刷新、或中途建群/进群后同步时, 让选择器实时跟进)。
	g.emitEvent("dialogs:changed")

	// 清晰头像不在此预拉: 改为前端按需经 /avatars/{peerId} 端点拉取 (见 AvatarBytes)。
	// 只下载可见的、命中磁盘缓存秒返回, 避免启动时一拥而上下载全部导致整批超时。
	return out, nil
}

// Folders 返回缓存的文件夹列表 (若未缓存则先拉一次会话)。
func (g *GoTD) Folders(ctx context.Context) ([]core.Folder, error) {
	g.mu.Lock()
	cache := g.foldersCache
	has := g.dialogsCache != nil
	g.mu.Unlock()
	if !has {
		if _, err := g.Dialogs(ctx); err != nil {
			return nil, err
		}
		g.mu.Lock()
		cache = g.foldersCache
		g.mu.Unlock()
	}
	return cache, nil
}

// Topics 返回某 forum 群的话题列表。
func (g *GoTD) Topics(ctx context.Context, peerID int64) ([]core.Topic, error) {
	g.mu.Lock()
	p := g.peers[peerID]
	api := g.api
	g.mu.Unlock()
	ipc, ok := p.(*tg.InputPeerChannel)
	if !ok {
		return nil, fmt.Errorf("会话 %d 不是频道/群", peerID)
	}
	if api == nil {
		return nil, fmt.Errorf("客户端尚未就绪")
	}
	res, err := api.MessagesGetForumTopics(ctx, &tg.MessagesGetForumTopicsRequest{
		Peer:  ipc,
		Limit: 100,
	})
	if err != nil {
		return nil, fmt.Errorf("拉取话题失败: %w", err)
	}
	out := make([]core.Topic, 0, len(res.Topics))
	for _, t := range res.Topics {
		if ft, ok := t.(*tg.ForumTopic); ok {
			out = append(out, core.Topic{ID: ft.ID, Title: ft.Title})
		}
	}
	return out, nil
}

// ResolvePeer 按 @username 解析任意机器人/频道/群 (不依赖它在最近会话列表里)。
// 解析成功会把 InputPeer 存入 g.peers, 使后续 SendMessage/Topics 可用。
func (g *GoTD) ResolvePeer(ctx context.Context, username string) (core.Dialog, error) {
	g.mu.Lock()
	api := g.api
	g.mu.Unlock()
	if api == nil {
		return core.Dialog{}, fmt.Errorf("客户端尚未就绪")
	}

	// 容忍 "@name" 与 "t.me/name" / "https://t.me/name" 形式。
	uname := strings.TrimSpace(username)
	uname = strings.TrimPrefix(uname, "@")
	if i := strings.LastIndex(uname, "/"); i >= 0 {
		uname = uname[i+1:]
	}
	if uname == "" {
		return core.Dialog{}, fmt.Errorf("请输入用户名")
	}

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: uname})
	if err != nil {
		return core.Dialog{}, fmt.Errorf("解析 @%s 失败: %w", uname, err)
	}

	chatByID := make(map[int64]tg.ChatClass, len(res.Chats))
	for _, c := range res.Chats {
		switch ch := c.(type) {
		case *tg.Chat:
			chatByID[ch.ID] = ch
		case *tg.Channel:
			chatByID[ch.ID] = ch
		}
	}
	userByID := make(map[int64]*tg.User, len(res.Users))
	for _, u := range res.Users {
		if usr, ok := u.(*tg.User); ok {
			userByID[usr.ID] = usr
		}
	}

	g.mu.Lock()
	// 缩略图先收集到局部变量, 解锁后再写盘 —— 持锁做文件 I/O 会拖住整把锁
	// (连带 SendMessage/消息分发), fetchDialogs 是同款处理。
	// defer LIFO: Unlock → 写缩略图 → savePeers, 后两者都在锁外执行。
	var thumbID int64
	var thumbData []byte
	defer g.savePeers()
	defer func() {
		if thumbID != 0 {
			g.writeThumbCache(thumbID, thumbData)
		}
	}()
	defer g.mu.Unlock()
	switch p := res.Peer.(type) {
	case *tg.PeerUser:
		usr, ok := userByID[p.UserID]
		if !ok {
			return core.Dialog{}, fmt.Errorf("未找到用户")
		}
		if !usr.Bot {
			return core.Dialog{}, fmt.Errorf("@%s 是普通用户, 暂只支持机器人/群组/频道", uname)
		}
		g.peers[usr.ID] = &tg.InputPeerUser{UserID: usr.ID, AccessHash: usr.AccessHash}
		pid, thumb := userPhoto(usr.Photo)
		g.photoIDs[usr.ID] = pid
		thumbID, thumbData = usr.ID, thumb
		return core.Dialog{
			PeerID: usr.ID, Title: strings.TrimSpace(usr.FirstName + " " + usr.LastName),
			Username: at(usr.Username), Kind: core.KindBot,
		}, nil
	case *tg.PeerChannel:
		ch, ok := chatByID[p.ChannelID].(*tg.Channel)
		if !ok {
			return core.Dialog{}, fmt.Errorf("未找到频道/群")
		}
		g.peers[ch.ID] = &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}
		pid, thumb := chatPhoto(ch.Photo)
		g.photoIDs[ch.ID] = pid
		thumbID, thumbData = ch.ID, thumb
		kind := core.KindGroup
		if ch.Broadcast {
			kind = core.KindChannel
		}
		return core.Dialog{
			PeerID: ch.ID, Title: ch.Title, Username: at(ch.Username), Kind: kind,
			Members: ch.ParticipantsCount, IsForum: ch.Forum,
		}, nil
	case *tg.PeerChat:
		ch, ok := chatByID[p.ChatID].(*tg.Chat)
		if !ok {
			return core.Dialog{}, fmt.Errorf("未找到群组")
		}
		g.peers[ch.ID] = &tg.InputPeerChat{ChatID: ch.ID}
		pid, thumb := chatPhoto(ch.Photo)
		g.photoIDs[ch.ID] = pid
		thumbID, thumbData = ch.ID, thumb
		return core.Dialog{
			PeerID: ch.ID, Title: ch.Title, Kind: core.KindGroup, Members: ch.ParticipantsCount,
		}, nil
	default:
		return core.Dialog{}, fmt.Errorf("不支持的目标类型")
	}
}

func (g *GoTD) SendMessage(ctx context.Context, peerID int64, topicID int, text string) error {
	// 启动初期调度器可能在客户端连上前就触发到期签到 → 先等首次连接就绪,
	// 否则会因 sender/api 尚未就绪或连接未建立而失败。
	if err := g.waitReady(ctx, 30*time.Second); err != nil {
		return fmt.Errorf("连接未就绪: %w", err)
	}

	peer, ok := g.lookupPeer(peerID)
	if !ok {
		// 强制重新拉取 (含归档), 而非用可能不含该 peer 的旧缓存。
		if _, err := g.RefreshDialogs(ctx); err != nil {
			return err
		}
		if peer, ok = g.lookupPeer(peerID); !ok {
			return fmt.Errorf("找不到会话 %d 对应的 peer (可能已退群或无权限)", peerID)
		}
	}

	// 重试策略:
	//   - 连接瞬断 (connection dead): gotd 后台自动重连, 短退避后重试, 避免偶发抖动烧掉当天签到。
	//   - peer 失效 (持久化的 access_hash 过期): 强制重拉一次会话, 用最新 peer 重试 (仅一次)。
	//   - 其它错误 (权限/参数等): 立即返回, 不重试。
	var lastErr error
	refreshedStale := false
	for range 4 {
		err := g.sendOnce(ctx, peer, topicID, text)
		if err == nil {
			return nil
		}
		lastErr = err
		switch {
		case isStalePeerErr(err) && !refreshedStale:
			refreshedStale = true
			if _, rerr := g.RefreshDialogs(ctx); rerr != nil {
				return err
			}
			p, ok := g.lookupPeer(peerID)
			if !ok {
				return fmt.Errorf("找不到会话 %d 对应的 peer (可能已退群或无权限)", peerID)
			}
			peer = p // 用刷新后的最新 peer 立即重试
		case isTransientSendErr(err):
			select {
			case <-time.After(3 * time.Second):
			case <-ctx.Done():
				return ctx.Err()
			}
		default:
			return err // 非可恢复错误
		}
	}
	return lastErr
}

// isStalePeerErr 判断错误是否为 peer (access_hash) 失效, 需重拉会话刷新后重试。
func isStalePeerErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	for _, s := range []string{"PEER_ID_INVALID", "CHANNEL_INVALID", "USER_ID_INVALID", "INPUT_USER_DEACTIVATED", "CHANNEL_PRIVATE", "access_hash"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// sendOnce 执行一次实际发送 (普通消息或 forum 话题消息)。
func (g *GoTD) sendOnce(ctx context.Context, peer tg.InputPeerClass, topicID int, text string) error {
	g.mu.Lock()
	sender := g.sender
	api := g.api
	g.mu.Unlock()

	// 发到 forum 群的指定话题: 用 ReplyTo.TopMsgID 精确投递。
	if topicID > 0 {
		if api == nil {
			return fmt.Errorf("客户端尚未就绪")
		}
		_, err := api.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
			Peer:     peer,
			Message:  text,
			RandomID: rand.Int63(),
			ReplyTo:  &tg.InputReplyToMessage{TopMsgID: topicID},
		})
		if err != nil {
			return fmt.Errorf("发送话题消息失败: %w", err)
		}
		return nil
	}

	if sender == nil {
		return fmt.Errorf("客户端尚未就绪")
	}
	if _, err := sender.To(peer).Text(ctx, text); err != nil {
		return fmt.Errorf("发送消息失败: %w", err)
	}
	return nil
}

// isTransientSendErr 判断发送错误是否为可重试的连接瞬断 (gotd 会自动重连)。
func isTransientSendErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	for _, s := range []string{"connection dead", "waitSession", "unexpected EOF", "deadline exceeded", "engine was closed", "connection reset"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// SubscribeMessages 注册会话新消息回调 (回执验证用)。回调在更新流 goroutine 中被调用。
// 客户端重连会重建内部 client 与 dispatcher, 但回调保存在 g 上, startRun 每次重新挂接。
func (g *GoTD) SubscribeMessages(fn func(core.IncomingMessage)) {
	g.mu.Lock()
	g.onMessage = fn
	g.mu.Unlock()
}

// dispatchIncoming 把更新流里的一条消息归一化后转交订阅者 (跳过自己发的)。
func (g *GoTD) dispatchIncoming(msg *tg.Message) {
	if msg == nil || msg.Out {
		return
	}
	txt := strings.TrimSpace(msg.Message)
	if txt == "" {
		return
	}
	peerID := peerClassID(msg.PeerID)
	if peerID == 0 {
		return
	}
	g.mu.Lock()
	fn := g.onMessage
	g.mu.Unlock()
	if fn != nil {
		fn(core.IncomingMessage{PeerID: peerID, Text: txt, Date: int64(msg.Date)})
	}
}

// RecentIncoming 拉一次会话历史, 返回 sinceUnix 之后对端 (非自己) 的新消息 (启动补查漏掉的回执)。
func (g *GoTD) RecentIncoming(ctx context.Context, peerID int64, sinceUnix int64) ([]core.IncomingMessage, error) {
	peer, ok := g.lookupPeer(peerID)
	if !ok {
		return nil, nil
	}
	g.mu.Lock()
	api := g.api
	g.mu.Unlock()
	if api == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	hist, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: peer, Limit: 20})
	if err != nil {
		return nil, fmt.Errorf("拉取会话历史失败: %w", err)
	}
	return incomingSince(hist, peerID, sinceUnix), nil
}

// incomingSince 从历史响应中取 date>=sinceUnix 且非自己发送的消息 (按时间正序返回)。
func incomingSince(res tg.MessagesMessagesClass, peerID, sinceUnix int64) []core.IncomingMessage {
	var msgs []tg.MessageClass
	switch m := res.(type) {
	case *tg.MessagesMessages:
		msgs = m.Messages
	case *tg.MessagesMessagesSlice:
		msgs = m.Messages
	case *tg.MessagesChannelMessages:
		msgs = m.Messages
	default:
		return nil
	}
	var out []core.IncomingMessage
	for _, mc := range msgs {
		msg, ok := mc.(*tg.Message)
		if !ok {
			continue
		}
		if int64(msg.Date) < sinceUnix || msg.Out {
			continue
		}
		if txt := strings.TrimSpace(msg.Message); txt != "" {
			out = append(out, core.IncomingMessage{PeerID: peerID, Text: txt, Date: int64(msg.Date)})
		}
	}
	// getHistory 倒序返回 → 反转为正序 (按时间先后判定)。
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// peerClassID 取出 tg.PeerClass 的数值 ID。
func peerClassID(p tg.PeerClass) int64 {
	switch v := p.(type) {
	case *tg.PeerUser:
		return v.UserID
	case *tg.PeerChat:
		return v.ChatID
	case *tg.PeerChannel:
		return v.ChannelID
	default:
		return 0
	}
}

func (g *GoTD) lookupPeer(peerID int64) (tg.InputPeerClass, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.peers[peerID]
	return p, ok
}

// folderRule 是预处理后的文件夹成员判定规则。
type folderRule struct {
	id                       int
	include, exclude         map[int64]bool
	groups, broadcasts, bots bool
	chatlist                 bool // 共享文件夹: 仅显式包含
}

// topMessageDate 在消息数组里按 ID 找到会话的置顶消息日期 (分页偏移用)。
func topMessageDate(messages []tg.MessageClass, msgID int) int {
	for _, m := range messages {
		if m.GetID() != msgID {
			continue
		}
		switch msg := m.(type) {
		case *tg.Message:
			return msg.Date
		case *tg.MessageService:
			return msg.Date
		}
	}
	return 0
}

// offsetInputPeer 把会话 peer 转成分页偏移所需的 InputPeer (带 access_hash)。
func offsetInputPeer(peer tg.PeerClass, chatByID map[int64]tg.ChatClass, userByID map[int64]*tg.User) tg.InputPeerClass {
	switch p := peer.(type) {
	case *tg.PeerChat:
		return &tg.InputPeerChat{ChatID: p.ChatID}
	case *tg.PeerChannel:
		if ch, ok := chatByID[p.ChannelID].(*tg.Channel); ok {
			return &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}
		}
	case *tg.PeerUser:
		if usr, ok := userByID[p.UserID]; ok {
			return &tg.InputPeerUser{UserID: usr.ID, AccessHash: usr.AccessHash}
		}
	}
	return nil
}

// fetchFilters 拉取 Telegram 文件夹并预处理成判定规则 + 展示用列表。失败返回空。
func fetchFilters(ctx context.Context, api *tg.Client) ([]folderRule, []core.Folder) {
	res, err := api.MessagesGetDialogFilters(ctx)
	if err != nil {
		return nil, nil
	}
	var rules []folderRule
	var folders []core.Folder
	for _, f := range res.Filters {
		switch flt := f.(type) {
		case *tg.DialogFilter:
			rules = append(rules, folderRule{
				id:      flt.ID,
				include: peerSet(flt.IncludePeers, flt.PinnedPeers),
				exclude: peerSet(flt.ExcludePeers),
				groups:  flt.Groups, broadcasts: flt.Broadcasts, bots: flt.Bots,
			})
			folders = append(folders, core.Folder{ID: flt.ID, Title: flt.Title.Text})
		case *tg.DialogFilterChatlist:
			rules = append(rules, folderRule{
				id:       flt.ID,
				include:  peerSet(flt.IncludePeers, flt.PinnedPeers),
				chatlist: true,
			})
			folders = append(folders, core.Folder{ID: flt.ID, Title: flt.Title.Text})
		}
	}
	return rules, folders
}

// foldersForPeer 返回某会话所属的文件夹 ID 列表。
func foldersForPeer(rules []folderRule, peerID int64, kind core.DialogKind) []int {
	var ids []int
	for _, r := range rules {
		if r.exclude[peerID] {
			continue
		}
		in := r.include[peerID]
		if !in && !r.chatlist {
			switch kind {
			case core.KindGroup:
				in = r.groups
			case core.KindChannel:
				in = r.broadcasts
			case core.KindBot:
				in = r.bots
			}
		}
		if in {
			ids = append(ids, r.id)
		}
	}
	return ids
}

// peerSet 把若干 InputPeer 列表合成 peerID 集合。
func peerSet(lists ...[]tg.InputPeerClass) map[int64]bool {
	m := map[int64]bool{}
	for _, l := range lists {
		for _, p := range l {
			if id := inputPeerID(p); id != 0 {
				m[id] = true
			}
		}
	}
	return m
}

// downscaleJPEG 把 JPEG 缩到 size×size; 失败返回 nil (调用方保留原图)。
func downscaleJPEG(data []byte, size int) []byte {
	src, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	var buf bytes.Buffer
	if jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 82}) != nil {
		return nil
	}
	return buf.Bytes()
}

// inputPeerID 取出 InputPeer 的数值 ID (聊天/频道/用户)。
func inputPeerID(p tg.InputPeerClass) int64 {
	switch v := p.(type) {
	case *tg.InputPeerChat:
		return v.ChatID
	case *tg.InputPeerChannel:
		return v.ChannelID
	case *tg.InputPeerUser:
		return v.UserID
	default:
		return 0
	}
}

// buildDial 把代理 URL 转成 gotd 的拨号函数; 空串或不支持返回 nil (直连)。
// 支持 socks5 与 http(s) CONNECT。
func buildDial(proxyURL string) dcs.DialFunc {
	if proxyURL == "" {
		return nil
	}
	u, err := url.Parse(proxyURL)
	if err != nil {
		return nil
	}
	var a *proxy.Auth
	if u.User != nil {
		a = &proxy.Auth{User: u.User.Username()}
		if p, ok := u.User.Password(); ok {
			a.Password = p
		}
	}
	var base dcs.DialFunc
	switch u.Scheme {
	case "socks5", "socks5h":
		d, err := proxy.SOCKS5("tcp", u.Host, a, proxy.Direct)
		if err != nil {
			return nil
		}
		cd, ok := d.(proxy.ContextDialer)
		if !ok {
			return nil
		}
		base = cd.DialContext
	case "http", "https":
		base = httpConnectDialer(u.Host, a)
	default:
		return nil
	}
	return withDialTimeout(base, 12*time.Second)
}

// withDialTimeout 给每次拨号强制一个超时, 并记录拨号的目标地址与结果。关键:
//   - gotd 的 DialTimeout 在 dcs.Plain 自定义 Dial 下未必生效, 某 DC 候选地址不可达时
//     拨号会一直挂起、也不轮换到下一候选 → 强制超时使坏候选快速失败、触发轮换/重试。
//   - 日志打出每次拨的 IP:端口 与 成功/失败 —— 用于确认"主 DC 通、文件所在次级 DC 拨哪个
//     地址、为何不通"(是 IPv6 / 某被屏蔽 IP / 过时地址), 不靠猜。
func withDialTimeout(base dcs.DialFunc, timeout time.Duration) dcs.DialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		start := time.Now()
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		conn, err := base(ctx, network, addr)
		took := time.Since(start).Round(time.Millisecond)
		if err != nil {
			log.Printf("[tg] 拨号失败 %s (耗时 %s): %v", addr, took, err)
		} else {
			log.Printf("[tg] 拨号成功 %s (耗时 %s)", addr, took)
		}
		return conn, err
	}
}

// httpConnectDialer 通过 HTTP CONNECT 代理建立隧道。
func httpConnectDialer(proxyHost string, a *proxy.Auth) dcs.DialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		var d net.Dialer
		conn, err := d.DialContext(ctx, "tcp", proxyHost)
		if err != nil {
			return nil, err
		}
		var req strings.Builder
		fmt.Fprintf(&req, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n", addr, addr)
		if a != nil {
			cred := base64.StdEncoding.EncodeToString([]byte(a.User + ":" + a.Password))
			fmt.Fprintf(&req, "Proxy-Authorization: Basic %s\r\n", cred)
		}
		req.WriteString("\r\n")
		if _, err := conn.Write([]byte(req.String())); err != nil {
			conn.Close()
			return nil, err
		}
		br := bufio.NewReader(conn)
		resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
		if err != nil {
			conn.Close()
			return nil, err
		}
		// CONNECT 响应体须关闭 (http.ReadResponse 契约); 隧道场景体为空, 关闭即归还内部 reader。
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			conn.Close()
			return nil, fmt.Errorf("HTTP 代理 CONNECT 失败: %s", resp.Status)
		}
		return &bufferedConn{Reader: br, Conn: conn}, nil
	}
}

// bufferedConn 让握手后残留在缓冲区的字节也能被读到。
type bufferedConn struct {
	*bufio.Reader
	net.Conn
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.Reader.Read(p) }

// at 给非空 username 加上 "@" 前缀。
func at(username string) string {
	if username == "" {
		return ""
	}
	return "@" + username
}
