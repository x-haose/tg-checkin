# 签到回执验证（事件驱动）设计

**日期**: 2026-06-06
**状态**: 已确认，待实现

## 目标

区分「**发送成功**」与「**签到成功**」。当前 `EvaluateReply` 用全局内置词表 + 宽松策略（无回复/无命中→当成功）。改为：每任务可开「回执验证」，**事件监听**机器人回复，命中用户配的成功词才算真成功。

## 用户拍板的关键决策

1. **每任务开关 + 自定义成功词**（不是全局强制）。不回复的打卡群保持「发送即成功」。
2. **成功词必须手动配置**，无内置默认、无回退。验证开但词为空 → 不让保存。
3. **子串包含匹配**（忽略大小写）——回复常带名字/积分，不能要求完全相等。
4. **删掉全局内置词表**。验证关 = 纯「发送即成功」，完全不看回执内容（回执仍存日志供查）。
5. **事件监听，不要超时**。没等到回执就一直停在 `等待回执`——这是正确的状态。
6. **多事件日志**：一次签到写多条，每个状态各一条。
7. **app 关闭期间的回复**：监听为主 + **启动时补查一次**（拉历史补漏）。

## A. 数据 / 状态 / 日志模型

### CheckinTask 新增字段
```go
Verify       bool     `json:"verify"`       // 是否开启回执验证
SuccessWords []string `json:"successWords"` // 成功词（验证开时必填，子串匹配）
```
- 校验：`Verify && len(SuccessWords)==0` → `Validate()` 报错，service 层拒绝保存。

### Status 新增
```go
StatusAwaiting Status = "awaiting" // 已发送·待确认（验证开、尚未命中成功词）
```
完整：waiting / running / awaiting / done / failed / paused。

### RunLog 改为事件流
```go
type RunEvent string
const (
    EventSent         RunEvent = "sent"          // 已发送（验证关 OK=true；验证开 OK=false）
    EventSendFailed   RunEvent = "send_failed"   // 发送失败
    EventReplyUnmatch RunEvent = "reply_unmatch" // 收到回复·未命中成功词
    EventReplyMatch   RunEvent = "reply_match"   // 回执命中 → 签到成功
)

type RunLog struct {
    TaskID  string
    At      int64
    Kind    RunEvent // 新增
    OK      bool     // reply_match / (验证关的 sent) 为 true
    Message string
    Reply   string   // reply_* 事件存机器人回复原文
    Err     string
}
```
一次签到产生 1–2 条：发送时 `sent`/`send_failed`；回执到时 `reply_match`/`reply_unmatch`（可多条，未命中后仍可被命中升级）。

### 统计
- 当日「次数」= `Kind IN (sent, send_failed)` 行数（每次运行恰一条）。
- 当日「成功」= `OK=true` 行数。
- streak：仅 `reply_match`（验证开）或 `sent`（验证关）时 +1，同日不重复加。
- 「今日已签」（防重发）：发送时即置 `LastRunDate=today`，与「成功」解耦。

## B. 运行架构

### 更新流监听
- `tdtelegram.Options.UpdateHandler = tg.NewUpdateDispatcher()`。
- 因选了「启动补查」，**不上重型 `updates.Manager`**（不处理 gap），用裸 dispatcher 收实时更新即可。
- 注册 `OnNewMessage`（私聊/机器人=user）+ `OnNewChannelMessage`（频道/超级群）。

### 待确认表（内存）
```
peerID → pending{ taskID, sentAt, topicID, successWords }
```
- 发送验证任务成功后登记。
- 收到该 peer 在 `sentAt` 之后、非自己发的消息 → `evaluate(reply, successWords)`：
  - 命中 → 写 `reply_match`、status=done、streak+1、清 pending、emit `tasks:changed`。
  - 未命中 → 写 `reply_unmatch`、pending 保留（后续消息仍可升级）。

### 发送流（scheduler.run 改造）
1. 标记 running，emit。
2. `SendMessage`：失败 → 写 `send_failed`、status=failed、return。
3. 成功 → 写 `sent`、置 `LastRunDate=today`。
   - 验证关：`sent`.OK=true、status=done、streak+1。
   - 验证开：`sent`.OK=false、status=awaiting、登记 pending。
4. **不再同步 `AwaitReply` 等回执**——回执由更新流异步处理。「立即签到」即时返回。

### 启动补查
- 启动连上后，扫 `LastRunDate==today && Verify && Status==awaiting` 的任务。
- 取今天 `sent` 事件的 `At` 作 sinceUnix，`MessagesGetHistory` 拉一次，evaluate，命中则升级（同上）。
- 同时把仍未命中的重新登记进 pending，继续实时监听。

### 时序边界
- pending 持续到：命中成功 / 次日调度重置（新一天 run 覆盖）。
- 跨天：scheduler 跨天复位时，昨日仍 awaiting 的任务当日不算成功（streak 不加），状态回 waiting。

## C. UI

- `NewTaskDialog` 配置步：
  - `回执验证` 开关（Switch）。
  - 开启后显示 `成功词` 标签输入（多词 chips，回车/逗号加词，子串匹配提示）；留空保存时 toast 拦截。
- 任务行 / 日志四态色：🔴 发送失败 / ⚪ 待确认(无回执) / 🟡 未匹配 / 🟢 成功。
- 日志页：点开看 `Reply` 原文；可按事件类型筛选（可选增强）。

## 影响面 / 验证

- 改动：`core/checkin.go`（字段/状态）、`core/reply.go`（删内置词表，改 evaluate 签名收 words）、`core/scheduler.go`（发送流 + 启动补查 + 待确认表）、`core/ports.go`（TgClient 加更新订阅口 / Repository 加按事件查询）、`infra/telegram/gotd.go`（更新流 + OnNewMessage）、`infra/storage`（schema 加 kind 列、sent 列；queries 调整 + sqlc generate）、`service/*`、前端 `NewTaskDialog`/`view.ts`/`logs`/`tasks`、`wails3 generate bindings`。
- 验证：`go test -race ./internal/...`、`svelte-check`、`go build`、`go vet`、真机（发一条验证任务→看机器人回复是否升级成功；关 app 期间回复→重启补查到）。
