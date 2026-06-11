package main

import (
	"context"
	"embed"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/icons"

	"github.com/x-haose/tg-checkin/internal/core"
	"github.com/x-haose/tg-checkin/internal/infra/config"
	"github.com/x-haose/tg-checkin/internal/infra/storage"
	"github.com/x-haose/tg-checkin/internal/infra/telegram"
	"github.com/x-haose/tg-checkin/internal/service"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// ---- 组装依赖 (基础设施 → 核心 → 应用层) ----
	// SQLite 落在用户配置目录; TG 暂用桩客户端, 接入真实后端时替换这一行。
	repo, err := storage.NewSQLite(dbPath())
	if err != nil {
		log.Fatal(err)
	}
	// 单账号 → 多账号布局迁移 (一次性, 幂等): 根目录散落的 session/peers/dialogs/avatars
	// 整体搬进 accounts/<id>/, 既有任务/日志归属该账号。
	if id, migrated, err := storage.MigrateToAccountsLayout(dataPath(""), repo); err != nil {
		log.Fatalf("多账号布局迁移失败: %v", err)
	} else if migrated {
		log.Printf("[migrate] 已迁移到多账号布局, 主账号=%s", id)
	}
	// 主账号: accounts 表首个; 全新安装则生成占位 (登录成功后由上层补全身份信息)。
	primaryID, err := ensurePrimaryAccount(repo)
	if err != nil {
		log.Fatal(err)
	}
	// 应用级上下文; 取消时停止调度与 TG 客户端。
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 代理设置 (国内连 Telegram 通常必需), 启动时读出并用于建立连接。
	proxyStore := config.NewFileProxyStore(dataPath("proxy.json"))
	proxyURL := ""
	if pc, err := proxyStore.GetProxy(); err == nil {
		proxyURL = pc.URL()
	}

	// API 凭据: 用户自定义优先, 否则内置默认 (见 newTgClient 的优先级解析)。
	credStore := config.NewFileCredentialStore(dataPath("apicreds.json"))

	// 应用级界面偏好 (语言等)。
	settingsStore := config.NewFileSettingsStore(dataPath("settings.json"))

	// 多账号客户端管理器: 每个账号一个 gotd 客户端, 全员在线。
	appID, appHash := resolveCredentials(credStore)
	manager := telegram.NewManager(ctx, dataPath("accounts"), appID, appHash, proxyURL)
	// 打开全部已有账号的客户端 (调度器跨账号签到的前提)。
	accs, err := repo.StoredAccounts()
	if err != nil {
		log.Fatal(err)
	}
	for _, a := range accs {
		if _, err := manager.Open(a.ID); err != nil {
			log.Printf("[tg] 打开账号 %s 客户端失败: %v", a.ID, err)
		}
	}
	if _, err := manager.Open(primaryID); err != nil {
		log.Fatal(err)
	}

	// 当前账号 (工作区视角): settings 里的持久化选择, 失效则回落主账号。
	currentID := primaryID
	if st, err := settingsStore.GetSettings(); err == nil && st.CurrentAccountID != "" {
		if _, ok := manager.Get(st.CurrentAccountID); ok {
			currentID = st.CurrentAccountID
		}
	}
	hub := service.NewAccountHub(manager, settingsStore, currentID)

	scheduler := core.NewScheduler(repo, manager)
	// 各账号客户端的新消息带账号上下文路由给调度器 (回执验证)。
	manager.SetIncomingHandler(scheduler.HandleIncoming)

	// ---- 创建应用并注册前端可调用的 Service ----
	app := application.New(application.Options{
		Name:        "TG Checkin",
		Description: "Telegram 群组/机器人定时自动签到",
		Services: []application.Service{
			application.NewService(service.NewAccountService(hub, manager, repo)),
			application.NewService(service.NewDialogService(hub)),
			application.NewService(service.NewCheckinService(repo, scheduler, hub.ID)),
			application.NewService(service.NewProxyService(proxyStore, manager)),
			application.NewService(service.NewCredentialsService(credStore, manager)),
			application.NewService(service.NewSettingsService(settingsStore)),
		},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: avatarMiddleware(manager, hub),
		},
		Mac: application.MacOptions{
			// 关闭窗口不退出: 转为后台常驻 (托盘/菜单栏), 自动签到继续运行。
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})

	// 应用菜单 (含标准 编辑 菜单, 让输入框的复制/粘贴/全选与 Cmd+Q 退出可用;
	// 否则 macOS 默认空菜单, 输入框无法粘贴)。
	app.Menu.Set(application.DefaultApplicationMenu())

	// 调度器在后台自动签到后, 通过事件通知前端刷新界面 (倒计时/进度/状态)。
	// 必须在启动调度循环前设置好回调, 避免与 goroutine 产生数据竞争。
	scheduler.OnChange = func() { app.Event.Emit("tasks:changed") }
	go scheduler.Start(ctx)

	// 会话列表先以缩略图秒开, 清晰头像后台下载完成后逐个推给前端原地替换。
	// 经 Manager 广播到全部账号客户端 (含后续新开的)。
	manager.SetEmitter(func(name string, data ...any) { app.Event.Emit(name, data...) })

	mainWindow := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "TG Checkin",
		Width:  1180,
		Height: 760,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 50,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(10, 10, 12),
		URL:              "/",
	})

	// 关闭窗口 = 隐藏到托盘 (而非退出), 自动签到继续在后台跑。
	// 真正退出走 Cmd+Q / 托盘「退出」(app.Quit 直接终止, 不经此 hook)。
	mainWindow.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		mainWindow.Hide()
		e.Cancel()
	})

	// 系统托盘: 图标常驻菜单栏; 左键点开/聚焦主窗; 菜单含 显示 / 退出。
	tray := app.SystemTray.New()
	tray.SetTooltip("TG Checkin")
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(icons.SystrayMacTemplate)
	}
	showMain := func() {
		mainWindow.Show()
		mainWindow.Focus()
	}
	trayMenu := app.NewMenu()
	trayMenu.Add("显示 TG Checkin").OnClick(func(*application.Context) { showMain() })
	trayMenu.Add("退出 TG Checkin").OnClick(func(*application.Context) { app.Quit() })
	tray.SetMenu(trayMenu)
	tray.OnClick(showMain)

	// macOS: 隐藏到托盘后点 Dock 图标重新显示主窗 (否则 Dock 点击无反应)。
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		showMain()
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// avatarMiddleware 提供按需头像端点:
//
//	GET /avatars/{accountId}/{peerId}  指定账号
//	GET /avatars/{peerId}              当前账号 (旧 URL 兼容)
//
// 命中磁盘缓存秒返回, 未命中才经 MTProto 下载并写盘; 无头像/出错返回 404 (前端回退到 emoji)。
// 浏览器只请求可见头像, 天然限流, 避免启动时一拥而上下载全部导致超时。
func avatarMiddleware(manager *telegram.Manager, hub *service.AccountHub) application.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			const prefix = "/avatars/"
			if !strings.HasPrefix(r.URL.Path, prefix) {
				next.ServeHTTP(w, r)
				return
			}
			rest := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, prefix), ".jpg")
			accountID := hub.ID()
			idStr := rest
			if i := strings.IndexByte(rest, '/'); i >= 0 {
				accountID, idStr = rest[:i], rest[i+1:]
			}
			id, err := strconv.ParseInt(idStr, 10, 64)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			client, okc := manager.Get(accountID)
			if !okc {
				http.NotFound(w, r)
				return
			}
			gt, okg := client.(*telegram.GoTD)
			if !okg {
				http.NotFound(w, r)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			defer cancel()
			data, isClear, aerr := gt.AvatarBytes(ctx, id)
			if aerr != nil || len(data) == 0 {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/jpeg")
			if isClear {
				w.Header().Set("Cache-Control", "public, max-age=86400")
			} else {
				// 缩略图: 禁止缓存。否则 WKWebView 可能在清晰版就绪后仍长期返回缓存的旧缩略图
				// (max-age 常被其磁盘缓存超期保留), 导致同一头像在某些视图永久模糊 ——
				// 清晰版已在盘上却显示不出来。no-store 让 ?a=0 每次都反映磁盘真实状态。
				w.Header().Set("Cache-Control", "no-store")
			}
			_, _ = w.Write(data)
		})
	}
}

// resolveCredentials 解析 TG API 凭据。
// 优先级: 用户自定义 (配置文件) > 环境变量 TGCHECKIN_API_* > 内置默认。
func resolveCredentials(credStore core.CredentialStore) (int, string) {
	// 1) 用户在设置里保存的自定义凭据 (最高优先级)。
	if c, err := credStore.GetCredentials(); err == nil && c.IsCustom() {
		appID, appHash := c.Resolve()
		log.Printf("[tg] API 凭据: app_id=%d (自定义)", appID)
		return appID, appHash
	}

	// 2) 环境变量覆盖; 3) 内置默认。
	appID := telegram.DefaultAppID
	if v := os.Getenv("TGCHECKIN_API_ID"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			appID = n
		} else {
			log.Printf("[tg] TGCHECKIN_API_ID 非法 (%q), 改用内置默认", v)
		}
	}
	appHash := telegram.DefaultAppHash
	if v := os.Getenv("TGCHECKIN_API_HASH"); v != "" {
		appHash = v
	}
	log.Printf("[tg] API 凭据: app_id=%d", appID)
	return appID, appHash
}

// ensurePrimaryAccount 返回主账号 ID: accounts 表首个; 空表 (全新安装) 时生成占位入库。
// 占位账号的 phone/display_name 为空, 登录成功后补全; 其目录承载登录流程的 session。
func ensurePrimaryAccount(repo *storage.SQLite) (string, error) {
	accs, err := repo.StoredAccounts()
	if err != nil {
		return "", fmt.Errorf("读取账号列表失败: %w", err)
	}
	if len(accs) > 0 {
		return accs[0].ID, nil
	}
	id := core.NewAccountID()
	if err := repo.SaveStoredAccount(core.StoredAccount{ID: id, CreatedAt: time.Now().Unix()}); err != nil {
		return "", fmt.Errorf("创建占位账号失败: %w", err)
	}
	log.Printf("[account] 全新安装, 创建主账号 %s", id)
	return id, nil
}

// dataPath 返回 <用户配置目录>/TG Checkin/<name>, 并确保目录存在。
func dataPath(name string) string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	dir = filepath.Join(dir, "TG Checkin")
	// 0700: 目录下有 session/凭据/任务库, 不给本机其他用户遍历权限。
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Fatalf("创建数据目录失败: %v", err)
	}
	return filepath.Join(dir, name)
}

// dbPath 返回 SQLite 数据库文件路径。
func dbPath() string { return dataPath("tg-checkin.db") }

// 编译期断言: 各实现满足 core 端口接口。
var (
	_ core.TgClient   = (*telegram.Stub)(nil)
	_ core.TgClient   = (*telegram.GoTD)(nil)
	_ core.Repository = (*storage.SQLite)(nil)
	_ core.Repository = (*storage.Memory)(nil)
)
