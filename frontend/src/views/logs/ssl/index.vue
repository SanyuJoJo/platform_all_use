<template>
  <t-card title="SSL 代理日志" :bordered="false">
    <ProxyLogTab module="ssl" />
  </t-card>
</template>

<script setup lang="ts">
import ProxyLogTab from '../components/ProxyLogTab.vue';
</script>
