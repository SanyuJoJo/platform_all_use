<template>
  <t-space direction="vertical" size="large" style="width: 100%">
    <t-space align="center" wrap>
      <t-select
        v-model="serviceId"
        :options="options"
        placeholder="选择代理实例"
        filterable
        clearable
        style="width: 320px"
      />
      <t-button :loading="loading" @click="loadServices">刷新实例</t-button>
      <t-tag v-if="serviceId" variant="light" size="small">
        {{ currentName || serviceId }}
      </t-tag>
    </t-space>

    <ProxyLogPanel v-if="serviceId" :module="module" :service-id="serviceId" />
    <t-empty v-else description="请选择一个代理实例查看日志" />
  </t-space>
</template>

<script setup lang="ts">
/**
 * 代理日志页签：先选实例，再复用 ProxyLogPanel。
 *
 * 为什么不直接在主页面列出所有日志文件：
 * 文件是按 service_id 命名的 UUID，运维根本认不出是哪个业务；
 * 这里用管理接口拿到"名称 → UUID"的映射，选名字即可。
 */
import { computed, onMounted, ref } from 'vue';
import { MessagePlugin } from 'tdesign-vue-next';

import { proxyApi } from '@/api/proxy';
import { tcpsApi } from '@/api/tcps';
import ProxyLogPanel from './ProxyLogPanel.vue';

const props = defineProps<{ module: 'ssl' | 'tcps' }>();

interface Option {
  label: string;
  value: string;
}

const loading = ref(false);
const serviceId = ref<string>('');
const services = ref<Option[]>([]);

const options = computed(() => services.value);
const currentName = computed(
  () => services.value.find((s) => s.value === serviceId.value)?.label ?? '',
);

async function loadServices() {
  loading.value = true;
  try {
    const res =
      props.module === 'ssl'
        ? await proxyApi.list({ page: 1, size: 200 } as any)
        : await tcpsApi.list({ page: 1, size: 200 });
    const items = (res.data?.items ?? []) as Array<any>;
    services.value = items.map((it: any) => ({
      label: `${it.service_name || it.service_id}`,
      value: it.service_id,
    }));
    // 只有一个实例时直接选中，少一次点击。
    if (!serviceId.value && services.value.length === 1) {
      serviceId.value = services.value[0].value;
    }
  } catch (err: any) {
    MessagePlugin.error(err?.message || '加载代理实例失败');
    services.value = [];
  } finally {
    loading.value = false;
  }
}

onMounted(loadServices);
</script>
