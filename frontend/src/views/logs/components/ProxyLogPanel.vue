<template>
  <div class="proxy-log-panel">
    <t-space wrap align="center" class="proxy-log-panel__toolbar">
      <t-radio-group v-model="kind" variant="default-filled" @change="handleReset">
        <t-radio-button value="access">访问日志</t-radio-button>
        <t-radio-button value="error">错误日志</t-radio-button>
      </t-radio-group>

      <t-select
        v-model="level"
        :options="levelOptions"
        style="width: 110px"
        @change="handleReset"
      />
      <t-input
        v-model="keyword"
        placeholder="关键字（包含即匹配）"
        clearable
        style="width: 210px"
        @enter="handleReset"
        @clear="handleReset"
      />
      <t-select
        v-model="tail"
        :options="tailOptions"
        style="width: 120px"
        @change="handleReset"
      />

      <t-button theme="default" :loading="loading" @click="reload">刷新</t-button>
      <t-button theme="default" :loading="downloading" @click="handleDownload">下载</t-button>

      <t-space align="center" size="small" class="proxy-log-panel__stream">
        <t-switch v-model="streaming" :loading="connecting" @change="handleStreamToggle" />
        <span class="proxy-log-panel__stream-label">实时</span>
      </t-space>
    </t-space>

    <t-alert
      v-if="meta"
      theme="info"
      class="proxy-log-panel__meta"
      :message="metaText"
    />
    <t-alert
      v-if="errorMessage"
      theme="error"
      class="proxy-log-panel__meta"
      :message="errorMessage"
    />

    <t-table
      :columns="columns"
      :data="entries"
      row-key="uid"
      size="small"
      :max-height="420"
      :loading="loading"
      :bordered="false"
      hover
    />

    <t-empty
      v-if="!loading && entries.length === 0"
      class="proxy-log-panel__empty"
      :description="emptyText"
    />
  </div>
</template>

<script setup lang="ts">
/**
 * 代理日志面板（SSL / TCPS 共用）。
 *
 * 设计取舍：
 *   - 过滤在后端做：日志动辄几十万行，前端全量拉取再筛会卡死；
 *   - "实时"用 fetch + ReadableStream 而不是 EventSource：
 *     EventSource 不能带 Authorization 头，只能把 token 拼进 URL（会进访问日志）；
 *   - 下载走 fetch + blob：直接用 <a href> 同样带不上 token。
 */
import { computed, h, onBeforeUnmount, ref, watch } from 'vue';
import { MessagePlugin, Tag } from 'tdesign-vue-next';
import type { PrimaryTableCol } from 'tdesign-vue-next';

import { proxyApi } from '@/api/proxy';
import { tcpsApi } from '@/api/tcps';
import type {
  ProxyLogEntry,
  ProxyLogKind,
  ProxyLogLevel,
  ProxyLogQuery,
  ProxyLogResult,
} from '@/types';

const props = defineProps<{
  module: 'ssl' | 'tcps';
  serviceId: string;
}>();

/** 表格行：在原始 Entry 上加一个稳定 key（原始行可能重复）。 */
interface LogRow extends ProxyLogEntry {
  uid: string;
}

const LEVEL_TAG_THEME: Record<ProxyLogLevel, 'default' | 'warning' | 'danger'> = {
  info: 'default',
  warn: 'warning',
  error: 'danger',
};

const levelOptions = [
  { label: '全部级别', value: '' },
  { label: '仅错误', value: 'error' },
  { label: '警告及以上', value: 'warn' },
  { label: '信息', value: 'info' },
];

const tailOptions = [
  { label: '最近 100 条', value: 100 },
  { label: '最近 200 条', value: 200 },
  { label: '最近 500 条', value: 500 },
  { label: '最近 2000 条', value: 2000 },
];

const kind = ref<ProxyLogKind>('error');
const level = ref<ProxyLogLevel | ''>('');
const keyword = ref('');
const tail = ref(200);

const entries = ref<LogRow[]>([]);
const meta = ref<ProxyLogResult | null>(null);
const loading = ref(false);
const downloading = ref(false);
const errorMessage = ref('');

const streaming = ref(false);
const connecting = ref(false);
/** 日志文件是否存在；null = 还没确认。 */
const fileExists = ref<boolean | null>(null);

let uidSeed = 0;
let abortController: AbortController | null = null;

function toRow(e: ProxyLogEntry): LogRow {
  uidSeed += 1;
  return { ...e, uid: `${uidSeed}` };
}

function apiGetLogs(serviceId: string, params: ProxyLogQuery) {
  return props.module === 'ssl'
    ? proxyApi.getLogs(serviceId, params)
    : tcpsApi.getLogs(serviceId, params);
}

function apiLogUrl(
  serviceId: string,
  k: ProxyLogKind,
  action: 'download' | 'stream',
) {
  return props.module === 'ssl'
    ? proxyApi.getLogUrl(serviceId, k, action)
    : tcpsApi.getLogUrl(serviceId, k, action);
}

// 空列表有两种原因，提示必须能区分：
//   - 文件根本不存在 → 服务没启动过，去看"启动"这一步；
//   - 文件有内容但被过滤掉了 → 提示放宽条件，不要让人以为日志丢了。
const emptyText = computed(() => {
  if (fileExists.value === false) {
    return '该服务还没有生成日志文件（实例可能未启动过）';
  }
  if (keyword.value || level.value) {
    return '没有匹配的日志，可尝试放宽关键字或级别';
  }
  return '暂无日志';
});

const metaText = computed(() => {
  const m = meta.value;
  if (!m) return '';
  const parts = [
    `文件：${m.path}`,
    `大小：${formatBytes(m.size)}`,
    `命中：${m.matched} 条`,
    `已解析：${m.scanned} 行`,
  ];
  if (m.truncated) {
    parts.push('文件较大，仅读取尾部 4MB');
  }
  if (streaming.value) {
    parts.push('实时跟随中（只显示新增日志）');
  }
  return parts.join('　|　');
});

function formatBytes(n: number): string {
  if (!n) return '0 B';
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  if (n < 1024 * 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`;
  return `${(n / 1024 / 1024 / 1024).toFixed(2)} GB`;
}

function formatTime(t?: string): string {
  if (!t) return '-';
  const d = new Date(t);
  if (Number.isNaN(d.getTime())) return t;
  const p = (v: number) => String(v).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
}

const columns = computed<PrimaryTableCol<LogRow>[]>(() => {
  const base: PrimaryTableCol<LogRow>[] = [
    {
      colKey: 'time',
      title: '时间',
      width: 170,
      cell: (_h, { row }) => formatTime(row.time),
    },
    {
      colKey: 'level',
      title: '级别',
      width: 80,
      cell: (_h, { row }) =>
        h(
          Tag,
          { theme: LEVEL_TAG_THEME[row.level] ?? 'default', variant: 'light', size: 'small' },
          () => row.level,
        ),
    },
    {
      colKey: 'message',
      title: kind.value === 'access' ? '请求' : '内容',
      ellipsis: true,
      cell: (_h, { row }) => h('span', { title: row.raw }, row.message),
    },
  ];

  if (kind.value === 'access') {
    base.push(
      {
        colKey: 'status',
        title: '状态',
        width: 80,
        cell: (_h, { row }) => {
          if (!row.status) return '-';
          const theme = row.status >= 500 ? 'danger' : row.status >= 400 ? 'warning' : 'success';
          return h(Tag, { theme, variant: 'light', size: 'small' }, () => String(row.status));
        },
      },
      {
        colKey: 'requestId',
        title: '请求 ID',
        width: 260,
        ellipsis: true,
        cell: (_h, { row }) => row.requestId || '-',
      },
    );
  }
  return base;
});

async function load() {
  loading.value = true;
  errorMessage.value = '';
  try {
    const res = await apiGetLogs(props.serviceId, {
      kind: kind.value,
      tail: tail.value,
      keyword: keyword.value.trim() || undefined,
      level: level.value || undefined,
    });
    meta.value = res.data;
    entries.value = (res.data?.entries ?? []).map(toRow);

    if (entries.value.length === 0) {
      fileExists.value = await detectFileExists();
    } else {
      fileExists.value = true;
    }
  } catch (err: any) {
    errorMessage.value = err?.message || '读取日志失败';
    entries.value = [];
    meta.value = null;
  } finally {
    loading.value = false;
  }
}

function stopStream() {
  if (abortController) {
    abortController.abort();
    abortController = null;
  }
  streaming.value = false;
  connecting.value = false;
}

async function reload() {
  stopStream();
  await load();
}

function handleReset() {
  fileExists.value = null;
  void reload();
}

async function handleStreamToggle(on: boolean | string | number) {
  if (!on) {
    stopStream();
    return;
  }
  await startStream();
}

/**
 * 启动 SSE 跟随。
 *
 * 后端先推最近 N 条（ready 事件），之后每秒推增量。
 * 这里的解析只认 `event:` / `data:` 两种行，够用且不依赖 polyfill。
 */
async function startStream() {
  stopStream();
  streaming.value = true;
  connecting.value = true;
  errorMessage.value = '';

  abortController = new AbortController();
  const params = new URLSearchParams({
    kind: kind.value,
    tail: String(tail.value),
  });
  if (level.value) params.set('level', level.value);
  if (keyword.value.trim()) params.set('keyword', keyword.value.trim());

  const url = `${apiLogUrl(props.serviceId, kind.value, 'stream')}&${params.toString()}`;
  const token = localStorage.getItem('token') || '';

  try {
    const resp = await fetch(url, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
      signal: abortController.signal,
    });
    if (!resp.ok || !resp.body) {
      throw new Error(`实时连接失败（HTTP ${resp.status}）`);
    }

    const reader = resp.body.getReader();
    const decoder = new TextDecoder();
    let buffer = '';

    // 首屏由后端重新推送，先清空当前列表，避免重复。
    entries.value = [];

    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });

      let idx = buffer.indexOf('\n\n');
      while (idx >= 0) {
        const chunk = buffer.slice(0, idx);
        buffer = buffer.slice(idx + 2);
        handleEventChunk(chunk);
        idx = buffer.indexOf('\n\n');
      }
    }
    stopStream();
  } catch (err: any) {
    if (err?.name !== 'AbortError') {
      errorMessage.value = err?.message || '实时连接中断';
      MessagePlugin.error(errorMessage.value);
    }
    stopStream();
  } finally {
    connecting.value = false;
  }
}

function handleEventChunk(chunk: string) {
  let event = 'message';
  const dataLines: string[] = [];
  for (const line of chunk.split('\n')) {
    if (line.startsWith('event:')) event = line.slice(6).trim();
    else if (line.startsWith('data:')) dataLines.push(line.slice(5).trim());
  }
  if (dataLines.length === 0) return;

  if (event === 'error') {
    try {
      errorMessage.value = JSON.parse(dataLines.join('\n')).message || '日志流错误';
    } catch {
      errorMessage.value = '日志流错误';
    }
    return;
  }
  if (event === 'rotate') {
    entries.value = [];
    MessagePlugin.info('日志已轮转，列表已重置');
    return;
  }
  if (event !== 'log') return;

  try {
    const entry = JSON.parse(dataLines.join('\n')) as ProxyLogEntry;
    entries.value.push(toRow(entry));
    // 实时模式不设上限会把页面拖垮，保留最近 500 条。
    if (entries.value.length > 500) {
      entries.value.splice(0, entries.value.length - 500);
    }
  } catch {
    // 单条解析失败不影响整个流
  }
}

/**
 * 判断当前服务的日志文件是否已经生成。
 *
 * 只看"文件在不在"，所以复用 sources 接口；
 * 失败时返回 null（不误判为"不存在"，避免给出错误引导）。
 */
async function detectFileExists(): Promise<boolean | null> {
  try {
    const res =
      props.module === 'ssl'
        ? await proxyApi.getLogSources()
        : await tcpsApi.getLogSources();
    const files = res.data?.files ?? [];
    return files.some(
      (f) => f.serviceId === props.serviceId && f.kind === kind.value,
    );
  } catch {
    return null;
  }
}

async function handleDownload() {
  downloading.value = true;
  try {
    const url = apiLogUrl(props.serviceId, kind.value, 'download');
    const token = localStorage.getItem('token') || '';
    const resp = await fetch(url, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    if (!resp.ok) {
      throw new Error(`下载失败（HTTP ${resp.status}）`);
    }
    const blob = await resp.blob();
    const objectUrl = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = objectUrl;
    a.download = `${props.module}-${props.serviceId}-${kind.value}.log`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(objectUrl);
    MessagePlugin.success('日志已开始下载（下载行为会写入审计日志）');
  } catch (err: any) {
    MessagePlugin.error(err?.message || '下载日志失败');
  } finally {
    downloading.value = false;
  }
}

watch(
  () => [props.serviceId, props.module],
  () => {
    stopStream();
    meta.value = null;
    entries.value = [];
    fileExists.value = null;
    void load();
  },
  { immediate: true },
);

onBeforeUnmount(() => stopStream());
</script>

<style scoped>
.proxy-log-panel__toolbar {
  margin-bottom: 12px;
}

.proxy-log-panel__meta {
  margin-bottom: 8px;
}

.proxy-log-panel__stream {
  padding-left: 4px;
}

.proxy-log-panel__stream-label {
  font-size: 13px;
  color: var(--td-text-color-secondary);
}

.proxy-log-panel__empty {
  padding: 24px 0;
}
</style>
