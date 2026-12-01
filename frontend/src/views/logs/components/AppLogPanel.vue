<template>
  <t-space direction="vertical" size="large" style="width: 100%">
    <t-space align="center" wrap>
      <t-select
        v-model="filters.level"
        placeholder="级别"
        clearable
        style="width: 120px"
        :options="levelOptions"
        @change="search"
      />
      <t-select
        v-model="filters.module"
        placeholder="模块"
        clearable
        filterable
        style="width: 160px"
        :options="moduleOptions"
        @change="search"
      />
      <t-input
        v-model="filters.keyword"
        placeholder="关键字（消息/路径/错误）"
        clearable
        style="width: 240px"
        @enter="search"
        @clear="search"
      />
      <t-input
        v-model="filters.request_id"
        placeholder="request_id"
        clearable
        style="width: 260px"
        @enter="search"
        @clear="search"
      />
      <t-date-range-picker
        v-model="range"
        enable-time-picker
        clearable
        style="width: 360px"
        @change="onRangeChange"
      />
      <t-button theme="primary" :loading="loading" @click="search">查询</t-button>
      <t-button @click="reset">重置</t-button>
    </t-space>

    <t-table
      :columns="columns"
      :data="list"
      row-key="id"
      :loading="loading"
      :pagination="pagination"
      size="small"
      :max-height="560"
      @page-change="onPageChange"
      @row-click="onRowClick"
    />

    <t-dialog v-model:visible="detailVisible" header="日志详情" :footer="false" width="760px">
      <t-descriptions v-if="detail" :column="1" bordered size="small">
        <t-descriptions-item label="时间">{{ formatTime(detail.created_at) }}</t-descriptions-item>
        <t-descriptions-item label="级别">{{ detail.level }}</t-descriptions-item>
        <t-descriptions-item label="模块">{{ detail.module || '-' }}</t-descriptions-item>
        <t-descriptions-item label="消息">{{ detail.message }}</t-descriptions-item>
        <t-descriptions-item label="请求">{{ detail.method }} {{ detail.path }}</t-descriptions-item>
        <t-descriptions-item label="request_id">{{ detail.request_id || '-' }}</t-descriptions-item>
        <t-descriptions-item label="客户端">{{ detail.client_ip || '-' }}</t-descriptions-item>
        <t-descriptions-item label="状态码">{{ detail.status || '-' }}</t-descriptions-item>
        <t-descriptions-item label="错误">{{ detail.error || '-' }}</t-descriptions-item>
        <t-descriptions-item label="明细">
          <pre class="detail-pre">{{ detail.detail || '-' }}</pre>
        </t-descriptions-item>
      </t-descriptions>
    </t-dialog>
  </t-space>
</template>

<script setup lang="ts">
/**
 * 应用日志（platform_system_log）。
 *
 * 只收 WARN/ERROR：INFO 级别的访问日志在文件里，不落库，
 * 否则一天就能把 SQLite 写满。
 */
import { computed, h, onMounted, reactive, ref } from 'vue';
import { MessagePlugin, Tag } from 'tdesign-vue-next';
import type { PageInfo, PrimaryTableCol } from 'tdesign-vue-next';

import { systemLogApi } from '@/api/system-log';
import type { SystemLog } from '@/types';

const LEVEL_THEME: Record<string, 'default' | 'warning' | 'danger'> = {
  info: 'default',
  warn: 'warning',
  error: 'danger',
};

const list = ref<SystemLog[]>([]);
const loading = ref(false);
const page = ref(1);
const pageSize = ref(20);
const total = ref(0);
const range = ref<Array<number | string> | null>(null);

const filters = reactive({
  level: '',
  module: '',
  keyword: '',
  request_id: '',
  start_time: '',
  end_time: '',
});

const moduleOptions = ref<{ label: string; value: string }[]>([]);
const levelOptions = [
  { label: '警告', value: 'warn' },
  { label: '错误', value: 'error' },
];

const detailVisible = ref(false);
const detail = ref<SystemLog | null>(null);

const pagination = computed(() => ({
  current: page.value,
  pageSize: pageSize.value,
  total: total.value,
  showJumper: true,
}));

function formatTime(v?: string): string {
  if (!v) return '-';
  const d = new Date(v);
  return Number.isNaN(d.getTime()) ? v : d.toLocaleString();
}

const columns: PrimaryTableCol<SystemLog>[] = [
  { colKey: 'created_at', title: '时间', width: 170, cell: (_h, { row }) => formatTime(row.created_at) },
  {
    colKey: 'level',
    title: '级别',
    width: 80,
    cell: (_h, { row }) =>
      h(Tag, { theme: LEVEL_THEME[row.level] ?? 'default', variant: 'light', size: 'small' }, () => row.level),
  },
  { colKey: 'module', title: '模块', width: 130 },
  { colKey: 'message', title: '消息', ellipsis: true },
  { colKey: 'path', title: '路径', width: 220, ellipsis: true },
  { colKey: 'request_id', title: 'request_id', width: 260, ellipsis: true },
  { colKey: 'client_ip', title: '客户端', width: 130 },
];

async function load() {
  loading.value = true;
  try {
    const res = await systemLogApi.list({
      page: page.value,
      page_size: pageSize.value,
      level: filters.level || undefined,
      module: filters.module || undefined,
      keyword: filters.keyword || undefined,
      request_id: filters.request_id || undefined,
      start_time: filters.start_time || undefined,
      end_time: filters.end_time || undefined,
    });
    list.value = res.data?.items ?? [];
    total.value = res.data?.total ?? 0;
  } catch (err: any) {
    MessagePlugin.error(err?.message || '加载应用日志失败');
    list.value = [];
  } finally {
    loading.value = false;
  }
}

async function loadModules() {
  try {
    const res = await systemLogApi.modules();
    moduleOptions.value = (res.data ?? []).map((m) => ({ label: m, value: m }));
  } catch {
    moduleOptions.value = [];
  }
}

function search() {
  page.value = 1;
  void load();
}

function reset() {
  filters.level = '';
  filters.module = '';
  filters.keyword = '';
  filters.request_id = '';
  filters.start_time = '';
  filters.end_time = '';
  range.value = null;
  search();
}

function onRangeChange(v: Array<number | string> | null) {
  if (!v || v.length !== 2) {
    filters.start_time = '';
    filters.end_time = '';
  } else {
    filters.start_time = new Date(v[0]).toISOString();
    filters.end_time = new Date(v[1]).toISOString();
  }
  search();
}

function onPageChange(info: PageInfo) {
  page.value = info.current;
  pageSize.value = info.pageSize;
  void load();
}

// 表格行点击看详情：日志里的 detail 往往很长，列表里放不下。
function onRowClick({ row }: { row: SystemLog }) {
  detail.value = row;
  detailVisible.value = true;
}

onMounted(() => {
  void load();
  void loadModules();
});
</script>

<style scoped>
.detail-pre {
  margin: 0;
  white-space: pre-wrap;
  word-break: break-all;
  font-size: 12px;
}
</style>
