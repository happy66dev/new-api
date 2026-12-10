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

import { getVirtualModelDistribution } from '@/features/dashboard/api'
import { resolveVirtualModelDistributionWindowHours } from '@/features/dashboard/lib/virtual-model-distribution'

// 同一模型与窗口的分布结果在 5 分钟内视为新鲜，悬停时不重复请求。
const VIRTUAL_MODEL_DISTRIBUTION_STALE_TIME_MS = 5 * 60 * 1000
// 未被使用的缓存保留 30 分钟，期间再次悬停同一模型直接命中缓存。
const VIRTUAL_MODEL_DISTRIBUTION_GC_TIME_MS = 30 * 60 * 1000

/**
 * 悬停时按需拉取全局虚拟模型的候选命中分布。
 * 整体思路：面板只在悬停到某个模型时挂载，所以请求天然是「需要时才发」；
 * 结果按「模型名 + 窗口小时数」缓存，同一模型重复悬停不会重复请求。
 * 输入：图表行上的模型名与当前图表的时间窗口小时数。
 * 输出：React Query 结果；data 为 null 表示没有可展示的分布（不是全局虚拟模型、不可见或请求失败）。
 * 边界条件：模型名为空时不发请求；小时数非法时回退到 24；请求失败不会进入错误通道。
 */
export function useVirtualModelDistribution(
  modelName: string,
  windowHours: number
) {
  // 去掉首尾空白，避免同一模型因多余空格被当成不同缓存键。
  const normalizedModelName = modelName.trim()
  // 把小时数收敛到后端接受的 1~720 整数，缺省 24。
  const normalizedWindowHours =
    resolveVirtualModelDistributionWindowHours(windowHours)
  return useQuery({
    // 缓存键包含模型名与窗口，同一模型不同窗口各自缓存。
    queryKey: [
      'virtual-model-distribution',
      normalizedModelName,
      normalizedWindowHours,
    ],
    // 查询函数永不抛错：失败时返回 null，由调用方保持 tooltip 原样。
    queryFn: () =>
      getVirtualModelDistribution(normalizedModelName, normalizedWindowHours),
    // 喵~防御：没有模型名（指针不在图元上）时不发请求。
    enabled: normalizedModelName !== '',
    // 5 分钟内不重新请求，避免鼠标在同一模型上移动时反复拉取。
    staleTime: VIRTUAL_MODEL_DISTRIBUTION_STALE_TIME_MS,
    // 缓存保留 30 分钟，短时间内再次悬停同一模型直接复用。
    gcTime: VIRTUAL_MODEL_DISTRIBUTION_GC_TIME_MS,
    // 喵~防御：查询函数理论上不会失败，这里仍关闭重试与错误提示，避免未来改动引入弹窗或整页跳转。
    retry: false,
    meta: { errorToast: false },
  })
}
