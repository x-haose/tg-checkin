<script lang="ts">
  import { onMount } from "svelte";
  import { app } from "$lib/store.svelte";
  import { Button } from "$lib/components/ui/button";
  import {
    listDialogs,
    refreshDialogs,
    listFolders,
    listTopics,
    resolveUsername,
    saveTask,
    CheckinTask,
    type Dialog,
    type Folder,
    type Topic,
    type GoStatus,
    type GoFrequency,
  } from "$lib/api";
  import { langOf, type ViewTask } from "$lib/view";
  import Avatar from "$lib/components/Avatar.svelte";
  import { toast, errMsg } from "$lib/toast.svelte";
  import { t } from "$lib/i18n.svelte";
  import { Events } from "@wailsio/runtime";
  import { Search, X, Loader2, ArrowLeft, Users, Bot, Hash, MessagesSquare, RefreshCw } from "@lucide/svelte";

  // editTask 非空时为编辑模式: 直接进入配置步, 预填现有设置, 不可改签到目标。
  let { onClose, editTask = null }: { onClose: () => void; editTask?: ViewTask | null } = $props();
  // ed 是 editTask 的一次性快照: 编辑对话框每次都重新挂载, editTask 在其生命周期内不变,
  // 用它初始化表单 ($state) 与派生展示是有意的初始值读取。
  // svelte-ignore state_referenced_locally
  const ed = editTask;
  const isEdit = !!ed;

  type Step = "pick" | "topic" | "config";
  let step = $state<Step>(isEdit ? "config" : "pick");

  let dialogs = $state<Dialog[]>([]);
  let folders = $state<Folder[]>([]);
  let loading = $state(true);
  let refreshing = $state(false);
  let loadErr = $state<string | null>(null);
  let search = $state("");
  let activeFolder = $state(0); // 0 = 所有聊天

  let resolving = $state(false);
  let resolveErr = $state<string | null>(null);

  let selected = $state<Dialog | null>(null);
  let topics = $state<Topic[]>([]);
  let topicsLoading = $state(false);
  let topicsErr = $state<string | null>(null);
  let selectedTopic = $state<Topic | null>(null); // null = 整个群

  // 配置 (编辑模式从 editTask 预填)
  let time = $state(ed?.time ?? "09:00");
  let frequency = $state<"daily" | "weekdays">(ed?.frequency === "weekdays" ? "weekdays" : "daily");
  let langCode = $state(ed?.langCode || "zh");
  let message = $state(ed?.message ?? "/checkin");
  let jitter = $state(ed?.jitterSec ?? 60);
  // 编辑模式保留原频率的自定义星期 (UI 暂只切换每天/工作日, 不丢失既有 custom 配置)。
  const keepWeekdays = ed?.weekdays ?? [];
  // 回执验证: 开启后, 必须收到含成功词的机器人回复才算 "签到成功" (否则只是 "已发送")。
  let verify = $state(ed?.verify ?? false);
  let successWords = $state<string[]>(ed?.successWords ? [...ed.successWords] : []);
  let wordInput = $state("");
  let saving = $state(false);
  let saveErr = $state<string | null>(null);

  function addWord() {
    const w = wordInput.trim();
    if (w && !successWords.includes(w)) successWords = [...successWords, w];
    wordInput = "";
  }

  // 24 小时制时间输入: 失焦时把 "9:5" / "930" / "2130" 规整为 "09:05" / "09:30" / "21:30";
  // 不合法不动原值, 由 save() 的校验兜底。(不用原生 type=time —— 它跟随系统
  // 12/24 小时偏好显示 AM/PM, 界面固定 24 小时制。)
  const TIME_RE = /^([01]\d|2[0-3]):[0-5]\d$/;
  function normalizeTime() {
    const raw = time.trim().replace(/[：.]/g, ":");
    // 带冒号: 时/分各允许 1-2 位; 纯数字: 末两位作分钟。
    const m = raw.match(/^(\d{1,2}):(\d{1,2})$/) ?? raw.match(/^(\d{1,2})(\d{2})$/);
    if (!m) return;
    const candidate = `${m[1].padStart(2, "0")}:${m[2].padStart(2, "0")}`;
    if (TIME_RE.test(candidate)) time = candidate;
  }
  function removeWord(w: string) {
    successWords = successWords.filter((x) => x !== w);
  }
  function onWordKey(e: KeyboardEvent) {
    if (e.key === "Enter" || e.key === ",") {
      e.preventDefault();
      addWord();
    }
  }

  const langs = ["zh", "en", "ru", "ja"];

  // 强制从 Telegram 重新拉取会话 (绕过缓存), 供打开即同步与手动刷新按钮共用。
  // manual=true 表示用户点了刷新按钮 (失败需提示); 打开即触发的后台同步失败则静默,
  // 不打断已有缓存列表的浏览/搜索 —— 共享 app_id 受 FLOOD_WAIT 限流时同步常超时,
  // 但缓存仍可用, 不应因后台同步失败就把列表替换成报错。
  async function refresh(manual = false) {
    if (refreshing) return;
    refreshing = true;
    try {
      dialogs = await refreshDialogs();
      loadErr = null;
    } catch (e) {
      const msg = errMsg(e);
      if (dialogs.length === 0) {
        loadErr = msg; // 冷启动无缓存可显示, 才阻塞展示错误
      } else if (manual) {
        toast.error(t("nt.syncFailed", { msg })); // 显式刷新才提示, 列表保持可用
      }
      // 自动后台同步失败且已有缓存: 静默, 列表/搜索照常工作。
    } finally {
      refreshing = false;
      loading = false;
    }
  }

  onMount(() => {
    // 编辑模式不需要会话选择列表 (目标已固定), 直接停在配置步。
    if (isEdit) {
      loading = false;
      return;
    }
    (async () => {
      try {
        // listDialogs 返回持久化/内存缓存 (秒开), 并在过期时后台自动刷新 (stale-while-revalidate)。
        // 不再每次打开都强制刷新 —— 那会持续重新触发 FLOOD_WAIT。中途新建/加入的群用右侧
        // 刷新按钮显式同步即可。
        const [d, f] = await Promise.all([listDialogs(), listFolders()]);
        dialogs = d;
        folders = f;
      } catch (e) {
        loadErr = e instanceof Error ? e.message : String(e);
      } finally {
        loading = false;
      }
    })();

    let offDialogs: (() => void) | undefined;
    try {
      // 会话列表刷新完成 (后台 stale 刷新或强制同步), 实时跟进最新列表。
      offDialogs = Events.On("dialogs:changed", () => {
        listDialogs()
          .then((d) => (dialogs = d))
          .catch(() => {});
      });
    } catch {
      // 非 Wails 环境忽略。
    }
    return () => offDialogs?.();
  });

  const filtered = $derived(
    dialogs.filter((d) => {
      const inFolder = activeFolder === 0 || (d.folderIds ?? []).includes(activeFolder);
      const q = search.trim().toLowerCase();
      const inSearch = !q || d.title.toLowerCase().includes(q) || d.username.toLowerCase().includes(q);
      return inFolder && inSearch;
    }),
  );
  const kindLabel = (k: string) => (k === "bot" ? t("nt.kindBot") : k === "channel" ? t("nt.kindChannel") : t("nt.kindGroup"));

  async function pickDialog(d: Dialog) {
    selected = d;
    selectedTopic = null;
    if (d.isForum) {
      step = "topic";
      topicsLoading = true;
      topicsErr = null;
      try {
        topics = await listTopics(d.peerId);
      } catch (e) {
        topicsErr = e instanceof Error ? e.message : String(e);
      } finally {
        topicsLoading = false;
      }
    } else {
      step = "config";
    }
  }

  // 按 @username 解析不在最近会话列表里的机器人/频道/群, 解析成功即加入列表并选中。
  async function resolveByUsername() {
    const q = search.trim();
    if (!q || resolving) return;
    resolving = true;
    resolveErr = null;
    try {
      const d = await resolveUsername(q);
      if (!dialogs.some((x) => x.peerId === d.peerId)) dialogs = [d, ...dialogs];
      await pickDialog(d);
    } catch (e) {
      resolveErr = errMsg(e);
    } finally {
      resolving = false;
    }
  }

  function pickTopic(tp: Topic | null) {
    selectedTopic = tp;
    step = "config";
  }

  function back() {
    if (isEdit) return; // 编辑模式没有上一步
    if (step === "config") step = selected?.isForum ? "topic" : "pick";
    else if (step === "topic") step = "pick";
  }

  const headerTitle = $derived(
    isEdit
      ? t("nt.editTitle")
      : step === "pick"
        ? t("nt.pickTitle")
        : step === "topic"
          ? t("nt.topicTitle")
          : t("nt.configTitle"),
  );

  // 配置步头部展示: 兼容新建 (来自所选 Dialog) 与编辑 (来自既有任务)。
  const dispTitle = $derived(isEdit ? (ed?.name ?? "") : (selected?.title ?? ""));
  const dispPeerId = $derived(isEdit ? (ed?.peerId ?? 0) : (selected?.peerId ?? 0));
  const dispTopicTitle = $derived(isEdit ? (ed?.topicTitle ?? "") : (selectedTopic?.title ?? ""));
  const dispSub = $derived(
    dispTopicTitle ||
      (isEdit ? ed?.username || kindLabel(ed?.kind ?? "") : selected?.username || kindLabel(selected?.kind ?? "")),
  );

  async function save() {
    // 新建模式必须已选目标; 编辑模式目标来自 editTask。
    if (!isEdit && !selected) return;
    normalizeTime();
    if (!TIME_RE.test(time)) {
      saveErr = t("nt.timeInvalid");
      toast.error(saveErr);
      return;
    }
    // 开了回执验证就必须配成功词 (与后端校验一致, 前端先拦更快)。
    if (verify && successWords.length === 0) {
      saveErr = t("nt.verifyNeedWords");
      toast.error(saveErr);
      return;
    }
    saving = true;
    saveErr = null;
    try {
      // 运行时字段 (status/streak/enabled/nextRunAt/lastRunDate) 由后端在编辑时
      // 从存量记录继承, 这里传占位值即可。
      const task = isEdit
        ? new CheckinTask({
            id: ed!.id,
            peerId: ed!.peerId,
            title: ed!.name,
            username: ed!.username,
            kind: ed!.kind as Dialog["kind"],
            members: ed!.members,
            status: "waiting" as GoStatus,
            topicId: ed!.topicId,
            topicTitle: ed!.topicTitle,
            time,
            frequency: frequency as GoFrequency,
            weekdays: keepWeekdays,
            langCode,
            message,
            jitterSeconds: Number(jitter),
            verify,
            successWords,
            streak: 0,
            enabled: true,
            nextRunAt: 0,
          })
        : (() => {
            const tid = selectedTopic?.id ?? 0;
            return new CheckinTask({
              id: tid > 0 ? `${selected!.peerId}:${tid}` : String(selected!.peerId),
              peerId: selected!.peerId,
              title: selected!.title,
              username: selected!.username,
              kind: selected!.kind,
              members: selected!.members,
              status: "waiting" as GoStatus,
              topicId: tid,
              topicTitle: selectedTopic?.title ?? "",
              time,
              frequency: frequency as GoFrequency,
              weekdays: [],
              langCode,
              message,
              jitterSeconds: Number(jitter),
              verify,
              successWords,
              streak: 0,
              enabled: true,
              nextRunAt: 0,
            });
          })();
      await saveTask(task);
      await app.refresh();
      toast.success(isEdit ? t("nt.updated", { name: task.title }) : t("nt.created", { name: task.title }));
      onClose();
    } catch (e) {
      saveErr = errMsg(e);
    } finally {
      saving = false;
    }
  }
</script>

{#snippet avatar(peerId: number, cls: string)}
  <Avatar {peerId} class={cls} text="text-base" />
{/snippet}

<div
  class="fixed inset-0 z-50 grid place-items-center bg-black/60 p-6 backdrop-blur-sm"
  onclick={(e) => e.target === e.currentTarget && onClose()}
  onkeydown={(e) => e.key === "Escape" && onClose()}
  role="presentation"
>
  <div class="flex max-h-[82vh] w-[460px] flex-col overflow-hidden rounded-2xl border border-border bg-card shadow-2xl">
    <!-- 头 -->
    <div class="flex items-center gap-2 border-b border-border px-5 py-3.5">
      {#if step !== "pick"}
        <button class="text-muted-foreground hover:text-foreground" onclick={back}>
          <ArrowLeft class="size-4" />
        </button>
      {/if}
      <h2 class="text-[15px] font-semibold">{headerTitle}</h2>
      <button class="ml-auto text-muted-foreground hover:text-foreground" onclick={onClose}>
        <X class="size-4" />
      </button>
    </div>

    {#if step === "pick"}
      <!-- 搜索 -->
      <div class="border-b border-border px-4 pb-2 pt-3">
        <div class="flex items-center gap-2">
          <div class="flex flex-1 items-center gap-2 rounded-lg border border-border bg-background px-3 py-2 text-[13px]">
            <Search class="size-3.5 text-muted-foreground" />
            <input bind:value={search} placeholder={t("tasks.searchPlaceholder")} class="w-full bg-transparent outline-none placeholder:text-muted-foreground" />
          </div>
          <button
            onclick={() => refresh(true)}
            disabled={refreshing}
            title={t("nt.refreshTip")}
            class="grid size-9 shrink-0 place-items-center rounded-lg border border-border bg-background text-muted-foreground transition-colors hover:text-foreground disabled:opacity-50"
          >
            <RefreshCw class="size-3.5 {refreshing ? 'animate-spin' : ''}" />
          </button>
        </div>
        <!-- 文件夹标签栏 -->
        {#if folders.length}
          <div class="no-scrollbar mt-2.5 flex gap-1.5 overflow-x-auto pb-1">
            <button
              onclick={() => (activeFolder = 0)}
              class="shrink-0 rounded-full px-3 py-1 text-[12px] font-medium transition-colors
                {activeFolder === 0 ? 'bg-primary text-primary-foreground' : 'bg-secondary text-muted-foreground hover:text-foreground'}"
            >{t("nt.allChats")}</button>
            {#each folders as f (f.id)}
              <button
                onclick={() => (activeFolder = f.id)}
                class="shrink-0 rounded-full px-3 py-1 text-[12px] font-medium transition-colors
                  {activeFolder === f.id ? 'bg-primary text-primary-foreground' : 'bg-secondary text-muted-foreground hover:text-foreground'}"
              >{f.title}</button>
            {/each}
          </div>
        {/if}
      </div>
      <div data-scroll class="flex-1 overflow-y-auto p-2">
        {#if loading}
          <div class="grid place-items-center py-12 text-muted-foreground"><Loader2 class="size-5 animate-spin" /></div>
        {:else if loadErr}
          <div class="px-3 py-8 text-center text-[12.5px] text-destructive">{t("nt.loadDialogsFailed", { msg: loadErr })}</div>
        {:else if filtered.length === 0 && !search.trim()}
          <div class="px-3 py-8 text-center text-[12.5px] text-muted-foreground">{t("nt.noDialogs")}</div>
        {:else}
          {#each filtered as d (d.peerId)}
            <button
              class="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left transition-colors hover:bg-accent"
              onclick={() => pickDialog(d)}
            >
              {@render avatar(d.peerId, "size-9 rounded-xl")}
              <div class="min-w-0 flex-1">
                <div class="truncate text-[13px] font-medium">{d.title}</div>
                <div class="truncate font-mono text-[11px] text-muted-foreground">{d.username || kindLabel(d.kind)}</div>
              </div>
              {#if d.isForum}
                <span class="flex items-center gap-1 rounded-full bg-primary/15 px-2 py-0.5 text-[10px] text-primary">
                  <MessagesSquare class="size-3" /> {t("nt.forumBadge")}
                </span>
              {/if}
              <span class="flex items-center gap-1 rounded-full bg-secondary px-2 py-0.5 text-[10px] text-muted-foreground">
                {#if d.kind === "bot"}<Bot class="size-3" />{:else}<Users class="size-3" />{/if}
                {kindLabel(d.kind)}
              </span>
            </button>
          {/each}
        {/if}

        <!-- 按 @username 解析: 要签到的机器人常不在最近会话里, 直接输入用户名添加 -->
        {#if !loading && search.trim()}
          <div class="mt-1 border-t border-border/60 px-1 pt-2">
            <button
              onclick={resolveByUsername}
              disabled={resolving}
              class="flex w-full items-center gap-2.5 rounded-xl px-3 py-2.5 text-left transition-colors hover:bg-accent disabled:opacity-60"
            >
              <div class="grid size-9 shrink-0 place-items-center rounded-xl bg-primary/15 text-primary">
                {#if resolving}<Loader2 class="size-4 animate-spin" />{:else}<Search class="size-4" />{/if}
              </div>
              <div class="min-w-0 flex-1">
                <div class="truncate text-[13px] font-medium">{t("nt.resolve", { q: search.trim() })}</div>
                <div class="truncate text-[11px] text-muted-foreground">{t("nt.resolveHint")}</div>
              </div>
            </button>
            {#if resolveErr}
              <p class="px-3 pb-1 pt-1 text-[11.5px] text-destructive">{resolveErr}</p>
            {/if}
          </div>
        {/if}
      </div>
    {:else if step === "topic"}
      <!-- 选话题 -->
      <div class="flex items-center gap-3 border-b border-border px-5 py-3">
        {@render avatar(selected?.peerId ?? 0, "size-8 rounded-lg")}
        <div class="truncate text-[13px] font-medium">{selected?.title}</div>
      </div>
      <div class="flex-1 overflow-y-auto p-2">
        <button
          class="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left transition-colors hover:bg-accent"
          onclick={() => pickTopic(null)}
        >
          <div class="grid size-8 place-items-center rounded-lg bg-secondary text-muted-foreground"><MessagesSquare class="size-4" /></div>
          <div class="text-[13px] font-medium">{t("nt.wholeGroup")}</div>
        </button>
        {#if topicsLoading}
          <div class="grid place-items-center py-10 text-muted-foreground"><Loader2 class="size-5 animate-spin" /></div>
        {:else if topicsErr}
          <div class="px-3 py-6 text-center text-[12.5px] text-destructive">{t("nt.loadTopicsFailed", { msg: topicsErr })}</div>
        {:else}
          {#each topics as topic (topic.id)}
            <button
              class="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left transition-colors hover:bg-accent"
              onclick={() => pickTopic(topic)}
            >
              <div class="grid size-8 place-items-center rounded-lg bg-secondary text-muted-foreground"><Hash class="size-4" /></div>
              <div class="truncate text-[13px]">{topic.title}</div>
            </button>
          {/each}
        {/if}
      </div>
    {:else}
      <!-- 配置 -->
      <div class="flex-1 overflow-y-auto p-5">
        <div class="mb-5 flex items-center gap-3 rounded-xl border border-border bg-background p-3">
          {@render avatar(dispPeerId, "size-9 rounded-xl")}
          <div class="min-w-0 flex-1">
            <div class="truncate text-[13px] font-medium">{dispTitle}</div>
            <div class="truncate font-mono text-[11px] text-muted-foreground">
              {#if dispTopicTitle}<Hash class="inline size-3" /> {dispTopicTitle}{:else}{dispSub}{/if}
            </div>
          </div>
        </div>

        <div class="grid grid-cols-2 gap-4">
          <div class="flex flex-col gap-1.5">
            <span class="text-[11px] font-medium text-muted-foreground">{t("nt.timeLabel")}</span>
            <input
              bind:value={time}
              onblur={normalizeTime}
              inputmode="numeric"
              placeholder="09:00"
              maxlength="5"
              class="rounded-lg border border-border bg-background px-3 py-2 font-mono text-[13px] outline-none focus:border-primary"
            />
          </div>
          <div class="flex flex-col gap-1.5">
            <span class="text-[11px] font-medium text-muted-foreground">{t("nt.langLabel")}</span>
            <select bind:value={langCode} class="rounded-lg border border-border bg-background px-3 py-2 text-[13px] outline-none focus:border-primary">
              {#each langs as l (l)}
                <option value={l}>{langOf(l).flag} {langOf(l).label}</option>
              {/each}
            </select>
          </div>
        </div>

        <div class="mt-4 flex flex-col gap-1.5">
          <span class="text-[11px] font-medium text-muted-foreground">{t("nt.freqLabel")}</span>
          <div class="flex gap-1.5 rounded-xl border border-border bg-background p-1">
            {#each [["daily", t("freq.daily")], ["weekdays", t("freq.weekdays")]] as [v, label] (v)}
              <button
                onclick={() => (frequency = v as "daily" | "weekdays")}
                class="flex-1 rounded-lg py-1.5 text-[12.5px] font-medium transition-colors
                  {frequency === v ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:text-foreground'}"
              >{label}</button>
            {/each}
          </div>
        </div>

        <div class="mt-4 flex flex-col gap-1.5">
          <span class="text-[11px] font-medium text-muted-foreground">{t("nt.msgLabel")}</span>
          <input bind:value={message} placeholder="/checkin" class="rounded-lg border border-border bg-background px-3 py-2 font-mono text-[13px] outline-none focus:border-primary" />
        </div>

        <div class="mt-4 flex flex-col gap-1.5">
          <span class="text-[11px] font-medium text-muted-foreground">{t("nt.jitterLabel")}</span>
          <input type="number" bind:value={jitter} class="w-32 rounded-lg border border-border bg-background px-3 py-2 font-mono text-[13px] outline-none focus:border-primary" />
        </div>

        <div class="mt-5 rounded-xl border border-border bg-background/40 p-3.5">
          <button
            type="button"
            onclick={() => (verify = !verify)}
            class="flex w-full items-center justify-between text-left"
          >
            <span class="flex flex-col gap-0.5">
              <span class="text-[12.5px] font-medium">{t("nt.verifyLabel")}</span>
              <span class="text-[11px] text-muted-foreground">{t("nt.verifyHint")}</span>
            </span>
            <span class="relative h-[22px] w-[38px] shrink-0 rounded-full transition-colors {verify ? 'bg-primary' : 'bg-muted'}">
              <span class="absolute top-[3px] size-4 rounded-full bg-white transition-all {verify ? 'left-[19px]' : 'left-[3px]'}"></span>
            </span>
          </button>

          {#if verify}
            <div class="mt-3 flex flex-col gap-1.5">
              <span class="text-[11px] font-medium text-muted-foreground">{t("nt.wordsLabel")}</span>
              {#if successWords.length}
                <div class="flex flex-wrap gap-1.5">
                  {#each successWords as w (w)}
                    <span class="inline-flex items-center gap-1 rounded-md bg-primary/15 px-2 py-1 text-[12px] text-primary">
                      {w}
                      <button type="button" onclick={() => removeWord(w)} class="hover:text-foreground" aria-label={t("common.delete")}>
                        <X class="size-3" />
                      </button>
                    </span>
                  {/each}
                </div>
              {/if}
              <!-- 不在 onblur 提交: 点"保存"会先触发失焦, 把没敲完的词偷偷加进去 -->
              <input
                bind:value={wordInput}
                onkeydown={onWordKey}
                placeholder={t("nt.wordsPlaceholder")}
                class="rounded-lg border border-border bg-background px-3 py-2 text-[13px] outline-none focus:border-primary"
              />
              <p class="text-[11px] text-muted-foreground">{t("nt.wordsHint")}</p>
            </div>
          {/if}
        </div>

        {#if saveErr}
          <p class="mt-4 text-[12px] text-destructive">{saveErr}</p>
        {/if}
      </div>
      <div class="flex justify-end gap-2.5 border-t border-border px-5 py-3.5">
        <Button variant="ghost" size="sm" onclick={onClose}>{t("common.cancel")}</Button>
        <Button size="sm" disabled={saving} onclick={save}>
          {#if saving}<Loader2 class="size-4 animate-spin" />{/if}
          {isEdit ? t("nt.saveEdit") : t("nt.create")}
        </Button>
      </div>
    {/if}
  </div>
</div>
