<script setup lang="ts">
import { computed, ref } from 'vue'
import { Image, RefreshCw } from '@lucide/vue'
import { ApiError, get, put, remove, updateAvatarVersion } from '../../api/client'
import Dialog from '../../components/Dialog.vue'
import Feedback from '../../components/Feedback.vue'
import { notify, useAction, useResource } from '../../shared/state'

interface Binding {
  qq: string
  avatarVersion: string
}
const url = '/me/qq'
const { data, loading, error, reload } = useResource(async signal => {
  const binding = await get<Binding>(url, signal)
  if (!signal.aborted) updateAvatarVersion(binding.avatarVersion)
  return binding
})
const { busy, error: saveError, run } = useAction()
const editing = ref(false)
const removing = ref(false)
const number = ref('')
const warning = ref('')
const masked = computed(() => data.value?.qq.replace(/^(\d{2})\d+(\d{2})$/, '$1••••$2'))

function edit(active: boolean) {
  editing.value = active
  number.value = ''
  saveError.value = ''
}

function save(refresh = false) {
  void run(async () => {
    const qq = refresh ? data.value?.qq : number.value.trim()
    if (!qq || !/^[1-9]\d{4,10}$/.test(qq)) throw new Error('请输入 5 至 11 位 QQ 号，首位不能为 0。')
    warning.value = ''
    try {
      const result = await put<Binding & { avatarUpdated: boolean }>(url, { qq })
      updateAvatarVersion(result.avatarVersion)
      data.value = result
      edit(false)
      if (result.avatarUpdated) notify(refresh ? 'QQ 头像已更新' : '已绑定 QQ 并更新头像')
      else if (result.avatarVersion) warning.value = '暂时无法获取新头像，已保留上次的头像。'
    } catch (e) {
      if (!(e instanceof ApiError) || e.status !== 409) throw e
      edit(false)
      await reload()
      warning.value = '绑定信息已发生变化，请核对后再操作。'
    }
  })
}

function unbind() {
  void run(async () => {
    await remove(url)
    updateAvatarVersion('')
    data.value = { qq: '', avatarVersion: '' }
    removing.value = false
    warning.value = ''
    edit(false)
    notify('已解绑 QQ，头像已恢复为姓名首字')
  })
}
</script>

<template>
  <div class="qq-settings">
    <div class="card-head">
      <h2><Image class="green" />QQ 账号</h2>
      <span v-if="data" class="tag" :class="{ ok: data.qq }">{{ data.qq ? '已绑定' : '未绑定' }}</span>
    </div>
    <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="reload" />
    <div v-else-if="data" class="flow pad-bottom">
      <p class="hint">绑定后自动使用 QQ 头像。QQ 号仅本人可见，不用于登录。</p>
      <form v-if="!data.qq || editing" class="flow" novalidate @submit.prevent="save()">
        <label class="field">
          <span>{{ editing ? '新 QQ 号' : 'QQ 号' }}</span>
          <input v-model="number" type="text" :disabled="busy" required inputmode="numeric"
            autocomplete="off" placeholder="请输入本人 QQ 号" aria-describedby="qq-privacy" @input="saveError = ''">
        </label>
        <p class="mini" id="qq-privacy">校队服务会向腾讯查询该号码的公开头像，并将头像保存在校队服务器。</p>
        <div class="row">
          <button class="button main" :disabled="busy">{{ busy ? '正在获取头像…' : editing ? '确认换绑' : '绑定并获取头像' }}</button>
          <button v-if="editing" type="button" class="button" :disabled="busy" @click="edit(false)">取消</button>
        </div>
      </form>
      <template v-else>
        <div class="binding row between">
          <div><span class="mini">已绑定 QQ 号</span><strong>{{ masked }}</strong></div>
          <button class="button" :disabled="busy" @click="save(true)">
            <RefreshCw />{{ busy && !removing ? '正在获取…' : data.avatarVersion ? '刷新头像' : '重试获取头像' }}
          </button>
        </div>
        <p v-if="!data.avatarVersion" class="notice warn">QQ 号已保存，暂未获取到头像。请核对号码或稍后重试。</p>
        <div class="row">
          <button class="text-button" :disabled="busy" @click="edit(true)">换绑 QQ</button>
          <button class="text-button danger" :disabled="busy" @click="saveError = ''; removing = true">解除绑定</button>
        </div>
      </template>
      <p v-if="warning" role="status" class="notice warn">{{ warning }}</p>
      <p v-if="saveError && !removing" role="alert" class="notice error">{{ saveError }}</p>
    </div>
    <Dialog v-if="removing" title="解除 QQ 绑定" :busy="busy" @close="removing = false; saveError = ''">
      <div class="flow">
        <p>解除绑定后，校队会删除保存的 QQ 号和头像，恢复显示姓名首字。平台账号和训练记录不受影响。</p>
        <p v-if="saveError" role="alert" class="notice error">{{ saveError }}</p>
        <div class="actions">
          <button class="button" :disabled="busy" @click="removing = false; saveError = ''">取消</button>
          <button class="button danger" :disabled="busy" @click="unbind">确认解绑</button>
        </div>
      </div>
    </Dialog>
  </div>
</template>

<style scoped>
.binding { padding: 15px 17px; border-radius: 10px; background: var(--soft) }
.binding strong { display: block; font-size: 17px; letter-spacing: 1px; margin-top: 2px }
.text-button.danger { margin-left: 10px }
</style>
