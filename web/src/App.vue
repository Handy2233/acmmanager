<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Activity, ChevronDown, KeyRound, Link2, LogOut, Moon, ShieldCheck, Sun } from '@lucide/vue'
import { useRoute, useRouter } from 'vue-router'
import { homeFor } from './router'
import { isAdmin, isCoach, isLeader, logout, restoreSession, user } from './api/client'
import { firstLetter, roles } from './shared/format'
import { teamName, version } from './shared/site'
import { notification, useAction } from './shared/state'
import SignIn from './features/session/SignIn.vue'
import PasswordForm from './features/session/PasswordForm.vue'
import Feedback from './components/Feedback.vue'
import Dialog from './components/Dialog.vue'

const router = useRouter()
const route = useRoute()
const ready = ref(false)
const { busy, error, run } = useAction()
const menu = ref(false)
const menuHost = ref<HTMLElement>()
const changeOpen = ref(false)
const dark = ref(false)
const themePreference = window.matchMedia('(prefers-color-scheme: dark)')
const tabs = typeof BroadcastChannel !== 'undefined' ? new BroadcastChannel('acm-auth') : null

function storedTheme() {
  try { return localStorage.getItem('acm-theme') } catch { return null }
}
function setTheme() {
  dark.value = storedTheme() ? storedTheme() === 'dark' : themePreference.matches
}
function switchTheme() {
  dark.value = !dark.value
  try { localStorage.setItem('acm-theme', dark.value ? 'dark' : 'light') }
  catch { /* Theme remains valid for the current tab. */ }
}
setTheme()
watch(dark, enabled => document.documentElement.classList.toggle('dark', enabled), { immediate: true })

async function bootstrap() {
  await run(async () => {
    await Promise.all([restoreSession(), router.isReady()])
    ready.value = true
  })
}
async function leave() {
  await run(async () => {
    await logout()
    await router.replace('/')
  })
}
function outsideMenu(event: Event) {
  if (!menuHost.value?.contains(event.target as Node)) menu.value = false
}
function onShow(event: PageTransitionEvent) {
  if (event.persisted) window.location.reload()
}
onMounted(() => {
  void bootstrap()
  if (tabs) tabs.onmessage = () => window.location.reload()
  themePreference.addEventListener('change', setTheme)
  document.addEventListener('pointerdown', outsideMenu)
  window.addEventListener('pageshow', onShow)
})
onUnmounted(() => {
  tabs?.close()
  themePreference.removeEventListener('change', setTheme)
  document.removeEventListener('pointerdown', outsideMenu)
  window.removeEventListener('pageshow', onShow)
})

watch(user, (next, previous) => {
  // Refresh only after explicit session changes. No identifiers, cookies or
  // CSRF tokens are shared between tabs.
  if (ready.value && next?.id !== previous?.id) tabs?.postMessage('session-changed')
  if (next) notification.value = ''
})
const navigation = computed(() => router.getRoutes().filter(item => {
  if (!user.value || !item.meta.title || !item.meta.roles?.includes(user.value.role)) return false
  if (item.meta.collectors) return false
  if (item.path === '/operations') return isAdmin.value
  return item.path !== '/accounts' || user.value.role === 'coach'
}))
const canViewCollectors = computed(() => isLeader.value || isCoach.value || isAdmin.value)
const allowed = computed(() => user.value && route.meta.roles?.includes(user.value.role) &&
  (!route.meta.collectors || canViewCollectors.value))
watch([user, () => route.fullPath, ready], () => {
  menu.value = false
  changeOpen.value = false
  if (ready.value && user.value && !allowed.value) void router.replace(homeFor(user.value.role))
  const title = allowed.value && !user.value?.mustChangePassword ? route.meta.title : '登录'
  document.title = `${title || '校队训练'} · ${teamName || 'ACM Manager'}`
}, { immediate: true })
</script>

<template>
  <div v-if="!ready" class="bootstrap">
    <Feedback :loading="busy" :error="error" @retry="bootstrap" />
  </div>
  <template v-else-if="!user || user.mustChangePassword">
    <button class="icon-button auth-theme" :aria-label="dark ? '切换到浅色' : '切换到深色'" @click="switchTheme">
      <Sun v-if="dark" /><Moon v-else />
    </button>
    <SignIn />
  </template>
  <template v-else-if="allowed">
    <header>
      <div class="container bar">
        <RouterLink class="brand" :to="homeFor(user.role)"><img src="/mark.svg" width="34" height="34" alt="">ACM Manager</RouterLink>
        <nav v-if="navigation.length" :class="{multi: navigation.length > 5}" aria-label="主导航">
          <RouterLink v-for="item in navigation" :key="item.path" :to="item.path" :class="{section:route.path.startsWith(item.path + '/')}">{{ item.meta.title }}</RouterLink>
        </nav>
        <div class="tools">
          <button class="icon-button" :aria-label="dark ? '切换到浅色' : '切换到深色'" :title="dark ? '切换到浅色' : '切换到深色'" @click="switchTheme">
            <Sun v-if="dark" /><Moon v-else />
          </button>
          <span class="separator"></span>
          <div ref="menuHost" class="profile" @keydown.esc="menu = false">
            <button class="profile-trigger" :aria-expanded="menu" aria-label="个人菜单" @click="menu = !menu">
              <span class="avatar">{{ firstLetter(user.displayName) }}</span>
              <strong>{{ user.displayName }}</strong>
              <span v-if="isLeader" class="tag info leader">组长</span>
              <ChevronDown />
            </button>
            <div v-if="menu" class="card profile-menu">
              <div class="identity"><strong>{{ user.displayName }}</strong><p class="hint">{{ roles[user.role] }}{{ isLeader ? ' · 组长' : '' }} · {{ user.code }}</p></div>
              <RouterLink v-if="!isAdmin" to="/accounts" @click="menu = false"><Link2 />平台账号</RouterLink>
              <RouterLink v-if="canViewCollectors" to="/collectors" @click="menu = false"><ShieldCheck />采集授权</RouterLink>
              <RouterLink v-if="user.role === 'coach'" to="/operations" @click="menu = false"><Activity />采集状态</RouterLink>
              <button @click="menu = false; changeOpen = true"><KeyRound />修改密码</button>
              <button :disabled="busy" @click="leave"><LogOut />退出登录</button>
              <p v-if="error" class="notice error" role="alert">{{ error }}</p>
            </div>
          </div>
        </div>
      </div>
    </header>
    <main :key="user.id" class="container">
      <RouterView :key="route.path" />
    </main>
    <footer class="container">
      <span>{{ teamName || 'ACM Manager' }} · {{ roles[user.role] }}工作台<span v-if="version"> · v{{ version }}</span></span>
      <span>时间均为北京时间</span>
    </footer>
    <Dialog v-if="changeOpen" title="修改密码" @close="changeOpen = false"><PasswordForm @close="changeOpen = false" /></Dialog>
  </template>
  <div v-if="notification" class="toast" role="status">{{ notification }}</div>
</template>

<style scoped>
.auth-theme { position: fixed; top: 15px; right: 18px }
.bootstrap { min-height: 100dvh; display: grid; place-items: center }
header { background: var(--header); border-bottom: 1px solid var(--line) }
.bar, .tools, .brand, nav, .profile-trigger, footer { display: flex; align-items: center }
.bar { min-height: 72px; gap: 45px }
.brand { gap: 10px; font-size: 20px; letter-spacing: -.75px; font-weight: 750; white-space: nowrap }
nav { align-items: stretch; align-self: stretch; gap: 27px; color: var(--secondary); font-weight: 500; min-width: 0; overflow-x: auto; scrollbar-width: thin }
nav a { display: flex; align-items:center; position: relative; white-space: nowrap; transition: color .15s }
nav a:hover { color: var(--chart) }
nav .router-link-active, nav .section { color: var(--green); font-weight: 650 }
nav .router-link-active::after, nav .section::after { content: ""; position: absolute; bottom: 0; left: 0; right: 0; height: 3px; background: var(--chart); border-radius: 3px 3px 0 0 }
nav a:focus-visible { outline-offset: -3px }
.tools { margin-left: auto; gap: 15px; flex: none }
.tools svg { width: 20px; height: 20px }
.separator { width: 1px; height: 21px; background: var(--line) }
.profile { position: relative }
.profile-trigger { gap: 8px }
.profile-trigger .lucide { width: 15px; color: var(--muted) }
.leader { padding: 2px 6px }
.profile-trigger strong { overflow: hidden; max-width: 110px; text-overflow: ellipsis; white-space: nowrap }
.profile-menu { width: 220px; position: absolute; right: 0; top: calc(100% + 13px); padding: 6px; box-shadow: var(--shadow-float); z-index: 5 }
.profile-menu button, .profile-menu a { display: flex; gap: 12px; align-items: center; padding: 11px 13px; border-radius: 9px; width: 100%; color: var(--secondary); font-size: 14px }
.profile-menu button:hover, .profile-menu a:hover { background: var(--hover); color: var(--green) }
.profile-menu .lucide { width: 17px }
.identity { border-bottom: 1px solid var(--faint); padding: 13px; margin-bottom: 4px }
.toast { background: #16372f; color: #f7fffd; padding: 12px 19px; border-radius: 10px; box-shadow: var(--shadow-float); position: fixed; bottom: max(24px, env(safe-area-inset-bottom)); left: 50%; transform: translateX(-50%); z-index: 9; width: max-content; max-width: calc(100% - 32px); text-align: center }
footer { justify-content: space-between; flex-wrap: wrap; gap: 6px; overflow-wrap: anywhere; padding: 21px 1px 28px; font-size: 12px; color: var(--muted) }
@media (max-width: 1160px) {
  .bar { gap: 28px }
  nav { gap: 16px }
  .tools { gap: 11px }
  .profile-trigger strong { max-width: 65px }
}
@media (max-width: 1030px) {
  .bar { min-height: 0; flex-wrap: wrap; gap: 0; justify-content: space-between; padding-top: 13px }
  .brand { font-size: 18px }
  .brand img { width: 30px; height: 30px }
  nav { width: 100%; order: 3; gap: 16px; height: 46px; margin-top: 5px; scrollbar-width: none }
  .profile-trigger strong { max-width: 100px }
}
@media (max-width: 640px) {
  .brand { gap: 7px; font-size: 16px; letter-spacing: -.45px }
  .tools { gap: 6px }
  .profile-trigger strong, .separator { display: none }
  .profile-trigger { gap: 4px }
  .avatar { width: 31px; height: 31px }
  nav { gap: 6px; justify-content: space-between; font-size: 13px; margin-top: 5px; height: 44px }
  nav.multi { display: grid; grid-template-columns: repeat(4,minmax(0,1fr)); height: auto; gap: 0 }
  nav.multi a { justify-content: center; min-height: 38px }
  nav.multi .router-link-active::after, nav.multi .section::after { left: 18%; right: 18% }
  footer { font-size: 11px }
}
</style>
