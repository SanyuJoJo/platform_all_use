<template>
  <t-space direction="vertical" size="large" style="width: 100%">
    <t-space wrap align="center">
      <t-button theme="primary" @click="openIssue">签发 License</t-button>
      <t-button @click="load">刷新</t-button>
      <t-button variant="outline" @click="generateCRL">生成 CRL</t-button>
      <t-button variant="outline" @click="viewCRL">查看 CRL</t-button>
      <t-input
        v-model="keyword"
        placeholder="搜索客户 / license_key"
        clearable
        style="width: 260px"
        @enter="load"
        @clear="load"
      />
    </t-space>

    <t-table
      :columns="columns"
      :data="list"
      row-key="license_key"
      :loading="loading"
      :pagination="pagination"
      size="small"
      :max-height="560"
      @page-change="onPageChange"
    />

    <t-dialog
      v-model:visible="crlVisible"
      header="License CRL"
      width="720px"
      :footer="false"
    >
      <t-space direction="vertical" style="width: 100%">
        <t-space>
          <span>版本：{{ crlVersion || '-' }}</span>
          <t-button size="small" variant="outline" @click="downloadCRLText">下载 CRL</t-button>
        </t-space>
        <t-textarea
          :value="crlContent"
          readonly
          :autosize="{ minRows: 14, maxRows: 24 }"
        />
      </t-space>
    </t-dialog>

    <!-- 签发 -->
    <t-dialog
      v-model:visible="issueVisible"
      header="签发 License"
      width="720px"
      :confirm-btn="{ content: '签发', loading: submitting }"
      @confirm="submitIssue"
    >
      <t-form label-align="right" :label-width="110">
        <t-form-item label="客户名称">
          <t-input v-model="form.customer" placeholder="选填，仅用于识别" />
        </t-form-item>
        <t-form-item label="授权类型">
          <t-select v-model="form.license_type" :options="typeOptions" style="width: 200px" />
        </t-form-item>
        <t-form-item label="机器码">
          <t-space direction="vertical" style="width: 100%">
            <t-space>
              <t-input v-model="form.machine_code" placeholder="留空=不限机器" style="width: 300px" />
              <t-button variant="outline" @click="pickMachineCode">取本机</t-button>
              <t-button variant="outline" @click="triggerRequestPicker">上传申请文件</t-button>
              <input
                ref="requestInput"
                type="file"
                accept=".plrq,.json,.req,.txt"
                style="display: none"
                @change="onRequestFile"
              />
            </t-space>
            <t-textarea
              v-model="requestText"
              :autosize="{ minRows: 4, maxRows: 8 }"
              placeholder="或粘贴客户端下载的申请文件文本（含 machine_code / hostname），点击右侧「解析申请文本」自动填入"
              style="width: 100%"
            />
            <t-button variant="outline" size="small" @click="parseRequestText">解析申请文本</t-button>
          </t-space>
        </t-form-item>
        <t-form-item label="生效时间">
          <t-date-picker
            v-model="form.not_before"
            enable-time-picker
            value-type="timestamp"
            placeholder="留空=立即生效"
            clearable
          />
        </t-form-item>
        <t-form-item label="到期时间" required-mark>
          <t-date-picker
            v-model="form.expires_at"
            enable-time-picker
            value-type="timestamp"
            placeholder="必填"
            clearable
          />
        </t-form-item>
        <t-form-item label="宽限天数">
          <t-input-number v-model="form.grace_days" :min="0" :max="365" />
        </t-form-item>
        <t-form-item label="用户上限">
          <t-input-number v-model="form.max_users" :min="0" placeholder="0=不限" />
        </t-form-item>
        <t-form-item label="服务种类上限">
          <t-input-number v-model="form.max_services" :min="0" placeholder="0=不限" />
        </t-form-item>
        <t-form-item label="服务实例配额">
          <t-space>
            <span>SSL 代理</span>
            <t-input-number v-model="form.quotas.ssl_proxy" :min="0" style="width: 90px" />
            <span>TCPS</span>
            <t-input-number v-model="form.quotas.tcps_proxy" :min="0" style="width: 90px" />
            <span>直播</span>
            <t-input-number v-model="form.quotas.live" :min="0" style="width: 90px" />
          </t-space>
        </t-form-item>
        <t-form-item label="授权模块">
          <t-select
            v-model="form.authorized_modules"
            :options="moduleOptions"
            multiple
            filterable
            placeholder="留空=不限制模块"
            style="width: 100%"
          />
        </t-form-item>
        <t-form-item label="签发方">
          <t-input v-model="form.issuer" />
        </t-form-item>
      </t-form>
    </t-dialog>

    <!-- 签发结果 -->
    <t-dialog
      v-model:visible="resultVisible"
      header="签发成功"
      width="720px"
      :footer="false"
    >
      <t-space direction="vertical" style="width: 100%">
        <t-alert theme="success" :message="`License Key：${resultKey}`" />
        <t-textarea :value="resultContent" readonly :autosize="{ minRows: 10, maxRows: 16 }" />
        <t-space>
          <t-button theme="primary" @click="downloadResult">下载授权文件</t-button>
          <t-button @click="importResult">导入到本机</t-button>
        </t-space>
        <span class="muted">
          「导入到本机」等价于在“授权状态”页导入该文件；机器码不匹配时会失败。
        </span>
      </t-space>
    </t-dialog>

    <!-- 续期 -->
    <t-dialog
      v-model:visible="renewVisible"
      header="续期"
      :confirm-btn="{ content: '确定', loading: submitting }"
      @confirm="submitRenew"
    >
      <t-space direction="vertical" style="width: 100%">
        <span class="muted">License：{{ activeRow?.license_key }}</span>
        <t-date-picker
          v-model="renewForm.expires_at"
          enable-time-picker
          value-type="timestamp"
          placeholder="新的到期时间"
        />
        <t-input-number v-model="renewForm.grace_days" :min="0" :max="365" suffix="宽限天数" />
      </t-space>
    </t-dialog>

    <!-- 换绑 -->
    <t-dialog
      v-model:visible="rebindVisible"
      header="换绑机器码"
      :confirm-btn="{ content: '确定', loading: submitting }"
      @confirm="submitRebind"
    >
      <t-space direction="vertical" style="width: 100%">
        <span class="muted">License：{{ activeRow?.license_key }}</span>
        <t-space>
          <t-input v-model="rebindMachine" placeholder="新的机器码" style="width: 360px" />
          <t-button variant="outline" @click="pickMachineCodeTo('rebind')">取本机</t-button>
        </t-space>
        <t-textarea
          v-model="rebindRequestText"
          :autosize="{ minRows: 3, maxRows: 6 }"
          placeholder="粘贴新机器的 PLRQ1 申请文本（可选，用于更新安装公钥）"
          style="width: 100%"
        />
        <t-button size="small" variant="outline" @click="parseRebindRequest">解析新机器申请</t-button>
      </t-space>
    </t-dialog>

    <!-- 配额 -->
    <t-dialog
      v-model:visible="quotasVisible"
      header="调整配额"
      :confirm-btn="{ content: '确定', loading: submitting }"
      @confirm="submitQuotas"
    >
      <t-space direction="vertical" style="width: 100%">
        <span class="muted">License：{{ activeRow?.license_key }}</span>
        <t-space>
          <span>SSL 代理</span>
          <t-input-number v-model="quotaForm.ssl_proxy" :min="0" style="width: 100px" />
          <span>TCPS</span>
          <t-input-number v-model="quotaForm.tcps_proxy" :min="0" style="width: 100px" />
          <span>直播</span>
          <t-input-number v-model="quotaForm.live" :min="0" style="width: 100px" />
        </t-space>
        <t-space>
          <span>用户上限</span>
          <t-input-number v-model="quotaForm.max_users" :min="0" style="width: 120px" />
          <span>服务种类上限</span>
          <t-input-number v-model="quotaForm.max_services" :min="0" style="width: 120px" />
        </t-space>
      </t-space>
    </t-dialog>

    <!-- 吊销 -->
    <t-dialog
      v-model:visible="revokeVisible"
      header="吊销 License"
      theme="danger"
      :confirm-btn="{ content: '确认吊销', theme: 'danger', loading: submitting }"
      @confirm="submitRevoke"
    >
      <t-space direction="vertical" style="width: 100%">
        <t-alert
          theme="warning"
          message="吊销后该 License 无法再续期/换绑，且不能再签发同 key 的文件。"
        />
        <span class="muted">License：{{ activeRow?.license_key }}</span>
        <t-input v-model="revokeReason" placeholder="吊销原因（写审计）" />
      </t-space>
    </t-dialog>

    <!-- 删除 -->
    <t-dialog
      v-model:visible="deleteVisible"
      header="删除 License"
      theme="danger"
      :confirm-btn="{ content: '确认删除', theme: 'danger', loading: submitting }"
      @confirm="submitDelete"
    >
      <t-space direction="vertical" style="width: 100%">
        <t-alert
          theme="warning"
          message="删除会彻底移除该签发记录，不再可查、不可续期/换绑/下载；已下发的 .lic 在到期前仍可继续使用。删除前会写审计。"
        />
        <span class="muted">License：{{ activeRow?.license_key }}</span>
      </t-space>
    </t-dialog>
  </t-space>
</template>

<script setup lang="ts">
/**
 * License 签发中心（产品内置服务端）。
 *
 * 设计约束：
 *   - 私钥只在服务端 core/conf，页面只拿得到签名后的 .lic 文本；
 *   - 签发、续期、换绑、调配额都会重新签名并返回新文件，
 *     因此每次操作后都提示下载，避免"改了但客户还拿旧文件"；
 *   - 吊销不可逆，二次确认里写明后果。
 */
import { computed, h, onMounted, reactive, ref } from 'vue';
import { Button, MessagePlugin, Space, Tag } from 'tdesign-vue-next';
import type { PageInfo, PrimaryTableCol } from 'tdesign-vue-next';

import { licenseApi } from '@/api/license';
import { licenseCenterApi } from '@/api/license-center';
import type { IssueLicenseReq, IssuedLicense, LicenseQuotasReq } from '@/types';

const list = ref<IssuedLicense[]>([]);
const loading = ref(false);
const submitting = ref(false);
const keyword = ref('');
const page = ref(1);
const pageSize = ref(10);
const total = ref(0);

const issueVisible = ref(false);
const resultVisible = ref(false);
const renewVisible = ref(false);
const rebindVisible = ref(false);
const quotasVisible = ref(false);
const revokeVisible = ref(false);
const deleteVisible = ref(false);
const crlVisible = ref(false);
const crlContent = ref('');
const crlVersion = ref(0);

const resultKey = ref('');
const resultContent = ref('');
const activeRow = ref<IssuedLicense | null>(null);
const revokeReason = ref('');
const rebindMachine = ref('');
const rebindRequestText = ref('');
const rebindInstallPub = ref('');
const rebindInstallID = ref('');
const rebindFPVersion = ref(0);
/** 申请文件选择框（隐藏，由按钮触发）。 */
const requestInput = ref<HTMLInputElement | null>(null);
/** 粘贴的申请文件文本。 */
const requestText = ref('');

const typeOptions = [
  { label: '试用', value: 'trial' },
  { label: '标准', value: 'standard' },
  { label: '企业', value: 'enterprise' },
];

const moduleOptions = [
  'platform',
  'auth',
  'module_manager',
  'audit_log',
  'license',
  'crypto_console',
  'ssl_proxy',
  'media',
  'live',
].map((m) => ({ label: m, value: m }));

const form = reactive({
  customer: '',
  license_type: 'standard',
  machine_code: '',
  install_pub: '',
  install_id: '',
  machine_fp_version: 0,
  not_before: null as number | null,
  expires_at: null as number | null,
  grace_days: 0,
  max_users: 0,
  max_services: 0,
  issuer: 'license-center',
  authorized_modules: [] as string[],
  quotas: { ssl_proxy: 0, tcps_proxy: 0, live: 0 },
});

const renewForm = reactive({ expires_at: null as number | null, grace_days: 0 });
const quotaForm = reactive({
  ssl_proxy: 0,
  tcps_proxy: 0,
  live: 0,
  max_users: 0,
  max_services: 0,
});

const pagination = computed(() => ({
  current: page.value,
  pageSize: pageSize.value,
  total: total.value,
  showJumper: true,
}));

const columns = computed<PrimaryTableCol<IssuedLicense>[]>(() => [
  { colKey: 'license_key', title: 'License Key', width: 220, ellipsis: true },
  { colKey: 'customer', title: '客户', width: 140, ellipsis: true },
  { colKey: 'license_type', title: '类型', width: 90 },
  {
    colKey: 'machine_code',
    title: '机器码',
    width: 180,
    cell: (_h, { row }) =>
      h('span', { class: 'muted' }, row.machine_code || '不限机器'),
  },
  {
    colKey: 'expires_at',
    title: '到期时间',
    width: 170,
    cell: (_h, { row }) => formatTime(row.expires_at),
  },
  {
    colKey: 'status',
    title: '状态',
    width: 100,
    cell: (_h, { row }) =>
      h(
        Tag,
        { theme: statusTheme(row), variant: 'light', size: 'small' },
        () => statusText(row),
      ),
  },
  {
    colKey: 'op',
    title: '操作',
    width: 300,
    fixed: 'right',
    cell: (_h, { row }) =>
      h(Space, { size: 'small' }, () => [
        h(Button, { size: 'small', variant: 'text', theme: 'primary', onClick: () => downloadLicense(row) }, () => '下载'),
        h(Button, { size: 'small', variant: 'text', disabled: row.revoked, onClick: () => openRenew(row) }, () => '续期'),
        h(Button, { size: 'small', variant: 'text', disabled: row.revoked, onClick: () => openRebind(row) }, () => '换绑'),
        h(Button, { size: 'small', variant: 'text', disabled: row.revoked, onClick: () => openQuotas(row) }, () => '配额'),
        h(Button, { size: 'small', variant: 'text', theme: 'danger', disabled: row.revoked, onClick: () => openRevoke(row) }, () => '吊销'),
        h(Button, { size: 'small', variant: 'text', theme: 'danger', disabled: row.revoked, onClick: () => openDelete(row) }, () => '删除'),
      ]),
  },
]);

function formatTime(v?: string | null): string {
  if (!v) return '-';
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return v;
  return d.toLocaleString();
}

function statusText(row: IssuedLicense): string {
  if (row.revoked) return '已吊销';
  if (new Date(row.expires_at).getTime() < Date.now()) return '已过期';
  return '有效';
}

function statusTheme(row: IssuedLicense): 'success' | 'warning' | 'danger' {
  if (row.revoked) return 'danger';
  if (new Date(row.expires_at).getTime() < Date.now()) return 'warning';
  return 'success';
}

async function load() {
  loading.value = true;
  try {
    const res = await licenseCenterApi.list({
      page: page.value,
      page_size: pageSize.value,
      keyword: keyword.value.trim() || undefined,
    });
    list.value = res.data?.items ?? [];
    total.value = res.data?.total ?? 0;
  } catch (err: any) {
    MessagePlugin.error(err?.message || '加载已签发 License 失败');
    list.value = [];
  } finally {
    loading.value = false;
  }
}

function onPageChange(info: PageInfo) {
  page.value = info.current;
  pageSize.value = info.pageSize;
  void load();
}

function openIssue() {
  issueVisible.value = true;
}

/** 打开申请文件选择框。 */
function triggerRequestPicker() {
  requestInput.value?.click();
}

/**
 * 解析申请文件文本，提取 machine_code 并回填。
 *
 * 由服务端校验：请求带 mac=HMAC-SHA256(machine_code, 字段)，
 * 服务端验签后返回 integrity_ok——申请串被篡改时会提示。
 */
async function applyRequestText(text: string): Promise<boolean> {
  const trimmed = text.trim();
  if (!trimmed) {
    MessagePlugin.warning('请先粘贴或选择申请文件');
    return false;
  }
  try {
    const res = await licenseApi.parseRequest(trimmed);
    const data = res.data;
    const mc = String(data?.machine_code || '').trim();
    if (!mc) {
      MessagePlugin.warning('申请文件缺少 machine_code');
      return false;
    }
    form.machine_code = mc;
    if (data?.install_pub) form.install_pub = String(data.install_pub);
    if (data?.install_id) form.install_id = String(data.install_id);
    if (typeof data?.fp_version === 'number') form.machine_fp_version = data.fp_version;
    if (!form.customer && data?.hostname) form.customer = String(data.hostname);
    if (data?.integrity_ok === false) {
      MessagePlugin.warning('申请串完整性校验未通过，可能被篡改，请谨慎核对');
    } else {
      MessagePlugin.success(`已解析申请文件：${mc}`);
    }
    return true;
  } catch (err: any) {
    MessagePlugin.error(err?.message || '申请文件格式不正确');
    return false;
  }
}

/** 解析粘贴的申请文本。 */
async function parseRequestText() {
  await applyRequestText(requestText.value);
}

/**
 * 读取客户端上传的申请文件，填入机器码。
 * 文件本身不需要签名——签发端不信任文件内容，只把它当输入，
 * 最终授权仍由私钥签名保护。
 */
async function onRequestFile(e: Event) {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = '';
  if (!file) return;
  try {
    const text = await file.text();
    if (await applyRequestText(text)) {
      requestText.value = text;
    }
  } catch {
    MessagePlugin.error('读取申请文件失败');
  }
}

async function pickMachineCode() {
  try {
    const res = await licenseApi.getMachineCode();
    form.machine_code = res.data?.machine_code ?? '';
    MessagePlugin.success('已填入本机机器码');
  } catch (err: any) {
    MessagePlugin.error(err?.message || '获取机器码失败');
  }
}

async function pickMachineCodeTo(target: 'rebind') {
  try {
    const res = await licenseApi.getMachineCode();
    if (target === 'rebind') rebindMachine.value = res.data?.machine_code ?? '';
  } catch (err: any) {
    MessagePlugin.error(err?.message || '获取机器码失败');
  }
}

async function parseRebindRequest() {
  const text = rebindRequestText.value.trim();
  if (!text) {
    MessagePlugin.warning('请先粘贴新机器的申请文本');
    return;
  }
  try {
    const res = await licenseApi.parseRequest(text);
    const data = res.data;
    rebindMachine.value = String(data?.machine_code || '');
    rebindInstallPub.value = String(data?.install_pub || '');
    rebindInstallID.value = String(data?.install_id || '');
    rebindFPVersion.value = typeof data?.fp_version === 'number' ? data.fp_version : 0;
    MessagePlugin.success('已解析新机器申请');
  } catch (err: any) {
    MessagePlugin.error(err?.message || '解析申请失败');
  }
}

function buildQuotas(q: { ssl_proxy: number; tcps_proxy: number; live: number }) {
  const out: Record<string, number> = {};
  if (q.ssl_proxy > 0) out.ssl_proxy = q.ssl_proxy;
  if (q.tcps_proxy > 0) out.tcps_proxy = q.tcps_proxy;
  if (q.live > 0) out.live = q.live;
  return Object.keys(out).length ? out : undefined;
}

async function submitIssue() {
  if (!form.expires_at) {
    MessagePlugin.warning('请选择到期时间');
    return;
  }
  submitting.value = true;
  try {
    const req: IssueLicenseReq = {
      customer: form.customer || undefined,
      license_type: form.license_type,
      machine_code: form.machine_code || undefined,
      install_pub: form.install_pub || undefined,
      install_id: form.install_id || undefined,
      machine_fp_version: form.machine_fp_version || undefined,
      expires_at: new Date(form.expires_at).toISOString(),
      not_before: form.not_before ? new Date(form.not_before).toISOString() : null,
      grace_days: form.grace_days,
      max_users: form.max_users,
      max_services: form.max_services,
      authorized_modules: form.authorized_modules,
      issuer: form.issuer,
      service_quotas: buildQuotas(form.quotas),
    };
    const res = await licenseCenterApi.issue(req);
    resultKey.value = res.data.license_key;
    resultContent.value = res.data.content;
    issueVisible.value = false;
    resultVisible.value = true;
    await load();
  } catch (err: any) {
    MessagePlugin.error(err?.message || '签发失败');
  } finally {
    submitting.value = false;
  }
}

function downloadText(name: string, content: string) {
  const blob = new Blob([content], { type: 'application/json' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

function resultExt(): string {
  return resultContent.value.trim().startsWith('PLIC1.') ? '.plic' : '.lic';
}

function downloadResult() {
  downloadText(`${resultKey.value}${resultExt()}`, resultContent.value);
}

async function generateCRL() {
  try {
    const res = await licenseCenterApi.generateCRL();
    crlVersion.value = res.data?.document?.version || 0;
    crlContent.value = JSON.stringify(res.data, null, 2);
    crlVisible.value = true;
    MessagePlugin.success('CRL 已生成');
  } catch (err: any) {
    MessagePlugin.error(err?.message || '生成 CRL 失败');
  }
}

async function viewCRL() {
  try {
    const res = await licenseCenterApi.currentCRL();
    crlVersion.value = res.data?.document?.version || 0;
    crlContent.value = JSON.stringify(res.data, null, 2);
    crlVisible.value = true;
  } catch (err: any) {
    MessagePlugin.error(err?.message || 'CRL 不存在');
  }
}

function downloadCRLText() {
  downloadText(`license-crl-v${crlVersion.value}.json`, crlContent.value);
}

async function importResult() {
  try {
    const file = new File([resultContent.value], `${resultKey.value}${resultExt()}`, {
      type: 'application/json',
    });
    await licenseApi.importLicenseFile(file);
    MessagePlugin.success('已导入到本机');
  } catch (err: any) {
    MessagePlugin.error(err?.message || '导入失败');
  }
}

function openRenew(row: IssuedLicense) {
  activeRow.value = row;
  renewForm.expires_at = new Date(row.expires_at).getTime();
  renewForm.grace_days = row.grace_days;
  renewVisible.value = true;
}

async function submitRenew() {
  if (!activeRow.value || !renewForm.expires_at) {
    MessagePlugin.warning('请选择新的到期时间');
    return;
  }
  submitting.value = true;
  try {
    const res = await licenseCenterApi.renew(activeRow.value.license_key, {
      expires_at: new Date(renewForm.expires_at).toISOString(),
      grace_days: renewForm.grace_days,
    });
    resultKey.value = res.data.license_key;
    resultContent.value = res.data.content;
    renewVisible.value = false;
    resultVisible.value = true;
    await load();
  } catch (err: any) {
    MessagePlugin.error(err?.message || '续期失败');
  } finally {
    submitting.value = false;
  }
}

function openRebind(row: IssuedLicense) {
  activeRow.value = row;
  rebindMachine.value = row.machine_code || '';
  rebindRequestText.value = '';
  rebindInstallPub.value = '';
  rebindInstallID.value = '';
  rebindFPVersion.value = row.machine_fp_version ?? 0;
  rebindVisible.value = true;
}

async function submitRebind() {
  if (!activeRow.value || !rebindMachine.value.trim()) {
    MessagePlugin.warning('请填写新的机器码');
    return;
  }
  submitting.value = true;
  try {
    const res = await licenseCenterApi.rebind(
      activeRow.value.license_key,
      rebindMachine.value.trim(),
      rebindInstallPub.value || undefined,
      rebindInstallID.value || undefined,
      rebindFPVersion.value || undefined,
    );
    resultKey.value = res.data.license_key;
    resultContent.value = res.data.content;
    rebindVisible.value = false;
    resultVisible.value = true;
    await load();
  } catch (err: any) {
    MessagePlugin.error(err?.message || '换绑失败');
  } finally {
    submitting.value = false;
  }
}

function openQuotas(row: IssuedLicense) {
  activeRow.value = row;
  quotaForm.ssl_proxy = row.service_quotas?.ssl_proxy ?? 0;
  quotaForm.tcps_proxy = row.service_quotas?.tcps_proxy ?? 0;
  quotaForm.live = row.service_quotas?.live ?? 0;
  quotaForm.max_users = row.max_users ?? 0;
  quotaForm.max_services = row.max_services ?? 0;
  quotasVisible.value = true;
}

async function submitQuotas() {
  if (!activeRow.value) return;
  submitting.value = true;
  try {
    const req: LicenseQuotasReq = {
      service_quotas: buildQuotas(quotaForm),
      max_users: quotaForm.max_users,
      max_services: quotaForm.max_services,
    };
    const res = await licenseCenterApi.setQuotas(activeRow.value.license_key, req);
    resultKey.value = res.data.license_key;
    resultContent.value = res.data.content;
    quotasVisible.value = false;
    resultVisible.value = true;
    await load();
  } catch (err: any) {
    MessagePlugin.error(err?.message || '调整配额失败');
  } finally {
    submitting.value = false;
  }
}

function openRevoke(row: IssuedLicense) {
  activeRow.value = row;
  revokeReason.value = '';
  revokeVisible.value = true;
}

async function submitRevoke() {
  if (!activeRow.value) return;
  submitting.value = true;
  try {
    await licenseCenterApi.revoke(activeRow.value.license_key, revokeReason.value);
    MessagePlugin.success('已吊销');
    revokeVisible.value = false;
    await load();
  } catch (err: any) {
    MessagePlugin.error(err?.message || '吊销失败');
  } finally {
    submitting.value = false;
  }
}

function openDelete(row: IssuedLicense) {
  activeRow.value = row;
  deleteVisible.value = true;
}

async function submitDelete() {
  if (!activeRow.value) return;
  submitting.value = true;
  try {
    await licenseCenterApi.delete(activeRow.value.license_key);
    MessagePlugin.success('已删除');
    deleteVisible.value = false;
    await load();
  } catch (err: any) {
    MessagePlugin.error(err?.message || '删除失败');
  } finally {
    submitting.value = false;
  }
}

/** 查看/下载已签发文件：用续期接口按原到期时间重新签名，不改内容。 */
async function downloadLicense(row: IssuedLicense) {
  try {
    const res = await licenseCenterApi.renew(row.license_key, {
      expires_at: row.expires_at,
      grace_days: row.grace_days,
    });
    const content = String(res.data.content || '');
    const ext = content.trim().startsWith('PLIC1.') ? '.plic' : '.lic';
    downloadText(`${row.license_key}${ext}`, content);
  } catch (err: any) {
    MessagePlugin.error(err?.message || '生成文件失败');
  }
}

// Tag 等组件通过 columns 的 cell 渲染函数使用
onMounted(load);
</script>

<style scoped>
.muted {
  color: var(--td-text-color-placeholder);
  font-size: 13px;
}
</style>
