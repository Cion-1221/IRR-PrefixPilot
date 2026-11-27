// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

import { createRouter, createWebHistory } from 'vue-router'
import { useAuth } from '../composables/useAuth'
import LoginView from '../views/LoginView.vue'
import AppLayout from '../views/AppLayout.vue'
import DashboardView from '../views/DashboardView.vue'
import InfrastructureView from '../views/InfrastructureView.vue'
import CustomersView from '../views/CustomersView.vue'
import PeersView from '../views/PeersView.vue'
import DiffApprovalView from '../views/DiffApprovalView.vue'
import RouterHistoryView from '../views/RouterHistoryView.vue'
import SystemLogsView from '../views/SystemLogsView.vue'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/login',
      name: 'login',
      component: LoginView,
    },
    {
      path: '/',
      component: AppLayout,
      children: [
        { path: '', redirect: '/dashboard' },
        { path: 'dashboard', name: 'dashboard', component: DashboardView },
        { path: 'infrastructure', name: 'infrastructure', component: InfrastructureView },
        { path: 'customers', name: 'customers', component: CustomersView },
        { path: 'peers', name: 'peers', component: PeersView },
        { path: 'diff-console', name: 'diff-console', component: DiffApprovalView },
        { path: 'router-history', name: 'router-history', component: RouterHistoryView },
        { path: 'system', name: 'system', component: SystemLogsView },
      ],
    },
  ],
})

router.beforeEach((to) => {
  const { isAuthenticated } = useAuth()
  if (to.name !== 'login' && !isAuthenticated.value) {
    return { name: 'login' }
  }
  if (to.name === 'login' && isAuthenticated.value) {
    return { name: 'dashboard' }
  }
  return true
})
