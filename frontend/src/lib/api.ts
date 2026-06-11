// 前端 API 层: 封装 Wails 生成的 Go 服务绑定, 并把 Go 形状映射成视图模型。
// 页面只依赖这里, 不直接碰 bindings/。

import {
  AccountService,
  CheckinService,
  CredentialsService,
  DialogService,
  ProxyService,
  SettingsService,
} from "../../bindings/github.com/x-haose/tg-checkin/internal/service/index.js";
import {
  APICredentials,
  AppSettings,
  ProxyConfig,
  CheckinTask,
} from "../../bindings/github.com/x-haose/tg-checkin/internal/core/models.js";
import type {
  Account,
  CheckinTask as GoTask,
  Dialog,
  DayStat,
  Folder,
  Frequency as GoFrequency,
  LogEntry,
  RunLog,
  Status as GoStatus,
  Topic,
} from "../../bindings/github.com/x-haose/tg-checkin/internal/core/models.js";
import type { AccountView } from "../../bindings/github.com/x-haose/tg-checkin/internal/service/models.js";
export type { AccountView };

export type { Account, Dialog, DayStat, Folder, LogEntry, RunLog, Topic };
export type { GoFrequency, GoStatus };
export { APICredentials, AppSettings, ProxyConfig, CheckinTask };
import {
  emojiOf,
  langOf,
  tintOf,
  type CheckinStatus,
  type Frequency,
  type ViewTask,
} from "./view";

/** Go CheckinTask → 前端 ViewTask (补齐 emoji/渐变/语言/下次执行)。 */
function toView(t: GoTask): ViewTask {
  const status = String(t.status) as CheckinStatus;
  return {
    id: t.id,
    accountId: t.accountId,
    name: t.title,
    username: t.username,
    emoji: emojiOf(t.id),
    tint: tintOf(t.id),
    members: t.members,
    status,
    time: t.time,
    frequency: String(t.frequency) as Frequency,
    langCode: t.langCode,
    langLabel: langOf(t.langCode),
    message: t.message,
    jitterSec: t.jitterSeconds,
    streak: t.streak,
    enabled: t.enabled,
    nextRunAt: t.nextRunAt,
    weekdays: t.weekdays ?? [],
    topicId: t.topicId,
    topicTitle: t.topicTitle,
    peerId: t.peerId,
    kind: String(t.kind),
    verify: t.verify,
    successWords: t.successWords ?? [],
  };
}

export async function listTasks(): Promise<ViewTask[]> {
  const rows = await CheckinService.ListTasks();
  return rows.map(toView);
}

export async function todayProgress(): Promise<{ done: number; total: number }> {
  const p = await CheckinService.TodayProgress();
  return { done: p.done, total: p.total };
}

export async function history(days = 14): Promise<DayStat[]> {
  return CheckinService.History(days);
}

export async function setEnabled(id: string, enabled: boolean): Promise<ViewTask> {
  return toView(await CheckinService.SetEnabled(id, enabled));
}

export async function runNow(id: string): Promise<RunLog> {
  return CheckinService.RunNow(id);
}

/** 全局最近的执行记录 (跨任务, 带任务标题), 供日志页展示。 */
export async function recentLogs(limit = 200): Promise<LogEntry[]> {
  return CheckinService.RecentLogs(limit);
}

export async function deleteTask(id: string): Promise<void> {
  await CheckinService.DeleteTask(id);
}

export async function listGroups() {
  return DialogService.ListGroups();
}

export async function listBots() {
  return DialogService.ListBots();
}

/** 群组 + 机器人合并列表 (新建签到时选择目标用, 已去重)。 */
export async function listDialogs(): Promise<Dialog[]> {
  return DialogService.List();
}

/** 强制绕过缓存重新拉取会话列表 (中途建群/进群后主动同步)。 */
export async function refreshDialogs(): Promise<Dialog[]> {
  return DialogService.Refresh();
}

/** Telegram 聊天文件夹。 */
export async function listFolders(): Promise<Folder[]> {
  return DialogService.Folders();
}

/** 某 forum 群的话题列表。 */
export async function listTopics(peerId: number): Promise<Topic[]> {
  return DialogService.Topics(peerId);
}

/** 按 @username 解析机器人/频道/群 (添加不在最近会话列表里的目标)。 */
export async function resolveUsername(username: string): Promise<Dialog> {
  return DialogService.Resolve(username);
}

export async function saveTask(t: CheckinTask): Promise<void> {
  await CheckinService.SaveTask(t);
}

// ---- 账号 / 登录 ----

export async function currentAccount(): Promise<Account> {
  return AccountService.Current();
}

export async function startLogin(phone: string): Promise<void> {
  await AccountService.StartLogin(phone);
}

export async function submitCode(code: string): Promise<Account> {
  return AccountService.SubmitCode(code);
}

export async function submitPassword(password: string): Promise<Account> {
  return AccountService.SubmitPassword(password);
}

export async function logout(): Promise<void> {
  await AccountService.Logout();
}

// ---- 多账号 ----

/** 全部账号 (按添加顺序, 含当前标记)。 */
export async function listAccounts(): Promise<AccountView[]> {
  return AccountService.List();
}

export async function currentAccountId(): Promise<string> {
  return AccountService.CurrentID();
}

/** 切换当前账号 (工作区视角), 返回该账号的登录状态。 */
export async function switchAccount(id: string): Promise<Account> {
  return AccountService.Switch(id);
}

/** 新建账号 (占位+切换过去), 返回其 ID; 前端随后走登录流程。 */
export async function addAccount(): Promise<string> {
  return AccountService.Add();
}

/** 删除账号: 登出 + 删本地数据 + 删其全部任务。 */
export async function removeAccount(id: string): Promise<void> {
  await AccountService.Remove(id);
}

// ---- 代理 ----

export async function getProxy(): Promise<ProxyConfig> {
  return ProxyService.Get();
}

export async function saveProxy(cfg: ProxyConfig): Promise<void> {
  await ProxyService.Save(cfg);
}

// ---- Telegram API 凭据 (app_id / api_hash) ----

export async function getCredentials(): Promise<APICredentials> {
  return CredentialsService.Get();
}

export async function saveCredentials(cfg: APICredentials): Promise<void> {
  await CredentialsService.Save(cfg);
}

// ---- 应用设置 (界面语言等) ----

export async function getSettings(): Promise<AppSettings> {
  return SettingsService.Get();
}

export async function saveSettings(cfg: AppSettings): Promise<void> {
  await SettingsService.Save(cfg);
}
