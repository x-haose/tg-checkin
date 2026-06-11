# TG Checkin 多账号设计

日期: 2026-06-11
状态: 已确认 (用户拍板), 分两期实现

## 决策 (用户拍板)

1. **全部同时在线**: 每账号一个 gotd 客户端常驻, 调度器跨账号自动签到; UI 切换只换视角不影响签到。
2. **账号即工作区**: 任务/日志/概览/会话列表只显示当前账号的数据 (Slack workspace 式), 页面逻辑不变, 数据按账号过滤。
3. 代理与 API 凭据维持**应用级全局** (沿用设置页重构时的定调); 语言等设置全局。

## 数据模型与目录

```
<UserConfigDir>/TG Checkin/
├── tg-checkin.db          # 单库: tasks/run_logs 加 account_id; 新增 accounts 表
├── settings.json          # 应用级: 语言 + 当前选中账号 currentAccountId
├── proxy.json / apicreds.json   # 应用级
└── accounts/<uuid>/       # 每账号一目录, UUID 一次生成永不变
    ├── session.json       # 登录态
    ├── peers.json / dialogs.json
    └── avatars/
```

- accounts 表: `id TEXT PK / phone / display_name / created_at`。
- **迁移**: 启动检测旧版根目录 session.json → 生成 UUID 建 accounts/<uuid>/ 整体搬入
  (session/peers/dialogs/avatars), tasks.account_id 回填该 UUID。幂等, 一次性。

## 后端架构 (一期)

- **telegram.Manager**: 持 `map[accountID]*GoTD`; 启动为每个账号建客户端并连接;
  Add(登录新账号)/Remove(登出删数据)/Get(accountID)。SetProxy/SetCredentials 广播到全部客户端。
- **调度器**: 单实例不变。CheckinTask 加 AccountID; run() 经 `TgResolver{Resolve(accountID) (TgClient, bool)}`
  路由到对应客户端; 回执监听按客户端订阅、带账号上下文分发 pending (pending key 改 accountID+peerID)。
- **头像端点**: `/avatars/{accountId}/{peerId}` (磁盘缓存随账号目录天然隔离)。
- **Service 层**: 引入"当前账号"概念 (AccountsService.Current 持有/切换, 持久化到 settings.json);
  Dialog/Checkin 服务按当前账号路由, 前端无需每调用传 accountID。
- **登录流程**: 添加账号 = 创建 pending 客户端 (新 UUID 目录) 走 StartLogin/SubmitCode/SubmitPassword,
  authorized 后写 accounts 表并入 Manager; 取消/失败则清理目录。

## 前端交互 (二期)

- 侧边栏账号弹层: 列全部账号 (头像/名字/当前标记) + 点击切换 + 「添加账号」(登录页以新增模式打开,
  可取消返回) + 每账号退出登录。
- 切换 = SwitchAccount → store 重拉任务/进度/日志; 页面逻辑零改动。
- 删除账号: 危险确认 → 登出 + 删目录 + 删其任务/日志。
- 头像 URL 加账号段; Avatar 组件传 accountId。

## 测试

- 迁移: 旧单账号布局 → 新布局幂等测试; tasks 回填。
- 调度路由: 两账号两任务, 各自路由到对应 fake client。
- accounts 表 CRUD + 当前账号持久化。
- 一期结束验收: 单账号行为与现状完全一致 (回归), 多账号能力后端就绪。

## 不做 (YAGNI)

- 每账号独立代理/凭据 (需求出现再说)。
- 账号数量上限/排序拖拽。
- 跨账号聚合概览 (用户选了纯工作区视角)。
