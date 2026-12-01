<template>
  <t-card title="权限管理" :bordered="false">
    <template #subtitle>
      权限码来自后端 <code>RequirePermission</code>（接口校验）与 <code>platform_menu.perms</code>（角色勾选）。
      本页用于核对两者是否对齐——**只有出现在菜单里的权限码，管理员才可能授予给普通角色**。
    </template>

    <t-space direction="vertical" size="large" style="width: 100%">
      <!-- 体检条 -->
      <t-alert
        v-if="report"
        :theme="report.healthy ? 'success' : 'error'"
        :message="report.healthy ? '权限码三方一致，无异常' : '发现权限码不一致，可能导致部分接口无法授权'"
      >
        <template #description>
          <div class="report-desc">
            字典 {{ report.dictionary_count }} 条 · 菜单 {{ report.menu_count }} 条 · 路由清单 {{ report.route_count }} 条
            <t-button size="small" variant="text" theme="primary" @click="fetchAll">重新检查</t-button>
          </div>
          <div v-if="!report.healthy" class="report-items">
            <div v-for="item in issues" :key="`${item.level}-${item.code}`" class="report-item">
              <t-tag size="small" :theme="item.theme" variant="light">{{ item.level }}</t-tag>
              <code>{{ item.code }}</code>
              <span class="report-hint">{{ item.hint }}</span>
            </div>
          </div>
        </template>
      </t-alert>
      <t-alert v-else-if="reportError" theme="error" :message="`一致性检查失败：${reportError}`" />

      <!-- 筛选 -->
      <t-space>
        <t-select
          v-model="filterModule"
          placeholder="按模块筛选"
          clearable
          style="width: 200px"
          :options="moduleOptions"
          @change="fetchPermissions"
        />
        <t-select
          v-model="filterResource"
          placeholder="按资源筛选"
          clearable
          style="width: 200px"
          :options="resourceOptions"
          @change="fetchPermissions"
        />
        <t-input v-model="keyword" placeholder="搜索权限码/名称" clearable style="width: 240px" />
        <t-button @click="resetFilter">重置</t-button>
      </t-space>

      <t-table
        row-key="id"
        :columns="columns"
        :data="visibleList"
        :loading="loading"
        :pagination="false"
        size="small"
        :max-height="600"
      />
    </t-space>
  </t-card>
</template>

<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue';
import { Tag } from 'tdesign-vue-next';
import type { PrimaryTableCol } from 'tdesign-vue-next';
import {
  permissionApi,
  type PermissionConsistencyReport,
  type PermissionRef,
} from '@/api/permission';


const permissionList = ref<PermissionRef[]>([]);
const loading = ref(false);
const loadError = ref('');
const report = ref<PermissionConsistencyReport | null>(null);
const reportError = ref('');

const filterModule = ref<string | null>(null);
const filterResource = ref<string | null>(null);
const keyword = ref('');

const columns: PrimaryTableCol<PermissionRef>[] = [
  { colKey: 'code', title: '权限码' },
  { colKey: 'name', title: '名称' },
  { colKey: 'module_id', title: '模块', width: 140 },
  { colKey: 'resource', title: '资源', width: 120 },
  { colKey: 'action', title: '操作', width: 110 },
  {
    colKey: 'coverage',
    title: '引用（菜单/角色/路由）',
    width: 260,
    // 引用数量用渲染函数而不是 slot：menu_names 为空时不会触发 .length 异常。
    cell: (_h, { row }) =>
      h('div', { style: 'display:flex;gap:6px;flex-wrap:wrap' }, [
        h(Tag, {
          size: 'small',
          theme: (row.menu_count ?? 0) > 0 ? 'success' : 'danger',
          variant: 'light-outline',
        }, () => `菜单 ${row.menu_count ?? 0}`),
        h(Tag, { size: 'small', theme: 'default', variant: 'light-outline' },
          () => `角色 ${row.role_count ?? 0}`),
        h(Tag, { size: 'small', theme: 'primary', variant: 'light-outline' },
          () => `路由 ${row.route_count ?? 0}`),
      ]),
  },
  {
    colKey: 'menu_names',
    title: '菜单引用',
    cell: (_h, { row }) => {
      const names = row.menu_names ?? [];
      if (!names.length) return h('span', { class: 'muted' }, '无菜单可勾选');
      return h('div', { style: 'display:flex;gap:6px;flex-wrap:wrap' },
        names.map((n) => h(Tag, { key: n, size: 'small', variant: 'light' }, () => n)));
    },
  },
];

const moduleOptions = computed(() => {
  const set = new Set(permissionList.value.map((p) => p.module_id).filter(Boolean));
  return Array.from(set).sort().map((m) => ({ label: m, value: m }));
});
const resourceOptions = computed(() => {
  const set = new Set(
    permissionList.value
      .filter((p) => !filterModule.value || p.module_id === filterModule.value)
      .map((p) => p.resource)
      .filter(Boolean),
  );
  return Array.from(set).sort().map((r) => ({ label: r, value: r }));
});

/** 每个问题类别对应一个严重度标签。 */
const ISSUE_LEVELS: { key: keyof PermissionConsistencyReport; level: string; theme: 'danger' | 'warning' | 'default' }[] = [
  { key: 'orphan_in_route', level: '严重', theme: 'danger' },
  { key: 'route_without_permission', level: '严重', theme: 'danger' },
  { key: 'orphan_in_menu', level: '警告', theme: 'warning' },
  { key: 'orphan_in_dictionary', level: '提示', theme: 'default' },
  { key: 'unreferenced_in_dictionary', level: '提示', theme: 'default' },
];

interface IssueRow {
  level: string;
  theme: 'danger' | 'warning' | 'default';
  code: string;
  hint: string;
}

const issues = computed<IssueRow[]>(() => {
  const out: IssueRow[] = [];
  const r = report.value;
  if (!r) return out;
  for (const meta of ISSUE_LEVELS) {
    const list = r[meta.key];
    if (!Array.isArray(list)) continue;
    for (const item of list as { code: string; hint: string }[]) {
      out.push({ level: meta.level, theme: meta.theme, code: item.code, hint: item.hint });
    }
  }
  return out;
});

const visibleList = computed(() => {
  const kw = keyword.value.trim().toLowerCase();
  return permissionList.value.filter((p) => {
    if (filterResource.value && p.resource !== filterResource.value) return false;
    if (!kw) return true;
    return (
      String(p.code).toLowerCase().includes(kw) ||
      String(p.name || '').toLowerCase().includes(kw)
    );
  });
});

async function fetchPermissions() {
  loading.value = true;
  loadError.value = '';
  try {
    // 模块变化时资源筛选可能失效，先清掉
    const params: { module_id?: string; resource?: string } = {};
    if (filterModule.value) params.module_id = filterModule.value;
    if (filterResource.value) params.resource = filterResource.value;
    const res = await permissionApi.getList(params);
    permissionList.value = Array.isArray(res.data) ? res.data : [];
  } catch (err: any) {
    permissionList.value = [];
    loadError.value = err?.message || `加载权限失败（${err?.code ?? '未知错误'}）`;
  } finally {
    loading.value = false;
  }
}

async function fetchConsistency() {
  reportError.value = '';
  try {
    const res = await permissionApi.consistency();
    report.value = res.data ?? null;
  } catch (err: any) {
    report.value = null;
    reportError.value = err?.message || '检查失败';
  }
}

async function fetchAll() {
  await Promise.all([fetchConsistency(), fetchPermissions()]);
}

function resetFilter() {
  filterModule.value = null;
  filterResource.value = null;
  keyword.value = '';
  fetchPermissions();
}

onMounted(fetchAll);
</script>

<style scoped>
.report-desc {
  font-size: 13px;
}

.report-items {
  margin-top: 8px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 220px;
  overflow-y: auto;
}

.report-item {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
}

.report-item code {
  font-family: var(--td-font-family-medium);
  padding: 0 4px;
  border-radius: 3px;
  background: var(--td-bg-color-container-hover);
}

.report-hint {
  color: var(--td-text-color-secondary);
}

.muted {
  color: var(--td-text-color-placeholder);
  font-size: 13px;
}
</style>
