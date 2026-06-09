// 轻量 toast 通知 (Svelte 5 runes)。无第三方依赖。
// 用法: import { toast } from "$lib/toast.svelte"; toast.success("已保存")。
// 由 +layout.svelte 中的 <Toaster /> 渲染。

export type ToastKind = "success" | "error" | "info";

export interface Toast {
  id: number;
  kind: ToastKind;
  text: string;
}

const DURATION: Record<ToastKind, number> = {
  success: 2800,
  info: 3200,
  error: 5000, // 错误停留更久, 给用户阅读时间
};

class ToastStore {
  items = $state<Toast[]>([]);
  private seq = 0;

  private push(kind: ToastKind, text: string): void {
    const id = ++this.seq;
    this.items = [...this.items, { id, kind, text }];
    setTimeout(() => this.dismiss(id), DURATION[kind]);
  }

  success(text: string): void {
    this.push("success", text);
  }
  error(text: string): void {
    this.push("error", text);
  }
  info(text: string): void {
    this.push("info", text);
  }

  dismiss(id: number): void {
    this.items = this.items.filter((t) => t.id !== id);
  }
}

export const toast = new ToastStore();

/** 把 unknown 错误规整成可读文案。 */
export function errMsg(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}
