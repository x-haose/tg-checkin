<script lang="ts">
  // 登录页用: 把代理与 API 凭据两节叠在一起 (登录前可能两者都要配)。
  // 设置页则把它们拆成两个独立分类, 各自直接用 ProxySettings / ApiCredentialsSettings。
  import ProxySettings from "$lib/components/ProxySettings.svelte";
  import ApiCredentialsSettings from "$lib/components/ApiCredentialsSettings.svelte";
</script>

<div class="flex flex-col gap-6">
  <ProxySettings />
  <div class="h-px bg-border"></div>
  <ApiCredentialsSettings />
</div>
