# 自定义 Telegram API 凭据 + 统一「连接设置」面板

日期: 2026-06-05 · 状态: 已实现

## 背景与目标

共享公开 `app_id=2040` 被 Telegram 重度 FLOOD_WAIT 限流(会话列表慢、超时)。让用户可填入自己在
my.telegram.org/apps 申请的 `app_id`/`api_hash` 独享、避免限流。配置入口须**登录前可用**(和代理一样),
且**实时生效**(无需重启)。把代理配置一并重新设计进同一个面板。

## 决策

- **默认仍内置公开 2040**;用户可在设置里覆盖。优先级: **配置文件 > 环境变量 `CHECKMATE_API_*` > 内置默认**。
- **实时生效**: 保存即用新凭据重连(复用代理已有的 `startRun` 重建机制),不重启。
  - 登录前改(主场景): 无缝,重连后用新凭据登录。
  - 已登录改 `app_id`: 旧 session 可能在新 app_id 下失效 → 重连后判定未登录 → 前端登录门禁自动回登录页,
    用新凭据重登一次即可(全程无需重启、无崩溃)。
- **统一面板**: 新建 `ConnectionSettings.svelte`(代理 + API 凭据两节),登录页与设置页复用,删除旧 `ProxySettings.svelte`。

## 后端

- `core/credentials.go`: `APICredentials{AppID,AppHash}` + `IsCustom()`/`Resolve()`/`Validate()`(空=用默认;
  填则 app_id 正整数、api_hash 32 位十六进制) + `CredentialStore` 端口。`DefaultAppID/Hash` 常量单一真相移到 core,
  telegram 包别名引用。
- `infra/config/credentials.go`: `FileCredentialStore` → `apicreds.json`(与 `FileProxyStore` 同构)。
- `telegram/gotd.go`: `SetCredentials(ctx, appID, appHash)`(与 `SetProxy` 同构,复用 `startRun`,共享 session 存储)。
  `TgClient` 端口与 `Stub` 同步新增。
- `service/credentials_service.go`: `Get()`/`Save(cfg)`(校验 → 持久化 → `SetCredentials` 重连)。
- `main.go`: 启动按优先级解析凭据构造 `GoTD`;注册 `CredentialsService`。

## 前端

- `ConnectionSettings.svelte`: 代理节(原 ProxySettings 逻辑)+ API 凭据节(app_id/api_hash 输入、当前来源徽章、
  my.telegram.org 链接、留空=默认提示、保存即 `app.bootstrap()` 重探登录态)。
- `api.ts`: `getCredentials`/`saveCredentials` + `APICredentials` 类型。
- Login 与 settings 页改用 `ConnectionSettings`;删除 `ProxySettings.svelte`。

## 验证

后端 `go test ./internal/...` 全绿(含 `TestAPICredentials`);二进制构建通过;前端 `svelte-check` 0 错误。
真机验证项(用户): 登录前填自有 app_id 后登录、已登录改凭据回登录页、留空恢复默认。
