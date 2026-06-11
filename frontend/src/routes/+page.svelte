<script lang="ts">
  import { onMount } from "svelte";
  import { Button } from "$lib/components/ui/button";
  import NewTaskDialog from "$lib/components/NewTaskDialog.svelte";
  import Avatar from "$lib/components/Avatar.svelte";
  import { app } from "$lib/store.svelte";
  import { runNow, setEnabled } from "$lib/api";
  import { runNowToast, formatNextRun } from "$lib/view";
  import { toast, errMsg } from "$lib/toast.svelte";
  import { t, i18n } from "$lib/i18n.svelte";
  import { Clock, TrendingUp, Flame, TriangleAlert, ArrowRight } from "@lucide/svelte";

  let editing = $state(false);

  const tasks = $derived(app.tasks);
  // 即将执行: 启用且今日未完成, 按后端权威 nextRunAt 升序 (最近的在最前)。
  const upcoming = $derived(
    tasks
      .filter((task) => task.enabled && task.status !== "done" && task.nextRunAt > 0)
      .sort((a, b) => a.nextRunAt - b.nextRunAt)
      .slice(0, 3),
  );
  // 下一个签到: 即将执行里最近的一个; 没有则任取启用任务兜底。
  const next = $derived(upcoming[0] ?? tasks.find((task) => task.enabled) ?? tasks[0]);
  const failedCount = $derived(tasks.filter((task) => task.status === "failed").length);
  const failedTask = $derived(tasks.find((task) => task.status === "failed"));
  const waitingCount = $derived(tasks.filter((task) => task.enabled && task.status === "waiting").length);
  const topStreakTask = $derived(
    tasks.reduce<(typeof tasks)[number] | undefined>((a, b) => (!a || b.streak > a.streak ? b : a), undefined),
  );
  const done = $derived(app.progress.done);
  const total = $derived(app.progress.total);
  const pct = $derived(total ? Math.round((done / total) * 100) : 0);

  // 今日时间线: 由启用任务按时间排布
  const timeline = $derived(
    [...tasks]
      .filter((task) => task.enabled)
      .sort((a, b) => a.time.localeCompare(b.time))
      .slice(0, 6)
      .map((task) => ({ t: task.time, s: task.status })),
  );
  const dotCls: Record<string, string> = {
    done: "bg-[var(--success)]",
    waiting: "bg-primary shadow-[0_0_0_4px_var(--accent)]",
    failed: "bg-destructive",
    paused: "bg-secondary border border-border",
  };

  // 灵魂控件: 到下一次签到的实时倒计时
  let countdown = $state("--:--:--");
  function tick() {
    if (!next || !next.nextRunAt) {
      countdown = "--:--:--";
      return;
    }
    // 基于后端 nextRunAt 求倒计时, 工作日/自定义频率也准确。
    let s = Math.max(0, Math.floor((next.nextRunAt * 1000 - Date.now()) / 1000));
    const days = Math.floor(s / 86_400);
    s %= 86_400;
    const hh = String(Math.floor(s / 3600)).padStart(2, "0");
    s %= 3600;
    const mm = String(Math.floor(s / 60)).padStart(2, "0");
    const ss = String(s % 60).padStart(2, "0");
    const clock = `${hh}:${mm}:${ss}`;
    countdown = days > 0 ? t("dash.countdownDays", { days, clock }) : clock;
  }
  onMount(() => {
    tick();
    const id = setInterval(tick, 1000);
    return () => clearInterval(id);
  });

  const today = $derived(
    new Date().toLocaleDateString(i18n.lang === "zh" ? "zh-CN" : "en-US", {
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      weekday: "long",
    }),
  );

  // 按当前时段 + 真实账号名问候。小时取值放在 $derived 内:
  // 语言切换/数据刷新触发重算时取当下时段, 不会用挂载时冻结的旧值。
  const greeting = $derived.by(() => {
    const hour = new Date().getHours();
    if (hour < 6) return t("dash.greetingDawn");
    if (hour < 12) return t("dash.greetingMorning");
    if (hour < 14) return t("dash.greetingNoon");
    if (hour < 18) return t("dash.greetingAfternoon");
    return t("dash.greetingEvening");
  });
  const displayName = $derived(app.account?.displayName ?? "");

  let checkingIn = $state(false);
  const nextRunning = $derived(checkingIn || next?.status === "running");

  async function checkinNow() {
    if (!next || nextRunning) return;
    const target = next;
    checkingIn = true;
    try {
      const log = await runNow(target.id);
      await app.refresh();
      const r = runNowToast(log.kind, log.ok, log.err, target.name);
      toast[r.tone](r.text);
    } catch (e) {
      toast.error(t("dash.checkinError", { msg: errMsg(e) }));
    } finally {
      checkingIn = false;
    }
  }
  async function pauseNext() {
    if (!next) return;
    const target = next;
    try {
      await setEnabled(target.id, false);
      await app.refresh();
      toast.success(t("dash.pausedTask", { name: target.name }));
    } catch (e) {
      toast.error(t("dash.pauseFailed", { msg: errMsg(e) }));
    }
  }

  // 近 14 天热力图: 由真实运行日志按天聚合; 无记录的天为空格
  function buildHeat(stats: { date: string; total: number; ok: number }[], days: number) {
    const map = new Map(stats.map((s) => [s.date, s]));
    const out: string[] = [];
    const now = new Date();
    for (let i = days - 1; i >= 0; i--) {
      const d = new Date(now);
      d.setDate(now.getDate() - i);
      const key = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
      const s = map.get(key);
      if (!s || s.total === 0) out.push("");
      else if (s.ok === 0) out.push("miss");
      else if (s.ok >= s.total) out.push("l3");
      else out.push("l2");
    }
    return out;
  }
  const heat = $derived(buildHeat(app.history, 14));
  const heatCls: Record<string, string> = {
    l1: "bg-[var(--success)]/25",
    l2: "bg-[var(--success)]/50",
    l3: "bg-[var(--success)]/80",
    miss: "bg-destructive/40",
  };
</script>

<div class="p-6">
  <header class="mb-5 flex items-end justify-between">
    <div>
      <h1 class="text-[22px] font-bold tracking-tight">{greeting}{displayName ? "," + displayName : ""} 👋</h1>
      <p class="mt-1 text-[12.5px] text-muted-foreground">
        {t("dash.summary", { total, done, waiting: waitingCount, failed: failedCount })}
      </p>
    </div>
    <div class="font-mono text-[12px] text-muted-foreground">{today}</div>
  </header>

  <div class="grid grid-cols-4 gap-3.5" style="grid-auto-rows: minmax(130px, auto);">
    <!-- Hero: 下一个签到 -->
    <div class="col-span-2 row-span-2 flex flex-col rounded-2xl border border-primary/30 bg-gradient-to-br from-primary/15 via-card to-card p-5">
      <div class="flex items-center gap-2 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
        <Clock class="size-3.5" /> {t("dash.nextCheckin")}
      </div>
      {#if next}
        <div class="mt-3.5 flex items-center gap-3">
          <Avatar peerId={next.peerId} accountId={next.accountId} emoji={next.emoji} tint={next.tint} class="size-10 rounded-xl" text="text-lg" />
          <div>
            <div class="text-[15px] font-semibold">{next.name}</div>
            <div class="font-mono text-[11.5px] text-muted-foreground">{next.username} · {next.message}</div>
          </div>
        </div>
        <div class="mt-auto font-mono text-[54px] font-semibold leading-none tracking-tight tabular">{countdown}</div>
        <div class="mb-3.5 mt-1 text-[13px] text-muted-foreground">
          {t("dash.runsAt", { when: formatNextRun(next.nextRunAt, next.status), lang: next.langLabel })}
        </div>
        <div class="flex gap-2.5">
          <Button size="sm" disabled={nextRunning} onclick={checkinNow}>{nextRunning ? t("dash.checkingIn") : t("dash.checkinNow")}</Button>
          <Button size="sm" variant="secondary" onclick={() => (editing = true)}>{t("dash.editPlan")}</Button>
          <Button size="sm" variant="ghost" onclick={pauseNext}>{t("dash.pause")}</Button>
        </div>
      {:else}
        <div class="mt-auto mb-auto text-center text-[13px] text-muted-foreground">
          {app.loaded ? t("dash.emptyTasks") : t("common.loading")}
        </div>
      {/if}
    </div>

    <!-- 今日已签 -->
    <div class="relative rounded-2xl border border-border bg-card p-[18px]">
      <div class="flex items-center gap-2 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
        <TrendingUp class="size-3.5" /> {t("dash.todayDone")}
      </div>
      <div class="mt-3.5 font-mono text-[32px] font-semibold tracking-tight">{done}<span class="text-[18px] text-muted-foreground">/{total}</span></div>
      <div class="mt-0.5 text-[12px] text-muted-foreground">{t("dash.completionRate", { pct })}</div>
    </div>

    <!-- 最长连续 -->
    <div class="rounded-2xl border border-border bg-card p-[18px]">
      <div class="flex items-center gap-2 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
        <Flame class="size-3.5" /> {t("dash.topStreak")}
      </div>
      <div class="mt-3.5 font-mono text-[32px] font-semibold tracking-tight">{topStreakTask?.streak ?? 0}</div>
      <div class="mt-0.5 truncate text-[12px] text-muted-foreground">{topStreakTask?.name ?? "—"} · {t("dash.daysUnit")}</div>
    </div>

    <!-- 状态分布 -->
    <div class="rounded-2xl border border-border bg-card p-[18px]">
      <div class="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">{t("dash.statusDist")}</div>
      <div class="mt-4 flex flex-col gap-2">
        <!-- key 用稳定的状态名而非翻译文案, 切换语言时原地更新不重建 DOM -->
        {#each [["done", t("status.done"), done, "bg-[var(--success)]"], ["waiting", t("status.waiting"), waitingCount, "bg-primary"], ["failed", t("status.failed"), failedCount, "bg-destructive"]] as [sk, k, v, c] (sk)}
          <div class="flex items-center gap-2 text-[12px]">
            <span class="w-11 text-muted-foreground">{k}</span>
            <div class="h-1.5 flex-1 overflow-hidden rounded bg-secondary">
              <div class="{c} h-full" style="width: {total ? (Number(v) / total) * 100 : 0}%"></div>
            </div>
            <span class="w-5 text-right font-mono text-[11px] text-muted-foreground">{v}</span>
          </div>
        {/each}
      </div>
    </div>

    <!-- 需处理 -->
    <div class="relative rounded-2xl border border-border bg-card p-[18px]">
      <div class="flex items-center gap-2 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
        <TriangleAlert class="size-3.5" /> {t("dash.needsAttention")}
      </div>
      <div class="mt-3.5 font-mono text-[32px] font-semibold tracking-tight {failedCount ? 'text-destructive' : ''}">{failedCount}</div>
      <div class="mt-0.5 truncate text-[12px] text-muted-foreground">{failedTask ? t("dash.taskFailed", { name: failedTask.name }) : t("dash.allGood")}</div>
    </div>

    <!-- 今日时间线 -->
    <div class="col-span-2 rounded-2xl border border-border bg-card p-[18px]">
      <div class="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">{t("dash.timeline")}</div>
      <div class="relative mt-8 h-7">
        <div class="absolute inset-x-0 top-1.5 h-0.5 bg-border"></div>
        {#each timeline as p, i (i)}
          <div class="absolute flex -translate-x-1/2 flex-col items-center gap-2" style="left: {timeline.length > 1 ? 6 + i * (88 / (timeline.length - 1)) : 50}%">
            <span class="size-3 rounded-full border-2 border-background {dotCls[p.s]}"></span>
            <span class="font-mono text-[10px] text-muted-foreground">{p.t}</span>
          </div>
        {/each}
      </div>
    </div>

    <!-- 即将执行 -->
    <div class="col-span-2 rounded-2xl border border-border bg-card p-[18px]">
      <div class="flex items-center gap-2 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
        <ArrowRight class="size-3.5" /> {t("dash.upcoming")}
      </div>
      <div class="mt-1.5">
        {#each upcoming as task (task.id)}
          <div class="flex items-center gap-2.5 border-b border-border/60 py-2 text-[12.5px] last:border-0">
            <span class="w-11 font-mono text-[11.5px] text-primary">{task.time}</span>
            <Avatar peerId={task.peerId} accountId={task.accountId} emoji={task.emoji} tint={task.tint} class="size-6 rounded-md" text="text-[12px]" />
            <span class="flex-1 truncate">{task.name}</span>
            <span class="rounded-full bg-accent px-2 py-0.5 font-mono text-[10px] text-primary">{formatNextRun(task.nextRunAt, task.status)}</span>
          </div>
        {/each}
      </div>
    </div>

    <!-- 热力图 -->
    <div class="rounded-2xl border border-border bg-card p-[18px]">
      <div class="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">{t("dash.heatmap")}</div>
      <div class="mt-4 grid grid-cols-7 gap-1.5">
        {#each heat as h, i (i)}
          <div class="aspect-square rounded {heatCls[h] ?? 'bg-secondary'}"></div>
        {/each}
      </div>
    </div>
  </div>
</div>

{#if editing && next}
  <NewTaskDialog editTask={next} onClose={() => (editing = false)} />
{/if}
