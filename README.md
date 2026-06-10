<div align="center">

<img src="build/appicon.png" width="128" alt="TG Checkin icon" />

# TG Checkin

**Automated daily check-ins for Telegram groups and bots.**

A native macOS desktop app — schedule check-in messages, verify bot replies, keep your streaks alive.

[简体中文](#简体中文) · Built with [Wails v3](https://v3.wails.io) + Go + SvelteKit

</div>

---

## Features

- ⏰ **Scheduled check-ins** — daily or weekdays, with random jitter to look human
- ✅ **Reply verification** — only count a check-in as successful when the bot replies with your configured success words
- 🔥 **Streak tracking** — per-task consecutive-day counters, daily progress, 14-day heatmap
- 🗂 **Forum topics** — check in to a specific topic of a forum group
- 🌐 **Proxy support** — SOCKS5 / HTTP, essential behind restricted networks
- 🔑 **Custom API credentials** — use your own `app_id` / `api_hash` for a private, rate-limit-free quota
- 🖥 **Menu-bar resident** — closing the window keeps the scheduler running in the background
- 🌍 **Bilingual UI** — English / 中文, follows system or set manually

## Install

Download the latest `.dmg` from [Releases](../../releases) *(coming soon — signed & notarized)*.

Or build from source:

```bash
# Requirements: Go 1.23+, Node 20+, Wails v3 CLI
go install github.com/wailsapp/wails/v3/cmd/wails3@latest

git clone https://github.com/x-haose/tg-checkin.git
cd tg-checkin
wails3 task build        # or: wails3 task darwin:package for a .app bundle
```

Development mode with hot reload:

```bash
wails3 task dev
```

## First run

1. Configure a proxy if Telegram is blocked in your network (login page → connection settings).
2. Sign in with your phone number — the code is sent by Telegram itself; TG Checkin never sees your password.
3. Create a check-in task: pick a group/bot (or resolve by `@username`), set the time, message, and optional reply verification.

Your session, tasks, and settings are stored locally in `~/Library/Application Support/TG Checkin/` — nothing leaves your machine.

> **Note on API credentials**: the app ships with Telegram Desktop's public `app_id` as the default, which is shared globally and easily rate-limited. For a smooth experience, get your own pair at [my.telegram.org/apps](https://my.telegram.org/apps) and paste it in Settings → API Credentials.

## 简体中文

TG Checkin 是一个 Telegram 群组 / 机器人定时自动签到的 macOS 桌面应用：

- 每天 / 工作日定时发送签到消息，带随机延迟防风控
- 回执验证：机器人回复中包含成功词才算签到成功
- 连续天数、今日进度、14 天热力图
- 支持话题群（forum）指定话题签到
- SOCKS5 / HTTP 代理、自定义 API 凭据（独享配额避免限流）
- 关窗不退出，常驻菜单栏后台自动签到
- 中 / 英双语界面

数据（登录态 / 任务 / 设置）全部存在本机 `~/Library/Application Support/TG Checkin/`，不经过任何第三方服务器。

## License

MIT
