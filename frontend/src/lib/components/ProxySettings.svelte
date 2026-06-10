<script lang="ts">
  import { onMount } from "svelte";
  import { app } from "$lib/store.svelte";
  import { Button } from "$lib/components/ui/button";
  import { getProxy, saveProxy, ProxyConfig } from "$lib/api";
  import { errMsg } from "$lib/toast.svelte";
  import { t } from "$lib/i18n.svelte";
  import { Loader2, Check, CircleAlert, Network } from "@lucide/svelte";

  type Kind = "off" | "socks5" | "http";
  // 直连的标签走 i18n, SOCKS5/HTTP 是协议名不翻译。
  const kinds: { v: Kind; label?: string }[] = [
    { v: "off" },
    { v: "socks5", label: "SOCKS5" },
    { v: "http", label: "HTTP" },
  ];
  let kind = $state<Kind>("off");
  let host = $state("127.0.0.1");
  let port = $state(7897);
  let username = $state("");
  let password = $state("");
  let saving = $state(false);
  let result = $state<{ ok: boolean; msg: string } | null>(null);

  onMount(async () => {
    try {
      const p = await getProxy();
      kind = !p.enabled ? "off" : p.type === "http" ? "http" : "socks5";
      host = p.host || "127.0.0.1";
      port = p.port || 7897;
      username = p.username || "";
      password = p.password || "";
    } catch {
      /* 首次无配置 */
    }
  });

  async function save() {
    saving = true;
    result = null;
    try {
      await saveProxy(
        new ProxyConfig({
          enabled: kind !== "off",
          type: kind === "off" ? "socks5" : kind,
          host,
          port: Number(port),
          username,
          password,
        }),
      );
      result = { ok: true, msg: kind === "off" ? t("proxy.okDirect") : t("proxy.okConnected") };
      await app.bootstrap();
    } catch (e) {
      result = { ok: false, msg: errMsg(e) };
    } finally {
      saving = false;
    }
  }
</script>

<section>
  <div class="mb-3 flex items-center gap-2">
    <Network class="size-4 text-muted-foreground" />
    <h3 class="text-[13px] font-semibold">{t("proxy.title")}</h3>
    <span class="text-[11.5px] text-muted-foreground">{t("proxy.hint")}</span>
  </div>

  <div class="flex gap-1.5 rounded-xl border border-border bg-background p-1">
    {#each kinds as k (k.v)}
      <button
        onclick={() => (kind = k.v)}
        class="flex-1 rounded-lg py-2 text-[13px] font-medium transition-colors
          {kind === k.v ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:text-foreground'}"
      >
        {k.label ?? t("proxy.direct")}
      </button>
    {/each}
  </div>

  {#if kind !== "off"}
    <div class="mt-4 grid grid-cols-[1fr_120px] gap-3">
      <div class="flex flex-col gap-1.5">
        <span class="text-[11px] font-medium text-muted-foreground">{t("proxy.server")}</span>
        <input bind:value={host} placeholder="127.0.0.1" class="rounded-lg border border-border bg-background px-3 py-2 font-mono text-[13px] outline-none focus:border-primary" />
      </div>
      <div class="flex flex-col gap-1.5">
        <span class="text-[11px] font-medium text-muted-foreground">{t("proxy.port")}</span>
        <input type="number" bind:value={port} placeholder="7897" class="rounded-lg border border-border bg-background px-3 py-2 font-mono text-[13px] outline-none focus:border-primary" />
      </div>
    </div>
    <div class="mt-3 grid grid-cols-2 gap-3">
      <div class="flex flex-col gap-1.5">
        <span class="text-[11px] font-medium text-muted-foreground">{t("proxy.username")}</span>
        <input bind:value={username} class="rounded-lg border border-border bg-background px-3 py-2 text-[13px] outline-none focus:border-primary" />
      </div>
      <div class="flex flex-col gap-1.5">
        <span class="text-[11px] font-medium text-muted-foreground">{t("proxy.password")}</span>
        <input type="password" bind:value={password} class="rounded-lg border border-border bg-background px-3 py-2 text-[13px] outline-none focus:border-primary" />
      </div>
    </div>
  {/if}

  <div class="mt-4 flex items-center gap-3">
    <Button size="sm" disabled={saving} onclick={save}>
      {#if saving}<Loader2 class="size-4 animate-spin" />{/if}
      {saving ? t("proxy.connecting") : t("proxy.saveApply")}
    </Button>
    {#if result}
      {#if result.ok}
        <span class="inline-flex items-center gap-1 text-[12px] text-[var(--success)]"><Check class="size-3.5" /> {result.msg}</span>
      {:else}
        <span class="inline-flex items-center gap-1.5 text-[12px] text-destructive"><CircleAlert class="size-3.5 shrink-0" /> {t("proxy.failed", { msg: result.msg })}</span>
      {/if}
    {/if}
  </div>
</section>
