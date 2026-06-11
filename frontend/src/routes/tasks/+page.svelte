<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { Switch } from "$lib/components/ui/switch";
  import NewTaskDialog from "$lib/components/NewTaskDialog.svelte";
  import Avatar from "$lib/components/Avatar.svelte";
  import { app } from "$lib/store.svelte";
  import { runNow, setEnabled, deleteTask } from "$lib/api";
  import { STATUS_META, FREQ_LABEL, runNowToast, formatNextRun, type CheckinStatus, type ViewTask } from "$lib/view";
  import { toast, errMsg } from "$lib/toast.svelte";
  import { confirmDialog } from "$lib/confirm.svelte";
  import { t, type MsgKey } from "$lib/i18n.svelte";
  import { Search, Plus, ArrowUpDown, Group, Play, Trash2, Pencil, Flame, Check, X, AlertCircle, Loader2 } from "@lucide/svelte";

  let showNew = $state(false);
  let editing = $state<ViewTask | null>(null);
  // 本地"立即签到"进行中集合: 点击后即时禁用按钮, 不必等后端 running 状态回传, 防重复点击。
  let runningLocal = $state<Set<string>>(new Set());

  // 工具栏交互状态
  let search = $state("");
  let statusFilter = $state<CheckinStatus | "all">("all");
  let sortBy = $state<"next" | "time" | "name" | "streak">("next");
  let grouping = $state(true);
  let openMenu = $state<"status" | "sort" | null>(null);

  // label 存消息 key, 渲染时 t() —— 切换语言即时更新。
  const STATUS_FILTERS: { key: CheckinStatus | "all"; label: MsgKey }[] = [
    { key: "all", label: "common.all" },
    { key: "waiting", label: "status.waiting" },
    { key: "running", label: "status.running" },
    { key: "done", label: "status.done" },
    { key: "failed", label: "status.failed" },
    { key: "paused", label: "status.paused" },
  ];
  const SORTS: { key: typeof sortBy; label: MsgKey }[] = [
    { key: "next", label: "tasks.sortNext" },
    { key: "time", label: "tasks.sortTime" },
    { key: "name", label: "tasks.sortName" },
    { key: "streak", label: "tasks.sortStreak" },
  ];
  const statusLabel = $derived(t(STATUS_FILTERS.find((s) => s.key === statusFilter)?.label ?? "common.all"));
  const sortLabel = $derived(t(SORTS.find((s) => s.key === sortBy)?.label ?? "tasks.sortNext"));

  // 表头 (空串 = 无标题列: 选中标记 / 操作)。
  const HEADERS: (MsgKey | "")[] = [
    "", "tasks.thTarget", "tasks.thStatus", "tasks.thTime", "tasks.thFreq",
    "tasks.thLang", "tasks.thNextRun", "tasks.thStreak", "tasks.thEnabled", "",
  ];

  const groupsOrder: CheckinStatus[] = ["running", "waiting", "done", "failed", "paused"];
  const enabledCount = $derived(app.tasks.filter((task) => task.enabled).length);

  function compare(a: ViewTask, b: ViewTask): number {
    switch (sortBy) {
      case "time":
        return a.time.localeCompare(b.time);
      case "name":
        return a.name.localeCompare(b.name, "zh");
      case "streak":
        return b.streak - a.streak;
      case "next":
      default: {
        // 已暂停 (nextRunAt=0) 沉底, 其余按最近的下次执行升序。
        const av = a.nextRunAt || Infinity;
        const bv = b.nextRunAt || Infinity;
        return av - bv;
      }
    }
  }

  // 搜索 + 状态筛选 → 排序。
  const filtered = $derived(
    app.tasks
      .filter((task) => {
        const q = search.trim().toLowerCase();
        const inSearch = !q || task.name.toLowerCase().includes(q) || task.username.toLowerCase().includes(q);
        const inStatus = statusFilter === "all" || task.status === statusFilter;
        return inSearch && inStatus;
      })
      .toSorted(compare),
  );

  const grouped = $derived(
    groupsOrder
      .map((s) => ({ status: s, items: filtered.filter((task) => task.status === s) }))
      .filter((g) => g.items.length > 0),
  );

  async function toggle(task: ViewTask, enabled: boolean) {
    try {
      await setEnabled(task.id, enabled);
      await app.refresh();
      toast.success(enabled ? t("tasks.enabledTask", { name: task.name }) : t("tasks.pausedTask", { name: task.name }));
    } catch (e) {
      toast.error(t("tasks.opFailed", { msg: errMsg(e) }));
    }
  }

  // 是否正在签到 (本地即时态 或 后端 running 状态)。
  const isRunning = (task: ViewTask) => runningLocal.has(task.id) || task.status === "running";

  async function checkin(task: ViewTask) {
    if (isRunning(task)) return; // 进行中, 忽略重复点击
    runningLocal = new Set(runningLocal).add(task.id);
    try {
      const log = await runNow(task.id);
      await app.refresh();
      const r = runNowToast(log.kind, log.ok, log.err, task.name);
      toast[r.tone](r.text);
    } catch (e) {
      toast.error(t("tasks.checkinError", { name: task.name, msg: errMsg(e) }));
    } finally {
      const remaining = new Set(runningLocal);
      remaining.delete(task.id);
      runningLocal = remaining;
    }
  }

  async function remove(task: ViewTask) {
    const ok = await confirmDialog.ask({
      title: t("tasks.deleteTitle", { name: task.name }),
      description: t("tasks.deleteDesc"),
      confirmText: t("common.delete"),
      danger: true,
    });
    if (!ok) return;
    try {
      await deleteTask(task.id);
      await app.refresh();
      toast.success(t("tasks.deleted", { name: task.name }));
    } catch (e) {
      toast.error(t("tasks.deleteFailed", { msg: errMsg(e) }));
    }
  }
</script>

<div class="flex h-full flex-col">
  <!-- 工具栏 -->
  <div class="flex items-center gap-2.5 border-b border-border px-5 py-3">
    <h1 class="mr-1.5 text-[15px] font-semibold">{t("tasks.title")}</h1>
    <span class="mr-auto font-mono text-[11.5px] text-muted-foreground">{t("tasks.enabledCount", { enabled: enabledCount, total: app.tasks.length })}</span>

    <!-- 搜索 -->
    <div class="flex w-52 items-center gap-2 rounded-lg border border-border bg-card px-2.5 py-1.5 text-[12px] focus-within:border-primary/50">
      <Search class="size-3.5 text-muted-foreground" />
      <input
        bind:value={search}
        placeholder={t("tasks.searchPlaceholder")}
        class="w-full bg-transparent text-foreground outline-none placeholder:text-muted-foreground"
      />
      {#if search}
        <button class="text-muted-foreground hover:text-foreground" onclick={() => (search = "")} aria-label={t("common.clear")}><X class="size-3.5" /></button>
      {/if}
    </div>

    <!-- 状态筛选 -->
    <div class="relative">
      <button
        onclick={() => (openMenu = openMenu === "status" ? null : "status")}
        class="flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-[12px] transition-colors
          {statusFilter !== 'all' ? 'border-primary/40 bg-accent text-primary' : 'border-border bg-card text-muted-foreground hover:text-foreground'}"
      >
        {t("tasks.statusFilter", { label: statusLabel })} <span class="text-muted-foreground">▾</span>
      </button>
      {#if openMenu === "status"}
        <div class="absolute right-0 z-30 mt-1.5 w-36 overflow-hidden rounded-lg border border-border bg-card p-1 shadow-xl">
          {#each STATUS_FILTERS as s (s.key)}
            <button
              onclick={() => { statusFilter = s.key; openMenu = null; }}
              class="flex w-full items-center justify-between rounded-md px-2.5 py-1.5 text-left text-[12px] hover:bg-accent
                {statusFilter === s.key ? 'text-primary' : 'text-foreground'}"
            >
              {t(s.label)}
              {#if statusFilter === s.key}<Check class="size-3.5" />{/if}
            </button>
          {/each}
        </div>
      {/if}
    </div>

    <!-- 排序 -->
    <div class="relative">
      <button
        onclick={() => (openMenu = openMenu === "sort" ? null : "sort")}
        class="flex items-center gap-1.5 rounded-lg border border-border bg-card px-2.5 py-1.5 text-[12px] text-muted-foreground hover:text-foreground"
      >
        <ArrowUpDown class="size-3.5" /> {sortLabel}
      </button>
      {#if openMenu === "sort"}
        <div class="absolute right-0 z-30 mt-1.5 w-36 overflow-hidden rounded-lg border border-border bg-card p-1 shadow-xl">
          {#each SORTS as s (s.key)}
            <button
              onclick={() => { sortBy = s.key; openMenu = null; }}
              class="flex w-full items-center justify-between rounded-md px-2.5 py-1.5 text-left text-[12px] hover:bg-accent
                {sortBy === s.key ? 'text-primary' : 'text-foreground'}"
            >
              {t(s.label)}
              {#if sortBy === s.key}<Check class="size-3.5" />{/if}
            </button>
          {/each}
        </div>
      {/if}
    </div>

    <!-- 分组开关 -->
    <button
      onclick={() => (grouping = !grouping)}
      title={t("tasks.groupTitle")}
      class="flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-[12px] transition-colors
        {grouping ? 'border-primary/40 bg-accent text-primary' : 'border-border bg-card text-muted-foreground hover:text-foreground'}"
    >
      <Group class="size-3.5" /> {t("tasks.group")}
    </button>

    <Button size="sm" onclick={() => (showNew = true)}><Plus class="size-4" /> {t("tasks.new")}</Button>
  </div>

  <!-- 点击空白关闭下拉 -->
  {#if openMenu}
    <button class="fixed inset-0 z-20 cursor-default" onclick={() => (openMenu = null)} tabindex="-1" aria-hidden="true"></button>
  {/if}

  <!-- 加载失败提示条 (保留旧数据, 仅提示) -->
  {#if app.lastError}
    <div class="flex items-center gap-2 border-b border-destructive/30 bg-destructive/10 px-5 py-2 text-[12px] text-destructive">
      <AlertCircle class="size-3.5" />
      <span class="flex-1">{t("tasks.refreshFailed", { msg: app.lastError })}</span>
      <button class="rounded-md border border-destructive/30 px-2 py-0.5 hover:bg-destructive/15" onclick={() => app.refresh()}>{t("common.retry")}</button>
    </div>
  {/if}

  <!-- 表格 -->
  <div class="flex-1 overflow-auto">
    {#if app.loaded && app.tasks.length === 0}
      <div class="grid h-full place-items-center text-center text-[13px] text-muted-foreground">
        {t("tasks.empty")}
      </div>
    {:else if filtered.length === 0}
      <div class="grid h-full place-items-center text-center text-[13px] text-muted-foreground">
        {t("tasks.noMatch")}
      </div>
    {:else}
      <table class="w-full border-collapse text-[12.5px]">
        <thead>
          <tr class="sticky top-0 z-10 bg-background">
            {#each HEADERS as h, i (i)}
              <th class="border-b border-border px-3.5 py-2.5 text-left text-[10.5px] font-semibold uppercase tracking-wide text-muted-foreground whitespace-nowrap">{h ? t(h) : ""}</th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#if grouping}
            {#each grouped as g (g.status)}
              <tr>
                <td colspan="10" class="border-b border-border/60 bg-secondary/40 px-3.5 py-1.5 text-[11px] font-semibold tracking-wide text-muted-foreground">
                  <span class="inline-block size-1.5 -translate-y-px rounded-full {STATUS_META[g.status].dot} mr-2"></span>
                  {t(STATUS_META[g.status].label)}
                  <span class="ml-1.5 font-mono font-normal text-muted-foreground/70">{g.items.length}</span>
                </td>
              </tr>
              {#each g.items as task (task.id)}
                {@render row(task)}
              {/each}
            {/each}
          {:else}
            {#each filtered as task (task.id)}
              {@render row(task)}
            {/each}
          {/if}
        </tbody>
      </table>
    {/if}
  </div>
</div>

{#snippet row(task: ViewTask)}
  <tr class="group transition-colors hover:bg-card {task.enabled ? '' : 'opacity-55'}">
    <td class="border-b border-border/60 px-3.5 py-2.5">
      <span class="inline-block size-3.5 rounded border border-border align-middle {task.enabled ? 'border-primary bg-primary' : ''}"></span>
    </td>
    <td class="border-b border-border/60 px-3.5 py-2.5">
      <div class="flex items-center gap-2.5">
        <Avatar peerId={task.peerId} accountId={task.accountId} emoji={task.emoji} tint={task.tint} />
        <div class="min-w-0">
          <div class="flex items-center gap-1.5">
            <span class="truncate font-medium">{task.name}</span>
            {#if task.topicTitle}
              <span class="shrink-0 rounded bg-primary/15 px-1.5 py-0.5 text-[10px] text-primary">› {task.topicTitle}</span>
            {/if}
          </div>
          <div class="font-mono text-[11px] text-muted-foreground">{task.username}</div>
        </div>
      </div>
    </td>
    <td class="border-b border-border/60 px-3.5 py-2.5">
      <span class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 font-mono text-[10.5px] {STATUS_META[task.status].cls}">
        <span class="size-1.5 rounded-full {STATUS_META[task.status].dot}"></span>
        {t(STATUS_META[task.status].label)}
      </span>
    </td>
    <td class="border-b border-border/60 px-3.5 py-2.5 font-mono font-medium">{task.time}</td>
    <td class="border-b border-border/60 px-3.5 py-2.5 text-muted-foreground">{t(FREQ_LABEL[task.frequency])}</td>
    <td class="border-b border-border/60 px-3.5 py-2.5">{task.langLabel}</td>
    <td class="border-b border-border/60 px-3.5 py-2.5 font-mono text-[11.5px] text-primary">{formatNextRun(task.nextRunAt, task.status)}</td>
    <td class="border-b border-border/60 px-3.5 py-2.5">
      {#if task.streak > 0}
        <span class="inline-flex items-center gap-1 font-mono text-[var(--warning)]">{task.streak}<Flame class="size-3" /></span>
      {:else}
        <span class="text-muted-foreground">—</span>
      {/if}
    </td>
    <td class="border-b border-border/60 px-3.5 py-2.5">
      <Switch checked={task.enabled} onCheckedChange={(v: boolean) => toggle(task, v)} />
    </td>
    <td class="border-b border-border/60 px-3.5 py-2.5">
      <div class="flex items-center gap-1">
        <button
          class="rounded-md p-1.5 text-muted-foreground hover:bg-accent hover:text-primary disabled:opacity-40 disabled:hover:bg-transparent"
          onclick={() => checkin(task)}
          disabled={isRunning(task)}
          title={isRunning(task) ? t("tasks.runningTip") : t("tasks.runNowTip")}
        >
          {#if isRunning(task)}<Loader2 class="size-3.5 animate-spin" />{:else}<Play class="size-3.5" />{/if}
        </button>
        <button class="rounded-md p-1.5 text-muted-foreground hover:bg-accent hover:text-foreground" onclick={() => (editing = task)} title={t("common.edit")}>
          <Pencil class="size-3.5" />
        </button>
        <button class="rounded-md p-1.5 text-muted-foreground hover:bg-accent hover:text-destructive" onclick={() => remove(task)} title={t("common.delete")}>
          <Trash2 class="size-3.5" />
        </button>
      </div>
    </td>
  </tr>
{/snippet}

{#if showNew}
  <NewTaskDialog onClose={() => (showNew = false)} />
{/if}
{#if editing}
  <NewTaskDialog editTask={editing} onClose={() => (editing = null)} />
{/if}
