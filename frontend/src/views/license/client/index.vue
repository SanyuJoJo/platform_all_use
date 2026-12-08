<template>
  <t-card title="License 客户端" :bordered="false">
    <template #subtitle>
      本机授权状态。换机器/首次安装时：先「下载申请文件」，交给 License 服务端签发，
      再回来「导入 License」即可激活。
    </template>

    <t-space direction="vertical" size="large" style="width: 100%">
      <t-space wrap>
        <t-button theme="primary" v-permission="'license:license:create'" @click="showImportModal = true">
          导入 License
        </t-button>
        <t-button @click="downloadRequest">下载申请文件</t-button>
        <t-button @click="fetchStatus">刷新</t-button>
      </t-space>

      <t-loading :loading="loading" :text="'加载中...'">
        <t-alert
          v-if="licenseStatus?.clock_anomaly"
          theme="warning"
          :message="'检测到系统时间异常（' + licenseStatus.clock_anomaly + '），授权仍按安全时间计算，回拨不会延长有效期。'"
          style="margin-bottom: 16px"
        />
        <t-card
          v-if="licenseStatus"
          :title="'License 状态 (' + licenseStatus.license_type + ')'"
          :bordered="true"
          hoverable
        >
          <t-descriptions :column="2" bordered>
            <t-descriptions-item label="授权状态">
              <t-tag :theme="licenseStatus.is_valid ? 'success' : 'danger'" variant="light">
                {{ stateText(licenseStatus.state) }}
              </t-tag>
            </t-descriptions-item>
            <t-descriptions-item label="类型">{{ licenseStatus.license_type }}</t-descriptions-item>
            <t-descriptions-item label="过期时间">
              {{ licenseStatus.expires_at ? new Date(licenseStatus.expires_at).toLocaleString() : '无限制' }}
            </t-descriptions-item>
            <t-descriptions-item label="剩余天数">
              <span
                :style="{
                  color:
                    licenseStatus.days_remaining !== null && licenseStatus.days_remaining <= 30
                      ? 'red'
                      : 'inherit',
                }"
              >
                {{ licenseStatus.days_remaining !== null ? licenseStatus.days_remaining + ' 天' : '-' }}
              </span>
            </t-descriptions-item>
            <t-descriptions-item label="最大用户数">{{ licenseStatus.max_users ?? '无限制' }}</t-descriptions-item>
            <t-descriptions-item label="当前用户数">{{ licenseStatus.current_users ?? '-' }}</t-descriptions-item>
            <t-descriptions-item label="授权模块" :span="2">
              <t-space wrap>
                <t-tag
                  v-for="mod in licenseStatus.authorized_modules"
                  :key="mod"
                  theme="success"
                  variant="light"
                >
                  {{ mod }}
                </t-tag>
                <span v-if="!licenseStatus.authorized_modules.length">无</span>
              </t-space>
            </t-descriptions-item>
            <t-descriptions-item label="宽限期">
              <t-tag :theme="licenseStatus.is_in_grace ? 'warning' : 'default'" variant="light">
                {{ licenseStatus.is_in_grace ? '宽限期内' : '否' }}
              </t-tag>
            </t-descriptions-item>
            <t-descriptions-item label="机器绑定">
              <t-tag :theme="licenseStatus.machine_matched ? 'success' : 'danger'" variant="light">
                {{ licenseStatus.machine_matched ? '匹配' : '不匹配' }}
              </t-tag>
            </t-descriptions-item>
            <t-descriptions-item label="授权时钟" :span="2">
              {{ licenseStatus.clock_source || '-' }}
              <span v-if="licenseStatus.clock_watermark">（水位 {{ licenseStatus.clock_watermark }}）</span>
            </t-descriptions-item>
            <t-descriptions-item label="是否过期" :span="2">
              <t-tag :theme="licenseStatus.is_expired ? 'danger' : 'success'" variant="light">
                {{ licenseStatus.is_expired ? '已过期' : '未过期' }}
              </t-tag>
            </t-descriptions-item>
            <t-descriptions-item label="即将过期" :span="2">
              <t-tag :theme="licenseStatus.is_expiring_soon ? 'warning' : 'default'" variant="light">
                {{ licenseStatus.is_expiring_soon ? '是（剩余≤7天）' : '否' }}
              </t-tag>
            </t-descriptions-item>
          </t-descriptions>
        </t-card>
        <t-empty v-else description="暂无 License 信息" />
      </t-loading>
    </t-space>

    <ImportModal v-model:visible="showImportModal" @success="fetchStatus" />
  </t-card>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue';
import { MessagePlugin } from 'tdesign-vue-next';
import { licenseApi } from '@/api/license';
import ImportModal from '../components/ImportModal.vue';
import type { LicenseStatus } from '@/types';

const licenseStatus = ref<LicenseStatus | null>(null);
const loading = ref(false);
const showImportModal = ref(false);

const STATE_TEXT: Record<string, string> = {
  active: '有效',
  expiring_soon: '即将到期',
  grace: '宽限期内',
  expired: '已过期',
  pending: '尚未生效',
  missing: '未导入',
  revoked: '已吊销',
  invalid: '无效',
};

function stateText(state: string): string {
  return STATE_TEXT[state] || state || '未知';
}

async function fetchStatus() {
  loading.value = true;
  try {
    const res = await licenseApi.getStatus();
    licenseStatus.value = res.data;
  } catch (error: any) {
    MessagePlugin.error(error.message || '获取License状态失败');
  } finally {
    loading.value = false;
  }
}

async function downloadRequest() {
  try {
    const res = await licenseApi.getMachineRequest();
    const text = res.data?.content || '';
    const filename = res.data?.filename || 'license-request.txt';
    const blob = new Blob([text], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
    MessagePlugin.success('申请文件已下载，请交给 License 服务端签发');
  } catch (err: any) {
    MessagePlugin.error(err?.message || '生成申请文件失败');
  }
}

onMounted(fetchStatus);
</script>