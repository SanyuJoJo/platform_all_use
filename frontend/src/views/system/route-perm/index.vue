<template>
  <t-card title="路由权限清单" :bordered="false">
    <template #subtitle>
      本页仅维护“接口需要什么权限”的清单，用于核对与审计。
      实际拦截由后端路由注册处的 RequirePermission 完成，改表不会即时改变放行结果。
    </template>

    <t-space direction="vertical" size="large" style="width: 100%">
      <t-space>
        <t-select
          v-model="filterModule"
          placeholder="按模块筛选"
          clearable
          style="width: 200px"
          :options="moduleOptions"
          @change="handleFilter"
        />
        <t-input
          v-model="keyword"
          placeholder="搜索路由、权限码或描述"
          clearable
          style="width: 260px"
          @change="handleFilter"
        />
        <t-button @click="resetFilter">重置</t-button>
        <t-button theme="primary" @click="openCreate">新增映射</t-button>
      </t-space>

      <t-table
        row-key="id"
        :columns="columns"
        :data="pageRows"
        :loading="loading"
        :pagination="pagination"
        size="small"
        :max-height="620"
        empty="暂无路由权限映射，可新增或确认后端已启动种子数据"
        @page-change="handlePageChange"
      >
        <template #status="{ row }">
          <t-tag :theme="routeStatusView(row.status).theme" variant="light-outline">
            {{ routeStatusView(row.status).text }}
          </t-tag>
        </template>
        <template #op="{ row }">
          <t-space size="small">
            <t-link theme="primary" @click="openEdit(row)">编辑</t-link>
            <t-link
              :theme="row.status === 0 ? 'warning' : 'success'"
              @click="toggleStatus(row)"
            >
              {{ row.status === 0 ? '停用' : '启用' }}
            </t-link>
            <t-link theme="danger" @click="handleDelete(row)">删除</t-link>
          </t-space>
        </template>
      </t-table>
    </t-space>

    <t-dialog
      v-model:visible="dialogVisible"
      :header="editingRow ? '编辑路由权限' : '新增路由权限'"
      width="600px"
      :confirm-btn="{ content: '保存', loading: saving }"
      @confirm="handleSubmit"
    >
      <t-form :data="form" label-width="120px">
        <t-form-item label="HTTP 方法" name="httpMethod">
          <t-select v-model="form.httpMethod" :options="methodOptions" style="width: 160px" />
        </t-form-item>
        <t-form-item label="路由" name="routePattern">
          <t-input v-model="form.routePattern" placeholder="/api/v1/example/:id" />
        </t-form-item>
        <t-form-item label="权限码" name="permissionCode">
          <t-input v-model="form.permissionCode" placeholder="module:resource:action" />
        </t-form-item>
        <t-form-item label="所属模块" name="moduleId">
          <t-input v-model="form.moduleId" placeholder="ssl_proxy" />
        </t-form-item>
        <t-form-item label="描述" name="description">
          <t-textarea v-model="form.description" :autosize="{ minRows: 2, maxRows: 4 }" />
        </t-form-item>
      </t-form>
    </t-dialog>
  </t-card>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import { MessagePlugin, DialogPlugin } from 'tdesign-vue-next';
import type { PrimaryTableCol } from 'tdesign-vue-next';
import {
  routePermApi,
  type RoutePermission,
  type RoutePermissionForm,
} from '@/api/route-permission';
import { routeStatusView } from '@/utils/status';

const list = ref<RoutePermission[]>([]);
const loading = ref(false);
const saving = ref(false);

const filterModule = ref<string | null>(null);
const keyword = ref('');

const dialogVisible = ref(false);
const editingRow = ref<RoutePermission | null>(null);

const form = reactive<RoutePermissionForm>({
  httpMethod: 'GET',
  routePattern: '',
  permissionCode: '',
  moduleId: '',
  description: '',
});

const methodOptions = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'].map((m) => ({
  label: m,
  value: m,
}));

const moduleOptions = computed(() => {
  const set = new Set(list.value.map((item) => item.moduleId).filter(Boolean));
  return Array.from(set).map((m) => ({ label: m, value: m }));
});

const filteredRows = computed(() => {
  const kw = keyword.value.trim().toLowerCase();
  return list.value.filter((item) => {
    if (filterModule.value && item.moduleId !== filterModule.value) return false;
    if (!kw) return true;
    return (
      item.routePattern.toLowerCase().includes(kw) ||
      item.permissionCode.toLowerCase().includes(kw) ||
      (item.description || '').toLowerCase().includes(kw)
    );
  });
});

const pageSize = ref(50);
const currentPage = ref(1);

const pageRows = computed(() => {
  const start = (currentPage.value - 1) * pageSize.value;
  return filteredRows.value.slice(start, start + pageSize.value);
});

const pagination = computed(() => ({
  current: currentPage.value,
  pageSize: pageSize.value,
  total: filteredRows.value.length,
  showJumper: true,
  pageSizeOptions: [20, 50, 100, 200],
}));

const columns: PrimaryTableCol<RoutePermission>[] = [
  { colKey: 'httpMethod', title: '方法', width: 90 },
  { colKey: 'routePattern', title: '路由', ellipsis: true },
  { colKey: 'permissionCode', title: '权限码', ellipsis: true },
  { colKey: 'moduleId', title: '模块', width: 140 },
  { colKey: 'description', title: '描述', ellipsis: true },
  { colKey: 'status', title: '状态', width: 90 },
  { colKey: 'op', title: '操作', width: 180, fixed: 'right' },
];

async function fetchList() {
  loading.value = true;
  try {
    const res = await routePermApi.list();
    list.value = Array.isArray(res.data) ? res.data : [];
  } catch (err: any) {
    MessagePlugin.error(err?.message || '加载路由权限失败');
    list.value = [];
  } finally {
    loading.value = false;
  }
}

function handleFilter() {
  currentPage.value = 1;
}

function handlePageChange(pageInfo: { current: number; pageSize: number }) {
  currentPage.value = pageInfo.current;
  pageSize.value = pageInfo.pageSize;
}

function resetFilter() {
  filterModule.value = null;
  keyword.value = '';
  currentPage.value = 1;
}

function openCreate() {
  editingRow.value = null;
  Object.assign(form, {
    httpMethod: 'GET',
    routePattern: '',
    permissionCode: '',
    moduleId: '',
    description: '',
  });
  dialogVisible.value = true;
}

function openEdit(row: RoutePermission) {
  editingRow.value = row;
  Object.assign(form, {
    httpMethod: row.httpMethod,
    routePattern: row.routePattern,
    permissionCode: row.permissionCode,
    moduleId: row.moduleId,
    description: row.description,
  });
  dialogVisible.value = true;
}

async function handleSubmit() {
  const payload: RoutePermissionForm = {
    httpMethod: form.httpMethod.trim().toUpperCase(),
    routePattern: form.routePattern.trim(),
    permissionCode: form.permissionCode.trim(),
    moduleId: form.moduleId.trim(),
    description: form.description.trim(),
  };
  if (!payload.routePattern || !payload.permissionCode) {
    MessagePlugin.warning('路由与权限码不能为空');
    return;
  }

  saving.value = true;
  try {
    if (editingRow.value) {
      await routePermApi.update(editingRow.value.id, payload);
      MessagePlugin.success('已更新');
    } else {
      await routePermApi.create(payload);
      MessagePlugin.success('已新增');
    }
    dialogVisible.value = false;
    await fetchList();
  } catch (err: any) {
    MessagePlugin.error(err?.message || '保存失败');
  } finally {
    saving.value = false;
  }
}

async function toggleStatus(row: RoutePermission) {
  const next = row.status === 0 ? 1 : 0;
  try {
    await routePermApi.update(
      row.id,
      {
        httpMethod: row.httpMethod,
        routePattern: row.routePattern,
        permissionCode: row.permissionCode,
        moduleId: row.moduleId,
        description: row.description,
      },
      next,
    );
    MessagePlugin.success(next === 0 ? '已启用' : '已停用');
    await fetchList();
  } catch (err: any) {
    MessagePlugin.error(err?.message || '状态修改失败');
  }
}

async function handleDelete(row: RoutePermission) {
  const dialog = DialogPlugin.confirm({
    theme: 'warning',
    header: '删除映射',
    body: `确定删除 ${row.httpMethod} ${row.routePattern} 指向 ${row.permissionCode} 吗？删除不会影响接口实际鉴权。`,
    confirmBtn: '删除',
    cancelBtn: '取消',
    onConfirm: async () => {
      try {
        await routePermApi.remove(row.id);
        MessagePlugin.success('已删除');
        await fetchList();
      } catch (err: any) {
        MessagePlugin.error(err?.message || '删除失败');
      }
      dialog.destroy();
    },
    onCancel: () => dialog.destroy(),
    onClose: () => dialog.destroy(),
  });
}

onMounted(fetchList);
</script>
