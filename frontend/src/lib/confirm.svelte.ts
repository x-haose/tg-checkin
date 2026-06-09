// 全局确认对话框 (Svelte 5 runes), 替代原生 confirm()。
// 用法: if (await confirmDialog.ask({ title: "删除?", danger: true })) { ... }
// 由 +layout.svelte 中的 <ConfirmDialog /> 渲染。

export interface ConfirmOptions {
  title: string;
  description?: string;
  confirmText?: string;
  cancelText?: string;
  danger?: boolean; // true 时确认按钮用危险色
}

interface PendingConfirm extends ConfirmOptions {
  resolve: (ok: boolean) => void;
}

class ConfirmStore {
  current = $state<PendingConfirm | null>(null);

  ask(opts: ConfirmOptions): Promise<boolean> {
    // 同一时间只保留一个对话框: 若已有未决, 先拒绝它。
    if (this.current) this.current.resolve(false);
    return new Promise<boolean>((resolve) => {
      this.current = { ...opts, resolve };
    });
  }

  private settle(ok: boolean): void {
    const c = this.current;
    this.current = null;
    c?.resolve(ok);
  }

  confirm(): void {
    this.settle(true);
  }
  cancel(): void {
    this.settle(false);
  }
}

export const confirmDialog = new ConfirmStore();
