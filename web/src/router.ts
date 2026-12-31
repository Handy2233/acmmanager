import { createRouter, createWebHashHistory } from 'vue-router'
import type { Role } from './api/types'
import PasswordForm from './features/session/PasswordForm.vue'

declare module 'vue-router' {
  interface RouteMeta {
    roles?: Role[]
    title?: string
    collectors?: boolean
    menuOnly?: boolean
  }
}

export const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/', redirect: '/overview' },
    { path: '/overview', component: () => import('./features/evaluation/DashboardPage.vue'), meta: { roles: ['coach', 'member'], title: '总览' } },
    { path: '/contests', component: () => import('./features/contests/ContestsPage.vue'), meta: { roles: ['coach', 'member'], title: '训练赛' } },
    { path: '/contests/:id(\\d+)', component: () => import('./features/contests/ContestDetailPage.vue'), meta: { roles: ['coach', 'member'] } },
    { path: '/training', component: () => import('./features/training/TrainingPage.vue'), meta: { roles: ['coach', 'member'], title: '日常训练' } },
    { path: '/evaluation', component: () => import('./features/evaluation/EvaluationPage.vue'), meta: { roles: ['coach', 'member'], title: '训练评估' } },
    { path: '/selections', component: () => import('./features/selection/SelectionPage.vue'), meta: { roles: ['coach'], title: '选拔组队' } },
    { path: '/reports', component: () => import('./features/reports/ReportsPage.vue'), meta: { roles: ['coach', 'member'], title: '训练档案' } },
    { path: '/reports/:id(\\d+)', component: () => import('./features/reports/ReportDetailsPage.vue'), meta: { roles: ['coach', 'member'] } },
    { path: '/members', component: () => import('./features/members/MembersPage.vue'), meta: { roles: ['coach', 'admin'], title: '成员管理' } },
    {
      path: '/settings', component: () => import('./features/settings/AccountSettings.vue'),
      meta: { roles: ['coach', 'member', 'admin'], title: '账号设置', menuOnly: true },
      children: [
        { path: '', component: () => import('./features/settings/QQSettings.vue') },
        { path: 'accounts', name: 'settings-accounts', component: () => import('./features/accounts/AccountsPage.vue'), meta: { roles: ['coach', 'member'] } },
        { path: 'password', name: 'settings-password', component: PasswordForm },
      ],
    },
    { path: '/accounts', redirect: '/settings/accounts' },
    {
      path: '/settings/accounts/luogu-extension', name: 'luogu-extension',
      component: () => import('./features/accounts/ExtensionGuide.vue'),
      meta: { roles: ['coach', 'member'], title: '洛谷插件侧载教程', menuOnly: true },
    },
    { path: '/operations', component: () => import('./features/operations/SyncStatusPage.vue'), meta: { roles: ['coach','admin'], title: '采集状态' } },
    { path: '/collectors', component: () => import('./features/operations/CollectorsPage.vue'), meta: { roles:['member','coach','admin'], title:'采集授权', collectors:true } },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
  scrollBehavior: () => ({ top: 0 }),
})

export function homeFor(role: Role): string {
  return role === 'admin' ? '/members' : '/overview'
}
