// 共享的应用状态 (Svelte 5 runes)。账号、任务、进度一处管理, 各页面/侧边栏共用。
import * as api from "./api";
import type { Account, DayStat } from "./api";
import type { ViewTask } from "./view";

class AppStore {
  account = $state<Account | null>(null);
  bootstrapped = $state(false); // 是否已检查过登录态
  tasks = $state<ViewTask[]>([]);
  progress = $state<{ done: number; total: number }>({ done: 0, total: 0 });
  history = $state<DayStat[]>([]);
  loaded = $state(false); // 任务是否已加载
  lastError = $state<string | null>(null); // 最近一次数据加载失败原因 (null = 正常)

  /** 是否已登录。 */
  get authorized(): boolean {
    return String(this.account?.stage ?? "") === "authorized";
  }

  /** 启动时检查登录态; 已登录则顺带拉数据。 */
  async bootstrap(): Promise<void> {
    try {
      this.account = await api.currentAccount();
      if (this.authorized) await this.refresh();
    } catch {
      // 非 Wails 环境 (如浏览器预览) 调用会失败, 忽略即可。
    } finally {
      this.bootstrapped = true;
    }
  }

  // ---- 登录流程 (出错向上抛, 由登录组件展示) ----

  async startLogin(phone: string): Promise<void> {
    await api.startLogin(phone);
    this.account = await api.currentAccount();
  }

  async submitCode(code: string): Promise<void> {
    this.account = await api.submitCode(code);
    if (this.authorized) await this.refresh();
  }

  async submitPassword(password: string): Promise<void> {
    this.account = await api.submitPassword(password);
    if (this.authorized) await this.refresh();
  }

  // 登出进行中标记: 等待后端响应期间若调度器恰好发 tasks:changed 触发 refresh,
  // 不让旧任务又被灌回来 (登出竞态)。
  private loggingOut = false;

  async logout(): Promise<void> {
    this.loggingOut = true;
    try {
      await api.logout();
      this.tasks = [];
      this.progress = { done: 0, total: 0 };
      this.loaded = false;
      this.lastError = null;
      this.account = await api.currentAccount();
    } finally {
      this.loggingOut = false;
    }
  }

  /**
   * 拉取任务与今日进度。
   * 加载失败时保留上一次的数据 (不清空), 并记录 lastError ——
   * 避免把 "加载失败" 误显示成 "还没有任务"。
   */
  async refresh(): Promise<void> {
    if (this.loggingOut) return;
    try {
      const [tasks, progress, history] = await Promise.all([
        api.listTasks(),
        api.todayProgress(),
        api.history(14),
      ]);
      this.tasks = tasks;
      this.progress = progress;
      this.history = history;
      this.lastError = null;
    } catch (e) {
      // 保留旧数据, 仅记录错误供页面展示重试条。
      this.lastError = e instanceof Error ? e.message : String(e);
    } finally {
      this.loaded = true;
    }
  }
}

export const app = new AppStore();
