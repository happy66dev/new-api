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
import type { ReactNode } from 'react'

// ----------------------------------------------------------------------------
// 全局虚拟模型「候选命中分布」纯函数工具
// ----------------------------------------------------------------------------
//
// 整体思路：排行榜柱状图与数据看板折线图在悬停时，会把图表回调里的原始数据交给这里做
// 清洗，再交给 tooltip 面板渲染。这里只做纯计算，不发请求、不碰 DOM，方便单元测试。
// 输入：图表回调给的原始 datum、后端返回的候选数组、调用方算出的时间窗口小时数。
// 输出：可直接渲染的候选行、模型名、合法的小时数。
// 边界条件：任何 null / undefined / 类型不符 / 非有限数都回退到安全默认值，绝不抛错。

/**
 * 图表 tooltip 追加内容的渲染函数签名，与 react-vchart 的 `tooltip.tooltipRender` 回调一致。
 * 输入：tooltip 根节点、图表算出的 tooltip 内容（未使用）、触发 tooltip 的事件参数。
 * 输出：渲染进 tooltip 内部的 React 节点。
 */
export type VirtualModelDistributionTooltipRender = (
  tooltipElement: HTMLElement,
  actualTooltip: unknown,
  params: { datum?: unknown }
) => ReactNode

/** 后端允许的最小统计窗口，单位：小时。 */
export const MIN_VIRTUAL_MODEL_DISTRIBUTION_HOURS = 1

/** 后端允许的最大统计窗口，单位：小时（30 天）。 */
export const MAX_VIRTUAL_MODEL_DISTRIBUTION_HOURS = 720

/** 统计窗口缺省值，单位：小时。 */
export const DEFAULT_VIRTUAL_MODEL_DISTRIBUTION_HOURS = 24

/** tooltip 面板渲染用的单行候选数据，数值都已经过清洗。 */
export type VirtualModelDistributionRow = {
  /** React 列表 key，由序号、显示名与位置拼成，保证唯一。 */
  key: string
  /** 候选在链上的序号，从 1 起。 */
  order: number
  /** 候选显示名；后端未给出时为空串，由面板回退到「候选 N」。 */
  label: string
  /** 窗口内请求数，单位：次。 */
  requestCount: number
  /** 窗口内成功率，取值 0~1。 */
  successRate: number
  /** 平均延迟，单位：毫秒。 */
  avgLatencyMs: number
}

/**
 * 把调用方给出的时间窗口换算成后端接受的整数小时数。
 * 输入：任意值（可能是 undefined、NaN、负数、超出上限的数）。
 * 输出：1~720 之间的整数；无法识别时返回缺省 24。
 */
export function resolveVirtualModelDistributionWindowHours(
  hours: unknown
): number {
  // 喵~防御：不是有限数字（含 null、undefined、字符串、NaN、Infinity）时回退到缺省窗口，避免发出会被后端拒绝的请求。
  if (typeof hours !== 'number' || !Number.isFinite(hours)) {
    return DEFAULT_VIRTUAL_MODEL_DISTRIBUTION_HOURS
  }
  // 喵~防御：负数与 0 没有统计意义，先抬到下限。
  if (hours < MIN_VIRTUAL_MODEL_DISTRIBUTION_HOURS) {
    return MIN_VIRTUAL_MODEL_DISTRIBUTION_HOURS
  }
  // 喵~防御：超过后端上限会返回 400，这里直接截断到上限。
  if (hours > MAX_VIRTUAL_MODEL_DISTRIBUTION_HOURS) {
    return MAX_VIRTUAL_MODEL_DISTRIBUTION_HOURS
  }
  // 后端用整数解析小时数，这里四舍五入避免小数被拒绝。
  return Math.round(hours)
}

/**
 * 从图表回调的 datum 里读出模型名。
 * 输入：图表给的原始 datum（可能是 undefined、数组、字符串等）与字段名（排行榜是 model，看板是 Model）。
 * 输出：去掉首尾空白后的模型名；读不到时返回空串，调用方据此跳过请求。
 */
export function readVirtualModelTooltipModelName(
  datum: unknown,
  field: string
): string {
  // 喵~防御：datum 为空或不是对象（指针不在图元上、图表内部传了数组）时直接返回空串。
  if (!datum || typeof datum !== 'object') {
    return ''
  }
  // 字段名由调用方写死，这里只取该字段，不遍历其它属性。
  const rawModelName = (datum as Record<string, unknown>)[field]
  // 喵~防御：字段缺失或不是字符串（例如数值型系列名）时返回空串，避免把 "[object Object]" 当模型名发出去。
  if (typeof rawModelName !== 'string') {
    return ''
  }
  // 去掉首尾空白，空白名同样视为没有模型名。
  return rawModelName.trim()
}

/**
 * 把非负数值清洗成安全整数；负数、NaN、Infinity 与非数字一律回退到 0。
 * 输入：任意值。输出：大于等于 0 的整数。
 */
function toSafeCount(value: unknown): number {
  // 喵~防御：非有限数字（null、undefined、字符串、NaN、Infinity）按 0 处理，避免表格出现 NaN。
  if (typeof value !== 'number' || !Number.isFinite(value) || value <= 0) {
    return 0
  }
  // 请求数与延迟都是整数，这里向下取整避免出现小数。
  return Math.floor(value)
}

/**
 * 把成功率清洗到 0~1 之间；越界、NaN 与非数字一律回退到 0。
 * 输入：任意值。输出：0~1 之间的数。
 */
function toSafeSuccessRate(value: unknown): number {
  // 喵~防御：非有限数字按 0 处理。
  if (typeof value !== 'number' || !Number.isFinite(value)) {
    return 0
  }
  // 喵~防御：后端理论上只返回 0~1，这里仍做钳制，防止异常数据把百分比渲染成天文数字。
  if (value <= 0) {
    return 0
  }
  if (value >= 1) {
    return 1
  }
  return value
}

/**
 * 把后端返回的候选数组清洗成可渲染的行。
 * 输入：候选数组（可能是 undefined、null、对象、含 null 元素的数组）。
 * 输出：清洗后的行数组；没有可用候选时返回空数组，面板据此保持 tooltip 原样。
 */
export function normalizeVirtualModelDistributionRows(
  candidates: unknown
): VirtualModelDistributionRow[] {
  // 喵~防御：不是数组（接口字段缺失、返回了对象或字符串）时按「没有候选」处理。
  if (!Array.isArray(candidates)) {
    return []
  }
  // 清洗后的行按原顺序累积，后端已按链上顺序排好。
  const rows: VirtualModelDistributionRow[] = []
  // 遍历候选；candidateIndex 只用于兜底序号与生成唯一 key。
  candidates.forEach((candidate, candidateIndex) => {
    // 喵~防御：数组里的 null、undefined、原始值一律跳过，只渲染真正的候选对象。
    if (!candidate || typeof candidate !== 'object') {
      return
    }
    // 候选对象字段很多，这里只读取需要的五个。
    const rawCandidate = candidate as Record<string, unknown>
    // 序号缺失或非法时用位置兜底，保证每行都有可展示的序号。
    const order = toSafeCount(rawCandidate.order) || candidateIndex + 1
    // 显示名只接受字符串；后端未给出时留空，由面板回退到「候选 N」。
    const label =
      typeof rawCandidate.label === 'string' ? rawCandidate.label.trim() : ''
    // 把清洗后的行加入结果。
    rows.push({
      // key 里带上位置，避免序号或名称重复时 React 报警告。
      key: `${order}-${label}-${candidateIndex}`,
      order,
      label,
      requestCount: toSafeCount(rawCandidate.request_count),
      successRate: toSafeSuccessRate(rawCandidate.success_rate),
      avgLatencyMs: toSafeCount(rawCandidate.avg_latency_ms),
    })
  })
  // 返回清洗结果；空数组表示 tooltip 不追加任何内容。
  return rows
}
