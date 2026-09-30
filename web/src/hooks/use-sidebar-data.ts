/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery } from '@tanstack/react-query'
import {
  Activity,
  Box,
  ClipboardList,
  CreditCard,
  Cpu,
  FileText,
  FlaskConical,
  Globe,
  Key,
  LayoutDashboard,
  ListTodo,
  MessageSquare,
  PlugZap,
  Radio,
  ServerCog,
  Settings,
  ShieldCheck,
  Ticket,
  User,
  Users,
  Wallet,
} from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import type { SidebarData } from '@/components/layout/types'
import { getSupportUnreadCount } from '@/features/support/api'
import { useVirtualModelAnomalies } from '@/features/virtual-models/hooks/use-virtual-model-anomalies'
import { getCustomTabIcon, parseCustomTabs } from '@/lib/custom-tabs'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { useStatus } from './use-status'

/**
 * Root navigation groups for the application sidebar.
 *
 * These are shown when the URL does not match any nested sidebar view
 * registered in `layout/lib/sidebar-view-registry.ts`.
 */
export function useSidebarData(): SidebarData {
  const { t } = useTranslation()
  const { status } = useStatus()
  const user = useAuthStore((state) => state.auth.user)
  const isAdmin = (user?.role ?? ROLE.GUEST) >= ROLE.ADMIN
  const supportEnabled = status !== null && status.support_enabled !== false
  // 用户自建上游总开关：关闭时隐藏"上游模型"入口（默认开启，状态未加载前不闪烁隐藏）喵。
  const userUpstreamEnabled = status?.user_upstream_enabled !== false
  const supportUnreadQuery = useQuery({
    queryKey: ['support-unread', user?.id, isAdmin],
    queryFn: getSupportUnreadCount,
    enabled: status !== null && Boolean(user?.id) && supportEnabled,
    refetchInterval: 5000,
    refetchIntervalInBackground: false,
    staleTime: 0,
    retry: false,
  })
  const supportUnreadCount = supportUnreadQuery.data?.data?.count || 0
  // 虚拟模型候选被动变化未读数：有未读异常时给侧边栏菜单项亮红点喵。
  const { hasUnread: virtualModelAnomalyHasUnread } = useVirtualModelAnomalies()

  const customTabs = useMemo(
    () => parseCustomTabs(status?.custom_tabs),
    [status?.custom_tabs]
  )

  return useMemo(() => {
    const toNavItem = (tab: (typeof customTabs)[number]) => ({
      title: tab.label,
      url: tab.external ? tab.url : `/custom-tab/${tab.id}`,
      icon: getCustomTabIcon(tab.icon),
      external: tab.external,
    })

    return {
      navGroups: [
        {
          id: 'chat',
          title: t('Chat'),
          items: [
            {
              title: t('Playground'),
              url: '/playground',
              icon: FlaskConical,
            },
            {
              title: t('Chat'),
              icon: MessageSquare,
              type: 'chat-presets',
            },
            ...customTabs
              .filter((tab) => tab.category === 'chat')
              .map(toNavItem),
          ],
        },
        {
          id: 'general',
          title: t('General'),
          items: [
            {
              title: t('Overview'),
              url: '/dashboard/overview',
              icon: Activity,
            },
            {
              title: t('Status Check'),
              url: '/status',
              icon: Cpu,
            },
            {
              title: t('Dashboard'),
              url: '/dashboard/models',
              icon: LayoutDashboard,
            },
            {
              title: t('API Keys'),
              url: '/keys',
              icon: Key,
            },
            {
              title: t('Virtual Models'),
              url: '/virtual-models',
              icon: Radio,
              dot: virtualModelAnomalyHasUnread,
            },
            ...(userUpstreamEnabled
              ? [
                  {
                    title: t('Upstream Models'),
                    url: '/upstream-models',
                    icon: Globe,
                  },
                ]
              : []),
            {
              title: t('Usage Logs'),
              url: '/usage-logs/common',
              icon: FileText,
            },
            // 审计日志入口（上游引入）：管理操作留痕页面，路由 /usage-logs/audit 由路由树提供喵。
            {
              title: t('Audit Logs'),
              url: '/usage-logs/audit',
              icon: ClipboardList,
            },
            {
              title: t('Task Logs'),
              url: '/usage-logs/task',
              activeUrls: ['/usage-logs/drawing'],
              configUrls: ['/usage-logs/drawing', '/usage-logs/task'],
              icon: ListTodo,
            },
            ...customTabs
              .filter((tab) => tab.category === 'general')
              .map(toNavItem),
          ],
        },
        {
          id: 'personal',
          title: t('Personal'),
          items: [
            {
              title: t('Wallet'),
              url: '/wallet',
              icon: Wallet,
            },
            ...(supportEnabled
              ? [
                  {
                    title: t('Support'),
                    url: '/support',
                    icon: MessageSquare,
                    badge:
                      supportUnreadCount > 0
                        ? String(supportUnreadCount)
                        : undefined,
                  },
                ]
              : []),
            {
              title: t('Profile'),
              url: '/profile',
              icon: User,
            },
            // 安全与访问入口（上游引入）：登录设备、密钥等安全设置页，路由 /security 由路由树提供喵。
            {
              title: t('Security & Access'),
              url: '/security',
              icon: ShieldCheck,
            },
            ...customTabs
              .filter((tab) => tab.category === 'personal')
              .map(toNavItem),
          ],
        },
        {
          id: 'admin',
          title: t('Admin'),
          items: [
            {
              title: t('Channels'),
              url: '/channels',
              icon: Radio,
            },
            {
              title: t('Models'),
              url: '/models/metadata',
              icon: Box,
            },
            {
              title: t('Users'),
              url: '/users',
              icon: Users,
            },
            {
              title: t('Redemption Codes'),
              url: '/redemption-codes',
              icon: Ticket,
            },
            {
              title: t('Subscriptions'),
              url: '/subscriptions',
              icon: CreditCard,
            },
            {
              title: t('Task Plugins'),
              url: '/task-plugins',
              icon: PlugZap,
              requiredRole: ROLE.SUPER_ADMIN,
            },
            {
              title: t('System Info'),
              url: '/system-info',
              icon: ServerCog,
              requiredRole: ROLE.SUPER_ADMIN,
            },
            {
              title: t('System Settings'),
              url: '/system-settings/site',
              activeUrls: ['/system-settings'],
              icon: Settings,
              // 系统设置仅超级管理员可见，避免普通管理员在侧边栏看到无权访问的入口喵。
              requiredRole: ROLE.SUPER_ADMIN,
            },
            ...customTabs
              .filter((tab) => tab.category === 'admin')
              .map(toNavItem),
          ],
        },
      ],
    }
  }, [customTabs, supportEnabled, supportUnreadCount, userUpstreamEnabled, virtualModelAnomalyHasUnread, t])
}
