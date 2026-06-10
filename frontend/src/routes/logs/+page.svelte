<script lang="ts">
  import { onMount } from "svelte";
  import { recentLogs, type LogEntry } from "$lib/api";
  import { emojiOf, tintOf, EVENT_META, type RunEventKind } from "$lib/view";
  import { errMsg } from "$lib/toast.svelte";
  import { t, type MsgKey } from "$lib/i18n.svelte";
  import { Events } from "@wailsio/runtime";
  import { ScrollText, RefreshCw, XCircle, CornerDownRight } from "@lucide/svelte";

  type Filter = "all" | "success" | "pending" | "failed";

  // 把一条事件归到一个粗类别 (用于筛选)。
  function cat(l: LogEntry): "success" | "pending" | "failed" {
    if (l.kind === "send_failed") return "failed";
    if (l.ok) return "success";
    return "pending"; // 已发送·待确认 / 回执未匹配
  }
  function meta(l: LogEntry) {
    return EVENT_META[(l.kind as RunEventKind) ?? "sent"] ?? EVENT_META.sent;
  }

  let logs = $state<LogEntry[]>([]);
  let loading = $state(true);
  let loadErr = $state<string | null>(null);
  let filter = $state<Filter>("all");

  async function load() {
    loading = true;
    loadErr = null;
    try {
      logs = await recentLogs(200);
    } catch (e) {
      loadErr = errMsg(e);
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    load();
    let off: (() => void) | undefined;
    try {
      // 调度器签到完成后发 "tasks:changed", 日志页同步刷新最新记录。
      off = Events.On("tasks:changed", () => {
        void load(); // load 内部已处理错误 (loadErr), 显式丢弃 Promise
      });
    } catch {
      // 非 Wails 环境忽略。
    }
    return () => off?.();
  });

  const counts = $derived({
    all: logs.length,
    success: logs.filter((l) => cat(l) === "success").length,
    pending: logs.filter((l) => cat(l) === "pending").length,
    failed: logs.filter((l) => cat(l) === "failed").length,
  });

  const visible = $derived(
    filter === "all" ? logs : logs.filter((l) => cat(l) === filter),
  );

  // 按本地日期分组 (最近在前; visible 已按 at 降序)。
  // 分组 key 用稳定的 YYYY-MM-DD (切语言不变, {#each} 原地更新不重建 DOM);
  // 展示文案 day 单独派生, dayLabel 走 t() 故语言切换时自动重算。
  const groups = $derived.by(() => {
    const map = new Map<string, { day: string; items: LogEntry[] }>();
    for (const l of visible) {
      const d = new Date(l.at * 1000);
      const dateKey = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
      const g = map.get(dateKey);
      if (g) g.items.push(l);
      else map.set(dateKey, { day: dayLabel(l.at), items: [l] });
    }
    return [...map.entries()].map(([dateKey, g]) => ({ dateKey, day: g.day, items: g.items }));
  });

  function dayLabel(at: number): string {
    const d = new Date(at * 1000);
    const start = new Date();
    start.setHours(0, 0, 0, 0);
    const that = new Date(d);
    that.setHours(0, 0, 0, 0);
    const diff = Math.round((start.getTime() - that.getTime()) / 86_400_000);
    if (diff === 0) return t("date.today");
    if (diff === 1) return t("date.yesterday");
    return t("date.fullDate", {
      y: d.getFullYear(),
      m: d.getMonth() + 1,
      d: d.getDate(),
      mm: String(d.getMonth() + 1).padStart(2, "0"),
      dd: String(d.getDate()).padStart(2, "0"),
    });
  }

  function clock(at: number): string {
    const d = new Date(at * 1000);
    return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}:${String(d.getSeconds()).padStart(2, "0")}`;
  }

  const FILTERS: { key: Filter; label: MsgKey }[] = [
    { key: "all", label: "common.all" },
    { key: "success", label: "logs.filterSuccess" },
    { key: "pending", label: "logs.filterPending" },
    { key: "failed", label: "logs.filterFailed" },
  ];
</script>

<div class="flex h-full flex-col">
  <!-- 工具栏 -->
  <div class="flex items-center gap-2.5 border-b border-border px-5 py-3">
    <h1 class="mr-1.5 text-[15px] font-semibold">{t("logs.title")}</h1>
    <span class="mr-auto font-mono text-[11.5px] text-muted-foreground">{t("logs.recentCount", { n: logs.length })}</span>

    <div class="flex gap-1 rounded-lg border border-border bg-card p-0.5">
      {#each FILTERS as f (f.key)}
        <button
          onclick={() => (filter = f.key)}
          class="rounded-md px-2.5 py-1 text-[12px] font-medium transition-colors
            {filter === f.key ? 'bg-secondary text-foreground' : 'text-muted-foreground hover:text-foreground'}"
        >
          {t(f.label)}
          <span class="ml-1 font-mono text-[10.5px] text-muted-foreground/70">{counts[f.key]}</span>
        </button>
      {/each}
    </div>
    <button
      onclick={load}
      disabled={loading}
      title={t("common.refresh")}
      class="grid size-8 shrink-0 place-items-center rounded-lg border border-border bg-card text-muted-foreground transition-colors hover:text-foreground disabled:opacity-50"
    >
      <RefreshCw class="size-3.5 {loading ? 'animate-spin' : ''}" />
    </button>
  </div>

  <!-- 内容 -->
  <div class="flex-1 overflow-auto">
    {#if loading && logs.length === 0}
      <div class="grid h-full place-items-center text-muted-foreground">
        <RefreshCw class="size-5 animate-spin" />
      </div>
    {:else if loadErr}
      <div class="grid h-full place-items-center text-center">
        <div>
          <XCircle class="mx-auto size-9 text-destructive/70" />
          <p class="mt-3 text-[13px] text-foreground">{t("logs.loadFailed")}</p>
          <p class="mt-1 text-[12px] text-muted-foreground">{loadErr}</p>
          <button class="mt-3 rounded-lg border border-border bg-card px-3 py-1.5 text-[12px] hover:bg-accent" onclick={load}>{t("common.retry")}</button>
        </div>
      </div>
    {:else if visible.length === 0}
      <div class="grid h-full place-items-center text-center">
        <div>
          <ScrollText class="mx-auto size-10 text-muted-foreground/40" />
          <h2 class="mt-3 text-[14px] font-semibold">
            {filter === "all" ? t("logs.emptyAll") : t("logs.emptyFiltered", { label: t(FILTERS.find((f) => f.key === filter)?.label ?? "common.all") })}
          </h2>
          <p class="mt-1 text-[12.5px] text-muted-foreground">{t("logs.emptyHint")}</p>
        </div>
      </div>
    {:else}
      <div class="px-5 py-4">
        {#each groups as g (g.dateKey)}
          <div class="mb-1 mt-3 flex items-center gap-2 first:mt-0">
            <span class="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">{g.day}</span>
            <span class="font-mono text-[10.5px] text-muted-foreground/60">{g.items.length}</span>
            <div class="h-px flex-1 bg-border/60"></div>
          </div>
          {#each g.items as l, i (l.taskId + l.at + i)}
            <div class="flex items-start gap-3 border-b border-border/40 py-2.5">
              <span class="mt-0.5 w-[58px] shrink-0 font-mono text-[11px] tabular-nums text-muted-foreground">{clock(l.at)}</span>
              <span class="mt-1 size-2 shrink-0 rounded-full {meta(l).dot}"></span>
              <div class="grid size-6 shrink-0 place-items-center rounded-md bg-gradient-to-br {tintOf(l.taskId)} text-[11px]">
                {emojiOf(l.taskId)}
              </div>
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-2">
                  <span class="truncate text-[12.5px] font-medium">{l.title || t("logs.deletedTask")}</span>
                  <span class="shrink-0 rounded px-1.5 py-0.5 text-[10.5px] font-medium {meta(l).cls}">{t(meta(l).label)}</span>
                  {#if l.message}
                    <span class="shrink-0 rounded bg-secondary px-1.5 py-0.5 font-mono text-[10.5px] text-muted-foreground">{l.message}</span>
                  {/if}
                </div>
                {#if l.reply}
                  <div class="mt-1 flex items-start gap-1.5 text-[11.5px] text-muted-foreground">
                    <CornerDownRight class="mt-0.5 size-3 shrink-0 opacity-60" />
                    <span class="line-clamp-2 break-words">{l.reply}</span>
                  </div>
                {/if}
                {#if l.err}
                  <div class="mt-1 text-[11.5px] text-destructive">{l.err}</div>
                {/if}
              </div>
            </div>
          {/each}
        {/each}
      </div>
    {/if}
  </div>
</div>
