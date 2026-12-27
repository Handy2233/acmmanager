<script setup lang="ts">
import { ref } from 'vue'
import { changePassword } from '../../api/client'
import { useAction, notify } from '../../shared/state'
import { checkPassword } from '../../shared/format'

const currentPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const { busy, error, run } = useAction()
const emit = defineEmits<{ close: [] }>()
async function save() {
  await run(async () => {
    checkPassword(newPassword.value)
    if (newPassword.value !== confirmPassword.value) throw new Error('两次输入的新密码不一致。')
    if (newPassword.value === currentPassword.value) throw new Error('请选择与当前密码不同的新密码。')
    await changePassword(currentPassword.value, newPassword.value)
    notify('密码已更新，请重新登录。')
    emit('close')
  })
}
</script>

<template>
  <form class="flow" @submit.prevent="save">
    <label class="field">
      <span>当前密码</span>
      <input v-model="currentPassword" type="password" autocomplete="current-password" required>
    </label>
    <label class="field">
      <span>新密码</span>
      <input v-model="newPassword" type="password" placeholder="10 至 72 字节" autocomplete="new-password" required>
    </label>
    <label class="field">
      <span>确认新密码</span>
      <input v-model="confirmPassword" type="password" autocomplete="new-password" required>
    </label>
    <p class="hint">保存后，所有设备都需要重新登录。</p>
    <div v-if="error" role="alert" class="notice error">{{ error }}</div>
    <button class="button main" :disabled="busy">{{ busy ? '正在保存' : '保存新密码' }}</button>
  </form>
</template>
