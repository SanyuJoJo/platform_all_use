<template>
  <t-card title="TCPS 代理日志" :bordered="false">
    <ProxyLogTab module="tcps" />
  </t-card>
</template>

<script setup lang="ts">
import ProxyLogTab from '../components/ProxyLogTab.vue';
</script>
