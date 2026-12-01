<template>
  <t-card :title="'角色管理'" :bordered="false">
    <t-space direction="vertical" size="large" style="width: 100%">
      <t-space>
        <t-input
          v-model="searchKeyword"
          placeholder="搜索角色名/编码"
          style="width: 300px"
          clearable
          @input="handleSearch"
        />
        <t-button theme="primary" v-permission="'auth:role:create'" @click="handleCreate">新建角色</t-button>
        <t-button @click="resetSearch">重置</t-button>
      </t-space>
      <t-table
        row-key="id"
        :columns="columns"
        :data="roleList"
        :loading="loading"
        :pagination="pagination"
        size="small"
        @page-change="onPageChange"
      >
        <template #empty>
          <div v-if="loadError" class="table-error">
            <t-icon name="error-circle" size="20px" style="color: var(--td-error-color)" />
            <span>角色列表加载失败：{{ loadError }}</span>
            <t-button size="small" variant="outline" @click="fetchRoles">重试</t-button>
          </div>
          <div v-else class="table-empty">暂无角色，可点击右上角「新建角色」添加</div>
        </template>
      </t-table>
    </t-space>
    <RoleFormModal
      v-model:visible="formModalVisible"
      :mode="formMode"
      :initial-data="editData"
      @success="fetchRoles"
    />
  </t-card>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted, h } from 'vue';
import type { VNode } from 'vue';
import { Tag, Space, Button, Popconfirm, MessagePlugin, DialogPlugin } from 'tdesign-vue-next';
import type { PrimaryTableCol, PageInfo } from 'tdesign-vue-next';
import { roleApi } from '@/api/role';
import RoleFormModal from './components/RoleFormModal.vue';
import { useUserStore } from '@/store/user';
import type { Role } from '@/types';

const userStore = useUserStore();

const roleList = ref<Role[]>([]);
const loading = ref(false);
/** 加载失败原因；非空时表格展示可重试的错误态，而不是伪装成空数据。 */
const loadError = ref('');
const pagination = reactive({
  current: 1,
  pageSize: 20,
  total: 0,
  showJumper: true,
});
const searchKeyword = ref('');

const columns: PrimaryTableCol<any>[] = [
  { colKey: 'id', title: 'ID' },
  { colKey: 'name', title: '角色名' },
  { colKey: 'code', title: '编码' },
  { colKey: 'description', title: '描述' },
  {
    colKey: 'is_system',
    title: '系统内置',
    cell: (_h, { row }) =>
      h(Tag, { theme: row.is_system ? 'primary' : 'default', variant: 'light' }, () =>
        row.is_system ? '是' : '否',
      ),
  },
  {
    colKey: 'menuCount',
    title: '菜单数',
    cell: (_h, { row }) => row.menuCount ?? row.menuIds?.length ?? 0,
  },
  {
    colKey: 'created_at',
    title: '创建时间',
    cell: (_h, { row }) => new Date(row.created_at).toLocaleString(),
  },
  {
    colKey: 'actions',
    title: '操作',
    width: 160,
    cell: (_h, { row }) => {
      const canEdit = userStore.hasPermission('auth:role:edit');
      const canDelete = userStore.hasPermission('auth:role:delete');
      const buttons: VNode[] = [];

      if (canEdit) {
        buttons.push(
          h(Button, { size: 'small', variant: 'text', theme: 'primary', onClick: () => handleEdit(row) }, () => '编辑'),
        );
      }
      if (canDelete) {
        buttons.push(
          h(
            Popconfirm,
            { content: '确认删除该角色？', onConfirm: () => handleDelete(row) },
            () =>
              h(
                Button,
                { size: 'small', variant: 'text', theme: 'danger', disabled: Boolean(row.is_system) },
                () => '删除',
              ),
          ),
        );
      }
      return h(Space, { size: 4 }, () => buttons);
    },
  },
];

const formModalVisible = ref(false);
const formMode = ref<'create' | 'edit'>('create');
const editData = ref<Role | null>(null);

async function fetchRoles() {
  loading.value = true;
  try {
    const res = await roleApi.getList({
      page: pagination.current,
      page_size: pagination.pageSize,
      keyword: searchKeyword.value || undefined,
    });
    roleList.value = res.data.items;
    pagination.total = res.data.total;
  } catch (error: any) {
    // request 层不做全局提示；失败时清空并记录原因，避免误显示旧数据。
    roleList.value = [];
    loadError.value = error?.message || `加载角色失败（${error?.code ?? '未知错误'}）`;
  } finally {
    loading.value = false;
  }
}

function handleSearch() {
  pagination.current = 1;
  fetchRoles();
}

function resetSearch() {
  searchKeyword.value = '';
  pagination.current = 1;
  fetchRoles();
}

function onPageChange(info: PageInfo) {
  pagination.current = info.current;
  pagination.pageSize = info.pageSize;
  fetchRoles();
}

function handleCreate() {
  formMode.value = 'create';
  editData.value = null;
  formModalVisible.value = true;
}

function handleEdit(row: Role) {
  formMode.value = 'edit';
  editData.value = row;
  formModalVisible.value = true;
}

async function handleDelete(row: Role) {
  // 先查影响面：DeleteRole 在有用户关联时会直接拒绝（20005），
  // 等用户点了确认再弹错误体验很差。这里提前说明原因并给出可行动建议。
  let detail: Role | null = null;
  try {
    const res = await roleApi.getDetail(row.id);
    detail = res.data;
  } catch {
    // 预检失败不阻塞删除：仍提交给后端，由后端错误码兜底提示。
  }

  const userCount = Number(detail?.userCount ?? 0);
  const usernames = detail?.usernames ?? [];

  if (userCount > 0) {
    const preview = usernames.length
      ? usernames.slice(0, 10).join('、') + (userCount > usernames.length ? ' 等' : '')
      : '';
    MessagePlugin.warning(
      preview
        ? `该角色仍有 ${userCount} 个用户（${preview}），请先在用户管理中改挂其他角色后再删除`
        : `该角色仍有 ${userCount} 个用户，请先在用户管理中改挂其他角色后再删除`,
    );
    return;
  }

  const dialog = DialogPlugin.confirm({
    header: '删除角色',
    body: `确认删除角色「${row.name}」？该角色当前没有关联用户，删除后不可恢复。`,
    confirmBtn: '删除',
    cancelBtn: '取消',
    theme: 'danger',
    onConfirm: async () => {
      await doDelete(row, dialog);
    },
    onCancel: () => dialog.destroy(),
    onClose: () => dialog.destroy(),
  });
}

async function doDelete(row: Role, dialog: ReturnType<typeof DialogPlugin.confirm>) {
  try {
    await roleApi.delete(row.id);
    MessagePlugin.success('删除成功');
    await fetchRoles();
  } catch (error: any) {
    if (error.code === 20003) {
      MessagePlugin.error('系统内置角色不可删除');
    } else if (error.code === 20005) {
      // 预检与删除之间存在竞态（他人刚好分配了用户），以后端为准。
      MessagePlugin.error('该角色下仍有用户，请先在用户管理中改挂其他角色');
    } else {
      MessagePlugin.error(error.message || '删除失败');
    }
  } finally {
    dialog.destroy();
  }
}

onMounted(fetchRoles);
</script>