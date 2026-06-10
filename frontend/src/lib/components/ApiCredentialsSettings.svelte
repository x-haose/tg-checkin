<script lang="ts">
  import { onMount } from "svelte";
  import { app } from "$lib/store.svelte";
  import { Button } from "$lib/components/ui/button";
  import { getCredentials, saveCredentials, APICredentials } from "$lib/api";
  import { errMsg } from "$lib/toast.svelte";
  import { t } from "$lib/i18n.svelte";
  import { Loader2, Check, CircleAlert, KeyRound, ExternalLink } from "@lucide/svelte";

  let appId = $state("");
  let appHash = $state("");
  let isCustom = $state(false); // 已保存的是否为自定义凭据
  let saving = $state(false);
  let result = $state<{ ok: boolean; msg: string } | null>(null);

  onMount(async () => {
    try {
      const c = await getCredentials();
      isCustom = c.appId !== 0 || !!c.appHash;
      appId = c.appId ? String(c.appId) : "";
      appHash = c.appHash || "";
    } catch {
      /* 首次无配置 */
    }
  });

  async function save() {
    // 轻量客户端校验: 要么都留空 (用默认), 要么都填。
    const idStr = appId.trim();
    const hashStr = appHash.trim();
    if ((idStr === "") !== (hashStr === "")) {
      result = { ok: false, msg: t("creds.bothOrNone") };
      return;
    }
    saving = true;
    result = null;
    try {
      await saveCredentials(
        new APICredentials({
          appId: idStr === "" ? 0 : Number(idStr),
          appHash: hashStr,
        }),
      );
      isCustom = idStr !== "";
      // 重连可能使旧 session 失效; 重新探测登录态 (掉登录则门禁自动回登录页)。
      await app.bootstrap();
      result = { ok: true, msg: isCustom ? t("creds.okCustom") : t("creds.okDefault") };
    } catch (e) {
      result = { ok: false, msg: errMsg(e) };
    } finally {
      saving = false;
    }
  }
</script>

<section>
  <div class="mb-1.5 flex items-center gap-2">
    <KeyRound class="size-4 text-muted-foreground" />
    <h3 class="text-[13px] font-semibold">{t("creds.title")}</h3>
    <span class="rounded-full px-2 py-0.5 text-[10.5px] font-medium {isCustom ? 'bg-primary/15 text-primary' : 'bg-secondary text-muted-foreground'}">
      {t("creds.current", { which: isCustom ? t("creds.custom") : t("creds.builtin") })}
    </span>
  </div>
  <p class="mb-3 text-[11.5px] leading-relaxed text-muted-foreground">
    {t("creds.descBefore")}
    <a href="https://my.telegram.org/apps" target="_blank" rel="noreferrer" class="inline-flex items-center gap-0.5 text-primary hover:underline">
      my.telegram.org/apps <ExternalLink class="size-3" />
    </a>
    {t("creds.descAfter")}
  </p>

  <div class="grid grid-cols-[160px_1fr] gap-3">
    <div class="flex flex-col gap-1.5">
      <span class="text-[11px] font-medium text-muted-foreground">app_id</span>
      <input bind:value={appId} inputmode="numeric" placeholder={t("creds.idPlaceholder")} class="rounded-lg border border-border bg-background px-3 py-2 font-mono text-[13px] outline-none focus:border-primary" />
    </div>
    <div class="flex flex-col gap-1.5">
      <span class="text-[11px] font-medium text-muted-foreground">api_hash</span>
      <input bind:value={appHash} placeholder={t("creds.hashPlaceholder")} class="rounded-lg border border-border bg-background px-3 py-2 font-mono text-[13px] outline-none focus:border-primary" />
    </div>
  </div>

  <div class="mt-4 flex items-center gap-3">
    <Button size="sm" disabled={saving} onclick={save}>
      {#if saving}<Loader2 class="size-4 animate-spin" />{/if}
      {saving ? t("creds.applying") : t("creds.saveApply")}
    </Button>
    {#if result}
      {#if result.ok}
        <span class="inline-flex items-center gap-1 text-[12px] text-[var(--success)]"><Check class="size-3.5" /> {result.msg}</span>
      {:else}
        <span class="inline-flex items-center gap-1.5 text-[12px] text-destructive"><CircleAlert class="size-3.5 shrink-0" /> {result.msg}</span>
      {/if}
    {/if}
  </div>
  <p class="mt-2 text-[11px] text-muted-foreground/80">
    {t("creds.relogNote")}
  </p>
</section>
