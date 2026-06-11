<script lang="ts">
  // 会话头像: emoji 渐变占位即时显示; 真实头像经 /avatars/{peerId} 端点按需加载,
  // 加载成功后淡入覆盖占位。端点 404 (无头像) 则保持占位。浏览器原生缓存, 重复挂载秒显。
  // 先显示缩略图(随会话列表落盘, 秒得); 后台下完清晰版时收 avatar:ready 事件原地重取替换。
  import { Events } from "@wailsio/runtime";
  import { emojiOf, tintOf } from "$lib/view";
  import { app } from "$lib/store.svelte";

  let {
    peerId,
    accountId,
    emoji,
    tint,
    class: cls = "size-7 rounded-lg",
    text = "text-sm",
  }: {
    peerId: number;
    accountId?: string; // 所属账号; 缺省用当前账号 (头像数据按账号目录隔离)
    emoji?: string;
    tint?: string;
    class?: string;
    text?: string;
  } = $props();

  const ph = $derived(emoji ?? emojiOf(String(peerId)));
  const phTint = $derived(tint ?? tintOf(String(peerId)));

  let loaded = $state(false);
  let attempt = $state(0);
  let dead = $state(false);
  // ?a= 用于冷启动重试时强制重新请求 (端点 404 不被浏览器缓存, 改变 URL 确保重发)。
  // 账号段缺省取当前账号; 启动早期 currentAccountId 未就绪时退回旧 URL (服务端按当前账号路由)。
  const acct = $derived(accountId || app.currentAccountId);
  const src = $derived(
    peerId ? (acct ? `/avatars/${acct}/${peerId}?a=${attempt}` : `/avatars/${peerId}?a=${attempt}`) : "",
  );

  function onError() {
    // 冷启动时端点可能短暂 404 (尚未连上 / 未拉会话): 退避重试几次再放弃。
    if (attempt < 3) {
      const delay = 2000 * (attempt + 1);
      setTimeout(() => (attempt += 1), delay);
    } else {
      dead = true;
    }
  }

  // 后台清晰版下完时, 后端按 peerID 发 avatar:ready → 改 ?a= 触发重取, 原地换清晰版。
  $effect(() => {
    if (!peerId) return;
    try {
      const off = Events.On("avatar:ready", (e: { data?: number }) => {
        if (e?.data === peerId) {
          dead = false;
          attempt += 1; // 变更 src 绕过缩略图缓存, 端点这次返回清晰版
        }
      });
      return () => off();
    } catch {
      // 非 Wails 环境 (浏览器预览) 没有 runtime, 忽略。
    }
  });

  // 升级保险: 挂载后稍候一次性重取。覆盖"清晰版早已在盘、本会话不再下载 (故 avatar:ready
  // 不触发), 而首屏 ?a=0 可能命中 webview 残留的旧缩略图"的情况 —— 换 ?a= 强制重取拿清晰版。
  $effect(() => {
    if (!peerId) return;
    const t = setTimeout(() => (attempt += 1), 1500);
    return () => clearTimeout(t);
  });
</script>

<div class="relative {cls} shrink-0 overflow-hidden">
  <div class="grid size-full place-items-center bg-gradient-to-br {phTint} {text}">{ph}</div>
  {#if src && !dead}
    <img
      {src}
      alt=""
      loading="lazy"
      class="absolute inset-0 size-full object-cover transition-opacity duration-200 {loaded ? 'opacity-100' : 'opacity-0'}"
      onload={() => (loaded = true)}
      onerror={onError}
    />
  {/if}
</div>
