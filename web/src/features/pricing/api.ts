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

import type {
  GlobalVirtualModelSquareDetail,
  GlobalVirtualModelSquareImportResponse,
  PricingData,
} from './types'

// ----------------------------------------------------------------------------
// Pricing APIs
// ----------------------------------------------------------------------------

// Get model pricing data
export async function getPricing(): Promise<PricingData> {
  const res = await api.get('/api/pricing')
  return res.data
}

// 读取全局虚拟模型在模型广场的候选详情喵。
// 入参是模型广场条目里的 virtual_model_id；接口需要登录，返回候选价格、实况、冻结、失败计数与失败规则喵。
export async function getGlobalVirtualModelSquareDetail(
  virtualModelId: number
): Promise<{
  success: boolean
  message?: string
  data: GlobalVirtualModelSquareDetail
}> {
  const res = await api.get(`/api/pricing/virtual-models/${virtualModelId}`)
  return res.data
}

// 把全局虚拟模型复制一份到调用者名下喵。
// 非 2xx（禁止导入、没有可导入候选、重名）时由 axios 抛出，调用方从错误里读取稳定错误码与跳过清单喵。
export async function importGlobalVirtualModelFromSquare(
  virtualModelId: number,
  input: { normalized_name: string; display_name: string }
): Promise<GlobalVirtualModelSquareImportResponse> {
  const res = await api.post(
    `/api/pricing/virtual-models/${virtualModelId}/import`,
    input
  )
  return res.data
}

// 管理员停止某个用户共享模型：关闭其共享开关，属主自用保留喵。
// 入参取自模型广场条目的 share_owner_user_id 与对外调用名 model_name（形如 user/<name>）喵。
export async function stopSharingUserUpstreamModel(
  ownerUserId: number,
  modelName: string
): Promise<{ success: boolean; message?: string }> {
  const res = await api.post('/api/upstream-models/admin/stop-sharing', {
    owner_user_id: ownerUserId,
    model_name: modelName,
  })
  return res.data
}
