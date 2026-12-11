/*
  Copyright (C) 2023-2026 QuantumNous

  This program is free software: you can redistribute it and/or modify
  it under the terms of the GNU Affero General Public License as published by
  the Free Software Foundation, either version 3 of the License, or
  (at your option) any later version.
*/
import { getServerErrorSources } from '@/lib/server-error-message'

import type {
  GlobalVirtualModelInput,
  VirtualModel,
  VirtualModelInput,
  VirtualModelMaskField,
  VirtualModelPricingMode,
  VirtualModelStatsLevel,
} from '../api'

// MAX_VIRTUAL_MODEL_ALIAS_LENGTH 是别名最大长度，单位：字符，与后端 VirtualModelMaxAliasLength 一致喵。
export const MAX_VIRTUAL_MODEL_ALIAS_LENGTH = 64
// MAX_VIRTUAL_MODEL_DESCRIPTION_LENGTH 是简介最大长度，单位：字符，与后端 VirtualModelMaxDescriptionLength 一致喵。
export const MAX_VIRTUAL_MODEL_DESCRIPTION_LENGTH = 512
// MAX_VIRTUAL_MODEL_ICON_LENGTH 是图标键名最大长度，单位：字符，与后端 VirtualModelMaxIconLength 一致喵。
export const MAX_VIRTUAL_MODEL_ICON_LENGTH = 128
// MAX_VIRTUAL_MODEL_SQUARE_GROUP_COUNT 是注册地分组最大数量，单位：个，与后端 VirtualModelMaxSquareGroupCount 一致喵。
export const MAX_VIRTUAL_MODEL_SQUARE_GROUP_COUNT = 64
// MAX_VIRTUAL_MODEL_PRICE_VALUE 是独立定价单项金额上限，单位：美元，与后端 VirtualModelMaxPriceValue 一致喵。
export const MAX_VIRTUAL_MODEL_PRICE_VALUE = 1_000_000

// VIRTUAL_MODEL_CANDIDATE_REASONING_EFFORTS 是候选可覆盖的推理强度等级，顺序即界面展示顺序喵。
// 喵~防御：这里刻意不复用游乐场的 REASONING_EFFORTS，因为游乐场用 none 表示不覆盖，
// 而候选契约里的 minimal 是独立等级、空串才表示不覆盖，混用会把 minimal 误提交成 none 喵。
export const VIRTUAL_MODEL_CANDIDATE_REASONING_EFFORTS = [
  'minimal',
  'low',
  'medium',
  'high',
  'xhigh',
  'max',
] as const

// VirtualModelCandidateReasoningEffort 是候选推理强度的合法取值，空串表示不覆盖喵。
export type VirtualModelCandidateReasoningEffort =
  | ''
  | (typeof VIRTUAL_MODEL_CANDIDATE_REASONING_EFFORTS)[number]

// virtualModelReasoningEffortLabelKeys 把候选推理强度等级映射到英文 i18n 键，组件必须用 t() 渲染喵。
export const virtualModelReasoningEffortLabelKeys: Record<
  Exclude<VirtualModelCandidateReasoningEffort, ''>,
  string
> = {
  minimal: 'Minimal',
  low: 'Low',
  medium: 'Medium',
  high: 'High',
  xhigh: 'Extra high',
  max: 'Max',
}

// parseVirtualModelReasoningEffort 把响应里的推理强度规整成合法等级喵。
// 输入：候选响应里的 reasoning_effort（可能是任意脏值）；输出：合法等级，未知值一律回退为空串（不覆盖）喵。
export function parseVirtualModelReasoningEffort(rawReasoningEffort: unknown): VirtualModelCandidateReasoningEffort {
  // 喵~防御：非字符串一律按不覆盖处理，避免未知结构导致下拉框显示空白项喵。
  if (typeof rawReasoningEffort !== 'string') {
    return ''
  }
  // 去掉首尾空白后匹配白名单，后端新增等级而前端未升级时安全回退为不覆盖喵。
  const trimmedReasoningEffort = rawReasoningEffort.trim()
  // 喵~防御：白名单外取值回退空串，保证提交时不会把非法等级原样回传喵。
  if (!VIRTUAL_MODEL_CANDIDATE_REASONING_EFFORTS.includes(
    trimmedReasoningEffort as Exclude<VirtualModelCandidateReasoningEffort, ''>
  )) {
    return ''
  }
  return trimmedReasoningEffort as VirtualModelCandidateReasoningEffort
}

// MAX_VIRTUAL_MODEL_RPM_LIMIT 是虚拟模型 RPM 限制上限，单位：次/分钟，与后端上限一致喵。
export const MAX_VIRTUAL_MODEL_RPM_LIMIT = 1_000_000

// VIRTUAL_MODEL_MASK_FIELDS 是候选脱敏元素白名单，数组顺序就是界面展示顺序喵。
export const VIRTUAL_MODEL_MASK_FIELDS: VirtualModelMaskField[] = [
  'model_name',
  'group',
  'price',
  'status',
  'freeze',
  'failure_count',
  'failure_rules',
  'reasoning_effort',
]

// virtualModelMaskFieldLabelKeys 把脱敏元素映射到英文 i18n 键，组件必须用 t() 渲染而不是直接当文案喵。
export const virtualModelMaskFieldLabelKeys: Record<VirtualModelMaskField, string> = {
  model_name: 'Model name',
  group: 'Group',
  price: 'Price',
  status: 'Live status',
  freeze: 'Freeze',
  failure_count: 'Failure count',
  failure_rules: 'Failure rules',
  reasoning_effort: 'Reasoning effort',
}

// virtualModelPricingModeLabelKeys 把计费方式映射到英文 i18n 键喵。
export const virtualModelPricingModeLabelKeys: Record<VirtualModelPricingMode, string> = {
  candidate: 'Charge by candidate price',
  fixed: 'Independent pricing',
}

// virtualModelStatsLevelLabelKeys 把统计级别映射到英文 i18n 键喵。
export const virtualModelStatsLevelLabelKeys: Record<VirtualModelStatsLevel, string> = {
  virtual: 'Aggregate by virtual model',
  candidate: 'Aggregate by matched candidate',
}

// TranslateFunction 是组件里 useTranslation() 返回的 t 函数形状，便于纯逻辑函数按需翻译错误文案喵。
type TranslateFunction = (key: string, options?: Record<string, unknown>) => string

// GlobalVirtualModelDraft 是抽屉里全局专属字段的草稿；金额用文本保存，避免输入中间态被数字解析吞掉喵。
export type GlobalVirtualModelDraft = {
  alias: string
  description: string
  icon: string
  squareVisible: boolean
  squareGroups: string[]
  pricingMode: VirtualModelPricingMode
  inputPrice: string
  outputPrice: string
  cacheReadPrice: string
  cacheWritePrice: string
  perCallPrice: string
  importable: boolean
  statsLevel: VirtualModelStatsLevel
  // userRpmLimit 是每个用户每分钟最多请求数的文本草稿，单位：次/分钟，0 表示不限喵。
  userRpmLimit: string
  // modelRpmLimit 是该虚拟模型所有用户合计每分钟最多请求数的文本草稿，单位：次/分钟，0 表示不限喵。
  modelRpmLimit: string
}

// parseVirtualModelSquareGroups 把响应里的注册地分组 JSON 数组文本解析成去重后的分组名列表喵。
// 输入：后端实体字段 square_groups 的原始文本；输出：分组名数组，解析失败时返回空数组喵。
export function parseVirtualModelSquareGroups(rawSquareGroups: string | null | undefined): string[] {
  // 喵~防御：空值与空文本表示没有注册任何分组，直接返回空数组，避免对空串做 JSON 解析喵。
  if (!rawSquareGroups || rawSquareGroups.trim() === '') {
    return []
  }
  try {
    // 后端用文本列保存 JSON 数组，这里按数组解析而不是按字符串展示喵。
    const parsedGroups: unknown = JSON.parse(rawSquareGroups)
    // 喵~防御：解析结果不是数组时按空列表处理，避免脏数据让编辑抽屉白屏喵。
    if (!Array.isArray(parsedGroups)) {
      return []
    }
    // seenGroups 记录已收录的分组名，用于去重并保持后端给出的顺序喵。
    const seenGroups = new Set<string>()
    // normalizedGroups 收集清洗后的分组名喵。
    const normalizedGroups: string[] = []
    for (const parsedGroup of parsedGroups) {
      // 喵~防御：非字符串项直接跳过，避免把对象当成分组名提交给后端喵。
      if (typeof parsedGroup !== 'string') {
        continue
      }
      // 去掉首尾空白，空名与重复名都不收录喵。
      const trimmedGroup = parsedGroup.trim()
      if (trimmedGroup === '' || seenGroups.has(trimmedGroup)) {
        continue
      }
      seenGroups.add(trimmedGroup)
      normalizedGroups.push(trimmedGroup)
    }
    return normalizedGroups
  } catch {
    // 喵~防御：JSON 损坏时按未注册处理，管理员仍可在抽屉里重新选择分组而不是卡死在解析异常上喵。
    return []
  }
}

// parseVirtualModelMaskFields 过滤响应里的脱敏元素，只保留白名单内的值并按白名单顺序输出喵。
// 输入：候选响应里的 mask_fields（可能是数组、null 或任意脏值）；输出：合法脱敏元素数组喵。
export function parseVirtualModelMaskFields(rawMaskFields: unknown): VirtualModelMaskField[] {
  // 喵~防御：非数组一律按不脱敏处理，避免未知结构导致界面崩溃或错误展示脱敏状态喵。
  if (!Array.isArray(rawMaskFields)) {
    return []
  }
  // 只认白名单里的值，后端新增元素而前端未升级时会被安全忽略喵。
  return VIRTUAL_MODEL_MASK_FIELDS.filter((maskField) => rawMaskFields.includes(maskField))
}

// isVirtualModelNameConflictError 判断接口异常是否为虚拟模型重名冲突喵。
// 后端在创建、改名与克隆撞名时返回 HTTP 409 与稳定错误码 virtual_model_name_conflict，
// 全局模型与个人模型共用同一个调用名空间，因此两种作用域都要给出同一句中性提示喵。
export function isVirtualModelNameConflictError(error: unknown): boolean {
  // 逐层查找错误来源（含 response.data 与 cause），命中稳定错误码即判为重名冲突喵。
  return getServerErrorSources(error).some(
    (source) => source.code === 'virtual_model_name_conflict'
  )
}

// createGlobalVirtualModelDraft 从模型响应生成全局专属草稿；新建模型时给出安全默认值喵。
// 输入：模型响应（新建时为空）；输出：可直接绑定到表单的草稿喵。
export function createGlobalVirtualModelDraft(model?: VirtualModel | null): GlobalVirtualModelDraft {
  // 把金额格式化成文本，零值显示为 "0" 而不是空串，方便管理员直接改写喵。
  const priceText = (configuredPrice: number | undefined) => String(configuredPrice ?? 0)
  return {
    alias: model?.alias ?? '',
    description: model?.description ?? '',
    icon: model?.icon ?? '',
    // 喵~防御：新建模型默认不在广场显示，避免未核对配置就意外上架喵。
    squareVisible: model?.square_visible ?? false,
    squareGroups: parseVirtualModelSquareGroups(model?.square_groups),
    // 喵~防御：空计费方式按候选价格处理，与后端归一化口径保持一致喵。
    pricingMode: model?.pricing_mode === 'fixed' ? 'fixed' : 'candidate',
    inputPrice: priceText(model?.input_price),
    outputPrice: priceText(model?.output_price),
    cacheReadPrice: priceText(model?.cache_read_price),
    cacheWritePrice: priceText(model?.cache_write_price),
    perCallPrice: priceText(model?.per_call_price),
    // 喵~防御：响应缺省时按允许导入处理，与后端「新建默认允许」的口径一致喵。
    importable: model?.importable ?? true,
    // 喵~防御：空统计级别按虚拟模型本身处理，与后端归一化口径保持一致喵。
    statsLevel: model?.stats_level === 'candidate' ? 'candidate' : 'virtual',
    // RPM 限制缺省时回填 0（不限），与后端「零值即不限」的口径一致喵。
    userRpmLimit: String(model?.user_rpm_limit ?? 0),
    modelRpmLimit: String(model?.model_rpm_limit ?? 0),
  }
}

// parsePriceText 把金额输入解析成非负有限数；空文本按零处理，非法文本抛出可展示的错误喵。
// 输入：金额文本、字段的 i18n 键、翻译函数；输出：解析后的金额，单位：美元喵。
function parsePriceText(priceText: string, fieldLabelKey: string, translate: TranslateFunction): number {
  // 去掉首尾空白，空串表示未填写该项金额喵。
  const trimmedPriceText = priceText.trim()
  // 喵~防御：空串按零处理，避免 Number('') 得到零之外的结果或把未填项误判成非法输入喵。
  if (trimmedPriceText === '') {
    return 0
  }
  // Number 会把 "1e999" 解析成 Infinity，把 "abc" 解析成 NaN，两者都必须拒绝喵。
  const parsedPrice = Number(trimmedPriceText)
  // 喵~防御：非有限数、负数与超过上限的金额一律拒绝，避免负价、NaN 或溢出金额进入计费喵。
  if (!Number.isFinite(parsedPrice) || parsedPrice < 0 || parsedPrice > MAX_VIRTUAL_MODEL_PRICE_VALUE) {
    throw new Error(
      translate('{{field}} must be a number between 0 and {{max}}', {
        field: translate(fieldLabelKey),
        max: MAX_VIRTUAL_MODEL_PRICE_VALUE,
      })
    )
  }
  return parsedPrice
}

// parseRpmLimitText 把 RPM 输入解析成非负整数；空文本按零处理，非法文本抛出可展示的字段级错误喵。
// 输入：RPM 文本、字段的 i18n 键、翻译函数；输出：解析后的请求数上限，单位：次/分钟喵。
function parseRpmLimitText(rpmText: string, fieldLabelKey: string, translate: TranslateFunction): number {
  // 去掉首尾空白，空串表示未填写，按不限处理喵。
  const trimmedRpmText = rpmText.trim()
  // 喵~防御：空串按零处理，避免 Number('') 之外的解析差异把未填项误判成非法输入喵。
  if (trimmedRpmText === '') {
    return 0
  }
  // Number 会把 "1e999" 解析成 Infinity，把 "1.5" 解析成小数，两种都必须拒绝喵。
  const parsedRpmLimit = Number(trimmedRpmText)
  // 喵~防御：非整数、负数与超过上限的取值一律拒绝，避免小数或越界值写入限流配置喵。
  if (
    !Number.isInteger(parsedRpmLimit) ||
    parsedRpmLimit < 0 ||
    parsedRpmLimit > MAX_VIRTUAL_MODEL_RPM_LIMIT
  ) {
    throw new Error(
      translate('{{field}} must be a whole number between 0 and {{max}}', {
        field: translate(fieldLabelKey),
        max: MAX_VIRTUAL_MODEL_RPM_LIMIT,
      })
    )
  }
  return parsedRpmLimit
}

// GlobalVirtualModelFields 是全局专属字段的提交载荷，不含个人模型也有的基础字段喵。
export type GlobalVirtualModelFields = Omit<GlobalVirtualModelInput, keyof VirtualModelInput>

// validateGlobalVirtualModelDraft 校验全局专属草稿并转换成提交载荷，非法时抛出可展示的错误喵。
// 输入：抽屉里的草稿与翻译函数；输出：可直接并入 GlobalVirtualModelInput 的字段集合喵。
// 边界条件：长度按字符（Unicode 码点）计数，与后端 []rune 口径一致；金额必须是 0 到上限之间的有限数喵。
export function validateGlobalVirtualModelDraft(
  draft: GlobalVirtualModelDraft,
  translate: TranslateFunction
): GlobalVirtualModelFields {
  // 别名、简介与图标在提交前统一去掉首尾空白，避免把纯空格当成有效配置喵。
  const trimmedAlias = draft.alias.trim()
  const trimmedDescription = draft.description.trim()
  const trimmedIcon = draft.icon.trim()
  // 喵~防御：按码点计数而不是按 UTF-16 单元，保证含表情或生僻字的文本与后端校验结果一致喵。
  if ([...trimmedAlias].length > MAX_VIRTUAL_MODEL_ALIAS_LENGTH) {
    throw new Error(
      translate('Alias must be at most {{count}} characters', { count: MAX_VIRTUAL_MODEL_ALIAS_LENGTH })
    )
  }
  if ([...trimmedDescription].length > MAX_VIRTUAL_MODEL_DESCRIPTION_LENGTH) {
    throw new Error(
      translate('Description must be at most {{count}} characters', { count: MAX_VIRTUAL_MODEL_DESCRIPTION_LENGTH })
    )
  }
  if ([...trimmedIcon].length > MAX_VIRTUAL_MODEL_ICON_LENGTH) {
    throw new Error(
      translate('Icon key must be at most {{count}} characters', { count: MAX_VIRTUAL_MODEL_ICON_LENGTH })
    )
  }
  // 注册地分组先去重再计数，避免同一分组被重复提交导致数量虚高喵。
  const uniqueSquareGroups = [...new Set(draft.squareGroups.map((groupName) => groupName.trim()).filter(Boolean))]
  // 喵~防御：分组数量超限时在提交前拦截，避免管理员保存后才收到后端报错喵。
  if (uniqueSquareGroups.length > MAX_VIRTUAL_MODEL_SQUARE_GROUP_COUNT) {
    throw new Error(
      translate('At most {{count}} registration groups can be selected', { count: MAX_VIRTUAL_MODEL_SQUARE_GROUP_COUNT })
    )
  }
  // 五项金额逐个解析，字段名参与错误文案，方便管理员定位是哪一项填错了喵。
  const inputPrice = parsePriceText(draft.inputPrice, 'Input price', translate)
  const outputPrice = parsePriceText(draft.outputPrice, 'Output price', translate)
  const cacheReadPrice = parsePriceText(draft.cacheReadPrice, 'Cache read price', translate)
  const cacheWritePrice = parsePriceText(draft.cacheWritePrice, 'Cache write price', translate)
  const perCallPrice = parsePriceText(draft.perCallPrice, 'Per-call price', translate)
  // 喵~防御：独立定价至少要有按次单价或输入价，否则后端会算出零价并拒绝保存喵。
  if (draft.pricingMode === 'fixed' && perCallPrice <= 0 && inputPrice <= 0) {
    throw new Error(translate('Independent pricing requires a per-call price or an input price'))
  }
  // 两项 RPM 限制逐个解析，字段名参与错误文案，方便管理员定位是哪一项填错了喵。
  const userRpmLimit = parseRpmLimitText(draft.userRpmLimit, 'Per-user RPM limit', translate)
  const modelRpmLimit = parseRpmLimitText(draft.modelRpmLimit, 'Model RPM limit', translate)
  return {
    alias: trimmedAlias,
    description: trimmedDescription,
    icon: trimmedIcon,
    square_visible: draft.squareVisible,
    square_groups: uniqueSquareGroups,
    pricing_mode: draft.pricingMode,
    input_price: inputPrice,
    output_price: outputPrice,
    cache_read_price: cacheReadPrice,
    cache_write_price: cacheWritePrice,
    per_call_price: perCallPrice,
    importable: draft.importable,
    stats_level: draft.statsLevel,
    user_rpm_limit: userRpmLimit,
    model_rpm_limit: modelRpmLimit,
  }
}
