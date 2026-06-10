<script lang="ts">
  import { confirmDialog } from "$lib/confirm.svelte";
  import { t } from "$lib/i18n.svelte";
  import { Button } from "$lib/components/ui/button";
  import { AlertTriangle } from "@lucide/svelte";
  import { fade, scale } from "svelte/transition";

  const c = $derived(confirmDialog.current);
</script>

{#if c}
  <div
    class="fixed inset-0 z-[90] grid place-items-center bg-black/60 p-6 backdrop-blur-sm"
    transition:fade={{ duration: 140 }}
    onclick={(e) => e.target === e.currentTarget && confirmDialog.cancel()}
    onkeydown={(e) => e.key === "Escape" && confirmDialog.cancel()}
    role="presentation"
  >
    <div
      class="w-[360px] overflow-hidden rounded-2xl border border-border bg-card shadow-2xl"
      transition:scale={{ duration: 160, start: 0.96 }}
    >
      <div class="flex gap-3.5 px-5 pb-4 pt-5">
        {#if c.danger}
          <div class="grid size-9 shrink-0 place-items-center rounded-full bg-destructive/15 text-destructive">
            <AlertTriangle class="size-4.5" />
          </div>
        {/if}
        <div class="min-w-0 flex-1">
          <h2 class="text-[14px] font-semibold leading-snug">{c.title}</h2>
          {#if c.description}
            <p class="mt-1.5 text-[12.5px] leading-relaxed text-muted-foreground">{c.description}</p>
          {/if}
        </div>
      </div>
      <div class="flex justify-end gap-2.5 border-t border-border bg-secondary/30 px-5 py-3.5">
        <Button variant="ghost" size="sm" onclick={() => confirmDialog.cancel()}>
          {c.cancelText ?? t("common.cancel")}
        </Button>
        <Button
          size="sm"
          variant={c.danger ? "destructive" : "default"}
          onclick={() => confirmDialog.confirm()}
        >
          {c.confirmText ?? t("common.confirm")}
        </Button>
      </div>
    </div>
  </div>
{/if}
