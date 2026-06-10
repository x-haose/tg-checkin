<script lang="ts">
  import "../app.css";
  import { onMount } from "svelte";
  import Sidebar from "$lib/components/Sidebar.svelte";
  import Login from "$lib/components/Login.svelte";
  import Toaster from "$lib/components/Toaster.svelte";
  import ConfirmDialog from "$lib/components/ConfirmDialog.svelte";
  import { app } from "$lib/store.svelte";
  import { i18n, t } from "$lib/i18n.svelte";
  import { getSettings } from "$lib/api";
  import { Events } from "@wailsio/runtime";
  let { children } = $props();

  onMount(() => {
    app.bootstrap();
    // 持久化的语言偏好 (settings.json); 读到前先按系统语言显示, 注入后响应式切换。
    getSettings()
      .then((s) => i18n.init(s.lang))
      .catch(() => {
        // 非 Wails 环境或读取失败: 保持跟随系统。
      });
    // 后端调度器自动签到完成后会发 "tasks:changed", 收到即重新拉取数据,
    // 让倒计时/进度/状态实时更新, 无需用户手动刷新。
    let off: (() => void) | undefined;
    try {
      off = Events.On("tasks:changed", () => {
        void app.refresh(); // refresh 内部已捕获错误 (lastError), 显式丢弃 Promise
      });
    } catch {
      // 非 Wails 环境 (浏览器预览) 没有 runtime, 忽略。
    }
    return () => off?.();
  });
</script>

{#if !app.bootstrapped}
  <!-- 启动检查登录态 -->
  <div class="grid h-screen place-items-center bg-background text-[13px] text-muted-foreground">
    {t("common.loading")}
  </div>
{:else if !app.authorized}
  <Login />
{:else}
  <div class="flex h-screen overflow-hidden bg-background text-foreground">
    <Sidebar />
    <main class="flex-1 overflow-y-auto">
      {@render children()}
    </main>
  </div>
{/if}

<!-- 全局通知与确认对话框 (登录前后都可用) -->
<Toaster />
<ConfirmDialog />
