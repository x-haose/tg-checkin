<script lang="ts">
  import ProxySettings from "$lib/components/ProxySettings.svelte";
  import ApiCredentialsSettings from "$lib/components/ApiCredentialsSettings.svelte";
  import { i18n, t, type LangPref } from "$lib/i18n.svelte";
  import { saveSettings, AppSettings } from "$lib/api";
  import { toast, errMsg } from "$lib/toast.svelte";
  import { SlidersHorizontal, Network, KeyRound, Info, Languages, Check } from "@lucide/svelte";

  type Cat = "general" | "proxy" | "credentials" | "about";
  let active = $state<Cat>("general");

  const cats = $derived([
    { key: "general" as Cat, label: t("settings.general"), icon: SlidersHorizontal },
    { key: "proxy" as Cat, label: t("settings.proxy"), icon: Network },
    { key: "credentials" as Cat, label: t("settings.credentials"), icon: KeyRound },
    { key: "about" as Cat, label: t("settings.about"), icon: Info },
  ]);

  // 语言选项: "跟随系统" 走 i18n, 语言名用各自母语原文 (不翻译)。
  const LANG_OPTIONS: { value: LangPref; native?: string }[] = [
    { value: "" },
    { value: "zh", native: "中文" },
    { value: "en", native: "English" },
  ];

  function pickLang(p: LangPref) {
    if (i18n.pref === p) return;
    i18n.setPref(p); // UI 即时切换, 不等落盘
    saveSettings(new AppSettings({ lang: p })).catch((e) => {
      toast.error(t("settings.langSaveFailed", { msg: errMsg(e) }));
    });
  }
</script>

<div class="flex h-full">
  <!-- 左侧分类导航 -->
  <nav class="flex w-52 shrink-0 flex-col gap-0.5 border-r border-border px-3 py-5">
    <div class="px-2 pb-2 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">{t("settings.title")}</div>
    {#each cats as c (c.key)}
      {@const Icon = c.icon}
      <button
        onclick={() => (active = c.key)}
        class="flex items-center gap-3 rounded-lg px-2.5 py-2 text-left text-[13px] font-medium transition-colors
          {active === c.key ? 'bg-sidebar-accent text-sidebar-accent-foreground' : 'text-muted-foreground hover:bg-accent hover:text-foreground'}"
      >
        <Icon class="size-4 opacity-80" />
        {c.label}
      </button>
    {/each}
  </nav>

  <!-- 右侧详情 -->
  <div class="flex-1 overflow-y-auto">
    <div class="mx-auto max-w-2xl px-7 py-6">
      {#if active === "general"}
        <section>
          <div class="mb-1.5 flex items-center gap-2">
            <Languages class="size-4 text-muted-foreground" />
            <h3 class="text-[13px] font-semibold">{t("settings.langTitle")}</h3>
          </div>
          <p class="mb-3 text-[11.5px] text-muted-foreground">{t("settings.langHint")}</p>
          <div class="flex flex-col gap-1 rounded-xl border border-border bg-background p-1">
            {#each LANG_OPTIONS as o (o.value)}
              <button
                onclick={() => pickLang(o.value)}
                class="flex items-center justify-between rounded-lg px-3 py-2 text-left text-[13px] transition-colors
                  {i18n.pref === o.value ? 'bg-accent text-foreground' : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground'}"
              >
                <span>{o.native ?? t("settings.langSystem")}</span>
                {#if i18n.pref === o.value}<Check class="size-3.5 text-primary" />{/if}
              </button>
            {/each}
          </div>
        </section>
      {:else if active === "proxy"}
        <ProxySettings />
      {:else if active === "credentials"}
        <ApiCredentialsSettings />
      {:else if active === "about"}
        <section>
          <div class="mb-3 flex items-center gap-2">
            <Info class="size-4 text-muted-foreground" />
            <h3 class="text-[13px] font-semibold">{t("settings.about")}</h3>
          </div>
          <div class="flex flex-col gap-4">
            <div class="flex items-center gap-3">
              <div class="grid size-11 place-items-center rounded-xl bg-gradient-to-br from-primary to-violet-400 text-lg shadow-lg shadow-primary/20">✦</div>
              <div>
                <div class="text-[15px] font-semibold tracking-tight">TG Checkin</div>
                <div class="font-mono text-[11.5px] text-muted-foreground">v0.1</div>
              </div>
            </div>
            <p class="text-[12.5px] leading-relaxed text-muted-foreground">
              {t("settings.aboutDesc")}
            </p>
          </div>
        </section>
      {/if}
    </div>
  </div>
</div>
