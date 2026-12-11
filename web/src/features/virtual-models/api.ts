import { api } from '@/lib/api'

// VirtualModelScope 标记一次管理请求的作用域：personal 走属主隔离的个人接口，global 走管理员的全局接口喵。
// 两种作用域在后端共用同一套处理函数，只是基础路径不同；全局路径由后端中间件强制管理员鉴权喵。
export type VirtualModelScope = 'personal' | 'global'

// VIRTUAL_MODEL_PERSONAL_BASE_PATH 是个人虚拟模型接口的基础路径喵。
const VIRTUAL_MODEL_PERSONAL_BASE_PATH = '/api/virtual-models'
// VIRTUAL_MODEL_GLOBAL_BASE_PATH 是管理员全局虚拟模型接口的基础路径喵。
const VIRTUAL_MODEL_GLOBAL_BASE_PATH = '/api/virtual-models/admin'

// virtualModelBasePath 按作用域返回接口基础路径，避免每个函数各自拼路径产生漂移喵。
export function virtualModelBasePath(scope: VirtualModelScope = 'personal'): string {
  // 喵~防御：只有显式的 global 才走管理员路径，其余取值一律按个人处理，避免普通用户请求落到管理员接口喵。
  return scope === 'global' ? VIRTUAL_MODEL_GLOBAL_BASE_PATH : VIRTUAL_MODEL_PERSONAL_BASE_PATH
}

// VirtualModelMaskField 是候选级可脱敏的元素，取值与后端白名单完全一致喵。
export type VirtualModelMaskField =
  | 'model_name'
  | 'group'
  | 'price'
  | 'status'
  | 'freeze'
  | 'failure_count'
  | 'failure_rules'
  // reasoning_effort 是候选脱敏元素里新增的一项：隐藏该候选覆盖的推理强度喵。
  | 'reasoning_effort'

// VirtualModelPricingMode 是全局虚拟模型的计费方式：candidate 按命中候选价格，fixed 使用独立定价喵。
export type VirtualModelPricingMode = 'candidate' | 'fixed'

// VirtualModelStatsLevel 是全局虚拟模型的统计级别：virtual 按虚拟模型本身聚合，candidate 按命中候选聚合喵。
export type VirtualModelStatsLevel = 'virtual' | 'candidate'

// VirtualModelCandidate 是控制面读取候选链时可安全展示的脱敏响应结构喵。
export type VirtualModelCandidate = {
  // id 是后端为候选分配的稳定标识，用于冻结和解除冻结操作喵。
  id: number
  stable_order: number
  source_type: 'internal' | 'custom' | string
  enabled: boolean
  max_retries: number
  timeout_seconds: number
  // hedge_threshold 连续失败自动避险阈值，达到该次数才冻结退避；零表示关闭自动避险喵。
  hedge_threshold?: number
  // hedge_freeze_seconds 达到连续失败阈值后的退避冻结秒数；阈值非零时必填且必须为正数喵。
  hedge_freeze_seconds?: number
  group_name?: string
  real_model_name?: string
  // 喵~防御：候选响应绝不声明或接收可回显的上游 API Key 喵。
  base_url?: string
  auth_style?: VirtualModelCandidateAuthStyle
  // 引用用户上游模型条目时非空，凭据与真实模型名以该条目为准喵。
  upstream_model_id?: number | null
  // frozen_until 当前手动冻结到期时间（Unix 秒），未冻结时缺省，供调用链页面展示已冻结徽章喵。
  frozen_until?: number
  failure_rules?: VirtualModelFailureRule[]
  // allow_cross_group_call 是候选级跨权限调用开关，仅全局虚拟模型可配置；个人模型恒为 false 喵。
  allow_cross_group_call?: boolean
  // mask_fields 是候选级脱敏元素列表，仅全局虚拟模型可配置；后端已按白名单过滤喵。
  mask_fields?: VirtualModelMaskField[]
  // importable 标记候选是否允许被导入，仅全局虚拟模型可配置；缺省时按允许处理喵。
  importable?: boolean
  // reasoning_effort 是候选命中后覆盖请求的推理强度；空串或缺省表示不覆盖喵。
  reasoning_effort?: string
}

// VirtualModelCandidateAuthStyle 限制自定义上游能使用的认证头协议喵。
export type VirtualModelCandidateAuthStyle = 'bearer' | 'api_key' | 'anthropic'

// VirtualModelCandidateInput 是仅用于写入候选链的结构，API Key 不会出现在读取响应中喵。
export type VirtualModelCandidateInput = {
  id?: number
  source_type: 'internal' | 'custom'
  enabled: boolean
  max_retries: number
  timeout_seconds: number
  // hedge_threshold 连续失败自动避险阈值，达到该次数才冻结退避；零表示关闭自动避险喵。
  // 喵~防御：写入时可省略，省略表示保持候选既有避险配置；显式传零才是关闭，
  // 候选链编辑器不管理避险配置，因此保存调用链时必须省略这两个字段喵。
  hedge_threshold?: number
  // hedge_freeze_seconds 达到连续失败阈值后的退避冻结秒数；阈值非零时必填且必须为正数喵。
  hedge_freeze_seconds?: number
  group_name?: string
  real_model_name?: string
  base_url?: string
  api_key?: string
  auth_style?: VirtualModelCandidateAuthStyle
  // 引用用户上游模型条目时非空，直填凭据字段可省略喵。
  upstream_model_id?: number | null
  // allow_cross_group_call 开启后调用者没有该候选分组权限也能调用并计价；仅全局虚拟模型提交该字段喵。
  allow_cross_group_call?: boolean
  // mask_fields 是要隐藏的候选元素；仅全局虚拟模型提交该字段，个人模型提交会被后端忽略喵。
  mask_fields?: VirtualModelMaskField[]
  // importable 标记候选是否允许被导入；仅全局虚拟模型提交该字段，省略表示保持候选既有值喵。
  importable?: boolean
  // reasoning_effort 是候选命中后覆盖请求的推理强度；候选保存是整体替换，因此始终提交该字段，空串表示不覆盖喵。
  reasoning_effort?: string
}

// VirtualModelCandidatesReplaceInput 将候选链与读取时模型版本作为同一个原子写入请求发送喵。
export type VirtualModelCandidatesReplaceInput = {
  version: number
  candidates: VirtualModelCandidateInput[]
}

export type VirtualModelBindingsInput = {
  token_ids: number[]
  version: number
}

export type VirtualModel = {
  id: number
  // owner_user_id 是属主编号；零表示系统级全局虚拟模型，个人模型为登录用户编号喵。
  owner_user_id?: number
  normalized_name: string
  display_name: string
  enabled: boolean
  loop_enabled: boolean
  total_timeout_seconds: number
  max_loop_rounds: number
  // 流转伪流：开启后上游流式全量缓存到 [DONE] 再一次性伪流发出，断流按处理措施决策喵。
  fake_stream_enabled: boolean
  stream_cut_action: 'retry' | 'next' | 'freeze' | 'passthrough' | ''
  stream_cut_retries: number
  // description 是模型广场卡片与详情展示的简介，仅全局虚拟模型使用喵。
  description?: string
  // icon 是模型广场卡片的图标键名，仅全局虚拟模型使用喵。
  icon?: string
  // alias 是展示与统计别名，未设置时回退为 virtual/<名字>，仅全局虚拟模型使用喵。
  alias?: string
  // square_visible 控制该模型是否出现在模型广场，仅全局虚拟模型使用喵。
  square_visible?: boolean
  // square_groups 是注册地分组的 JSON 数组文本（后端实体按文本列存储），读取后需解析成列表喵。
  square_groups?: string
  // pricing_mode 决定计费方式，空值等价于 candidate（兼容历史数据）喵。
  pricing_mode?: VirtualModelPricingMode | ''
  // input_price 独立定价的输入价，单位：美元/百万 token，零表示未配置喵。
  input_price?: number
  // output_price 独立定价的输出价，单位：美元/百万 token，零表示未配置喵。
  output_price?: number
  // cache_read_price 独立定价的缓存读取价，单位：美元/百万 token，零表示未单独配置喵。
  cache_read_price?: number
  // cache_write_price 独立定价的缓存写入价，单位：美元/百万 token，零表示未单独配置喵。
  cache_write_price?: number
  // per_call_price 独立定价的按次单价，单位：美元/次，零表示未配置按次计费喵。
  per_call_price?: number
  // importable 控制普通用户能否从模型广场导入该模型，仅全局虚拟模型使用喵。
  importable?: boolean
  // stats_level 决定统计口径，空值等价于 virtual（兼容历史数据）喵。
  stats_level?: VirtualModelStatsLevel | ''
  // user_rpm_limit 是每个用户每分钟最多请求数，整数，0 表示不限喵。
  user_rpm_limit?: number
  // model_rpm_limit 是该虚拟模型所有用户合计每分钟最多请求数，整数，0 表示不限喵。
  model_rpm_limit?: number
  version: number
  candidates?: VirtualModelCandidate[]
  binding_token_ids?: number[]
  // global_failure_rules 是模型级全局兜底失败规则，候选未配置规则时运行时按其决策喵。
  global_failure_rules?: VirtualModelFailureRule[]
}

// GlobalVirtualModelInput 是管理员创建或更新全局虚拟模型时提交的完整载荷喵。
// 它在个人模型字段之上追加广场展示、注册地分组、计费方式与统计级别；金额单位均为美元喵。
export type GlobalVirtualModelInput = VirtualModelInput & {
  description: string
  icon: string
  alias: string
  square_visible: boolean
  // square_groups 是注册地分组名列表，提交时是数组，后端校验每个分组必须是站点现存的真实分组喵。
  square_groups: string[]
  pricing_mode: VirtualModelPricingMode
  input_price: number
  output_price: number
  cache_read_price: number
  cache_write_price: number
  per_call_price: number
  importable: boolean
  stats_level: VirtualModelStatsLevel
  // user_rpm_limit 是每个用户每分钟最多请求数，整数，0 表示不限喵。
  user_rpm_limit: number
  // model_rpm_limit 是该虚拟模型所有用户合计每分钟最多请求数，整数，0 表示不限喵。
  model_rpm_limit: number
}

// GlobalVirtualModelCloneInput 是管理员克隆全局虚拟模型时提交的载荷；展示名称留空时沿用源模型喵。
export type GlobalVirtualModelCloneInput = {
  normalized_name: string
  display_name?: string
}

export type VirtualModelInput = {
  normalized_name: string
  display_name: string
  enabled: boolean
  loop_enabled: boolean
  total_timeout_seconds: number
  max_loop_rounds: number
  // 流转伪流配置：开启后上游流式全量缓存到 [DONE] 再一次性伪流发出喵。
  fake_stream_enabled: boolean
  // 目标模式断流处理措施已由全局兜底失败规则代替，保留可选字段仅兼容旧数据喵。
  stream_cut_action?: 'retry' | 'next' | 'freeze' | 'passthrough' | ''
  stream_cut_retries?: number
  version?: number
}

// VirtualModelVersionedDeleteInput 表示必须以读取时版本确认的删除请求喵。
export type VirtualModelVersionedDeleteInput = {
  version: number
}

// VirtualModelStatus 是虚拟模型整体状态响应，含整体指标与候选节点摘要喵。
export type VirtualModelStatus = {
  model: string
  enabled: boolean
  candidate_count: number
  enabled_candidates: number
  // 以下为实体状态检测新增字段：整体可用性/延迟/请求数/24h 序列/最近一次喵。
  availability: number
  avg_latency_ms: number
  avg_ttft_ms: number
  cache_hit_rate: number
  total_tokens: number
  request_count: number
  availability_24h: number[]
  // series 是逐小时桶明细，供 Overview 图表与性能抽屉展示喵。
  series: EntityProbeBucket[]
  last_at: number
  last_success: boolean
  last_latency_ms: number
  last_error: string
  // last_failure_at 最近一次失败调用时间戳，即使最近一次调用成功也保留喵。
  last_failure_at: number
  // last_failure_error 最近一次失败调用错误分类，即使最近一次调用成功也保留喵。
  last_failure_error: string
  // candidates 是启用候选快照的节点摘要，供 Overview 状态卡片展示喵。
  candidates: VirtualModelCandidateStatus[]
  // current_requests 当前处理中的客户端请求数，供概览实时统计喵。
  current_requests: number
  // active_requests 活跃请求详情列表，展示当前调用链喵。
  active_requests: VirtualModelActiveRequest[]
}

// VirtualModelActiveRequest 是单个活跃虚拟模型请求的调用链详情喵。
export type VirtualModelActiveRequest = {
  request_id: string
  model_id: number
  model_name: string
  // candidate_index 当前候选在链上的序号，从 1 起喵。
  candidate_index: number
  // candidate_label 当前候选展示名，内部候选为真实模型名喵。
  candidate_label: string
  // started_at 请求进入活跃状态的时间点（ISO 8601）喵。
  started_at: string
}

// VirtualModelCandidateStatus 是单个候选节点的状态摘要，含富系列明细喵。
export type VirtualModelCandidateStatus = {
  candidate_id: number
  label: string
  availability: number
  avg_latency_ms: number
  avg_ttft_ms: number
  cache_hit_rate: number
  total_tokens: number
  request_count: number
  // series 是候选节点的逐小时桶明细，供性能抽屉图表喵。
  series: EntityProbeBucket[]
  last_at: number
  last_success: boolean
  last_error: string
  // last_failure_at 最近一次失败调用时间戳，即使最近一次调用成功也保留喵。
  last_failure_at: number
  // last_failure_error 最近一次失败调用错误分类，即使最近一次调用成功也保留喵。
  last_failure_error: string
}

// EntityProbeBucket 是实体被动统计的单个小时桶明细，与后端 series 字段对应喵。
export type EntityProbeBucket = {
  ts: number
  request_count: number
  success_rate: number
  avg_latency_ms: number
  avg_ttft_ms: number
  cache_hit_rate: number
  input_tokens: number
  output_tokens: number
  cached_tokens: number
  // 缓存写入 5m/1h 分类 token（Claude 语义），测试模型探测记录喵。
  cache_creation_5m_tokens: number
  cache_creation_1h_tokens: number
}

export type VirtualModelApiResponse<T> = {
  success: boolean
  message?: string
  code?: string
  data?: T
}

// getVirtualModels 读取当前登录用户自己的虚拟模型列表喵。
// 喵~防御：本函数保持零参数签名，因为它被其他模块直接当作 queryFn 传入，新增参数会被查询上下文误当作用域喵。
export async function getVirtualModels(): Promise<VirtualModelApiResponse<VirtualModel[]>> {
  const response = await api.get(virtualModelBasePath('personal'))
  return response.data
}

// getGlobalVirtualModels 读取管理员视角的全部全局虚拟模型，仅管理员接口可用喵。
export async function getGlobalVirtualModels(): Promise<VirtualModelApiResponse<VirtualModel[]>> {
  const response = await api.get(virtualModelBasePath('global'))
  return response.data
}

// createVirtualModel 创建模型；scope 为 global 时走管理员接口，由后端强制属主为系统级喵。
export async function createVirtualModel(
  input: VirtualModelInput,
  scope: VirtualModelScope = 'personal'
): Promise<VirtualModelApiResponse<VirtualModel>> {
  const response = await api.post(virtualModelBasePath(scope), input)
  return response.data
}

// updateVirtualModel 更新模型主配置；全局模型必须携带读取时的版本号做乐观并发控制喵。
export async function updateVirtualModel(
  id: number,
  input: VirtualModelInput,
  scope: VirtualModelScope = 'personal'
): Promise<VirtualModelApiResponse<VirtualModel>> {
  const response = await api.put(`${virtualModelBasePath(scope)}/${id}`, input)
  return response.data
}

// replaceVirtualModelCandidates 原子替换候选链；全局模型的候选级设置随同一请求提交喵。
export async function replaceVirtualModelCandidates(
  id: number,
  input: VirtualModelCandidatesReplaceInput,
  scope: VirtualModelScope = 'personal'
): Promise<VirtualModelApiResponse<VirtualModel>> {
  const response = await api.put(`${virtualModelBasePath(scope)}/${id}/candidates`, input)
  return response.data
}

export type VirtualModelFailureRule = {
  id?: number
  http_status: number
  // http_status_max 是状态码范围匹配上界，零或省略表示仅匹配 http_status 单值喵。
  http_status_max?: number
  error_class: string
  body_regex: string
  action: 'retry' | 'next' | 'freeze' | 'passthrough'
  freeze_seconds: number
  // freeze_field 是响应体中的冻结时间字段名，非空时启用从响应体解析冻结时间喵。
  freeze_field?: string
  // freeze_unit 标记响应体字段冻结时间的单位，仅在 freeze_field 非空时生效喵。
  freeze_unit?: 'seconds' | 'minutes' | 'mixed' | 'auto'
  // stall_timeout_seconds 静默多久判定流式卡流，单位：秒；零或省略表示默认 60 喵。
  stall_timeout_seconds?: number
  // min_content_chars 探测放流前需累积的内容字符门槛，零或省略表示默认 10 喵。
  min_content_chars?: number
  // probe_total_timeout_seconds 探测阶段总预算，单位：秒；零或省略表示默认 300 喵。
  probe_total_timeout_seconds?: number
  // timeout_seconds 超时条件判定阈值，单位：秒；零或省略表示沿用候选级执行超时喵。
  timeout_seconds?: number
  // retry_count 规则重试当前候选的最大重试次数，零或省略表示未配置时沿用候选 MaxRetries 喵。
  retry_count?: number
  // consecutive_failure_threshold 规则级连续失败阈值，零或省略表示该规则不启用连续失败冻结喵。
  // 只统计"匹配本条规则条件"的失败，命中阈值后按本条规则 freeze_seconds 冻结候选喵。
  consecutive_failure_threshold?: number
}

export type VirtualModelFailureRulesReplaceInput = {
  version: number
  rules: VirtualModelFailureRule[]
  // hedge_threshold 候选级连续失败自动避险阈值，随规则保存一并写入候选表；零表示关闭自动避险喵。
  hedge_threshold?: number
  // hedge_freeze_seconds 候选级达到连续失败阈值后的退避冻结秒数；阈值非零时必填且必须为正数喵。
  hedge_freeze_seconds?: number
}

export async function replaceVirtualModelCandidateFailureRules(
  modelID: number,
  candidateID: number,
  input: VirtualModelFailureRulesReplaceInput,
  scope: VirtualModelScope = 'personal'
): Promise<VirtualModelApiResponse<VirtualModel>> {
  const response = await api.put(
    `${virtualModelBasePath(scope)}/${modelID}/candidates/${candidateID}/failure-rules`,
    input
  )
  return response.data
}

// replaceVirtualModelGlobalFailureRules 原子替换模型级全局兜底失败规则喵。
export async function replaceVirtualModelGlobalFailureRules(
  modelID: number,
  input: VirtualModelFailureRulesReplaceInput,
  scope: VirtualModelScope = 'personal'
): Promise<VirtualModelApiResponse<VirtualModel>> {
  const response = await api.put(`${virtualModelBasePath(scope)}/${modelID}/failure-rules`, input)
  return response.data
}

export async function replaceVirtualModelBindings(
  id: number,
  input: VirtualModelBindingsInput
): Promise<VirtualModelApiResponse<VirtualModel>> {
  const response = await api.put(`/api/virtual-models/${id}/key-bindings`, input)
  return response.data
}

// deleteVirtualModel 删除模型及其全部关联数据；全局模型同样必须携带读取时的版本号喵。
export async function deleteVirtualModel(
  id: number,
  input: VirtualModelVersionedDeleteInput,
  scope: VirtualModelScope = 'personal'
): Promise<VirtualModelApiResponse<{ id: number }>> {
  const response = await api.delete(`${virtualModelBasePath(scope)}/${id}`, { data: input })
  return response.data
}

// cloneGlobalVirtualModel 克隆一个全局虚拟模型，连同候选、凭据与失败规则一起复制喵。
// 克隆体默认不在模型广场显示，重名时后端返回 409 与 virtual_model_name_conflict 错误码喵。
export async function cloneGlobalVirtualModel(
  id: number,
  input: GlobalVirtualModelCloneInput
): Promise<VirtualModelApiResponse<VirtualModel>> {
  const response = await api.post(`${virtualModelBasePath('global')}/${id}/clone`, input)
  return response.data
}

// getVirtualModelStatus 读取运行状态；失败时由页面内联展示而非全局 toast，
// 避免模型删除后 in-flight 状态请求返回 404 触发"虚拟模型不存在"弹窗喵。
// 喵~防御：真正压掉弹窗的是调用方 useQuery 的 meta.errorToast=false（全局 QueryCache 只看 meta），
// 这里的 skipErrorHandler 只跳过 401 会话跳转逻辑，不能阻止 404 弹窗喵。
// disableDuplicate 关闭 GET 在途去重，让概览「刷新」按钮与轮询都能真正命中后端拿最新值喵。
export async function getVirtualModelStatus(
  id: number,
  scope: VirtualModelScope = 'personal'
): Promise<VirtualModelApiResponse<VirtualModelStatus>> {
  const response = await api.get(`${virtualModelBasePath(scope)}/${id}/status`, {
    skipErrorHandler: true,
    disableDuplicate: true,
  })
  return response.data
}

// getVirtualModelCandidateStatus 读取单个候选节点的状态摘要；
// 候选被删除后 in-flight 请求会返回 404，因此同样由调用方 meta.errorToast=false 跳过全局错误弹窗喵。
// disableDuplicate 保证打开候选性能抽屉时总能拉到最新样本喵。
export async function getVirtualModelCandidateStatus(
  modelID: number,
  candidateID: number,
  scope: VirtualModelScope = 'personal'
): Promise<VirtualModelApiResponse<VirtualModelCandidateStatus>> {
  const response = await api.get(
    `${virtualModelBasePath(scope)}/${modelID}/candidates/${candidateID}/status`,
    { skipErrorHandler: true, disableDuplicate: true }
  )
  return response.data
}

export async function freezeVirtualModelCandidate(
  modelID: number,
  candidateID: number,
  freezeSeconds: number,
  version: number,
  scope: VirtualModelScope = 'personal'
): Promise<VirtualModelApiResponse<{ candidate_id: number; expires_at: number; version: number }>> {
  const response = await api.post(
    `${virtualModelBasePath(scope)}/${modelID}/candidates/${candidateID}/freeze`,
    // 以自定义秒数冻结，由后端换算到期时间戳喵。
    { freeze_seconds: freezeSeconds, version }
  )
  return response.data
}

export async function unfreezeVirtualModelCandidate(
  modelID: number,
  candidateID: number,
  version: number,
  scope: VirtualModelScope = 'personal'
): Promise<VirtualModelApiResponse<{ candidate_id: number; version: number }>> {
  const response = await api.delete(
    `${virtualModelBasePath(scope)}/${modelID}/candidates/${candidateID}/freeze`,
    { data: { version } }
  )
  return response.data
}

// VirtualModelShareCodeCreateInput 是生成分享码的请求体；两项都留空表示永不过期且不限次数喵。
export type VirtualModelShareCodeCreateInput = {
  // expires_at 是可选到期时间（Unix 秒），零或省略表示永不过期喵。
  expires_at?: number
  // max_imports 是可选最大导入次数，零或省略表示不限喵。
  max_imports?: number
}

// VirtualModelShareCodeCreated 是生成分享码的结果，含分享码本体与快照统计喵。
export type VirtualModelShareCodeCreated = {
  id: number
  code: string
  display_name: string
  candidate_count: number
  internal_candidate_count: number
  custom_candidate_count: number
  expires_at: number
  max_imports: number
  created_time: number
}

// VirtualModelShareCodeSummary 是分享码列表项，供分享者自查与删除喵。
export type VirtualModelShareCodeSummary = {
  id: number
  code: string
  display_name: string
  import_count: number
  max_imports: number
  expires_at: number
  created_time: number
}

// VirtualModelShareSkippedCandidate 描述导入时被跳过的候选及其稳定原因码喵。
export type VirtualModelShareSkippedCandidate = {
  order: number
  source: string
  group?: string
  model?: string
  // reason 是后端给出的稳定原因码，前端据此选择已翻译的说明文案喵。
  reason: string
  // message 是后端中文兜底说明，仅在原因码未知时使用喵。
  message: string
}

// VirtualModelShareImportPreview 是导入预检结果，不写入任何数据喵。
export type VirtualModelShareImportPreview = {
  share_code_id: number
  display_name: string
  plan: {
    loop_enabled: boolean
    total_timeout_seconds: number
    max_loop_rounds: number
    fake_stream_enabled: boolean
    stream_cut_action: string
    stream_cut_retries: number
  }
  // candidate_count 是快照里的候选总数，importable_candidate_count 是本次能导入的数量喵。
  candidate_count: number
  importable_candidate_count: number
  skipped_candidates: VirtualModelShareSkippedCandidate[]
  // warnings 是提示码，不阻断导入；前端按码翻译后展示喵。
  warnings: string[]
}

// VirtualModelShareImportResult 是真正导入后的结果喵。
export type VirtualModelShareImportResult = {
  id: number
  normalized_name: string
  display_name: string
  imported_candidate_count: number
  skipped_candidates: VirtualModelShareSkippedCandidate[]
  warnings: string[]
  // enabled 恒为 false：导入的模型默认停用，核对凭据后需用户自行启用喵。
  enabled: boolean
}

// createVirtualModelShareCode 为一个虚拟模型生成脱敏方案的分享码喵。
export async function createVirtualModelShareCode(
  modelID: number,
  input: VirtualModelShareCodeCreateInput
): Promise<VirtualModelApiResponse<VirtualModelShareCodeCreated>> {
  const response = await api.post(`/api/virtual-models/share-codes`, {
    virtual_model_id: modelID,
    ...input,
  })
  return response.data
}

// getVirtualModelShareCodes 读取当前用户生成过的分享码，供撤销与自查喵。
export async function getVirtualModelShareCodes(): Promise<
  VirtualModelApiResponse<{
    share_codes: VirtualModelShareCodeSummary[]
    total: number
  }>
> {
  const response = await api.get('/api/virtual-models/share-codes')
  return response.data
}

// deleteVirtualModelShareCode 删除自己的一枚分享码；删除后这枚码立即不可再导入喵。
export async function deleteVirtualModelShareCode(
  shareCodeID: number
): Promise<VirtualModelApiResponse<{ id: number }>> {
  const response = await api.delete(
    `/api/virtual-models/share-codes/${shareCodeID}`
  )
  return response.data
}

// precheckVirtualModelShareImport 解析分享码并按权限预演导入，不落库喵。
// 分享码无效属于用户可预期的输入错误，因此跳过全局错误弹窗，由弹窗内联展示喵。
export async function precheckVirtualModelShareImport(
  code: string
): Promise<VirtualModelApiResponse<VirtualModelShareImportPreview>> {
  const response = await api.post(
    '/api/virtual-models/import/precheck',
    { code },
    { skipErrorHandler: true }
  )
  return response.data
}

// importVirtualModelShareCode 把分享码里的方案复制一份到当前用户名下喵。
// 这里同样跳过全局错误弹窗，导入失败原因直接显示在导入弹窗里更方便重试喵。
// normalized_name 与 display_name 都由导入方自己决定且必填，撞名时后端返回 409 冲突喵。
export async function importVirtualModelShareCode(input: {
  code: string
  normalized_name: string
  display_name: string
}): Promise<VirtualModelApiResponse<VirtualModelShareImportResult>> {
  const response = await api.post('/api/virtual-models/import', input, {
    skipErrorHandler: true,
  })
  return response.data
}

// VirtualModelAnomaly 是候选被动变化异常项，供红点提醒与弹层展示喵。
export type VirtualModelAnomaly = {
  // virtual_model_id 与 virtual_model_name 定位所属虚拟模型喵。
  virtual_model_id: number
  virtual_model_name: string
  // candidate_id 定位候选，供逐候选展示红点喵。
  candidate_id: number
  source_type: string
  // group_name 与 real_model_name 是候选路由目标，供定位具体异常项喵。
  group_name?: string
  real_model_name?: string
  // reason_code 是稳定机器可读原因码，前端据此查 i18n 文案喵。
  reason_code: string
  // reason_message 是后端中文兜底说明，仅在原因码未知时使用喵。
  reason_message: string
}

// getVirtualModelAnomalies 读取当前用户虚拟模型候选的被动异常清单喵。
// 扫描是只读操作，失败时由页面内联处理而非全局 toast，避免轮询失败反复弹窗喵。
export async function getVirtualModelAnomalies(): Promise<
  VirtualModelApiResponse<{ anomalies: VirtualModelAnomaly[] }>
> {
  const response = await api.get('/api/virtual-models/anomalies', {
    skipErrorHandler: true,
  })
  return response.data
}
