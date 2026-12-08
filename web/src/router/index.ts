// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

import { createRouter, createWebHistory } from 'vue-router'
import { useAuth } from '../composables/useAuth'
import LoginView from '../views/LoginView.vue'
import AppLayout from '../views/AppLayout.vue'
import DashboardView from '../views/DashboardView.vue'
import InfrastructureView from '../views/InfrastructureView.vue'
import CustomersView from '../views/CustomersView.vue'
import IRRPoliciesView from '../views/IRRPoliciesView.vue'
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
        { path: 'infrastructure', redirect: '/routers' },
        { path: 'routers', name: 'routers', component: InfrastructureView, meta: { tab: 'routers' } },
        {
          path: 'routers/logical-systems',
          name: 'router-logical-systems',
          component: InfrastructureView,
          meta: { tab: 'lsys' },
        },
        {
          path: 'routers/routing-instances',
          name: 'router-routing-instances',
          component: InfrastructureView,
          meta: { tab: 'vrs' },
        },
        {
          path: 'routers/communities',
          name: 'router-communities',
          component: InfrastructureView,
          meta: { tab: 'communities' },
        },
        {
          path: 'routers/product-profiles',
          name: 'router-product-profiles',
          component: InfrastructureView,
          meta: { tab: 'profiles' },
        },
        // Backward-compatible redirects
        { path: 'logical-systems', redirect: '/routers/logical-systems' },
        { path: 'routing-instances', redirect: '/routers/routing-instances' },
        { path: 'communities', redirect: '/routers/communities' },
        { path: 'product-profiles', redirect: '/routers/product-profiles' },
        { path: 'customers', name: 'customers', component: CustomersView },
        { path: 'irr', name: 'irr-policies', component: IRRPoliciesView },
        { path: 'peers', name: 'peers', component: PeersView },
        { path: 'diff-console', name: 'diff-console', component: DiffApprovalView },
        { path: 'router-history', name: 'router-history', component: RouterHistoryView },
        { path: 'system', redirect: '/system/settings' },
        {
          path: 'system/settings',
          name: 'system-settings',
          component: SystemLogsView,
          meta: { tab: 'settings' },
        },
        {
          path: 'system/logs',
          name: 'system-logs',
          component: SystemLogsView,
          meta: { tab: 'logs' },
        },
        {
          path: 'system/audit',
          name: 'system-audit',
          component: SystemLogsView,
          meta: { tab: 'audit' },
        },
        {
          path: 'system/users',
          name: 'system-users',
          component: SystemLogsView,
          meta: { tab: 'users' },
        },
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
