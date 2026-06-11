<script lang="ts">
  import { app } from "$lib/store.svelte";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import ConnectionSettings from "$lib/components/ConnectionSettings.svelte";
  import { t } from "$lib/i18n.svelte";
  import { Phone, KeyRound, ShieldCheck, Loader2, ArrowLeft, Globe, X } from "@lucide/svelte";
  import { toast } from "$lib/toast.svelte";

  let showProxy = $state(false);
  let canceling = $state(false);

  // 添加账号流程中: 提供"取消添加"返回原账号 (移除占位账号)。
  async function cancelAdd() {
    if (canceling) return;
    canceling = true;
    try {
      await app.cancelAddAccount();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      canceling = false;
    }
  }

  const stage = $derived(String(app.account?.stage ?? "logged_out"));

  let phone = $state("+86 ");
  let code = $state("");
  let password = $state("");
  let loading = $state(false);
  let err = $state<string | null>(null);

  const steps = $derived([
    { key: "logged_out", label: t("login.stepPhone"), icon: Phone },
    { key: "need_code", label: t("login.stepCode"), icon: KeyRound },
    { key: "need_password", label: t("login.step2fa"), icon: ShieldCheck },
  ]);
  const stepIndex = $derived(Math.max(0, steps.findIndex((s) => s.key === stage)));

  function errMsg(e: unknown): string {
    return e instanceof Error ? e.message : String(e);
  }
  async function run(fn: () => Promise<void>): Promise<void> {
    loading = true;
    err = null;
    try {
      await fn();
    } catch (e) {
      err = errMsg(e);
    } finally {
      loading = false;
    }
  }

  const start = () => run(() => app.startLogin(phone.trim()));
  const verify = () => run(() => app.submitCode(code.trim()));
  const twofa = () => run(() => app.submitPassword(password));
  const reset = () => run(() => app.logout());

  function onEnter(e: KeyboardEvent, fn: () => void) {
    if (e.key === "Enter" && !loading) fn();
  }
</script>

<div class="relative grid h-screen place-items-center overflow-hidden bg-background">
  <!-- 顶部可拖拽条 (让用户能移动无边框窗口) -->
  <div class="absolute inset-x-0 top-0 h-10" style="--wails-draggable: drag;"></div>
  <!-- 氛围光 -->
  <div class="pointer-events-none absolute -top-40 left-1/2 size-[640px] -translate-x-1/2 rounded-full bg-primary/15 blur-[120px]"></div>

  <div class="relative flex w-[400px] flex-col gap-3">
    <div class="rounded-2xl border border-border bg-card/70 p-8 shadow-2xl backdrop-blur-xl">
    <!-- 品牌 -->
    <div class="mb-6 flex flex-col items-center text-center">
      <img src="/brand.png" alt="" class="mb-3 size-12 rounded-2xl shadow-lg shadow-primary/30" />
      <h1 class="text-lg font-bold tracking-tight">{t("login.title")}</h1>
      <p class="mt-1 text-[12.5px] text-muted-foreground">{t("login.subtitle")}</p>
    </div>

    <!-- 步骤指示 -->
    <div class="mb-6 flex items-center justify-center gap-2">
      {#each steps as s, i (s.key)}
        {@const Icon = s.icon}
        <div class="flex items-center gap-1.5 rounded-full px-2.5 py-1 text-[11px] font-medium transition-colors
          {i === stepIndex
            ? 'bg-primary/15 text-primary'
            : i < stepIndex
              ? 'text-[var(--success)]'
              : 'text-muted-foreground/50'}">
          <Icon class="size-3.5" />
          {s.label}
        </div>
        {#if i < steps.length - 1}
          <div class="h-px w-3 {i < stepIndex ? 'bg-[var(--success)]' : 'bg-border'}"></div>
        {/if}
      {/each}
    </div>

    {#if stage === "logged_out"}
      <div class="flex flex-col gap-3">
        <label class="text-[12px] font-medium text-muted-foreground" for="phone">{t("login.phoneLabel")}</label>
        <Input
          id="phone"
          bind:value={phone}
          placeholder="+86 138 0000 0000"
          autocomplete="off"
          class="font-mono"
          onkeydown={(e) => onEnter(e, start)}
        />
        <Button class="mt-1 w-full" disabled={loading || phone.trim().length < 6} onclick={start}>
          {#if loading}<Loader2 class="size-4 animate-spin" />{/if}
          {t("login.sendCode")}
        </Button>
      </div>
    {:else if stage === "need_code"}
      <div class="flex flex-col gap-3">
        <label class="text-[12px] font-medium text-muted-foreground" for="code">
          {t("login.codeLabel")} <span class="font-mono text-foreground/70">{t("login.codeSentTo", { phone: app.account?.phone ?? "" })}</span>
        </label>
        <Input
          id="code"
          bind:value={code}
          placeholder={t("login.codePlaceholder")}
          autocomplete="one-time-code"
          class="text-center font-mono text-lg tracking-[0.4em]"
          onkeydown={(e) => onEnter(e, verify)}
        />
        <Button class="mt-1 w-full" disabled={loading || code.trim().length < 4} onclick={verify}>
          {#if loading}<Loader2 class="size-4 animate-spin" />{/if}
          {t("login.signIn")}
        </Button>
        <button class="mt-1 flex items-center justify-center gap-1 text-[12px] text-muted-foreground hover:text-foreground" onclick={reset}>
          <ArrowLeft class="size-3.5" /> {t("login.changeNumber")}
        </button>
      </div>
    {:else if stage === "need_password"}
      <div class="flex flex-col gap-3">
        <label class="text-[12px] font-medium text-muted-foreground" for="pw">{t("login.passwordLabel")}</label>
        <Input
          id="pw"
          type="password"
          bind:value={password}
          placeholder={t("login.passwordPlaceholder")}
          onkeydown={(e) => onEnter(e, twofa)}
        />
        <Button class="mt-1 w-full" disabled={loading || password.length < 1} onclick={twofa}>
          {#if loading}<Loader2 class="size-4 animate-spin" />{/if}
          {t("login.verify")}
        </Button>
        <button class="mt-1 flex items-center justify-center gap-1 text-[12px] text-muted-foreground hover:text-foreground" onclick={reset}>
          <ArrowLeft class="size-3.5" /> {t("login.restart")}
        </button>
      </div>
    {/if}

    {#if err}
      <p class="mt-4 rounded-lg bg-destructive/10 px-3 py-2 text-center text-[12px] text-destructive">{err}</p>
    {/if}

    <p class="mt-6 text-center text-[11px] text-muted-foreground/70">
      {t("login.disclaimer")}
    </p>

    {#if app.addingAccountId}
      <button
        onclick={cancelAdd}
        disabled={canceling}
        class="mt-3 flex w-full items-center justify-center gap-1.5 text-[12px] text-muted-foreground transition-colors hover:text-foreground disabled:opacity-50"
      >
        {#if canceling}<Loader2 class="size-3.5 animate-spin" />{:else}<X class="size-3.5" />{/if}
        {t("login.cancelAdd")}
      </button>
    {/if}
    </div>

    <!-- 代理入口: 国内首次连不上时在此配置 -->
    <button
      onclick={() => (showProxy = !showProxy)}
      class="flex items-center justify-center gap-1.5 text-[12px] text-muted-foreground transition-colors hover:text-foreground"
    >
      <Globe class="size-3.5" />
      {showProxy ? t("login.hideConn") : t("login.showConn")}
    </button>
    {#if showProxy}
      <div class="rounded-2xl border border-border bg-card/70 p-5 shadow-2xl backdrop-blur-xl">
        <ConnectionSettings />
      </div>
    {/if}
  </div>
</div>
