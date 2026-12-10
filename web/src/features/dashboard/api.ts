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
import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

import type {
  FlowQuotaDataItem,
  QuotaDataItem,
  UptimeGroupResult,
  VirtualModelDistribution,
} from './types'

// ============================================================================
// Dashboard APIs
// ============================================================================

// ----------------------------------------------------------------------------
// Quota & Usage Data
// ----------------------------------------------------------------------------

// Get user quota data within a time range
// Admin users get all users' data by default.
export async function getUserQuotaDates(
  params: {
    start_timestamp: number
    end_timestamp: number
    default_time?: string
    username?: string
  },
  isAdmin = false
) {
  const endpoint = isAdmin ? '/api/data' : '/api/data/self'
  const res = await api.get<{ success: boolean; data: QuotaDataItem[] }>(
    endpoint,
    { params }
  )
  return res.data
}

// ----------------------------------------------------------------------------
// System Monitoring
// ----------------------------------------------------------------------------

export async function getUserQuotaDataByUsers(params: {
  start_timestamp: number
  end_timestamp: number
}) {
  const res = await api.get<{ success: boolean; data: QuotaDataItem[] }>(
    '/api/data/users',
    { params }
  )
  return res.data
}

export async function getFlowQuotaDates(
  params: {
    start_timestamp: number
    end_timestamp: number
    default_time?: string
    username?: string
  },
  isAdmin = false
) {
  const endpoint = isAdmin ? '/api/data/flow' : '/api/data/flow/self'
  const res = await api.get<{
    success: boolean
    data?: FlowQuotaDataItem[]
    message?: string
  }>(endpoint, { params })
  return res.data
}

// Get uptime monitoring status for all services
export async function getUptimeStatus() {
  const res = await api.get<{ success: boolean; data: UptimeGroupResult[] }>(
    '/api/uptime/status'
  )
  return res.data
}

// ----------------------------------------------------------------------------
// Virtual Model Candidate Distribution
// ----------------------------------------------------------------------------

// 读取全局虚拟模型的候选命中分布，供排行榜与看板的悬停提示使用。
// 输入：统计聚合名（别名或 virtual/<名字>）与窗口小时数（1~720 的整数）。
// 输出：候选分布；该模型不是全局虚拟模型、调用者不可见或请求失败时返回 null。
// 边界条件：接口需要登录，悬停是可选增强，任何失败都静默回退为 null：
//   1. 404 表示不是全局虚拟模型或不可见，调用方据此保持 tooltip 原样；
//   2. 跳过认证刷新与错误提示，避免公开页面上的悬停触发「会话过期」提示或跳转登录页；
//   3. 不让失败进入 React Query 的错误通道，否则 500 会把整页导航到 /500。
export async function getVirtualModelDistribution(
  modelName: string,
  windowHours: number
): Promise<VirtualModelDistribution | null> {
  try {
    const res = await api.get<{
      success: boolean
      data?: VirtualModelDistribution
    }>('/api/pricing/virtual-model-distribution', {
      params: { model: modelName, hours: windowHours },
      // 悬停请求不做认证刷新：401 直接按「无分布」处理，不产生任何副作用。
      skipAuthRefresh: true,
      // 悬停请求不弹错误提示：失败时 tooltip 保持原样。
      skipErrorHandler: true,
    })
    // 业务失败（success: false）按无分布处理；成功但没有数据时同样返回 null。
    return requireServerSuccess(res.data).data ?? null
  } catch {
    // 喵~防御：404、401、403、5xx、断网与超时全部回退为 null，绝不向调用方抛错。
    return null
  }
}
