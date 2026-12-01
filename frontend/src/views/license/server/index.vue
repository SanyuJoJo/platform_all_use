<template>
  <t-card title="License 服务端" :bordered="false">
    <template #subtitle>
      签发/续期/吊销授权。客户机器下载的申请文件可直接导入，机器码会自动绑定；
      签发完成后下载 .lic 交回客户端导入即可激活。
    </template>
    <LicenseCenter />
  </t-card>
</template>

<script setup lang="ts">
import LicenseCenter from '../components/LicenseCenter.vue';
</script>
