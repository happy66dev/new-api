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
// ----------------------------------------------------------------------------
// Pricing Types
// ----------------------------------------------------------------------------

export type PricingVendor = {
  id: number
  name: string
  icon?: string
  description?: string
}

export type BillingUsageUnit = 'second' | 'count' | 'token' | 'credit'

export type BillingUsageFieldSchema = {
  type?: 'number' | 'boolean'
  unit?: BillingUsageUnit
  enum?: string[]
  enumLabels?: Record<string, string | Record<string, string>>
  description?: string | Record<string, string>
}

export type BillingUsageSchema = Record<string, BillingUsageFieldSchema>

export type BillingUsageExample = {
  label: string
  facts: Record<string, string | number>
}

/**
 * 某个分组对某个模型的定制定价喵。
 *
 * 同一个模型 id 在不同分组下可以有完全不同的计费方式和价格（比如 A 组按次、B 组按量），
 * 后端只会下发「真的配过定制」的分组；没出现在 `group_pricing` 里的分组继续用模型顶层的
 * 全局价格字段喵。
 *
 * 约定喵：
 * - 这里的价格是「未乘分组倍率」的基础价，分组倍率仍由前端按 `group_ratio` 另乘，
 *   与后端「分组定制价 × 分组倍率 = 最终价」的语义一致喵。
 * - `billing_mode` 为空即代表「这个分组不是阶梯计费」，这条 entry 完全可信，
 *   不需要再回落去看模型顶层的 `billing_mode` 喵。
 */
export type GroupPricingEntry = {
  /** 0 表示按量计费，1 表示按次计费，与 PricingModel.quota_type 同义喵。 */
  quota_type: number
  model_ratio: number
  model_price: number
  completion_ratio: number
  cache_ratio?: number | null
  create_cache_ratio?: number | null
  image_ratio?: number | null
  audio_ratio?: number | null
  audio_completion_ratio?: number | null
  billing_mode?: string
  billing_expr?: string
}

/**
 * 按候选价格计费时全局虚拟模型的价格范围喵。
 *
 * 数值已按实扣口径计算（候选分组定价 × 分组倍率），与实际扣费一致；
 * 按量与按次分开给出，混合时两种都显示喵。
 */
export type VirtualModelPriceRange = {
  /** 是否存在按量计费的内部候选喵。 */
  has_per_token: boolean
  /** 按量计费的最低输入价，单位：美元/百万 token喵。 */
  per_token_min: number
  /** 按量计费的最高输入价，单位：美元/百万 token喵。 */
  per_token_max: number
  /** 是否存在按次计费的内部候选喵。 */
  has_per_call: boolean
  /** 按次计费的最低单价，单位：美元/次喵。 */
  per_call_min: number
  /** 按次计费的最高单价，单位：美元/次喵。 */
  per_call_max: number
  /** 不计费的自定义候选数量，单位：个喵。 */
  free_candidate_count: number
}

/**
 * 独立定价时管理员填写的原始金额喵。
 * 单位：输入/输出/缓存读取/缓存写入为美元/百万 token，按次单价为美元/次；均未乘分组倍率喵。
 */
export type VirtualModelFixedPrices = {
  /** 输入价，单位：美元/百万 token喵。 */
  input_price: number
  /** 输出价，单位：美元/百万 token喵。 */
  output_price: number
  /** 缓存读取价，单位：美元/百万 token喵。 */
  cache_read_price: number
  /** 缓存写入价，单位：美元/百万 token喵。 */
  cache_write_price: number
  /** 按次单价，单位：美元/次喵。 */
  per_call_price: number
}

export type PricingModel = {
  id: number
  model_name: string
  description?: string
  icon?: string
  vendor_id?: number
  vendor_name?: string
  vendor_icon?: string
  vendor_description?: string
  quota_type: number
  model_ratio: number
  completion_ratio: number
  model_price?: number
  cache_ratio?: number | null
  create_cache_ratio?: number | null
  image_ratio?: number | null
  audio_ratio?: number | null
  audio_completion_ratio?: number | null
  enable_groups: string[]
  tags?: string
  /** 条目来源标记；用户共享模型固定为 "user-shared" 喵。 */
  owner_by?: string
  supported_endpoint_types?: string[]
  key?: string
  group_ratio?: Record<string, number>
  /** 分组名 -> 该分组的定制定价；只包含真的配过定制的分组喵。 */
  group_pricing?: Record<string, GroupPricingEntry>
  /** Billing mode (e.g. "tiered_expr") used to flag dynamic pricing */
  billing_mode?: string
  /** Raw expression describing dynamic / tiered billing */
  billing_expr?: string
  /** Task-plugin usage facts and their billing units. */
  billing_usage_schema?: BillingUsageSchema
  /** Display-only labeled usage vectors for pricing examples. */
  billing_usage_examples?: BillingUsageExample[]
  /** Pricing version returned by backend, useful for cache busting */
  pricing_version?: string
  /**
   * 用户共享模型条目专用字段（owner_by === 'user-shared'）喵：
   * 共享剩余额度与上限对所有查看者可见；余额/可用额度仅属主可见喵。
   */
  share_remaining_cents?: number
  share_limit_cents?: number
  share_owner_user_id?: number
  balance_cents?: number
  available_cents?: number
  /**
   * 全局虚拟模型条目专用字段（owner_by === 'virtual'）喵：
   * 普通模型与用户共享模型不填充。
   */
  /** 全局虚拟模型编号，详情与导入入口据此请求后端喵。 */
  virtual_model_id?: number
  /** 计费方式：candidate 按候选价格，fixed 独立定价喵。 */
  virtual_pricing_mode?: 'candidate' | 'fixed'
  /** 按候选价格计费时的价格范围，按实扣口径计算喵。 */
  virtual_price_range?: VirtualModelPriceRange
  /** 独立定价时管理员填写的原始金额，未乘分组倍率喵。 */
  virtual_fixed_prices?: VirtualModelFixedPrices
  /** 独立定价的实扣价：结构与 virtual_fixed_prices 相同，金额已乘调用者分组倍率；调用者分组未配置倍率时为空喵。 */
  virtual_fixed_prices_billed?: VirtualModelFixedPrices | null
  /** 是否允许普通用户把该模型导入到自己名下喵。 */
  virtual_importable?: boolean
  /** 统计级别：virtual 按虚拟模型本身，candidate 按命中候选喵。 */
  virtual_stats_level?: string
  /** 候选数量，含停用候选，单位：个喵。 */
  virtual_candidate_count?: number
  /**
   * Optional model metadata fields reserved for backend-provided catalog data.
   * Keep them data-driven; do not synthesize display values on the client.
   */
  context_length?: number
  max_output_tokens?: number
  knowledge_cutoff?: string
  release_date?: string
  parameter_count?: string
  input_modalities?: Modality[]
  output_modalities?: Modality[]
  capabilities?: ModelCapability[]
}

/** Input/output modalities supported by a model. */
export type Modality = 'text' | 'image' | 'audio' | 'video' | 'file'

/** Functional capabilities a model exposes. */
export type ModelCapability =
  | 'function_calling'
  | 'streaming'
  | 'vision'
  | 'json_mode'
  | 'structured_output'
  | 'reasoning'
  | 'tools'
  | 'system_prompt'
  | 'web_search'
  | 'code_interpreter'
  | 'caching'
  | 'embeddings'

export type PricingData = {
  success: boolean
  message?: string
  data: PricingModel[]
  vendors: PricingVendor[]
  group_ratio: Record<string, number>
  usable_group: Record<string, { desc: string; ratio: number }>
  model_square_group_descriptions?: Record<string, string>
  supported_endpoint: Record<string, string>
  auto_groups: string[]
  model_square_groups?: string[]
  /** 分组分类映射：键为分组名、值为分类名，未配置分类的分组不会出现喵。 */
  model_square_group_categories?: Record<string, string>
}

/** 详情接口里单个候选的价格喵。 */
export type GlobalVirtualModelSquareCandidatePrice = {
  /** 是否向调用者计费；自定义上游候选一律不计费喵。 */
  billable: boolean
  /** 是否按次计费喵。 */
  use_price: boolean
  /** 按量计费的输入价，单位：美元/百万 token（已乘分组倍率）喵。 */
  per_token_input_price: number
  /** 按次计费的单价，单位：美元/次（已乘分组倍率）喵。 */
  per_call_price: number
}

/** 详情接口里单个候选的实况喵。 */
export type GlobalVirtualModelSquareCandidateStatus = {
  /** 窗口内成功率，取值 0~1喵。 */
  availability: number
  /** 平均延迟，单位：毫秒喵。 */
  avg_latency_ms: number
  /** 平均首字耗时，单位：毫秒喵。 */
  avg_ttft_ms: number
  /** 窗口内请求数，单位：次喵。 */
  request_count: number
  /** 最近一次调用是否成功喵。 */
  last_success: boolean
  /** 最近一次失败分类喵。 */
  last_error: string
}

/** 详情接口里单个候选的冻结情况喵。 */
export type GlobalVirtualModelSquareCandidateFreeze = {
  /** 手动冻结到期时间（Unix 秒），零表示未手动冻结喵。 */
  manual_frozen_until: number
  /** 自动冻结到期时间（Unix 秒），零表示未自动冻结喵。 */
  auto_frozen_until: number
  /** 最近一次失败分类喵。 */
  last_failure_class: string
}

/** 详情接口里单个候选的失败次数计数喵。 */
export type GlobalVirtualModelSquareCandidateFailureCount = {
  /** 候选级自动避险的连续失败次数，单位：次喵。 */
  consecutive_fails: number
  /** 规则序号到连续失败次数的映射，单位：次喵。 */
  rule_failure_counts: Record<string, number>
}

/** 详情接口里单条候选级失败规则喵。 */
export type GlobalVirtualModelSquareFailureRule = {
  /** 规则序号，决定匹配优先级喵。 */
  rule_order: number
  /** 状态码匹配下界喵。 */
  http_status: number
  /** 状态码匹配上界，零表示只匹配下界单值喵。 */
  http_status_max: number
  /** 错误分类匹配喵。 */
  error_class: string
  /** 失败后的动作：retry / next / freeze / passthrough喵。 */
  action: string
  /** 冻结秒数，单位：秒喵。 */
  freeze_seconds: number
  /** 规则级连续失败阈值，单位：次喵。 */
  consecutive_failure_threshold: number
}

/** 详情接口里单个候选的展示内容喵。 */
export type GlobalVirtualModelSquareCandidate = {
  /** 候选在链上的序号，从 1 起喵。 */
  order: number
  /** 候选编号，仅用于展示与排查喵。 */
  candidate_id: number
  /** 候选来源：internal 内部模型，custom 自定义上游喵。 */
  source_type: string
  /** 候选显示名；模型名被脱敏时后端下发占位名喵。 */
  label: string
  /** 内部候选的分组；被脱敏时为空喵。 */
  group_name: string
  /** 候选是否启用喵。 */
  enabled: boolean
  /** 调用者当前是否可能命中该候选喵。 */
  hittable: boolean
  /** 无法命中的原因：disabled / manual_freeze / auto_freeze / no_permission喵。 */
  unhittable_reason?: string
  /** 该候选是否允许被导入喵。 */
  importable: boolean
  /** 该候选是否有元素被脱敏喵。 */
  masked: boolean
  /** 候选下发的推理强度等级（minimal / low / medium / high / xhigh / max）；未设置为空串喵。 */
  reasoning_effort?: string
  /** 普通用户查看且该候选把推理强度纳入脱敏时为 true，管理员恒为 false喵。 */
  reasoning_effort_masked?: boolean
  /** 候选价格；被脱敏或不可用时缺失喵。 */
  price?: GlobalVirtualModelSquareCandidatePrice | null
  /** 候选实况；被脱敏或不可用时缺失喵。 */
  status?: GlobalVirtualModelSquareCandidateStatus | null
  /** 候选冻结情况；被脱敏或不可用时缺失喵。 */
  freeze?: GlobalVirtualModelSquareCandidateFreeze | null
  /** 候选失败计数；被脱敏或不可用时缺失喵。 */
  failure_count?: GlobalVirtualModelSquareCandidateFailureCount | null
  /** 候选级失败规则；被脱敏或不可用时缺失喵。 */
  failure_rules?: GlobalVirtualModelSquareFailureRule[] | null
}

/** 全局虚拟模型在模型广场的详情响应喵。 */
export type GlobalVirtualModelSquareDetail = {
  /** 全局虚拟模型编号喵。 */
  virtual_model_id: number
  /** 对外调用名，形如 virtual/<名字>喵。 */
  model_name: string
  /** 展示名称；设置别名时返回别名喵。 */
  display_name: string
  /** 模型简介喵。 */
  description: string
  /** 图标键名喵。 */
  icon: string
  /** 计费方式：candidate / fixed喵。 */
  pricing_mode: string
  /** 独立定价的原始金额，未乘分组倍率喵。 */
  fixed_prices?: VirtualModelFixedPrices | null
  /** 独立定价的实扣价：结构与 fixed_prices 相同，金额已乘调用者分组倍率；调用者分组未配置倍率时为空喵。 */
  fixed_prices_billed?: VirtualModelFixedPrices | null
  /** 是否允许被导入喵。 */
  importable: boolean
  /** 统计级别喵。 */
  stats_level: string
  /** 注册地分组喵。 */
  square_groups: string[]
  /** 每个用户每分钟的请求上限，单位：次/分钟；0 表示不限喵。 */
  user_rpm_limit: number
  /** 该虚拟模型所有用户合计每分钟的请求上限，单位：次/分钟；0 表示不限喵。 */
  model_rpm_limit: number
  /** 候选详情列表，按链上顺序排列喵。 */
  candidates: GlobalVirtualModelSquareCandidate[]
}

/** 导入时被跳过的候选及原因喵。 */
export type GlobalVirtualModelSquareImportSkippedCandidate = {
  /** 候选在源模型链上的序号，从 1 起喵。 */
  order: number
  /** 候选来源：internal / custom喵。 */
  source: string
  /** 稳定的跳过原因码，前端按语言展示喵。 */
  reason: string
  /** 后端给出的中性说明，作为未知原因码的兜底文案喵。 */
  message: string
}

/** 导入成功后的结果喵。 */
export type GlobalVirtualModelSquareImportResult = {
  /** 导入的候选数量，单位：个喵。 */
  imported_candidate_count: number
  /** 被跳过的候选及原因喵。 */
  skipped_candidates: GlobalVirtualModelSquareImportSkippedCandidate[]
}

/** 导入接口的原始响应契约喵。 */
export type GlobalVirtualModelSquareImportResponse = {
  success: boolean
  message?: string
  data?: GlobalVirtualModelSquareImportResult
}

export type TokenUnit = 'M' | 'K'
export type PriceType =
  | 'input'
  | 'output'
  | 'cache'
  | 'create_cache'
  | 'image'
  | 'audio_input'
  | 'audio_output'
export type QuotaType = 0 | 1 // 0: token-based, 1: per-request
