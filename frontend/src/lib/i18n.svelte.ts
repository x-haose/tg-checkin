// 轻量 i18n (Svelte 5 runes)。零依赖, 与 toast/confirm store 同风格。
// zh.ts 是消息 key 的唯一真相, en.ts 类型对账; t() 渲染期调用即响应语言切换。
// 持久化走后端 settings.json (设置页负责调 api.saveSettings), 本 store 保持纯净。

import { zh } from "./i18n/zh";
import { en } from "./i18n/en";

export type Lang = "zh" | "en";
/** 用户偏好: 空串 = 跟随系统 (从未显式选择)。 */
export type LangPref = "" | Lang;
export type MsgKey = keyof typeof zh;

const dicts: Record<Lang, Record<MsgKey, string>> = { zh, en };

/** 系统语言判定: 中文环境 → zh, 其余 → en (探不到兜底 zh)。 */
export function systemLang(): Lang {
  const l = typeof navigator !== "undefined" ? (navigator.language ?? "") : "";
  if (!l) return "zh";
  return l.toLowerCase().startsWith("zh") ? "zh" : "en";
}

class I18nStore {
  /** 持久化的偏好 (空 = 跟随系统)。启动由 layout 从后端 settings.json 注入。 */
  pref = $state<LangPref>("");

  /** 生效语言 (偏好优先, 否则跟随系统)。 */
  get lang(): Lang {
    return this.pref || systemLang();
  }

  /** 启动注入持久化偏好。 */
  init(pref: string): void {
    this.pref = pref === "zh" || pref === "en" ? pref : "";
  }

  /** 切换偏好, UI 即时生效 (落盘由调用方异步处理)。 */
  setPref(p: LangPref): void {
    this.pref = p;
  }
}

export const i18n = new I18nStore();

/**
 * 取当前语言文案, {name} 插值。
 * 读取 i18n.pref ($state) —— 在模板 / $derived 中调用即响应语言切换;
 * 不要把结果存进组件初始化期的普通常量 (切换后不会更新)。
 */
export function t(key: MsgKey, params?: Record<string, string | number>): string {
  let s: string = dicts[i18n.lang][key] ?? key;
  if (params) {
    for (const [k, v] of Object.entries(params)) {
      s = s.replaceAll(`{${k}}`, String(v));
    }
  }
  return s;
}
