<template>
  <t-dialog
    v-model:visible="visible"
    :header="'导入 License'"
    :confirm-btn="null"
    :cancel-btn="null"
    :width="560"
    @close="handleClose"
  >
    <t-space direction="vertical" style="width: 100%">
      <t-textarea
        v-model="formData.text"
        :autosize="{ minRows: 8, maxRows: 16 }"
        placeholder="粘贴 License 文本，或选择文件后自动填入"
      />
      <t-upload
        :auto-upload="false"
        :files="uploadFiles"
        :max="1"
        accept=".plic,.lic,.json,.txt"
        @change="handleFileChange"
        @remove="handleFileRemove"
      >
        <t-button variant="outline">选择文件上传</t-button>
      </t-upload>
    </t-space>
    <template #footer>
      <t-space>
        <t-button @click="handleClose">取消</t-button>
        <t-button theme="primary" :loading="submitting" @click="handleSubmit">确定</t-button>
      </t-space>
    </template>
  </t-dialog>
</template>
<script setup lang="ts">
import { ref, reactive, computed } from 'vue';
import { MessagePlugin, type UploadFile } from 'tdesign-vue-next';
import { licenseApi } from '@/api/license';

const props = defineProps<{ visible: boolean }>();
const emit = defineEmits(['update:visible', 'success']);

const submitting = ref(false);
const uploadFiles = ref<UploadFile[]>([]);
const formData = reactive({
  text: '',
  file: null as File | null,
});

const visible = computed({
  get: () => props.visible,
  set: (val) => emit('update:visible', val),
});

// 上传文件后自动把内容读进文本框；用户可再手动改/粘贴（输入与上传二选一，最终以文本框为准）。
function handleFileChange(files: UploadFile[]) {
  const file = files?.[0]?.raw as File | undefined;
  if (!file) return;
  formData.file = file;
  const reader = new FileReader();
  reader.onload = () => {
    const content = String(reader.result || '').trim();
    if (content) {
      formData.text = content;
      uploadFiles.value = files;
      MessagePlugin.success('已读取文件内容，可直接点击确定导入');
    }
  };
  reader.readAsText(file);
}

function handleFileRemove() {
  formData.file = null;
  uploadFiles.value = [];
}

function handleClose() {
  visible.value = false;
}

async function handleSubmit() {
  const text = formData.text.trim();
  if (!text) {
    MessagePlugin.warning('请输入 License 文本或选择文件');
    return;
  }
  submitting.value = true;
  try {
    await licenseApi.importLicenseText(text);
    MessagePlugin.success('导入成功');
    emit('success');
    handleClose();
  } catch (error: any) {
    MessagePlugin.error(error.message || '导入失败');
  } finally {
    submitting.value = false;
  }
}
</script>