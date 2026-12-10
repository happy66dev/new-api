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
import { useMutation, useQuery } from '@tanstack/react-query'

import { requireServerSuccess } from '@/lib/server-error-message'

import {
  getGlobalVirtualModelSquareDetail,
  importGlobalVirtualModelFromSquare,
} from '../api'
import type { GlobalVirtualModelSquareDetail } from '../types'

// ----------------------------------------------------------------------------
// 全局虚拟模型在模型广场里的数据 hook：候选详情查询与导入变更喵。
// ----------------------------------------------------------------------------

/** 详情查询键前缀，层级与 ['pricing'] 保持一致喵。 */
const GLOBAL_VIRTUAL_MODEL_SQUARE_QUERY_KEY = [
  'pricing',
  'global-virtual-model-square',
] as const

/**
 * 读取全局虚拟模型的候选详情喵。
 * 编号非法或未登录（enabled 为 false）时不发请求；失败由调用方在详情卡片里展示错误态并提供重试喵。
 */
export function useGlobalVirtualModelSquareDetail(
  virtualModelId: number | undefined,
  enabled: boolean
) {
  return useQuery<GlobalVirtualModelSquareDetail>({
    // 查询键带上模型编号，不同模型的详情互不串缓存喵。
    queryKey: [...GLOBAL_VIRTUAL_MODEL_SQUARE_QUERY_KEY, virtualModelId],
    queryFn: async () => {
      // 喵~防御：查询被禁用时不会走到这里，编号缺失直接抛错交给错误态展示，避免发出无效请求喵。
      if (typeof virtualModelId !== 'number') {
        throw new Error('Missing virtual model id')
      }
      // 业务失败（success=false）按服务端错误抛出，保留原始响应契约喵。
      const response = await getGlobalVirtualModelSquareDetail(virtualModelId)
      return requireServerSuccess(response).data
    },
    // 喵~防御：编号必须是正整数才发请求，避免把 undefined 拼进路径喵。
    enabled:
      enabled &&
      typeof virtualModelId === 'number' &&
      Number.isInteger(virtualModelId) &&
      virtualModelId > 0,
    // 候选实况会随请求变化，缓存半分钟即可，避免频繁刷新给后端压力喵。
    staleTime: 30 * 1000,
    // 详情失败在卡片里内联展示，不自动重试，避免对不存在或无权限的模型反复请求喵。
    retry: false,
    // 错误由详情卡片自己展示，关闭查询层的自动提示喵。
    meta: { errorToast: false },
  })
}

/** 导入全局虚拟模型时提交的参数喵。 */
export type ImportGlobalVirtualModelInput = {
  /** 全局虚拟模型编号喵。 */
  virtualModelId: number
  /** 导入后在自己名下的资源名称（virtual/ 后面那段）喵。 */
  normalizedName: string
  /** 导入后的展示名称喵。 */
  displayName: string
}

/**
 * 把全局虚拟模型导入到当前账号名下喵。
 * 非 2xx 时错误原样抛出，由调用方读取稳定错误码与跳过清单并给出中性提示喵。
 */
export function useImportGlobalVirtualModel() {
  return useMutation({
    mutationFn: async (input: ImportGlobalVirtualModelInput) => {
      // 喵~防御：编号必须是正整数，非法编号直接拒绝，避免发出无效请求喵。
      if (
        !Number.isInteger(input.virtualModelId) ||
        input.virtualModelId <= 0
      ) {
        throw new Error('Missing virtual model id')
      }
      return importGlobalVirtualModelFromSquare(input.virtualModelId, {
        normalized_name: input.normalizedName,
        display_name: input.displayName,
      })
    },
    // 导入失败由对话框自己按错误码给出中性提示，关闭变更层的自动提示避免重复弹窗喵。
    meta: { errorToast: false },
  })
}
