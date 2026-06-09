<script lang="ts">
  import ProxySettings from "$lib/components/ProxySettings.svelte";
  import ApiCredentialsSettings from "$lib/components/ApiCredentialsSettings.svelte";
  import { Network, KeyRound, Info } from "@lucide/svelte";

  type Cat = "proxy" | "credentials" | "about";
  let active = $state<Cat>("proxy");

  const cats: { key: Cat; label: string; icon: typeof Network }[] = [
    { key: "proxy", label: "代理", icon: Network },
    { key: "credentials", label: "API 凭据", icon: KeyRound },
    { key: "about", label: "关于", icon: Info },
  ];
</script>

<div class="flex h-full">
  <!-- 左侧分类导航 -->
  <nav class="flex w-52 shrink-0 flex-col gap-0.5 border-r border-border px-3 py-5">
    <div class="px-2 pb-2 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">设置</div>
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
      {#if active === "proxy"}
        <ProxySettings />
      {:else if active === "credentials"}
        <ApiCredentialsSettings />
      {:else if active === "about"}
        <section>
          <div class="mb-3 flex items-center gap-2">
            <Info class="size-4 text-muted-foreground" />
            <h3 class="text-[13px] font-semibold">关于</h3>
          </div>
          <div class="flex flex-col gap-4">
            <div class="flex items-center gap-3">
              <div class="grid size-11 place-items-center rounded-xl bg-gradient-to-br from-primary to-violet-400 text-lg shadow-lg shadow-primary/20">✦</div>
              <div>
                <div class="text-[15px] font-semibold tracking-tight">CheckMate</div>
                <div class="font-mono text-[11.5px] text-muted-foreground">v0.1</div>
              </div>
            </div>
            <p class="text-[12.5px] leading-relaxed text-muted-foreground">
              Telegram 群组 / 机器人定时自动签到。本地运行, 会话与配置仅存于本机。
            </p>
          </div>
        </section>
      {/if}
    </div>
  </div>
</div>
