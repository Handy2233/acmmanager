<script setup lang="ts">
import { useRoute } from 'vue-router'
import { KeyRound, Link2, UserRound } from '@lucide/vue'
import { isAdmin, isLeader, user } from '../../api/client'
import MemberAvatar from '../../components/MemberAvatar.vue'
import { roles } from '../../shared/format'

const route = useRoute()
</script>

<template>
  <div v-if="user" class="settings" :class="{ personal: route.name !== 'settings-accounts' }">
    <div class="page-head">
      <h1>账号设置</h1>
      <nav aria-label="账号设置" class="card tabs">
        <RouterLink to="/settings"><UserRound />个人资料</RouterLink>
        <RouterLink v-if="!isAdmin" to="/settings/accounts"><Link2 />平台账号</RouterLink>
        <RouterLink to="/settings/password"><KeyRound />修改密码</RouterLink>
      </nav>
    </div>
    <RouterView v-if="route.name === 'settings-accounts'" />
    <div v-else class="profile-layout">
      <aside class="card identity">
        <MemberAvatar class="portrait" :member="user" />
        <div class="profile-name">
          <h2>{{ user.displayName }}</h2>
          <span class="tag ok">{{ roles[user.role] }}{{ isLeader ? ' · 组长' : '' }}</span>
        </div>
        <dl>
          <div><dt>队内编号</dt><dd>{{ user.code }}</dd></div>
          <div><dt>头像来源</dt><dd>{{ user.avatarVersion ? 'QQ 头像' : '姓名首字' }}</dd></div>
        </dl>
      </aside>
      <section class="card panel">
        <h2 v-if="route.name === 'settings-password'" class="card-head"><KeyRound class="green" />修改密码</h2>
        <RouterView />
      </section>
    </div>
  </div>
</template>

<style scoped>
.personal { max-width: 940px; margin-inline: auto }
.tabs { gap: 2px; padding: 4px; border-radius: 12px }
.tabs a { display: flex; align-items: center; gap: 7px; font-weight: 550 }
.tabs a.router-link-exact-active { color: var(--green); background: var(--mint) }
.tabs a .lucide { width: 16px; height: 16px }
.profile-layout { display: grid; grid-template-columns: minmax(240px, 30%) minmax(0, 1fr); align-items: start; gap: 20px }
.identity { padding: 26px var(--gutter) 20px; text-align: center; background: linear-gradient(var(--hover), var(--card) 65%) }
.portrait { width: 88px; height: 88px; margin: auto; font-size: 34px; box-shadow: 0 0 0 4px var(--card), 0 0 0 5px var(--line) }
.profile-name { min-width: 0; margin: 17px 0 20px }
.profile-name h2 { font-size: 20px; margin-bottom: 7px }
dl { display: grid; gap: 10px; border-top: 1px solid var(--line); margin: 0; padding-top: 16px; font-size: 13px }
dl div { display: flex; gap: 16px; justify-content: space-between }
dt { flex: none; color: var(--muted) }
dd { margin: 0; text-align: right; font-weight: 550 }
.panel > h2 { justify-content: flex-start }
.panel > :deep(form) { padding: 0 var(--gutter) var(--gutter) }
.panel > :deep(form .button) { justify-self: start }
@media (max-width: 740px) {
  .profile-layout { grid-template-columns: minmax(0, 1fr); gap: 14px }
  .identity { display: grid; grid-template-columns: 56px minmax(0, 1fr); gap: 16px; align-items: center; padding: 18px var(--gutter) }
  .portrait { width: 54px; height: 54px; font-size: 22px }
  .profile-name { text-align: left; margin: 0 }
  .profile-name h2 { font-size: 17px; margin-bottom: 3px }
  dl { grid-column: 1/-1; padding-top: 12px }
}
@media (max-width: 580px) {
  .tabs { width: 100%; flex-wrap: nowrap }
  .tabs a { justify-content: center; flex: 1; padding-inline: 3px; white-space: nowrap }
  .tabs a .lucide { display: none }
}
</style>
