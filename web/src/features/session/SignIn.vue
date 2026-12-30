<script setup lang="ts">
import { ref } from 'vue'
import { ArrowRight, Eye, EyeOff, LockKeyhole, UserRound } from '@lucide/vue'
import { login, logout, user } from '../../api/client'
import { teamName } from '../../shared/site'
import { useAction } from '../../shared/state'
import PasswordForm from './PasswordForm.vue'

const code = ref('')
const password = ref('')
const revealed = ref(false)
const { busy, error, run } = useAction()

function signIn() {
  void run(async () => {
    if (!code.value.trim()) throw new Error('请输入队内编号。')
    await login(code.value.trim(), password.value)
    password.value = ''
    revealed.value = false
  })
}
</script>

<template>
  <main class="signin-page">
    <article class="card signin">
      <section class="signin-hero" aria-label="ACM Manager 校队训练与评估系统">
        <div class="product-name">
          <img src="/mark.svg" width="38" height="38" alt="">
          ACM Manager
        </div>
        <p>{{ teamName || '校队训练与评估系统' }}</p>
        <svg class="graph" viewBox="0 0 436 320" fill="none" aria-hidden="true">
          <defs>
            <pattern id="dots" width="23" height="23" patternUnits="userSpaceOnUse">
              <circle cx="2" cy="2" r="1" fill="#bbecdf" opacity=".2" />
            </pattern>
            <linearGradient id="path" x1="0" x2="1">
              <stop stop-color="#bcede1" stop-opacity=".35"/>
              <stop offset=".5" stop-color="#6be4bc"/>
              <stop offset="1" stop-color="#d5ffec"/>
            </linearGradient>
          </defs>
          <rect width="436" height="320" fill="url(#dots)" />
          <g stroke="#98c5bf" opacity=".32" stroke-width="1.6">
            <path d="M-22 180 79 150 170 51 210 205 342 118 466 178M0 313 79 150 210 205 310 295 342 118 325 -24M210 205 25 370M310 295 455 255M170 51 342 118" />
            <path d="M-22 180 210 205M170 51 107 -47 79 150 310 295" stroke-dasharray="4 6" />
          </g>
          <path d="M-22 300 79 150 210 205 342 118 455 48" stroke="url(#path)" stroke-width="3" />
          <g v-for="(node, i) in [[79, 150], [170, 51], [210, 205], [310, 295], [342, 118]]" :key="i"
            :transform="`translate(${node[0]},${node[1]})`">
            <circle v-if="i === 4" r="36" fill="#85edc6" opacity=".16" />
            <circle r="20" :fill="i === 4 ? '#8aefd0' : '#184944'" :stroke="i % 2 ? '#47807b' : '#6fdbc1'" stroke-width="1.8" />
            <text text-anchor="middle" y="6" :fill="i === 4 ? '#03332d' : '#daffef'" font-size="16" font-weight="bold">{{ 'ABCDE'[i] }}</text>
          </g>
        </svg>
      </section>
      <section class="signin-form">
        <template v-if="user?.mustChangePassword">
          <h1>设置新密码</h1>
          <p class="hint">{{ user.displayName }}，请先修改初始密码。</p>
          <PasswordForm />
          <button class="text-button" type="button" :disabled="busy" @click="run(logout)">退出登录</button>
          <p v-if="error" class="error" role="alert">{{ error }}</p>
        </template>
        <template v-else>
          <h1>登录训练工作台</h1>
          <p class="hint">使用校队分配的编号和密码登录。</p>
          <form class="flow" @submit.prevent="signIn">
            <label class="field">
              <span>队内编号</span>
              <span class="input-icon"><UserRound />
                <input v-model.trim="code" required maxlength="100" autocomplete="username" placeholder="输入队内编号">
              </span>
            </label>
            <label class="field">
              <span>密码</span>
              <span class="input-icon"><LockKeyhole />
                <input v-model="password" required :type="revealed ? 'text' : 'password'" autocomplete="current-password" placeholder="输入登录密码">
                <button type="button" class="icon-button" :aria-label="revealed ? '隐藏密码' : '显示密码'" @click.prevent="revealed = !revealed">
                  <EyeOff v-if="revealed" /><Eye v-else />
                </button>
              </span>
            </label>
            <div v-if="error" class="notice error" role="alert">{{ error }}</div>
            <button class="button main" :disabled="busy">{{ busy ? '正在登录' : '登录' }} <ArrowRight /></button>
          </form>
          <p class="hint account-help">忘记密码时，请联系教练或系统管理员重置。</p>
        </template>
      </section>
    </article>
  </main>
</template>

<style scoped>
.signin-page { min-height: 100dvh; display: grid; align-items: center; padding: 54px 20px; background: radial-gradient(ellipse at 15% 60%,color-mix(in srgb, var(--mint) 55%, transparent),transparent 61%) }
.signin { width: min(920px, 100%); margin: auto; display: grid; grid-template-columns: 1fr 1.15fr; overflow: hidden; box-shadow: 0 16px 60px rgb(23 60 50 / 8%); border-radius: 22px }
.signin-hero { position: relative; overflow: hidden; background: linear-gradient(135deg,#0a3333,#0f5349); padding: 52px 42px; min-height: 478px }
.signin-hero p { margin-top: 16px; color: #cce2dd; font-size: 15px; letter-spacing: 1.5px }
.product-name { display: flex; align-items: center; gap: 12px; color: white; font-size: 26px; font-weight: 700; letter-spacing: -.85px }
.signin-hero p { overflow-wrap: anywhere; position: relative; z-index: 1 }
.graph { position: absolute; bottom: 0; left: 0; width: 100%; mask-image: linear-gradient(to bottom, transparent, black 23%) }
.signin-form { padding: 54px 13%; margin: auto 0; min-width: 0 }
h1 { font-size: 24px }
h1 + p { margin-top: 8px; font-size: 14px }
form { margin-top: 27px; gap: 19px }
:deep(.button.main) { min-height: 44px; font-size: 15px; margin-top: 3px }
.text-button { margin: 15px auto 0 }
.input-icon { display: flex; align-items: center; position: relative }
.input-icon .icon-button { position: absolute; right: 6px }
.input-icon > .lucide { width: 17px; position: absolute; left: 13px; color: var(--muted) }
.field .input-icon input { padding: 12px 42px }
.account-help { text-align: center; margin-top: 19px; font-size: 12px }
@media(max-width:820px) {
  .signin-form { padding-inline: 9% }
  .signin-hero { padding-inline: 28px }
  .product-name { font-size: 23px }
}
@media(max-width:680px) {
  .signin-page { padding: 60px 16px 32px }
  .signin { display: block; max-width: 430px }
  .signin-hero { padding: 27px 24px; min-height: 0 }
  .signin-hero p { font-size: 12px; margin-top: 7px }
  .product-name { font-size: 20px; gap: 8px }
  .product-name img { width: 31px; height: 31px }
  .graph { width: 48%; right: -15%; left: auto; mask-image: linear-gradient(to right,transparent,black 70%) }
  .signin-form { padding: 28px 24px }
  .signin-form h1 { font-size: 21px }
}
</style>
