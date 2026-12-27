import { createRouter, createWebHashHistory } from 'vue-router'
import type { Role } from './api/types'

declare module 'vue-router' {
  interface RouteMeta {
    roles?: Role[]
    title?: string
  }
}

export const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/', redirect: '/contests' },
    { path: '/contests', component: () => import('./features/contests/ContestsPage.vue'), meta: { roles: ['coach', 'member'], title: '训练赛' } },
    { path: '/contests/:id(\\d+)', component: () => import('./features/contests/ContestDetailPage.vue'), meta: { roles: ['coach', 'member'] } },
    { path: '/training', component: () => import('./features/training/TrainingPage.vue'), meta: { roles: ['coach', 'member'], title: '日常训练' } },
    { path: '/members', component: () => import('./features/members/MembersPage.vue'), meta: { roles: ['coach', 'admin'], title: '成员管理' } },
    { path: '/accounts', component: () => import('./features/accounts/AccountsPage.vue'), meta: { roles: ['coach', 'member'], title: '平台账号' } },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
  scrollBehavior: () => ({ top: 0 }),
})

export function homeFor(role: Role): string {
  return role === 'admin' ? '/members' : '/contests'
}
