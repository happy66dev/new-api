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
import {
  getServerErrorMessage,
  getServerErrorMessageKey,
  getServerErrorSources,
} from '@/lib/server-error-message'

import type {
  GlobalVirtualModelSquareCandidate,
  GlobalVirtualModelSquareFailureRule,
  GlobalVirtualModelSquareImportSkippedCandidate,
  PricingModel,
} from '../types'

// ----------------------------------------------------------------------------
// 全局虚拟模型在模型广场里的纯逻辑：条目识别、候选分组、文案键与导入错误解析喵。
// 这里不做任何网络请求与界面渲染，方便单元测试直接覆盖边界输入喵。
// ----------------------------------------------------------------------------

/** 翻译函数签名：组件传入 useTranslation 的 t，测试传入简单桩函数喵。 */
export type TranslateFn = (
  key: string,
  options?: Record<string, unknown>
) => string

/** 无法命中原因码到 i18n 键的映射，键与后端下发的 unhittable_reason 一一对应喵。 */
const UNHITTABLE_REASON_LABEL_KEYS: Record<string, string> = {
  // 候选被停用喵。
  disabled: 'Disabled',
  // 候选被管理员手动冻结喵。
  manual_freeze: 'Manually frozen',
  // 候选因连续失败被自动冻结喵。
  auto_freeze: 'Automatically frozen',
  // 调用者没有该候选分组的权限喵。
  no_permission: 'No group permission',
}

/** 候选来源到 i18n 键的映射喵。 */
const CANDIDATE_SOURCE_LABEL_KEYS: Record<string, string> = {
  // 站内渠道里的真实模型喵。
  internal: 'Internal model',
  // 管理员直填凭据的自定义上游喵。
  custom: 'Custom upstream',
}

/** 已知错误分类到 i18n 键的映射，未登记的分类保留原始值便于排查喵。 */
const ERROR_CLASS_LABEL_KEYS: Record<string, string> = {
  // 请求超过超时阈值喵。
  timeout: 'Timeout',
  // 流式响应中途静默喵。
  stalled_stream: 'Stalled stream',
  // 伪流在结束标记前中断喵。
  stream_cut: 'Stream cut',
}

/** 失败规则动作到 i18n 键的映射，与虚拟模型控制台的用词保持一致喵。 */
const FAILURE_ACTION_LABEL_KEYS: Record<string, string> = {
  // 重试当前候选喵。
  retry: 'Retry current candidate',
  // 切换到下一个候选喵。
  next: 'Use next candidate',
  // 冻结当前候选喵。
  freeze: 'Freeze candidate',
  // 把上游错误原样返回给调用方喵。
  passthrough: 'Return upstream error',
}

/** 导入跳过原因码到 i18n 键的映射，键与后端下发的 reason 一一对应喵。 */
const IMPORT_SKIP_REASON_MESSAGE_KEYS: Record<string, string> = {
  // 自定义上游候选不随导入复制喵。
  custom_candidate_dropped:
    'Custom upstream candidates are not copied during import',
  // 候选级导入开关关闭喵。
  candidate_not_importable: 'This candidate does not allow import',
  // 候选没有配置分组喵。
  group_not_configured: 'This candidate has no group configured',
  // 候选使用了虚拟模型不支持的自动分组喵。
  auto_group_not_supported:
    'This candidate uses the automatic group, which virtual models do not support',
  // 调用者没有该候选分组的访问权限喵。
  group_not_accessible: "Your account cannot access this candidate's group",
  // 该分组下没有这个模型的可用渠道喵。
  model_not_available_in_group:
    "This model has no available channel in the candidate's group",
}

/** 推理强度等级到 i18n 键的映射，键与后端下发的 reasoning_effort 取值一一对应喵。 */
const REASONING_EFFORT_LABEL_KEYS: Record<string, string> = {
  // 最低推理强度喵。
  minimal: 'Minimal',
  // 低推理强度喵。
  low: 'Low',
  // 中等推理强度喵。
  medium: 'Medium',
  // 高推理强度喵。
  high: 'High',
  // 超高推理强度喵。
  xhigh: 'Extra high',
  // 最高推理强度喵。
  max: 'Max',
}

/** 导入错误码到 i18n 键的映射；重名错误码已在全局错误文案表登记，这里不重复登记喵。 */
const IMPORT_ERROR_MESSAGE_KEYS: Record<string, string> = {
  // 模型级导入开关关闭喵。
  virtual_model_import_disabled: 'This virtual model does not allow import',
  // 没有任何可导入的候选喵。
  virtual_model_import_nothing_importable:
    'This virtual model has no candidates available to your account',
}

/** 后端在模型名被脱敏或缺失时下发的占位名形如「候选 N」，这里据此换成本地化文案喵。 */
const BACKEND_CANDIDATE_PLACEHOLDER = /^候选\s+\d+$/

/** 导入后模型标识的最大长度，与后端 NormalizeVirtualModelName 保持一致，单位：字符喵。 */
const VIRTUAL_IMPORT_NAME_MAX_LENGTH = 96

/** 导入后模型标识允许的字符集，与后端校验规则保持一致喵。 */
const VIRTUAL_IMPORT_NAME_PATTERN = /^[A-Za-z0-9_-]+$/

/** 导入名称的校验结果：成功给出规范化名称，失败给出原因供界面选择文案喵。 */
export type VirtualImportNameResult =
  | { ok: true; name: string }
  | { ok: false; reason: 'empty' | 'invalid' }

/** 候选按「可以命中 / 无法命中」分堆后的结果喵。 */
export type VirtualCandidatePartition = {
  /** 当前可能命中的候选，按链上顺序排列喵。 */
  hittable: GlobalVirtualModelSquareCandidate[]
  /** 当前无法命中的候选，按链上顺序排列喵。 */
  unhittable: GlobalVirtualModelSquareCandidate[]
}

/** 规则级连续失败次数的展示条目喵。 */
export type VirtualRuleFailureCountEntry = {
  /** 规则序号喵。 */
  ruleOrder: number
  /** 连续失败次数，单位：次喵。 */
  count: number
}

/** 判断模型广场条目是否为全局虚拟模型喵。 */
export function isGlobalVirtualModel(model: PricingModel): boolean {
  // 喵~防御：条目为空时按非虚拟模型处理，避免详情分支空指针喵。
  if (!model) return false
  // 后端固定用 owner_by === 'virtual' 标记全局虚拟模型条目喵。
  return model.owner_by === 'virtual'
}

/** 读取条目的候选数量，字段缺失或非法时返回 null 由调用方决定不展示喵。 */
export function getVirtualCandidateCount(model: PricingModel): number | null {
  // 喵~防御：条目为空时返回 null，避免读取属性报错喵。
  if (!model) return null
  // 候选数量必须是有限的非负整数，否则不展示，避免渲染出 NaN 喵。
  const count = model.virtual_candidate_count
  if (typeof count !== 'number' || !Number.isFinite(count) || count < 0) {
    return null
  }
  return Math.floor(count)
}

/** 把候选按「可以命中 / 无法命中」分成两堆，保持链上顺序喵。 */
export function partitionVirtualCandidates(
  candidates: GlobalVirtualModelSquareCandidate[] | null | undefined
): VirtualCandidatePartition {
  // 两堆都从空数组起步，保证缺失输入时调用方拿到稳定的结构喵。
  const hittable: GlobalVirtualModelSquareCandidate[] = []
  const unhittable: GlobalVirtualModelSquareCandidate[] = []
  // 喵~防御：候选列表缺失或不是数组时按空列表处理，避免遍历空值喵。
  if (!Array.isArray(candidates)) return { hittable, unhittable }
  for (const candidate of candidates) {
    // 喵~防御：跳过空候选，避免渲染出没有内容的卡片喵。
    if (!candidate) continue
    if (candidate.hittable) {
      hittable.push(candidate)
      continue
    }
    unhittable.push(candidate)
  }
  return { hittable, unhittable }
}

/** 把无法命中的原因码翻译成中性文案，未知原因码给出统一兜底喵。 */
export function getVirtualUnhittableReasonLabel(
  reason: string | null | undefined,
  t: TranslateFn
): string {
  // 原因码必须是字符串才查表，否则直接走兜底喵。
  const labelKey =
    typeof reason === 'string'
      ? UNHITTABLE_REASON_LABEL_KEYS[reason]
      : undefined
  // 喵~防御：未知原因码不直接暴露后端原始值，统一显示中性文案喵。
  return t(labelKey ?? 'Currently unavailable')
}

/** 把候选下发的推理强度等级翻译成展示文案喵。 */
export function getVirtualReasoningEffortLabel(
  reasoningEffort: string | null | undefined,
  t: TranslateFn
): string {
  // 喵~防御：非字符串输入（字段缺失或旧后端）按空值处理，避免调用 trim 报错喵。
  const trimmed =
    typeof reasoningEffort === 'string' ? reasoningEffort.trim() : ''
  // 空串表示该候选没有覆盖推理强度，后端会把调用方的请求原样透传喵。
  if (trimmed === '') return t('Do not override')
  // 已知等级按语言展示，大小写不敏感，避免后端写成 XHigh 时漏翻喵。
  const labelKey = REASONING_EFFORT_LABEL_KEYS[trimmed.toLowerCase()]
  // 喵~防御：未知等级保留原始值便于排查，不直接显示空白喵。
  return labelKey ? t(labelKey) : trimmed
}

/** 把候选来源翻译成中性文案，未知来源保留原始值喵。 */
export function getVirtualCandidateSourceLabel(
  sourceType: string | null | undefined,
  t: TranslateFn
): string {
  // 来源必须是字符串才查表喵。
  const labelKey =
    typeof sourceType === 'string'
      ? CANDIDATE_SOURCE_LABEL_KEYS[sourceType]
      : undefined
  if (labelKey) return t(labelKey)
  // 喵~防御：来源为空时给出中性占位，避免卡片出现空白喵。
  const rawSource = typeof sourceType === 'string' ? sourceType.trim() : ''
  return rawSource !== '' ? rawSource : t('Unknown')
}

/** 把错误分类翻译成中性文案；空分类返回 null，由调用方显示「无」喵。 */
export function getVirtualErrorClassLabel(
  errorClass: string | null | undefined,
  t: TranslateFn
): string | null {
  // 喵~防御：非字符串或空串一律视为没有分类，避免渲染空白喵。
  const trimmed = typeof errorClass === 'string' ? errorClass.trim() : ''
  if (trimmed === '') return null
  // 已知分类按语言展示，未知分类保留原始值便于排查喵。
  const labelKey = ERROR_CLASS_LABEL_KEYS[trimmed]
  return labelKey ? t(labelKey) : trimmed
}

/** 把失败规则动作翻译成中性文案，未知动作保留原始值喵。 */
export function getVirtualFailureActionLabel(
  action: string | null | undefined,
  t: TranslateFn
): string {
  // 动作必须是字符串才查表喵。
  const labelKey =
    typeof action === 'string' ? FAILURE_ACTION_LABEL_KEYS[action] : undefined
  if (labelKey) return t(labelKey)
  // 喵~防御：动作为空时给出中性占位，避免表格出现空白单元格喵。
  const rawAction = typeof action === 'string' ? action.trim() : ''
  return rawAction !== '' ? rawAction : t('Unknown')
}

/** 把失败规则的状态码区间格式化成文本；null 表示不限状态码喵。 */
export function getVirtualFailureStatusText(
  rule: GlobalVirtualModelSquareFailureRule
): string | null {
  // 喵~防御：规则为空时按不限状态码处理，避免读取属性报错喵。
  if (!rule) return null
  // 上下界都必须是有限整数才可信，否则按不限状态码处理喵。
  const lower = Number(rule.http_status)
  const upper = Number(rule.http_status_max)
  if (!Number.isFinite(lower) || !Number.isFinite(upper)) return null
  // 区间上界有效且不小于下界时显示区间喵。
  if (upper > 0 && upper >= lower) return `${lower}–${upper}`
  // 只有下界有效时显示单个状态码喵。
  if (lower > 0) return String(lower)
  // 零表示不限制状态码，交给调用方显示「任意状态码」喵。
  return null
}

/** 读取候选显示名；后端占位名或空名换成本地化的「候选 N」喵。 */
export function getVirtualCandidateLabel(
  candidate: GlobalVirtualModelSquareCandidate,
  t: TranslateFn
): string {
  // 喵~防御：候选为空时直接给出序号占位，避免读取属性报错喵。
  if (!candidate) return t('Candidate {{index}}', { index: 1 })
  // 显示名必须是字符串才使用，空白一律视为没有名字喵。
  const label =
    typeof candidate.label === 'string' ? candidate.label.trim() : ''
  // 后端在模型名被脱敏或缺失时下发「候选 N」占位，这里换成本地化文案，避免英文界面出现中文占位喵。
  if (label === '' || BACKEND_CANDIDATE_PLACEHOLDER.test(label)) {
    return t('Candidate {{index}}', { index: candidate.order })
  }
  return label
}

/** 判断某个冻结到期时间是否仍然生效；零值与非有限数一律视为未冻结喵。 */
export function isVirtualFreezeActive(
  untilSeconds: number | null | undefined,
  nowSeconds: number
): boolean {
  // 喵~防御：非有限数、零值与已到期时间都按未冻结处理，避免误报冻结状态喵。
  if (typeof untilSeconds !== 'number' || !Number.isFinite(untilSeconds)) {
    return false
  }
  return untilSeconds > nowSeconds
}

/** 把冻结到期时间（Unix 秒）格式化成界面可读的本地时间文本喵。 */
export function formatVirtualFreezeTime(untilSeconds: number): string {
  // 喵~防御：非有限数不参与格式化，返回占位符避免出现 Invalid Date 喵。
  if (!Number.isFinite(untilSeconds)) return '—'
  return new Date(untilSeconds * 1000).toLocaleString()
}

/** 把规则级连续失败计数整理成按规则序号排序的展示条目喵。 */
export function getVirtualRuleFailureCountEntries(
  counts: Record<string, number> | null | undefined
): VirtualRuleFailureCountEntry[] {
  // 喵~防御：计数表缺失或不是对象时返回空数组，避免遍历空值喵。
  if (!counts || typeof counts !== 'object') return []
  const entries: VirtualRuleFailureCountEntry[] = []
  for (const [ruleOrderText, countValue] of Object.entries(counts)) {
    // 规则序号与次数都必须是有限数字，非法条目直接跳过喵。
    const ruleOrder = Number(ruleOrderText)
    const count = Number(countValue)
    if (!Number.isFinite(ruleOrder) || !Number.isFinite(count)) continue
    entries.push({ ruleOrder, count })
  }
  // 按规则序号升序排列，与失败规则的展示顺序一致喵。
  entries.sort((left, right) => left.ruleOrder - right.ruleOrder)
  return entries
}

/** 校验并规范化导入后的模型标识，规则与后端 NormalizeVirtualModelName 保持一致喵。 */
export function normalizeVirtualImportName(
  input: string | null | undefined
): VirtualImportNameResult {
  // 喵~防御：非字符串输入按空值处理，避免调用 trim 报错喵。
  const trimmed = typeof input === 'string' ? input.trim() : ''
  if (trimmed === '') return { ok: false, reason: 'empty' }
  // 用户可能连同固定前缀一起填写，这里先去掉前缀再校验喵。
  const withoutPrefix = trimmed.startsWith('virtual/')
    ? trimmed.slice('virtual/'.length)
    : trimmed
  // 超长或含非法字符一律拒绝，与后端返回的错误口径一致喵。
  if (
    withoutPrefix.length > VIRTUAL_IMPORT_NAME_MAX_LENGTH ||
    !VIRTUAL_IMPORT_NAME_PATTERN.test(withoutPrefix)
  ) {
    return { ok: false, reason: 'invalid' }
  }
  // 后端会转成小写存储，前端提前转好让预览与实际一致喵。
  return { ok: true, name: withoutPrefix.toLowerCase() }
}

/** 把导入跳过原因翻译成中性文案；未知原因码回落到后端说明喵。 */
export function describeVirtualImportSkipReason(
  reason: string | null | undefined,
  message: string | null | undefined,
  t: TranslateFn
): string {
  // 原因码必须是字符串才查表喵。
  const messageKey =
    typeof reason === 'string'
      ? IMPORT_SKIP_REASON_MESSAGE_KEYS[reason]
      : undefined
  if (messageKey) return t(messageKey)
  // 喵~防御：未知原因码回落到后端说明，说明也为空时给出中性兜底，避免出现空白喵。
  const fallbackMessage = typeof message === 'string' ? message.trim() : ''
  return fallbackMessage !== ''
    ? fallbackMessage
    : t('This candidate was skipped')
}

/** 判断一个值是不是普通对象，用于安全读取错误响应体里的字段喵。 */
function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object'
}

/** 把跳过条目里的字段收敛成稳定结构，字段缺失时补空串喵。 */
function toSkippedCandidate(
  value: unknown
): GlobalVirtualModelSquareImportSkippedCandidate | null {
  // 喵~防御：非对象条目直接丢弃，避免渲染出空行喵。
  if (!isRecord(value)) return null
  // 序号必须是有限数字，否则无法定位是哪条候选被跳过喵。
  const order = Number(value.order)
  if (!Number.isFinite(order)) return null
  return {
    order,
    // 来源、原因码与说明都按字符串读取，缺失时补空串喵。
    source: typeof value.source === 'string' ? value.source : '',
    reason: typeof value.reason === 'string' ? value.reason : '',
    message: typeof value.message === 'string' ? value.message : '',
  }
}

/**
 * 从导入失败的错误里取出后端响应体喵。
 * 只认「业务失败响应体」与「axios 响应体」，不把 axios 自身的 code（例如 ERR_BAD_REQUEST）当成业务错误码喵。
 */
function readImportErrorPayload(
  error: unknown
): Record<string, unknown> | null {
  for (const source of getServerErrorSources(error)) {
    // 喵~防御：来源不是对象时跳过，避免读取属性报错喵。
    if (!isRecord(source)) continue
    // 业务层用 createServerError 抛出的响应体：success 为 false 且带稳定错误码喵。
    if (source.success === false && typeof source.code === 'string') {
      return source
    }
    // axios 非 2xx 响应：业务错误码在 response.data 里喵。
    if (isRecord(source.response) && isRecord(source.response.data)) {
      const responseData = source.response.data
      if (typeof responseData.code === 'string') return responseData
    }
  }
  return null
}

/** 读取导入失败时的稳定错误码；取不到时返回 null，由调用方走兜底文案喵。 */
export function getVirtualImportErrorCode(error: unknown): string | null {
  // 响应体缺失时没有错误码可读喵。
  const payload = readImportErrorPayload(error)
  if (!payload) return null
  // 错误码必须是字符串才返回，避免把 undefined 传给文案表喵。
  return typeof payload.code === 'string' ? payload.code : null
}

/** 读取导入失败时后端附带的跳过清单；结构非法时返回空数组喵。 */
export function getVirtualImportSkippedCandidates(
  error: unknown
): GlobalVirtualModelSquareImportSkippedCandidate[] {
  // 响应体缺失时没有跳过清单可读喵。
  const payload = readImportErrorPayload(error)
  // 喵~防御：跳过清单不是数组时按空列表处理，避免遍历空值喵。
  const skippedCandidates = payload?.skipped_candidates
  if (!Array.isArray(skippedCandidates)) return []
  // 逐条收敛结构，丢弃无法定位序号的畸形条目喵。
  const normalized: GlobalVirtualModelSquareImportSkippedCandidate[] = []
  for (const skippedCandidate of skippedCandidates) {
    const normalizedCandidate = toSkippedCandidate(skippedCandidate)
    if (normalizedCandidate) normalized.push(normalizedCandidate)
  }
  return normalized
}

/** 把导入失败的错误翻译成中性可读的文案；已知错误码按语言展示，未知错误保留服务端原因喵。 */
export function describeVirtualImportError(
  error: unknown,
  t: TranslateFn,
  fallbackMessage: string
): string {
  // 已登记的稳定错误码（例如重名）优先走全局错误文案表，保证与其它页面一致喵。
  const registryKey = getServerErrorMessageKey(error)
  if (registryKey) return t(registryKey)
  // 本地登记的导入错误码按语言展示喵。
  const errorCode = getVirtualImportErrorCode(error)
  const messageKey = errorCode
    ? IMPORT_ERROR_MESSAGE_KEYS[errorCode]
    : undefined
  if (messageKey) return t(messageKey)
  // 喵~防御：未知错误保留服务端具体原因，取不到时用调用方的中性兜底文案喵。
  return getServerErrorMessage(error, fallbackMessage)
}
