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
import { formatBillingCurrencyFromUSD } from '@/lib/currency'

import { TOKEN_UNIT_DIVISORS } from '../constants'
import type {
  PricingModel,
  TokenUnit,
  VirtualModelFixedPrices,
  VirtualModelPriceRange,
} from '../types'
import { applyRechargeRate } from './price'

// ----------------------------------------------------------------------------
// 全局虚拟模型的价格展示纯逻辑喵。
//
// 口径喵：
// - 按候选价格（candidate）：后端下发的范围已按实扣口径计算（候选分组定价 × 分组倍率），前端只做单位与币种格式化喵。
// - 独立定价（fixed）：优先展示后端下发的实扣价（管理员填写金额 × 调用者分组倍率），与候选价格范围同为「实际会被扣的价」；
//   调用者分组未配置倍率时后端不下发实扣价，这时回退展示原始金额并由界面注明倍率说明，不做猜测性换算喵。
// ----------------------------------------------------------------------------

/** 价格格式化选项，与普通模型价格单元格的开关保持一致喵。 */
export type VirtualPriceFormatOptions = {
  /** token 展示单位：M 每百万 token，K 每千 token喵。 */
  tokenUnit: TokenUnit
  /** 是否按充值价展示喵。 */
  showRechargePrice: boolean
  /** 充值折扣：充值多少本地货币得到 1 美元额度喵。 */
  priceRate: number
  /** 美元兑本地货币汇率喵。 */
  usdExchangeRate: number
  /** 是否显示货币符号喵。 */
  showCurrencySymbol: boolean
}

/** 单条价格展示条目喵。 */
export type VirtualPriceEntry = {
  /** 稳定键，用作列表渲染的 key喵。 */
  key: 'input' | 'output' | 'cache-read' | 'cache-write' | 'per-call'
  /** 条目名称的 i18n 键喵。 */
  labelKey: string
  /** 计价单位：token 按量，request 按次喵。 */
  unit: 'token' | 'request'
  /** 已格式化的价格文本（范围时为「最低 – 最高」）喵。 */
  value: string
}

/** 一个虚拟模型的价格展示视图喵。 */
export type VirtualPriceView = {
  /** 计费方式：candidate 按候选价格，fixed 独立定价喵。 */
  mode: 'candidate' | 'fixed'
  /** 价格条目，按展示顺序排列喵。 */
  entries: VirtualPriceEntry[]
  /** 不计费的自定义候选数量，单位：个喵。 */
  freeCandidateCount: number
  /** 是否存在按量条目喵。 */
  hasTokenEntry: boolean
  /** 是否存在按次条目喵。 */
  hasPerCallEntry: boolean
  /** 独立定价时按次价是否优先于按量价喵。 */
  perCallTakesPriority: boolean
  /**
   * 展示的金额是否已经是实扣价（已乘调用者分组倍率）喵。
   * 按候选价格计费时恒为 true；独立定价时只有后端下发了实扣价才为 true，否则展示的是原始金额喵。
   */
  isBilled: boolean
}

/** 非法金额统一显示的占位符，避免把 NaN 渲染给用户看喵。 */
const INVALID_AMOUNT_TEXT = '—'

/** 独立定价金额的五个字段名，用于判断一组金额里是否至少有一个可用值喵。 */
const FIXED_PRICE_FIELDS = [
  'input_price',
  'output_price',
  'cache_read_price',
  'cache_write_price',
  'per_call_price',
] as const

/** 把非有限或负数金额收敛成 null，零与正数原样返回喵。 */
function toValidAmount(amount: unknown): number | null {
  // 喵~防御：非数字、NaN、无穷与负数一律视为非法金额，避免参与格式化与范围计算喵。
  if (typeof amount !== 'number' || !Number.isFinite(amount) || amount < 0) {
    return null
  }
  return amount
}

/** 把充值折扣与汇率收敛成可安全参与除法的正数，非法值回退为 1喵。 */
function toPositiveRate(rate: number): number {
  // 喵~防御：零、负数与非有限值会让充值换算除零或算出负价，一律回退为 1喵。
  return Number.isFinite(rate) && rate > 0 ? rate : 1
}

/** 把美元金额格式化成展示文本；按量价会按所选 token 单位缩放，按次价保持每次金额喵。 */
export function formatVirtualUsdAmount(
  amountUSD: number,
  unit: 'token' | 'request',
  options: VirtualPriceFormatOptions
): string {
  // 喵~防御：非法金额不参与格式化，直接返回占位符避免渲染 NaN 喵。
  const validAmount = toValidAmount(amountUSD)
  if (validAmount === null) return INVALID_AMOUNT_TEXT
  // 充值价开关与普通模型共用同一套换算，保证展示口径一致喵。
  const rechargedAmount = applyRechargeRate(
    validAmount,
    options.showRechargePrice,
    toPositiveRate(options.priceRate),
    toPositiveRate(options.usdExchangeRate)
  )
  // 按量价要按所选 token 单位缩放，按次价保持每次的金额喵。
  const scaledAmount =
    unit === 'token'
      ? rechargedAmount / TOKEN_UNIT_DIVISORS[options.tokenUnit]
      : rechargedAmount
  // 精度与普通模型价格单元格保持一致，避免虚拟模型出现另一套小数位喵。
  return formatBillingCurrencyFromUSD(scaledAmount, {
    showSymbol: options.showCurrencySymbol,
    digitsLarge: 4,
    digitsSmall: 6,
    abbreviate: false,
  })
}

/** 把金额区间格式化成「最低 – 最高」；格式化后上下界相同或金额非法时返回 null喵。 */
function formatVirtualUsdRange(
  minUSD: number,
  maxUSD: number,
  unit: 'token' | 'request',
  options: VirtualPriceFormatOptions
): string | null {
  // 喵~防御：任一端非法就放弃整条区间，避免只显示一半价格误导用户喵。
  const validMin = toValidAmount(minUSD)
  const validMax = toValidAmount(maxUSD)
  if (validMin === null || validMax === null) return null
  // 后端保证下界不大于上界，这里仍做一次兜底排序，异常数据也不会显示反向外溢喵。
  const lowerText = formatVirtualUsdAmount(
    Math.min(validMin, validMax),
    unit,
    options
  )
  const upperText = formatVirtualUsdAmount(
    Math.max(validMin, validMax),
    unit,
    options
  )
  // 上下界相同（或差距小到格式化后一致）时只显示一个价格，避免出现「$1 – $1」喵。
  if (lowerText === upperText) return lowerText
  return `${lowerText} – ${upperText}`
}

/** 构造按候选价格计费的价格视图喵。 */
function buildCandidatePriceView(
  priceRange: VirtualModelPriceRange | undefined,
  options: VirtualPriceFormatOptions
): VirtualPriceView | null {
  // 喵~防御：价格范围缺失时返回 null，由调用方回落到既有价格展示喵。
  if (!priceRange) return null
  // 条目从空数组起步，按量范围优先、按次范围其次喵。
  const entries: VirtualPriceEntry[] = []
  // 存在按量候选时展示输入价范围喵。
  if (priceRange.has_per_token) {
    const value = formatVirtualUsdRange(
      priceRange.per_token_min,
      priceRange.per_token_max,
      'token',
      options
    )
    // 喵~防御：区间金额非法时跳过该条目，不渲染半截价格喵。
    if (value !== null) {
      entries.push({ key: 'input', labelKey: 'Input', unit: 'token', value })
    }
  }
  // 存在按次候选时展示按次单价范围喵。
  if (priceRange.has_per_call) {
    const value = formatVirtualUsdRange(
      priceRange.per_call_min,
      priceRange.per_call_max,
      'request',
      options
    )
    // 喵~防御：区间金额非法时跳过该条目喵。
    if (value !== null) {
      entries.push({
        key: 'per-call',
        labelKey: 'Per-request',
        unit: 'request',
        value,
      })
    }
  }
  // 不计费候选数量缺失或非法时按零处理，避免渲染出 NaN 喵。
  const freeCandidateCount = toValidAmount(priceRange.free_candidate_count) ?? 0
  return {
    mode: 'candidate',
    entries,
    // 自定义候选数量只用于说明文案，取整后展示喵。
    freeCandidateCount: Math.floor(freeCandidateCount),
    hasTokenEntry: entries.some((entry) => entry.unit === 'token'),
    hasPerCallEntry: entries.some((entry) => entry.unit === 'request'),
    // 按候选价格计费时不存在「按次优先」的说法喵。
    perCallTakesPriority: false,
    // 候选价格范围本身就是实扣口径喵。
    isBilled: true,
  }
}

/** 判断一组独立定价金额里是否至少有一个有限的非负金额；空对象与全非法值都算不可用喵。 */
function hasUsableFixedAmount(
  prices: VirtualModelFixedPrices | null | undefined
): prices is VirtualModelFixedPrices {
  // 喵~防御：金额缺失或不是对象时一律视为不可用，避免把空对象当成实扣价展示喵。
  if (!prices || typeof prices !== 'object') return false
  return FIXED_PRICE_FIELDS.some(
    (field) => toValidAmount(prices[field]) !== null
  )
}

/** 把一组独立定价金额整理成价格条目，按输入、输出、缓存读取、缓存写入、按次的顺序展示喵。 */
function buildFixedPriceEntries(
  prices: VirtualModelFixedPrices,
  options: VirtualPriceFormatOptions
): VirtualPriceEntry[] {
  // 条目从空数组起步喵。
  const entries: VirtualPriceEntry[] = []
  // 追加一条按量条目；金额非法时跳过，避免显示占位符喵。
  const pushTokenEntry = (
    key: VirtualPriceEntry['key'],
    labelKey: string,
    amount: number
  ) => {
    const value = formatVirtualUsdAmount(amount, 'token', options)
    // 喵~防御：金额非法时整条跳过，不把占位符当成价格展示喵。
    if (value === INVALID_AMOUNT_TEXT) return
    entries.push({ key, labelKey, unit: 'token', value })
  }
  // 输入价与输出价是按量计费的必备项，零值表示免费也如实展示喵。
  pushTokenEntry('input', 'Input', prices.input_price)
  pushTokenEntry('output', 'Output', prices.output_price)
  // 缓存读取价零值表示未配置，不展示对应行喵。
  if (
    toValidAmount(prices.cache_read_price) !== null &&
    prices.cache_read_price > 0
  ) {
    pushTokenEntry('cache-read', 'Cached input', prices.cache_read_price)
  }
  // 缓存写入价零值表示未配置，不展示对应行喵。
  if (
    toValidAmount(prices.cache_write_price) !== null &&
    prices.cache_write_price > 0
  ) {
    pushTokenEntry('cache-write', 'Cache write', prices.cache_write_price)
  }
  // 按次单价零值表示未配置，只有配置了才展示喵。
  const perCallPrice = toValidAmount(prices.per_call_price)
  if (perCallPrice !== null && perCallPrice > 0) {
    entries.push({
      key: 'per-call',
      labelKey: 'Per-request',
      unit: 'request',
      value: formatVirtualUsdAmount(perCallPrice, 'request', options),
    })
  }
  return entries
}

/**
 * 构造独立定价的价格视图喵。
 * 优先展示已乘调用者分组倍率的实扣价；后端没下发实扣价（调用者分组未配置倍率）时回退展示原始金额喵。
 */
function buildFixedPriceView(
  fixedPrices: VirtualModelFixedPrices | undefined,
  billedPrices: VirtualModelFixedPrices | null | undefined,
  options: VirtualPriceFormatOptions
): VirtualPriceView | null {
  // 喵~防御：独立定价金额缺失时返回 null，由调用方回落到既有价格展示喵。
  if (!fixedPrices) return null
  // 实扣价可用时优先展示，与候选价格范围同为「实际会被扣的价」；不可用时回退到原始金额喵。
  const isBilled = hasUsableFixedAmount(billedPrices)
  const entries = buildFixedPriceEntries(
    isBilled ? billedPrices : fixedPrices,
    options
  )
  // 是否存在按量与按次条目决定说明文案喵。
  const hasTokenEntry = entries.some((entry) => entry.unit === 'token')
  const hasPerCallEntry = entries.some((entry) => entry.unit === 'request')
  return {
    mode: 'fixed',
    entries,
    // 独立定价与候选无关，不存在不计费候选的说法喵。
    freeCandidateCount: 0,
    hasTokenEntry,
    hasPerCallEntry,
    // 按次单价与按量价同时存在时按次优先，界面需要提示用户喵。
    perCallTakesPriority: hasTokenEntry && hasPerCallEntry,
    isBilled,
  }
}

/**
 * 构造虚拟模型的价格展示视图喵。
 * 返回 null 表示后端没有下发可用的虚拟模型价格字段，调用方应回落到既有的普通模型价格展示喵。
 */
export function buildVirtualPriceView(
  model: PricingModel,
  options: VirtualPriceFormatOptions
): VirtualPriceView | null {
  // 喵~防御：条目为空时返回 null，避免读取属性报错喵。
  if (!model) return null
  // 独立定价优先展示实扣价，没有实扣价时回退到原始金额喵。
  if (model.virtual_pricing_mode === 'fixed') {
    return buildFixedPriceView(
      model.virtual_fixed_prices,
      model.virtual_fixed_prices_billed,
      options
    )
  }
  // 按候选价格计费按后端下发的实扣范围展示喵。
  if (model.virtual_pricing_mode === 'candidate') {
    return buildCandidatePriceView(model.virtual_price_range, options)
  }
  // 喵~防御：计费方式缺失或未知时返回 null，避免展示空价格喵。
  return null
}
