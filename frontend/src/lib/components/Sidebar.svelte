<script lang="ts">
  import { page } from "$app/state";
  import { LayoutGrid, ListChecks, ScrollText, Settings, LogOut, UserPlus, Check } from "@lucide/svelte";
  import { app } from "$lib/store.svelte";
  import { errMsg, toast } from "$lib/toast.svelte";
  import { t } from "$lib/i18n.svelte";

  // 账号弹层 (多账号入口的雏形: 当前账号 + 退出 + 预留添加/切换)。
  let acctOpen = $state(false);
  let loggingOut = $state(false);
  async function logout() {
    loggingOut = true;
    try {
      await app.logout();
      acctOpen = false;
    } catch (e) {
      toast.error(t("sidebar.logoutFailed", { msg: errMsg(e) }));
    } finally {
      loggingOut = false;
    }
  }

  const nav = $derived([
    { href: "/", label: t("nav.overview"), icon: LayoutGrid, badge: "" },
    { href: "/tasks", label: t("nav.tasks"), icon: ListChecks, badge: app.tasks.length ? String(app.tasks.length) : "" },
    { href: "/logs", label: t("nav.logs"), icon: ScrollText, badge: "" },
    { href: "/settings", label: t("nav.settings"), icon: Settings, badge: "" },
  ]);

  const isActive = (href: string) =>
    href === "/" ? page.url.pathname === "/" : page.url.pathname.startsWith(href);

  const pct = $derived(
    app.progress.total ? Math.round((app.progress.done / app.progress.total) * 100) : 0,
  );
</script>

<aside class="flex h-screen w-60 flex-col border-r border-sidebar-border bg-sidebar px-3 pb-4 pt-10">
  <!-- 品牌 (顶部留出 macOS 交通灯空间, 整条可拖拽移动窗口) -->
  <div class="flex items-center gap-2.5 px-2 pb-4" style="--wails-draggable: drag;">
    <div class="grid size-7 place-items-center rounded-lg bg-gradient-to-br from-primary to-violet-400 text-sm shadow-lg shadow-primary/20">✦</div>
    <div class="font-semibold tracking-tight">TG Checkin</div>
    <div class="ml-auto font-mono text-[10px] text-muted-foreground">v0.1</div>
  </div>

  <!-- 账号 (点击展开弹层; 多账号切换的入口) -->
  <div class="relative mb-4">
    <button
      onclick={() => (acctOpen = !acctOpen)}
      class="flex w-full items-center gap-2.5 rounded-xl border border-border bg-card px-2.5 py-2 text-left transition-colors hover:bg-accent"
    >
      <div class="grid size-7 place-items-center rounded-full bg-gradient-to-br from-orange-400 to-amber-300 text-xs font-semibold text-zinc-900">
        {(app.account?.displayName ?? "?").slice(0, 1)}
      </div>
      <div class="min-w-0 flex-1">
        <div class="truncate text-[12.5px] font-medium">{app.account?.displayName || t("sidebar.notLoggedIn")}</div>
        <div class="font-mono text-[11px] text-muted-foreground">{app.account?.phone || "—"}</div>
      </div>
      <div class="size-1.5 rounded-full bg-[var(--success)] shadow-[0_0_8px_var(--success)]"></div>
    </button>

    {#if acctOpen}
      <!-- 点击空白关闭 -->
      <button class="fixed inset-0 z-30 cursor-default" onclick={() => (acctOpen = false)} tabindex="-1" aria-hidden="true"></button>
      <div class="absolute left-0 right-0 top-full z-40 mt-1.5 overflow-hidden rounded-xl border border-border bg-card p-1 shadow-2xl">
        <!-- 当前账号 -->
        <div class="flex items-center gap-2.5 rounded-lg px-2.5 py-2">
          <div class="grid size-7 place-items-center rounded-full bg-gradient-to-br from-orange-400 to-amber-300 text-xs font-semibold text-zinc-900">
            {(app.account?.displayName ?? "?").slice(0, 1)}
          </div>
          <div class="min-w-0 flex-1">
            <div class="truncate text-[12.5px] font-medium">{app.account?.displayName || t("sidebar.notLoggedIn")}</div>
            <div class="font-mono text-[11px] text-muted-foreground">{app.account?.phone || "—"}</div>
          </div>
          <Check class="size-3.5 text-primary" />
        </div>
        <div class="my-1 h-px bg-border"></div>
        <!-- 多账号占位 -->
        <div class="flex items-center gap-2.5 rounded-lg px-2.5 py-2 text-[12.5px] text-muted-foreground/60" title={t("sidebar.multiAccountSoon")}>
          <UserPlus class="size-4" /> {t("sidebar.addAccount")}
          <span class="ml-auto text-[10px]">{t("sidebar.comingSoon")}</span>
        </div>
        <button
          onclick={logout}
          disabled={loggingOut}
          class="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-[12.5px] text-destructive transition-colors hover:bg-destructive/10 disabled:opacity-50"
        >
          <LogOut class="size-4" /> {loggingOut ? t("sidebar.loggingOut") : t("sidebar.logout")}
        </button>
      </div>
    {/if}
  </div>

  <div class="px-2 pb-2 text-[10.5px] font-medium uppercase tracking-wider text-muted-foreground">{t("sidebar.workspace")}</div>
  <nav class="flex flex-col gap-0.5">
    {#each nav as item (item.href)}
      {@const Icon = item.icon}
      <a
        href={item.href}
        class="flex items-center gap-3 rounded-md px-2.5 py-2 text-[13px] font-medium transition-colors
          {isActive(item.href)
            ? 'bg-sidebar-accent text-sidebar-accent-foreground'
            : 'text-muted-foreground hover:bg-accent hover:text-foreground'}"
      >
        <Icon class="size-4 opacity-80" />
        <span>{item.label}</span>
        {#if item.badge}
          <span class="ml-auto font-mono text-[10.5px] text-muted-foreground">{item.badge}</span>
        {/if}
      </a>
    {/each}
  </nav>

  <div class="flex-1"></div>

  <!-- 今日进度 -->
  <div class="rounded-xl border border-sidebar-border bg-card p-3">
    <div class="mb-2 text-[10.5px] font-medium uppercase tracking-wider text-muted-foreground">{t("sidebar.todayCheckins")}</div>
    <div class="mb-2 h-1.5 overflow-hidden rounded-full bg-secondary">
      <div class="h-full rounded-full bg-primary" style="width: {pct}%"></div>
    </div>
    <div class="text-[12px] text-muted-foreground">
      <span class="font-mono text-foreground">{app.progress.done}</span> / {app.progress.total} {t("sidebar.doneSuffix")}
    </div>
  </div>
</aside>
