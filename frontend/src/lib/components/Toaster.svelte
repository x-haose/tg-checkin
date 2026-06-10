<script lang="ts">
  import { toast } from "$lib/toast.svelte";
  import { t } from "$lib/i18n.svelte";
  import { CheckCircle2, XCircle, Info, X } from "@lucide/svelte";
  import { fly, fade } from "svelte/transition";

  const ICON = { success: CheckCircle2, error: XCircle, info: Info } as const;
  const ACCENT = {
    success: "text-[var(--success)]",
    error: "text-destructive",
    info: "text-primary",
  } as const;
</script>

<div class="pointer-events-none fixed bottom-5 right-5 z-[100] flex w-80 flex-col gap-2">
  {#each toast.items as item (item.id)}
    {@const Icon = ICON[item.kind]}
    <div
      in:fly={{ y: 12, duration: 180 }}
      out:fade={{ duration: 140 }}
      class="pointer-events-auto flex items-start gap-2.5 rounded-xl border border-border bg-card/95 px-3.5 py-3 shadow-2xl backdrop-blur-sm"
    >
      <Icon class="mt-0.5 size-4 shrink-0 {ACCENT[item.kind]}" />
      <span class="flex-1 text-[12.5px] leading-snug text-foreground">{item.text}</span>
      <button
        class="shrink-0 text-muted-foreground transition-colors hover:text-foreground"
        onclick={() => toast.dismiss(item.id)}
        aria-label={t("common.close")}
      >
        <X class="size-3.5" />
      </button>
    </div>
  {/each}
</div>
