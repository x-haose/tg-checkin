<script lang="ts">
  import "../app.css";
  import { onMount } from "svelte";
  import Sidebar from "$lib/components/Sidebar.svelte";
  import Login from "$lib/components/Login.svelte";
  import Toaster from "$lib/components/Toaster.svelte";
  import ConfirmDialog from "$lib/components/ConfirmDialog.svelte";
  import { app } from "$lib/store.svelte";
  import { Events } from "@wailsio/runtime";
  let { children } = $props();

  onMount(() => {
    app.bootstrap();
    // 后端调度器自动签到完成后会发 "tasks:changed", 收到即重新拉取数据,
    // 让倒计时/进度/状态实时更新, 无需用户手动刷新。
    let off: (() => void) | undefined;
    try {
      off = Events.On("tasks:changed", () => app.refresh());
    } catch {
      // 非 Wails 环境 (浏览器预览) 没有 runtime, 忽略。
    }
    return () => off?.();
  });
</script>

{#if !app.bootstrapped}
  <!-- 启动检查登录态 -->
  <div class="grid h-screen place-items-center bg-background text-[13px] text-muted-foreground">
    加载中…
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
