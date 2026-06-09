// 前端视图模型与派生逻辑。
// Go 侧只存领域字段 (title/langCode/kind…), 头像 emoji、渐变色、语言标签、
// "下次执行" 文案等纯展示信息在这里派生, 让后端保持干净。

export type CheckinStatus = "waiting" | "running" | "awaiting" | "done" | "failed" | "paused";
export type Frequency = "daily" | "weekdays" | "custom";

// 运行日志事件类型 (与后端 core.RunEvent 对应)。
export type RunEventKind = "sent" | "send_failed" | "reply_unmatch" | "reply_match";

/** 页面使用的任务视图模型 (Go CheckinTask + 派生展示字段)。 */
export interface ViewTask {
  id: string;
  name: string;
  username: string;
  emoji: string;
  tint: string; // 头像渐变 Tailwind 类
  members: number;
  status: CheckinStatus;
  time: string; // HH:mm
  frequency: Frequency;
  langCode: string; // 原始语言代码 (编辑预填用)
  langFlag: string;
  langLabel: string;
  message: string;
  jitterSec: number;
  streak: number;
  enabled: boolean;
  nextRun: string; // 人类可读 (由 nextRunAt 派生)
  nextRunAt: number; // 后端权威的下次执行 Unix 秒 (排序/倒计时用单一可信源)
  weekdays: number[]; // 自定义频率的星期 (0=周日..6=周六)
  topicId: number; // forum 话题 ID (0 = 整个群)
  topicTitle: string; // forum 话题名 (空 = 整个群)
  peerId: number; // TG 会话 ID
  kind: string; // group / channel / bot
  verify: boolean; // 是否开启回执验证
  successWords: string[]; // 成功词 (验证开时用)
}

export const STATUS_META: Record<CheckinStatus, { label: string; dot: string; cls: string }> = {
  waiting: { label: "待执行", dot: "bg-primary", cls: "text-primary bg-primary/15" },
  running: { label: "进行中", dot: "bg-[var(--warning)] animate-pulse", cls: "text-[var(--warning)] bg-[var(--warning)]/15" },
  awaiting: { label: "待确认", dot: "bg-[var(--warning)] animate-pulse", cls: "text-[var(--warning)] bg-[var(--warning)]/15" },
  done: { label: "已签到", dot: "bg-[var(--success)]", cls: "text-[var(--success)] bg-[var(--success)]/12" },
  failed: { label: "失败", dot: "bg-destructive", cls: "text-destructive bg-destructive/15" },
  paused: { label: "已暂停", dot: "bg-muted-foreground", cls: "text-muted-foreground bg-muted" },
};

/** 一次"立即签到"返回的事件 (kind+ok) 该如何提示用户。 */
export function runNowToast(
  kind: string,
  ok: boolean,
  err: string,
  name: string,
): { tone: "success" | "error" | "info"; text: string } {
  if (kind === "send_failed") return { tone: "error", text: `「${name}」发送失败: ${err || "未知错误"}` };
  if (ok) return { tone: "success", text: `「${name}」签到成功` };
  // sent 但未确认 (开了回执验证): 已发出, 等机器人回复异步升级。
  return { tone: "info", text: `「${name}」已发送, 等待回执确认…` };
}

// EVENT_META 描述一条运行日志事件的展示 (四态: 发送失败/无回执/未匹配/成功)。
export const EVENT_META: Record<RunEventKind, { label: string; dot: string; cls: string }> = {
  send_failed: { label: "发送失败", dot: "bg-destructive", cls: "text-destructive bg-destructive/15" },
  sent: { label: "已发送", dot: "bg-muted-foreground", cls: "text-muted-foreground bg-muted" },
  reply_unmatch: { label: "未匹配", dot: "bg-[var(--warning)]", cls: "text-[var(--warning)] bg-[var(--warning)]/15" },
  reply_match: { label: "签到成功", dot: "bg-[var(--success)]", cls: "text-[var(--success)] bg-[var(--success)]/12" },
};

export const FREQ_LABEL: Record<Frequency, string> = {
  daily: "每天",
  weekdays: "工作日",
  custom: "自定义",
};

const TINTS = [
  "from-sky-500 to-blue-400",
  "from-purple-500 to-fuchsia-400",
  "from-emerald-500 to-teal-400",
  "from-orange-500 to-amber-400",
  "from-rose-500 to-pink-400",
  "from-cyan-500 to-sky-400",
];
const EMOJIS = ["📈", "🎮", "💎", "🛰️", "📰", "🚀", "🔥", "🪐", "🎯", "🧩"];

/** 稳定字符串哈希, 用于把同一会话固定映射到同一 emoji/渐变。 */
function hash(s: string): number {
  let h = 0;
  for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) >>> 0;
  return h;
}
const pick = <T>(arr: T[], key: string): T => arr[hash(key) % arr.length];

export const emojiOf = (key: string): string => pick(EMOJIS, key);
export const tintOf = (key: string): string => pick(TINTS, key);

const LANG: Record<string, { flag: string; label: string }> = {
  zh: { flag: "🇨🇳", label: "中文" },
  en: { flag: "🇬🇧", label: "EN" },
  ru: { flag: "🇷🇺", label: "RU" },
  ja: { flag: "🇯🇵", label: "日本語" },
};
export const langOf = (code: string): { flag: string; label: string } =>
  LANG[code] ?? { flag: "🌐", label: (code || "—").toUpperCase() };

const WEEKDAY_CN = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"];

/**
 * 由后端权威的 nextRunAt (Unix 秒) 推导 "今天/明天/周X/M月D日 HH:mm" 文案。
 * 这是单一可信源: 已考虑频率/工作日, 不再用前端按时分自行瞎算。
 */
export function formatNextRun(nextRunAt: number, status: CheckinStatus): string {
  if (status === "paused") return "—";
  if (!nextRunAt || nextRunAt <= 0) return "—";
  const d = new Date(nextRunAt * 1000);
  const hhmm = `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;

  const startToday = new Date();
  startToday.setHours(0, 0, 0, 0);
  const startTarget = new Date(d);
  startTarget.setHours(0, 0, 0, 0);
  const dayDiff = Math.round((startTarget.getTime() - startToday.getTime()) / 86_400_000);

  let tag: string;
  if (dayDiff <= 0) tag = "今天";
  else if (dayDiff === 1) tag = "明天";
  else if (dayDiff < 7) tag = WEEKDAY_CN[d.getDay()];
  else tag = `${d.getMonth() + 1}月${d.getDate()}日`;
  return `${tag} ${hhmm}`;
}
