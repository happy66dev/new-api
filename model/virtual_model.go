package model

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	// 候选推理强度等级复用推理意图层的统一解析器，保证与模型名后缀使用同一套枚举喵。
	"github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// VirtualModelSourceType 标记候选来自 new-api 内部模型还是用户自定义上游喵。
type VirtualModelSourceType string

const (
	// VirtualModelSourceInternal 表示候选复用 new-api 的分组和模型喵。
	VirtualModelSourceInternal VirtualModelSourceType = "internal"
	// VirtualModelSourceCustom 表示候选使用用户自己的上游凭据喵。
	VirtualModelSourceCustom VirtualModelSourceType = "custom"
)

// VirtualModelCandidateAttemptRecord 描述虚拟模型一次候选尝试的可审计摘要喵。
// 只保存受控信息，绝不携带上游凭据、完整 URL 或请求正文喵。
type VirtualModelCandidateAttemptRecord struct {
	Seq          int    `json:"seq"`           // 候选链序号（1 起）喵。
	CandidateID  int    `json:"candidate_id"`  // 候选编号喵。
	Source       string `json:"source"`        // 候选来源：internal / custom 喵。
	Label        string `json:"label"`         // 候选标识（internal: 真实模型名；custom: 模型名/显示名）喵。
	Success      bool   `json:"success"`       // 本次尝试是否成功喵。
	StatusCode   int    `json:"status_code"`   // 上游 HTTP 状态码，网络错误时为零喵。
	ErrorClass   string `json:"error_class"`   // 稳定错误分类，供失败规则匹配喵。
	ErrorMessage string `json:"error_message"` // 受控错误信息（受限于安全词表，不含密钥/URL/正文）喵。
	// TtftMs 本次尝试的首字耗时（毫秒），成功流式尝试才有，零表示未测到喵。
	TtftMs int64 `json:"ttft_ms"`
	// ElapsedMs 本次尝试的总耗时，单位：毫秒喵。
	ElapsedMs int64 `json:"elapsed_ms"`
	// ErrorBody 本次尝试的错误返回体（受限摘要），custom 候选填上游真实响应体，internal 填错误消息喵。
	ErrorBody  string `json:"error_body,omitempty"`
	RetryCount int    `json:"retry_count"` // 失败规则对该候选的重试次数喵。
	// Quota 本次尝试产生的 new-api 额度计费，单位：quota（与消费日志 Quota 列同口径）喵。
	// 候选被跳过但仍按原生口径计费时同样写入，供日志详情逐候选对账喵。
	Quota int `json:"quota,omitempty"`
	// CustomCostCents 本次尝试产生的自定义上游 RMB 计费，单位：10^-5 元（cents）喵。
	CustomCostCents int64 `json:"custom_cost_cents,omitempty"`
	// BilledOnSkip 标记该候选「已被跳过（未向客户端产出响应）但仍产生了计费」喵。
	BilledOnSkip bool `json:"billed_on_skip,omitempty"`
	// PromptTokens 本次尝试对应的输入 token 数，单位：个；零表示未统计到喵。
	PromptTokens int `json:"prompt_tokens,omitempty"`
	// CompletionTokens 本次尝试对应的输出 token 数，单位：个；零表示未统计到喵。
	CompletionTokens int `json:"completion_tokens,omitempty"`
	// CachedTokens 本次尝试命中的缓存读取 token 数，单位：个；零表示未命中或未统计到喵。
	CachedTokens int `json:"cached_tokens,omitempty"`
	// CacheCreationTokens 本次尝试的缓存写入 token 数，单位：个；零表示无写入或未统计到喵。
	CacheCreationTokens int `json:"cache_creation_tokens,omitempty"`
	// GroupName 是本次尝试的内部候选目标分组，仅个人虚拟模型写入，供前端把 internal 换成显示分组名喵。
	// 全局虚拟模型与自定义候选一律留空，避免跨权限泄露分组名或写入无意义字段喵。
	GroupName string `json:"group_name,omitempty"`
}

// VirtualModelFailureAction 描述候选失败后的编排动作喵。
type VirtualModelFailureAction string

const (
	// VirtualModelActionRetry 表示在预算内重试当前自定义候选喵。
	VirtualModelActionRetry VirtualModelFailureAction = "retry"
	// VirtualModelActionNext 表示跳过当前候选并进入下一候选喵。
	VirtualModelActionNext VirtualModelFailureAction = "next"
	// VirtualModelActionFreeze 表示冻结当前自定义候选后进入下一候选喵。
	VirtualModelActionFreeze VirtualModelFailureAction = "freeze"
	// VirtualModelActionPassthrough 表示立即把当前错误返回客户端喵。
	VirtualModelActionPassthrough VirtualModelFailureAction = "passthrough"
)

// VirtualModelFreezeUnit 标记响应体字段冻结时间的解析单位喵。
type VirtualModelFreezeUnit string

const (
	// VirtualModelFreezeUnitSeconds 表示字段值直接是秒数喵。
	VirtualModelFreezeUnitSeconds VirtualModelFreezeUnit = "seconds"
	// VirtualModelFreezeUnitMinutes 表示字段值是分钟数，换算为秒时乘以 60 喵。
	VirtualModelFreezeUnitMinutes VirtualModelFreezeUnit = "minutes"
	// VirtualModelFreezeUnitMixed 表示字段值是分钟+秒格式（如 1m30s）喵。
	VirtualModelFreezeUnitMixed VirtualModelFreezeUnit = "mixed"
	// VirtualModelFreezeUnitAuto 表示自动在响应体中扫描自然语言时间（如 "in 22 minutes"）喵。
	VirtualModelFreezeUnitAuto VirtualModelFreezeUnit = "auto"
)

// VirtualModelAuthStyle 标记自定义上游采用的认证头语义喵。
type VirtualModelAuthStyle string

const (
	// VirtualModelAuthBearer 表示使用 Authorization Bearer 认证喵。
	VirtualModelAuthBearer VirtualModelAuthStyle = "bearer"
	// VirtualModelAuthAPIKey 表示使用通用 x-api-key 认证喵。
	VirtualModelAuthAPIKey VirtualModelAuthStyle = "api_key"
	// VirtualModelAuthAnthropic 表示使用 Anthropic x-api-key 认证喵。
	VirtualModelAuthAnthropic VirtualModelAuthStyle = "anthropic"
	// virtualModelAuthLegacyAPIKey 保留已写入数据库的旧通用 API Key 枚举兼容性喵。
	virtualModelAuthLegacyAPIKey VirtualModelAuthStyle = "x-api-key"
	// virtualModelAuthLegacyAnthropic 保留已写入数据库的旧 Anthropic 枚举兼容性喵。
	virtualModelAuthLegacyAnthropic VirtualModelAuthStyle = "anthropic-x-api-key"
)

// GlobalVirtualModelOwnerID 是系统级全局虚拟模型的属主编号喵。
// 全局虚拟模型不属于任何用户，冻结与失败计数按「属主 0 + 候选」存一行，因此所有调用者天然共用同一份计数喵。
const GlobalVirtualModelOwnerID = 0

// GlobalVirtualModelStatsScope 是全局虚拟模型日志行的统计口径标记喵。
// 日志表的 stats_scope 列用它区分全局虚拟模型与个人虚拟模型，实时吞吐统计据此决定是否计入喵。
const GlobalVirtualModelStatsScope = "global_virtual"

// VirtualModelPricingMode 描述全局虚拟模型的计费方式喵。
type VirtualModelPricingMode string

const (
	// VirtualModelPricingCandidate 表示按命中候选的真实模型价格计费喵。
	VirtualModelPricingCandidate VirtualModelPricingMode = "candidate"
	// VirtualModelPricingFixed 表示忽略候选价格，使用虚拟模型独立定价喵。
	VirtualModelPricingFixed VirtualModelPricingMode = "fixed"
)

// VirtualModelStatsLevel 描述全局虚拟模型的统计级别喵。
type VirtualModelStatsLevel string

const (
	// VirtualModelStatsVirtual 表示排行榜、看板与性能按虚拟模型本身聚合喵。
	VirtualModelStatsVirtual VirtualModelStatsLevel = "virtual"
	// VirtualModelStatsCandidate 表示按实际命中的候选聚合喵。
	VirtualModelStatsCandidate VirtualModelStatsLevel = "candidate"
)

// VirtualModelMaskField 描述候选详情里可以被隐藏的元素喵。
type VirtualModelMaskField string

const (
	// VirtualModelMaskModelName 隐藏候选的模型名喵。
	VirtualModelMaskModelName VirtualModelMaskField = "model_name"
	// VirtualModelMaskGroup 隐藏候选的分组名喵。
	VirtualModelMaskGroup VirtualModelMaskField = "group"
	// VirtualModelMaskPrice 隐藏候选的价格喵。
	VirtualModelMaskPrice VirtualModelMaskField = "price"
	// VirtualModelMaskStatus 隐藏候选的实况（可用性、延迟、请求数）喵。
	VirtualModelMaskStatus VirtualModelMaskField = "status"
	// VirtualModelMaskFreeze 隐藏候选的冻结情况喵。
	VirtualModelMaskFreeze VirtualModelMaskField = "freeze"
	// VirtualModelMaskFailureCount 隐藏候选的失败次数计数喵。
	VirtualModelMaskFailureCount VirtualModelMaskField = "failure_count"
	// VirtualModelMaskFailureRules 隐藏候选的失败规则喵。
	VirtualModelMaskFailureRules VirtualModelMaskField = "failure_rules"
	// VirtualModelMaskReasoningEffort 隐藏候选配置的推理强度等级喵。
	VirtualModelMaskReasoningEffort VirtualModelMaskField = "reasoning_effort"
)

// allowedVirtualModelMaskFields 是候选脱敏元素的白名单，保存与读取都只认这些值喵。
var allowedVirtualModelMaskFields = map[VirtualModelMaskField]bool{
	VirtualModelMaskModelName:    true,
	VirtualModelMaskGroup:        true,
	VirtualModelMaskPrice:        true,
	VirtualModelMaskStatus:       true,
	VirtualModelMaskFreeze:       true,
	VirtualModelMaskFailureCount: true,
	VirtualModelMaskFailureRules: true,
	// 候选推理强度等级同样支持脱敏，避免通过等级反推上游能力喵。
	VirtualModelMaskReasoningEffort: true,
}

// VirtualModelMaxAliasLength 是全局虚拟模型别名的最大长度，单位：字符喵。
// 别名会写进小时级统计表的模型名列，限长避免超出列宽导致写入失败喵。
const VirtualModelMaxAliasLength = 64

// VirtualModelMaxDescriptionLength 是模型广场简介的最大长度，单位：字符喵。
const VirtualModelMaxDescriptionLength = 512

// VirtualModelMaxIconLength 是模型广场图标键名的最大长度，单位：字符喵。
const VirtualModelMaxIconLength = 128

// VirtualModelMaxSquareGroupCount 是注册地分组的最大数量，单位：个喵。
const VirtualModelMaxSquareGroupCount = 64

// VirtualModelMaxPriceValue 是独立定价单项价格的上限，单位：美元喵。
// 上界用于挡住天文数字价格，避免计费换算溢出喵。
const VirtualModelMaxPriceValue = 1_000_000

// maxVirtualModelRPMLimit 是全局虚拟模型每分钟请求数上限的最大允许值，单位：次/分钟喵。
// 该值同时约束用户级与模型级两个 RPM 上限；上界用于挡住异常配置，
// 避免把限流窗口键写成无意义的超大阈值而失去防护意义喵。
const maxVirtualModelRPMLimit = 1_000_000

// MaxVirtualModelRPMLimit 对外暴露 RPM 上限的硬边界，供控制面归一化与校验共用同一口径喵。
const MaxVirtualModelRPMLimit = maxVirtualModelRPMLimit

// VirtualModel 保存用户私有虚拟模型的主配置喵。
type VirtualModel struct {
	ID             int    `json:"id" gorm:"primaryKey"`
	OwnerUserID    int    `json:"owner_user_id" gorm:"index;not null;uniqueIndex:idx_virtual_model_owner_name,priority:1"`
	NormalizedName string `json:"normalized_name" gorm:"type:varchar(128);not null;uniqueIndex:idx_virtual_model_owner_name,priority:2"`
	DisplayName    string `json:"display_name" gorm:"type:varchar(128);not null"`
	// 喵~防御：Enabled 不能带 default 标签，否则 GORM 在 Create 时会跳过 false 值并回落到数据库默认 true，
	// 导致用户「创建即停用」的模型被静默写成启用状态并可被 API Key 调用喵。
	Enabled             bool `json:"enabled"`
	LoopEnabled         bool `json:"loop_enabled"`
	TotalTimeoutSeconds int  `json:"total_timeout_seconds" gorm:"default:120"`
	MaxLoopRounds       int  `json:"max_loop_rounds" gorm:"default:1"`
	// FakeStreamEnabled 流转伪流开关：开启后上游流式响应全量缓存到 [DONE] 再一次性伪流发给客户端，抵抗网络波动断流喵。
	FakeStreamEnabled bool `json:"fake_stream_enabled"`
	// StreamCutAction 流转伪流断流（上游未完整返回就中断）时的处理措施，与失败规则动作一致，空表示跟随失败规则喵。
	StreamCutAction VirtualModelFailureAction `json:"stream_cut_action" gorm:"type:varchar(16)"`
	// StreamCutRetries 流转伪流断流时对当前候选的重试次数，单位：次，零表示不额外重试喵。
	StreamCutRetries int `json:"stream_cut_retries"`
	// Description 是模型广场卡片与详情展示的简介，仅全局虚拟模型使用，个人模型为空喵。
	Description string `json:"description" gorm:"type:varchar(512)"`
	// Icon 是模型广场卡片的 @lobehub/icons 图标键名，仅全局虚拟模型使用喵。
	Icon string `json:"icon" gorm:"type:varchar(128)"`
	// Alias 是全局虚拟模型的展示与统计别名，用于广场展示名、日志行模型名与排行榜/看板聚合名喵。
	// 别名不要求全站唯一；未设置时这些位置回退为 virtual/<规范化名称>喵。
	Alias string `json:"alias" gorm:"type:varchar(64);index"`
	// SquareVisible 控制该模型是否出现在模型广场，仅全局虚拟模型使用喵。
	// 喵~防御：不带 default 标签，零值 false 表示默认不在广场显示，避免新建模型意外上架喵。
	SquareVisible bool `json:"square_visible"`
	// SquareGroups 保存注册地分组的 JSON 数组文本，仅全局虚拟模型使用喵。
	// 用文本列而不是 JSON 列，是为了同时兼容 SQLite、MySQL 与 PostgreSQL 喵。
	SquareGroups string `json:"square_groups" gorm:"type:text"`
	// PricingMode 决定计费方式：candidate 按命中候选的真实模型价格，fixed 使用虚拟模型独立定价喵。
	PricingMode VirtualModelPricingMode `json:"pricing_mode" gorm:"type:varchar(16)"`
	// InputPrice 是独立定价的输入价，单位：美元/百万 token，零表示未配置喵。
	InputPrice float64 `json:"input_price"`
	// OutputPrice 是独立定价的输出价，单位：美元/百万 token，零表示未配置喵。
	OutputPrice float64 `json:"output_price"`
	// CacheReadPrice 是独立定价的缓存读取价，单位：美元/百万 token，零表示未单独配置喵。
	CacheReadPrice float64 `json:"cache_read_price"`
	// CacheWritePrice 是独立定价的缓存写入价，单位：美元/百万 token，零表示未单独配置喵。
	CacheWritePrice float64 `json:"cache_write_price"`
	// PerCallPrice 是独立定价的按次单价，单位：美元/次，零表示未配置按次计费喵。
	PerCallPrice float64 `json:"per_call_price"`
	// Importable 控制普通用户能否从模型广场导入该模型，仅全局虚拟模型使用喵。
	// 喵~防御：不带 default 标签，默认值由控制面归一化给出，避免数据库默认值在三种库上表现不一致喵。
	Importable bool `json:"importable"`
	// StatsLevel 决定统计口径：virtual 按虚拟模型本身聚合，candidate 按实际命中候选聚合，仅全局虚拟模型使用喵。
	StatsLevel VirtualModelStatsLevel `json:"stats_level" gorm:"type:varchar(16)"`
	// UserRPMLimit 是全局虚拟模型的用户级每分钟请求数上限，按「虚拟模型 + 调用者」计数，零表示不限喵。
	// 只在全站限流与用户/分组级模型请求限流之后、首个候选激活之前做叠加检查，个人虚拟模型忽略该字段喵。
	UserRPMLimit int `json:"user_rpm_limit" gorm:"default:0"`
	// ModelRPMLimit 是全局虚拟模型的模型级每分钟请求数上限，按虚拟模型全局共享计数，零表示不限喵。
	ModelRPMLimit int            `json:"model_rpm_limit" gorm:"default:0"`
	Version       int64          `json:"version" gorm:"default:1"`
	CreatedTime   int64          `json:"created_time" gorm:"bigint"`
	UpdatedTime   int64          `json:"updated_time" gorm:"bigint"`
	DeletedAt     gorm.DeletedAt `json:"-" gorm:"index"`
}

// VirtualModelCandidate 保存候选顺序和通用运行参数喵。
type VirtualModelCandidate struct {
	ID             int                    `json:"id" gorm:"primaryKey"`
	VirtualModelID int                    `json:"virtual_model_id" gorm:"index;not null;uniqueIndex:idx_virtual_model_candidate_order,priority:1"`
	StableOrder    int                    `json:"stable_order" gorm:"not null;uniqueIndex:idx_virtual_model_candidate_order,priority:2"`
	SourceType     VirtualModelSourceType `json:"source_type" gorm:"type:varchar(16);not null"`
	// 喵~防御：同上，候选的 Enabled 也不能带 default 标签，否则新建停用候选会被写成启用并参与调用喵。
	Enabled        bool `json:"enabled"`
	MaxRetries     int  `json:"max_retries" gorm:"default:0"`
	TimeoutSeconds int  `json:"timeout_seconds" gorm:"default:60"`
	// HedgeThreshold 连续失败自动避险阈值，达到该次数才冻结退避；零表示关闭自动避险、维持失效规则既有语义喵。
	HedgeThreshold int `json:"hedge_threshold"`
	// HedgeFreezeSeconds 达到连续失败阈值后的退避冻结秒数；阈值非零时必填且必须为正数喵。
	HedgeFreezeSeconds int `json:"hedge_freeze_seconds"`
	// AllowCrossGroupCall 是候选级跨权限调用开关：开启时调用者没有该候选分组权限也能调用并计价喵。
	// 只对内部候选有意义，自定义候选没有分组概念，保存时忽略该字段喵。
	AllowCrossGroupCall bool `json:"allow_cross_group_call"`
	// MaskFields 保存该候选要脱敏的元素列表（JSON 数组文本），只对普通用户生效，管理员始终看完整信息喵。
	// 用文本列而不是 JSON 列，是为了同时兼容 SQLite、MySQL 与 PostgreSQL 喵。
	MaskFields string `json:"mask_fields" gorm:"type:text"`
	// Importable 控制该候选是否允许被普通用户导入到自己的虚拟模型里喵。
	// 喵~防御：不带 default 标签，默认值由控制面归一化给出，避免数据库默认值在三种库上表现不一致喵。
	Importable bool `json:"importable"`
	// ReasoningEffort 是候选级推理强度等级：空串表示不覆盖请求，其余只允许 minimal/low/medium/high/xhigh/max 喵。
	// 喵~防御：不带 default 标签，零值空串本身就表示「不覆盖」，由代码而非数据库默认值保证语义一致喵。
	ReasoningEffort string         `json:"reasoning_effort" gorm:"type:varchar(16)"`
	Version         int64          `json:"version" gorm:"default:1"`
	CreatedTime     int64          `json:"created_time" gorm:"bigint"`
	UpdatedTime     int64          `json:"updated_time" gorm:"bigint"`
	DeletedAt       gorm.DeletedAt `json:"-" gorm:"index"`
}

// VirtualModelInternalCandidate 保存 new-api 内部候选的分组和真实模型喵。
type VirtualModelInternalCandidate struct {
	ID            int    `json:"id" gorm:"primaryKey"`
	CandidateID   int    `json:"candidate_id" gorm:"uniqueIndex;not null"`
	GroupName     string `json:"group_name" gorm:"type:varchar(128);not null"`
	RealModelName string `json:"real_model_name" gorm:"type:varchar(256);not null"`
}

// VirtualModelCustomCandidate 保存加密后的自定义上游配置和脱敏摘要喵。
type VirtualModelCustomCandidate struct {
	ID                 int                   `json:"id" gorm:"primaryKey"`
	CandidateID        int                   `json:"candidate_id" gorm:"uniqueIndex;not null"`
	EncryptedBaseURL   string                `json:"-" gorm:"type:text;not null"`
	EncryptedAPIKey    string                `json:"-" gorm:"type:text;not null"`
	CredentialVersion  int                   `json:"credential_version" gorm:"default:1"`
	BaseURLSummary     string                `json:"base_url_summary" gorm:"type:varchar(255)"`
	BaseURLFingerprint string                `json:"-" gorm:"type:varchar(128);index"`
	APIKeyFingerprint  string                `json:"-" gorm:"type:varchar(128);index"`
	RealModelName      string                `json:"real_model_name" gorm:"type:varchar(256);not null"`
	AuthStyle          VirtualModelAuthStyle `json:"auth_style" gorm:"type:varchar(32);not null"`
	// UpstreamModelID 引用用户上游模型条目；非空时凭据与真实模型名以该条目为准，直填凭据仅作兼容喵。
	UpstreamModelID *int64 `json:"upstream_model_id,omitempty" gorm:"index"`
}

// VirtualModelFailureRule 保存候选级有序失败规则喵。
type VirtualModelFailureRule struct {
	ID          int `json:"id" gorm:"primaryKey"`
	CandidateID int `json:"candidate_id" gorm:"index;not null;uniqueIndex:idx_virtual_model_failure_rule_order,priority:1"`
	RuleOrder   int `json:"rule_order" gorm:"not null;uniqueIndex:idx_virtual_model_failure_rule_order,priority:2"`
	HTTPStatus  int `json:"http_status"`
	// HTTPStatusMax 是状态码范围匹配的上界，零表示仅匹配 HTTPStatus 单值喵。
	HTTPStatusMax int                       `json:"http_status_max"`
	ErrorClass    string                    `json:"error_class" gorm:"type:varchar(64)"`
	BodyRegex     string                    `json:"body_regex" gorm:"type:text"`
	Action        VirtualModelFailureAction `json:"action" gorm:"type:varchar(16);not null"`
	FreezeSeconds int                       `json:"freeze_seconds"`
	// FreezeField 是响应体中的冻结时间字段名，非空时启用从响应体解析冻结时间喵。
	FreezeField string `json:"freeze_field" gorm:"type:varchar(64)"`
	// FreezeUnit 标记响应体字段冻结时间的单位，仅在 FreezeField 非空时生效喵。
	FreezeUnit VirtualModelFreezeUnit `json:"freeze_unit" gorm:"type:varchar(16)"`
	// StallTimeoutSeconds 静默多久判定流式卡流，单位：秒；零表示使用运行时默认 60 喵。
	StallTimeoutSeconds int `json:"stall_timeout_seconds"`
	// MinContentChars 探测放流前需要累积的内容字符数门槛，零表示默认 10 喵。
	MinContentChars int `json:"min_content_chars"`
	// ProbeTotalTimeoutSeconds 探测阶段总预算，单位：秒；零表示默认 300 喵。
	ProbeTotalTimeoutSeconds int `json:"probe_total_timeout_seconds"`
	// TimeoutSeconds 超时条件判定阈值，单位：秒；零表示沿用候选级执行超时喵。
	TimeoutSeconds int `json:"timeout_seconds"`
	// RetryCount 失败规则重试当前候选的最大重试次数，零表示未配置时沿用候选 MaxRetries 喵。
	RetryCount int `json:"retry_count"`
	// ConsecutiveFailureThreshold 规则级连续失败阈值，达到该次数才冻结候选喵。
	// 只统计"匹配本条规则条件"的失败，其它错误类型既不计数也不清零（直接忽略）；
	// 阈值命中后按本条规则的 FreezeSeconds 冻结，零表示关闭该功能喵。
	ConsecutiveFailureThreshold int   `json:"consecutive_failure_threshold"`
	Version                     int64 `json:"version" gorm:"default:1"`
}

// VirtualModelGlobalFailureRule 保存模型级全局兜底失败规则喵。
// 当候选没有配置自己的失效规则时，运行时回退到这组全局规则做失败决策喵。
type VirtualModelGlobalFailureRule struct {
	ID             int `json:"id" gorm:"primaryKey"`
	VirtualModelID int `json:"virtual_model_id" gorm:"index;not null;uniqueIndex:idx_virtual_model_global_failure_rule_order,priority:1"`
	RuleOrder      int `json:"rule_order" gorm:"not null;uniqueIndex:idx_virtual_model_global_failure_rule_order,priority:2"`
	HTTPStatus     int `json:"http_status"`
	// HTTPStatusMax 是状态码范围匹配的上界，零表示仅匹配 HTTPStatus 单值喵。
	HTTPStatusMax int                       `json:"http_status_max"`
	ErrorClass    string                    `json:"error_class" gorm:"type:varchar(64)"`
	BodyRegex     string                    `json:"body_regex" gorm:"type:text"`
	Action        VirtualModelFailureAction `json:"action" gorm:"type:varchar(16);not null"`
	FreezeSeconds int                       `json:"freeze_seconds"`
	// FreezeField 是响应体中的冻结时间字段名，非空时启用从响应体解析冻结时间喵。
	FreezeField string `json:"freeze_field" gorm:"type:varchar(64)"`
	// FreezeUnit 标记响应体字段冻结时间的单位，仅在 FreezeField 非空时生效喵。
	FreezeUnit VirtualModelFreezeUnit `json:"freeze_unit" gorm:"type:varchar(16)"`
	// StallTimeoutSeconds 静默多久判定流式卡流，单位：秒；零表示使用运行时默认 60 喵。
	StallTimeoutSeconds int `json:"stall_timeout_seconds"`
	// MinContentChars 探测放流前需要累积的内容字符数门槛，零表示默认 10 喵。
	MinContentChars int `json:"min_content_chars"`
	// ProbeTotalTimeoutSeconds 探测阶段总预算，单位：秒；零表示默认 300 喵。
	ProbeTotalTimeoutSeconds int `json:"probe_total_timeout_seconds"`
	// TimeoutSeconds 超时条件判定阈值，单位：秒；零表示沿用候选级执行超时喵。
	TimeoutSeconds int `json:"timeout_seconds"`
	// RetryCount 失败规则重试当前候选的最大重试次数，零表示未配置时沿用候选 MaxRetries 喵。
	RetryCount int `json:"retry_count"`
	// ConsecutiveFailureThreshold 规则级连续失败阈值，达到该次数才冻结候选喵。
	// 只统计"匹配本条规则条件"的失败，其它错误类型既不计数也不清零（直接忽略）；
	// 阈值命中后按本条规则的 FreezeSeconds 冻结，零表示关闭该功能喵。
	ConsecutiveFailureThreshold int   `json:"consecutive_failure_threshold"`
	Version                     int64 `json:"version" gorm:"default:1"`
}

// VirtualModelTokenBinding 保存模型和用户 API Key 的显式授权关系喵。
type VirtualModelTokenBinding struct {
	ID             int   `json:"id" gorm:"primaryKey"`
	VirtualModelID int   `json:"virtual_model_id" gorm:"not null;uniqueIndex:idx_virtual_model_token_binding,priority:1"`
	TokenID        int   `json:"token_id" gorm:"not null;uniqueIndex:idx_virtual_model_token_binding,priority:2"`
	OwnerUserID    int   `json:"owner_user_id" gorm:"index;not null"`
	CreatedTime    int64 `json:"created_time" gorm:"bigint"`
}

// VirtualModelManualFreeze 保存用户手动冻结候选的时间范围喵。
type VirtualModelManualFreeze struct {
	ID          int   `json:"id" gorm:"primaryKey"`
	CandidateID int   `json:"candidate_id" gorm:"index;not null"`
	OperatorID  int   `json:"operator_id" gorm:"index;not null"`
	StartedAt   int64 `json:"started_at" gorm:"bigint"`
	ExpiresAt   int64 `json:"expires_at" gorm:"bigint"`
}

// VirtualModelCustomFreezeState 保存用户范围内共享的自动冻结状态喵。
type VirtualModelCustomFreezeState struct {
	ID             int    `json:"id" gorm:"primaryKey"`
	OwnerUserID    int    `json:"owner_user_id" gorm:"index;not null;uniqueIndex:idx_virtual_custom_freeze_identity,priority:1"`
	IdentityDigest string `json:"identity_digest" gorm:"type:varchar(128);not null;uniqueIndex:idx_virtual_custom_freeze_identity,priority:2"`
	FrozenUntil    int64  `json:"frozen_until" gorm:"bigint"`
	// ConsecutiveFails 是自动避险（候选级连续失败阈值）的连续失败次数，单位：次喵。
	ConsecutiveFails int    `json:"consecutive_fails"`
	LastFailureClass string `json:"last_failure_class" gorm:"type:varchar(64)"`
	UpdatedTime      int64  `json:"updated_time" gorm:"bigint"`
}

// VirtualModelInternalFreezeState 保存内部候选按候选编号共享的自动冻结状态喵。
type VirtualModelInternalFreezeState struct {
	ID          int   `json:"id" gorm:"primaryKey"`
	OwnerUserID int   `json:"owner_user_id" gorm:"index;not null;uniqueIndex:idx_virtual_internal_freeze_candidate,priority:1"`
	CandidateID int   `json:"candidate_id" gorm:"not null;uniqueIndex:idx_virtual_internal_freeze_candidate,priority:2"`
	FrozenUntil int64 `json:"frozen_until" gorm:"bigint"`
	// ConsecutiveFails 是自动避险（候选级连续失败阈值）的连续失败次数，单位：次喵。
	ConsecutiveFails int    `json:"consecutive_fails"`
	LastFailureClass string `json:"last_failure_class" gorm:"type:varchar(64)"`
	UpdatedTime      int64  `json:"updated_time" gorm:"bigint"`
}

// VirtualModelRuleFailureCounter 累计"匹配某条失败规则"的连续失败次数喵。
// 计数按「用户 + 候选 + 规则序号」三列隔离，因此不同失败规则的计数互不影响；
// 不匹配该规则的失败既不计数也不清零（直接忽略），天然实现"只统计当前选择的错误类型"喵。
// 主人注意：这里必须有独立的表，不能把规则序号塞进上面两张冻结状态表的唯一索引——
// GORM AutoMigrate 按索引名判断存在性，改了列数也不会重建旧索引，存量库会静默保留旧唯一键喵。
type VirtualModelRuleFailureCounter struct {
	ID          int `json:"id" gorm:"primaryKey"`
	OwnerUserID int `json:"owner_user_id" gorm:"not null;uniqueIndex:idx_virtual_rule_failure_counter,priority:1"`
	// CandidateKey 是候选稳定标识：内部候选为 "internal:<候选编号>"，自定义候选为 "custom:<身份摘要>" 喵。
	CandidateKey string `json:"candidate_key" gorm:"type:varchar(192);not null;uniqueIndex:idx_virtual_rule_failure_counter,priority:2"`
	// RuleOrder 是命中的失败规则序号；候选级规则与模型级全局规则共用各自的序号空间喵。
	RuleOrder int `json:"rule_order" gorm:"not null;uniqueIndex:idx_virtual_rule_failure_counter,priority:3"`
	// ConsecutiveFails 是当前连续命中该规则的失败次数，单位：次喵。
	ConsecutiveFails int `json:"consecutive_fails"`
	// UpdatedTime 是最后一次计数的秒级时间戳，用于并发清理与排查喵。
	UpdatedTime int64 `json:"updated_time" gorm:"bigint"`
}

// VirtualModelAuditLog 只保存不可还原的资源操作摘要喵。
type VirtualModelAuditLog struct {
	ID             int    `json:"id" gorm:"primaryKey"`
	VirtualModelID int    `json:"virtual_model_id" gorm:"index"`
	OwnerUserID    int    `json:"owner_user_id" gorm:"index;not null"`
	OperatorID     int    `json:"operator_id" gorm:"index;not null"`
	Action         string `json:"action" gorm:"type:varchar(64);not null"`
	SummaryDigest  string `json:"summary_digest" gorm:"type:varchar(128)"`
	CreatedTime    int64  `json:"created_time" gorm:"bigint"`
}

// NormalizeVirtualModelAuthStyle 将控制面稳定认证值与历史持久化值统一为当前安全枚举喵。
func NormalizeVirtualModelAuthStyle(authStyle VirtualModelAuthStyle) (VirtualModelAuthStyle, error) {
	// 喵~防御：未知认证方式直接拒绝，避免请求在无认证或错误认证状态下泄漏到上游喵。
	switch authStyle {
	case VirtualModelAuthBearer:
		return VirtualModelAuthBearer, nil
	case VirtualModelAuthAPIKey, virtualModelAuthLegacyAPIKey:
		return VirtualModelAuthAPIKey, nil
	case VirtualModelAuthAnthropic, virtualModelAuthLegacyAnthropic:
		return VirtualModelAuthAnthropic, nil
	default:
		return "", errors.New("自定义候选认证方式无效")
	}
}

// VirtualModelAuthStyleFromStorage 读取历史数据库值时返回可执行的稳定认证方式喵。
func VirtualModelAuthStyleFromStorage(authStyle VirtualModelAuthStyle) VirtualModelAuthStyle {
	normalizedAuthStyle, normalizeError := NormalizeVirtualModelAuthStyle(authStyle)
	// 喵~防御：异常的历史值保留原值，使执行层安全拒绝而不是错误降级认证方式喵。
	if normalizeError != nil {
		return authStyle
	}
	return normalizedAuthStyle
}

var virtualModelNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// NormalizeVirtualModelName 校验并规范化 virtual/ 后面的资源名称喵。
func NormalizeVirtualModelName(input string) (string, error) {
	// 喵~防御：拒绝空值、路径分隔符、非 ASCII 字符和超长名称，避免资源穿透与歧义喵。
	name := strings.TrimSpace(input)
	if strings.HasPrefix(name, "virtual/") {
		name = strings.TrimPrefix(name, "virtual/")
	}
	if name == "" || len(name) > 96 || !virtualModelNamePattern.MatchString(name) {
		return "", errors.New("虚拟模型名称只允许 ASCII 字母、数字、短横线和下划线")
	}
	return strings.ToLower(name), nil
}

// VirtualModelName 返回对外使用的 virtual/ 模型名称喵。
func (virtualModel *VirtualModel) VirtualModelName() string {
	if virtualModel == nil {
		return ""
	}
	return "virtual/" + virtualModel.NormalizedName
}

// IsGlobalVirtualModel 判断该模型是否为系统级全局虚拟模型喵。
func (virtualModel *VirtualModel) IsGlobalVirtualModel() bool {
	// 喵~防御：空对象按非全局处理，避免空指针调用方把它误判成系统级模型喵。
	return virtualModel != nil && virtualModel.OwnerUserID == GlobalVirtualModelOwnerID
}

// VirtualModelStatsModelName 返回该模型在日志行与统计聚合里使用的模型名喵。
// 全局虚拟模型设置了别名就用别名，否则回退为 virtual/<规范化名称>；个人模型始终返回 virtual/<规范化名称>喵。
func (virtualModel *VirtualModel) VirtualModelStatsModelName() string {
	// 喵~防御：空对象返回空串，避免调用方把空名字写进日志与统计喵。
	if virtualModel == nil {
		return ""
	}
	// 只有全局虚拟模型允许用别名，个人模型的别名必须被忽略以免污染既有统计口径喵。
	if virtualModel.IsGlobalVirtualModel() {
		trimmedAlias := strings.TrimSpace(virtualModel.Alias)
		if trimmedAlias != "" {
			return trimmedAlias
		}
	}
	return virtualModel.VirtualModelName()
}

// ParseVirtualModelSquareGroups 解析注册地分组的 JSON 数组文本，返回去重后的分组名列表喵。
func ParseVirtualModelSquareGroups(rawSquareGroups string) ([]string, error) {
	// 喵~防御：空文本表示没有注册任何分组，直接返回空列表，避免对空串做 JSON 解析喵。
	trimmedSquareGroups := strings.TrimSpace(rawSquareGroups)
	if trimmedSquareGroups == "" {
		return []string{}, nil
	}
	var parsedGroups []string
	// 喵~防御：解析失败返回错误，让控制面拒绝保存而不是静默丢掉管理员的配置喵。
	if parseError := common.UnmarshalJsonStr(trimmedSquareGroups, &parsedGroups); parseError != nil {
		return nil, errors.New("注册地分组格式无效")
	}
	normalizedGroups := make([]string, 0, len(parsedGroups))
	seenGroups := make(map[string]bool, len(parsedGroups))
	for _, groupName := range parsedGroups {
		// 喵~防御：跳过空分组名与重复项，避免注册地出现无效或重复的分组喵。
		trimmedGroupName := strings.TrimSpace(groupName)
		if trimmedGroupName == "" || seenGroups[trimmedGroupName] {
			continue
		}
		seenGroups[trimmedGroupName] = true
		normalizedGroups = append(normalizedGroups, trimmedGroupName)
	}
	return normalizedGroups, nil
}

// EncodeVirtualModelSquareGroups 把注册地分组列表编码为 JSON 数组文本喵。
func EncodeVirtualModelSquareGroups(squareGroups []string) (string, error) {
	// 喵~防御：空列表编码为空文本，避免写入没有意义的 "[]" 喵。
	if len(squareGroups) == 0 {
		return "", nil
	}
	encodedGroups, encodeError := common.Marshal(squareGroups)
	// 喵~防御：编码失败向上返回错误，避免把半截文本写进数据库喵。
	if encodeError != nil {
		return "", encodeError
	}
	return string(encodedGroups), nil
}

// ParseVirtualModelMaskFields 解析候选脱敏元素列表，只保留白名单里的值喵。
func ParseVirtualModelMaskFields(rawMaskFields string) ([]VirtualModelMaskField, error) {
	// 喵~防御：空文本表示不脱敏，直接返回空列表，避免对空串做 JSON 解析喵。
	trimmedMaskFields := strings.TrimSpace(rawMaskFields)
	if trimmedMaskFields == "" {
		return []VirtualModelMaskField{}, nil
	}
	var parsedFields []VirtualModelMaskField
	// 喵~防御：解析失败返回错误，让控制面拒绝保存而不是静默丢掉脱敏配置喵。
	if parseError := common.UnmarshalJsonStr(trimmedMaskFields, &parsedFields); parseError != nil {
		return nil, errors.New("候选脱敏元素格式无效")
	}
	normalizedFields := make([]VirtualModelMaskField, 0, len(parsedFields))
	seenFields := make(map[VirtualModelMaskField]bool, len(parsedFields))
	for _, maskField := range parsedFields {
		// 喵~防御：白名单之外的元素一律拒绝，避免脱敏配置被写入未知键导致读取方误判喵。
		if !allowedVirtualModelMaskFields[maskField] {
			return nil, errors.New("候选脱敏元素无效")
		}
		// 喵~防御：重复元素只保留一份，避免保存出冗余配置喵。
		if seenFields[maskField] {
			continue
		}
		seenFields[maskField] = true
		normalizedFields = append(normalizedFields, maskField)
	}
	return normalizedFields, nil
}

// EncodeVirtualModelMaskFields 把候选脱敏元素列表编码为 JSON 数组文本喵。
func EncodeVirtualModelMaskFields(maskFields []VirtualModelMaskField) (string, error) {
	// 喵~防御：空列表编码为空文本，避免写入没有意义的 "[]" 喵。
	if len(maskFields) == 0 {
		return "", nil
	}
	encodedFields, encodeError := common.Marshal(maskFields)
	// 喵~防御：编码失败向上返回错误，避免把半截文本写进数据库喵。
	if encodeError != nil {
		return "", encodeError
	}
	return string(encodedFields), nil
}

// HasVirtualModelMaskField 判断候选是否隐藏了指定元素；解析失败时按不隐藏处理喵。
func HasVirtualModelMaskField(rawMaskFields string, maskField VirtualModelMaskField) bool {
	parsedFields, parseError := ParseVirtualModelMaskFields(rawMaskFields)
	// 喵~防御：配置损坏时按不隐藏处理，宁可多展示也不要让脱敏配置失效后无法排查喵。
	if parseError != nil {
		return false
	}
	return slices.Contains(parsedFields, maskField)
}

// VirtualModelProbeKey 返回虚拟模型在性能统计表里的统计键，形如 virtual/<模型编号>喵。
// 键必须按模型编号而不是按名字构造：虚拟模型名只在单个用户内部唯一，
// 不同用户允许存在同名模型，若用「virtual/<名字>」当键，
// 两个用户的同名模型会共用同一份可用性/延迟/TTFT/Token 统计而互相污染喵。
func VirtualModelProbeKey(virtualModelID int) string {
	// 喵~防御：非法编号返回空串，调用方据此跳过统计读写而不是写入无意义的键喵。
	if virtualModelID <= 0 {
		return ""
	}
	return fmt.Sprintf("virtual/%d", virtualModelID)
}

// VirtualModelCandidateProbeKey 返回候选节点在性能统计表里的统计键，
// 形如 virtual/<模型编号>/candidate/<候选编号>，与整体统计键同源，保证读写口径一致喵。
func VirtualModelCandidateProbeKey(virtualModelID int, candidateID int) string {
	modelProbeKey := VirtualModelProbeKey(virtualModelID)
	// 喵~防御：模型编号或候选编号非法时返回空串，避免生成指向不存在资源的统计键喵。
	if modelProbeKey == "" || candidateID <= 0 {
		return ""
	}
	return fmt.Sprintf("%s/candidate/%d", modelProbeKey, candidateID)
}

// VirtualModelFunctionEnabled 读取独立功能开关，默认开启以支持虚拟模型调用喵。
// model/option.go 初始化时无条件写入 VirtualModelEnabled=true，因此自用部署开箱即用喵。
func VirtualModelFunctionEnabled() bool {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return common.OptionMap["VirtualModelEnabled"] == "true"
}

// UserVirtualModelEnabledOptionKey 是「用户（个人）虚拟模型」的系统设置键喵。
const UserVirtualModelEnabledOptionKey = "UserVirtualModelEnabled"

// UserVirtualModelFunctionEnabled 读取用户（个人）虚拟模型功能开关，默认开启喵。
// 关闭后个人虚拟模型的创建、编辑、分享、导入与调用全部不可用；系统级全局虚拟模型不受影响喵。
func UserVirtualModelFunctionEnabled() bool {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	// 喵~防御：选项尚未初始化时按开启处理，保证升级后既有个人虚拟模型不回归喵。
	if common.OptionMap == nil {
		return true
	}
	value, exists := common.OptionMap[UserVirtualModelEnabledOptionKey]
	if !exists {
		return true
	}
	return value == "true"
}

// VirtualModelRetryMinIntervalSecondsOptionKey 是「虚拟模型失败重试最低间隔」的系统设置键，单位：秒喵。
const VirtualModelRetryMinIntervalSecondsOptionKey = "VirtualModelRetryMinIntervalSeconds"

// DefaultVirtualModelRetryMinIntervalSeconds 是最低重试间隔默认值，单位：秒喵。
// 默认 1 秒与历史指数退避口径一致，升级后行为不突变喵。
const DefaultVirtualModelRetryMinIntervalSeconds = 1

// MaxVirtualModelRetryMinIntervalSeconds 是最低重试间隔允许的上界，单位：秒喵。
// 上界与单次退避硬顶一致，避免管理员把每次重试都拖到硬顶导致请求预算被等待吃光喵。
const MaxVirtualModelRetryMinIntervalSeconds = 30

// VirtualModelRetryMinIntervalSeconds 读取管理员配置的失败重试最低间隔秒数喵。
// 未配置、非法或超出 1~30 秒范围时回退默认 1 秒，保证退避永远从可用值起步喵。
func VirtualModelRetryMinIntervalSeconds() int {
	common.OptionMapRWMutex.RLock()
	rawValue := strings.TrimSpace(common.OptionMap[VirtualModelRetryMinIntervalSecondsOptionKey])
	common.OptionMapRWMutex.RUnlock()
	// 喵~防御：空值、非整数、负数与超出上界的配置一律回退默认，避免退避计算出零或负等待喵。
	if validationError := ValidateVirtualModelRetryMinIntervalSeconds(rawValue); validationError != nil {
		return DefaultVirtualModelRetryMinIntervalSeconds
	}
	configuredSeconds, _ := strconv.Atoi(rawValue)
	return configuredSeconds
}

// ValidateVirtualModelRetryMinIntervalSeconds 校验管理端写入的最低重试间隔秒数喵。
// 只接受 1~30 之间的整数，零会让退避退化成无等待的忙重试，过大则拖垮请求预算喵。
func ValidateVirtualModelRetryMinIntervalSeconds(value string) error {
	configuredSeconds, parseError := strconv.Atoi(strings.TrimSpace(value))
	// 喵~防御：非整数文本直接拒绝，避免把 "1s" 这类含单位输入静默解析成零喵。
	if parseError != nil {
		return fmt.Errorf("virtual model retry minimum interval must be an integer between %d and %d seconds", DefaultVirtualModelRetryMinIntervalSeconds, MaxVirtualModelRetryMinIntervalSeconds)
	}
	// 喵~防御：越界值拒绝，保证运行时退避始终落在安全区间喵。
	if configuredSeconds < DefaultVirtualModelRetryMinIntervalSeconds || configuredSeconds > MaxVirtualModelRetryMinIntervalSeconds {
		return fmt.Errorf("virtual model retry minimum interval must be between %d and %d seconds", DefaultVirtualModelRetryMinIntervalSeconds, MaxVirtualModelRetryMinIntervalSeconds)
	}
	return nil
}

// ValidateVirtualModelConfiguration 校验保存前的模型配置和系统硬上限喵。
func ValidateVirtualModelConfiguration(virtualModel *VirtualModel) error {
	// 喵~防御：拒绝空对象和负数所有者；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if virtualModel == nil || virtualModel.OwnerUserID < GlobalVirtualModelOwnerID {
		return errors.New("虚拟模型所有者无效")
	}
	if _, err := NormalizeVirtualModelName(virtualModel.NormalizedName); err != nil {
		return err
	}
	if strings.TrimSpace(virtualModel.DisplayName) == "" || len(virtualModel.DisplayName) > 128 {
		return errors.New("虚拟模型显示名称无效")
	}
	if virtualModel.TotalTimeoutSeconds < 1 || virtualModel.TotalTimeoutSeconds > 3600 {
		return errors.New("虚拟模型总超时必须介于 1 和 3600 秒之间")
	}
	if virtualModel.MaxLoopRounds < 1 || virtualModel.MaxLoopRounds > 100 {
		return errors.New("虚拟模型最大循环轮数必须介于 1 和 100 轮之间")
	}
	// 流转伪流断流重试次数不能超过候选允许的最大重试上界，避免异常配置无限重放当前候选喵。
	if virtualModel.StreamCutRetries < 0 || virtualModel.StreamCutRetries > 20 {
		return errors.New("虚拟模型断流重试次数必须介于 0 和 20 次之间")
	}
	// 流转伪流断流处理措施必须是已知动作枚举，空值表示跟随失败规则喵。
	if virtualModel.StreamCutAction != "" &&
		virtualModel.StreamCutAction != VirtualModelActionRetry &&
		virtualModel.StreamCutAction != VirtualModelActionNext &&
		virtualModel.StreamCutAction != VirtualModelActionFreeze &&
		virtualModel.StreamCutAction != VirtualModelActionPassthrough {
		return errors.New("虚拟模型断流处理措施无效")
	}
	// 喵~防御：别名超长会让统计表写入失败，必须在保存前拒绝喵。
	if len([]rune(strings.TrimSpace(virtualModel.Alias))) > VirtualModelMaxAliasLength {
		return errors.New("虚拟模型别名过长")
	}
	// 喵~防御：简介与图标键名超长会污染模型广场展示，必须在保存前拒绝喵。
	if len([]rune(virtualModel.Description)) > VirtualModelMaxDescriptionLength {
		return errors.New("虚拟模型简介过长")
	}
	if len([]rune(virtualModel.Icon)) > VirtualModelMaxIconLength {
		return errors.New("虚拟模型图标键名过长")
	}
	// 喵~防御：注册地分组必须是合法 JSON 数组，且数量不能超过上限，避免执行期反复解析超大文本喵。
	squareGroups, squareGroupsError := ParseVirtualModelSquareGroups(virtualModel.SquareGroups)
	if squareGroupsError != nil {
		return squareGroupsError
	}
	if len(squareGroups) > VirtualModelMaxSquareGroupCount {
		return errors.New("虚拟模型注册地分组数量超出允许范围")
	}
	// 喵~防御：计费方式只认两个枚举值，空值按按候选价格处理以兼容历史数据喵。
	if virtualModel.PricingMode != "" &&
		virtualModel.PricingMode != VirtualModelPricingCandidate &&
		virtualModel.PricingMode != VirtualModelPricingFixed {
		return errors.New("虚拟模型计费方式无效")
	}
	// 喵~防御：统计级别只认两个枚举值，空值按按虚拟模型本身处理以兼容历史数据喵。
	if virtualModel.StatsLevel != "" &&
		virtualModel.StatsLevel != VirtualModelStatsVirtual &&
		virtualModel.StatsLevel != VirtualModelStatsCandidate {
		return errors.New("虚拟模型统计级别无效")
	}
	// 喵~防御：用户级每分钟请求数上限必须在 0 到硬上限之间，负数会让限流窗口键变成非法阈值喵。
	if virtualModel.UserRPMLimit < 0 || virtualModel.UserRPMLimit > maxVirtualModelRPMLimit {
		return fmt.Errorf("虚拟模型用户级每分钟请求数上限必须介于 0 和 %d 之间", maxVirtualModelRPMLimit)
	}
	// 喵~防御：模型级每分钟请求数上限同样必须在 0 到硬上限之间，避免异常配置绕过或压垮限流喵。
	if virtualModel.ModelRPMLimit < 0 || virtualModel.ModelRPMLimit > maxVirtualModelRPMLimit {
		return fmt.Errorf("虚拟模型模型级每分钟请求数上限必须介于 0 和 %d 之间", maxVirtualModelRPMLimit)
	}
	// 喵~防御：独立定价的每项价格必须是非负有限数且不超过上界，避免计费换算出现负价、NaN 或溢出喵。
	for _, configuredPrice := range []float64{virtualModel.InputPrice, virtualModel.OutputPrice, virtualModel.CacheReadPrice, virtualModel.CacheWritePrice, virtualModel.PerCallPrice} {
		if math.IsNaN(configuredPrice) || math.IsInf(configuredPrice, 0) || configuredPrice < 0 || configuredPrice > VirtualModelMaxPriceValue {
			return errors.New("虚拟模型独立定价超出允许范围")
		}
	}
	// 喵~防御：开启独立定价时必须至少给出按次单价或输入价，否则请求会算出零价喵。
	if virtualModel.PricingMode == VirtualModelPricingFixed && virtualModel.PerCallPrice <= 0 && virtualModel.InputPrice <= 0 {
		return errors.New("虚拟模型独立定价至少需要按次单价或输入价")
	}
	return nil
}

// ValidateVirtualModelCandidate 校验候选的来源、顺序和重试边界喵。
func ValidateVirtualModelCandidate(candidate *VirtualModelCandidate) error {
	// 喵~防御：拒绝空候选、非法来源、负数参数和过大的资源消耗上限喵。
	if candidate == nil || candidate.VirtualModelID <= 0 {
		return errors.New("虚拟模型候选无效")
	}
	if candidate.StableOrder < 0 || candidate.MaxRetries < 0 || candidate.MaxRetries > 20 || candidate.TimeoutSeconds < 1 || candidate.TimeoutSeconds > 600 {
		return errors.New("虚拟模型候选参数超出允许范围")
	}
	// 喵~防御：连续失败自动避险阈值必须在零到一千之间，超过该上限时累计计数失去运维意义喵。
	if candidate.HedgeThreshold < 0 || candidate.HedgeThreshold > 1000 {
		return errors.New("虚拟模型候选自动避险阈值超出允许范围")
	}
	// 喵~防御：配置了自动避险阈值时退避秒数必须为正且不超过一天，否则冻结退避形同虚设喵。
	if candidate.HedgeThreshold > 0 && (candidate.HedgeFreezeSeconds < 1 || candidate.HedgeFreezeSeconds > 24*60*60) {
		return errors.New("虚拟模型候选自动避险退避秒数超出允许范围")
	}
	if candidate.SourceType != VirtualModelSourceInternal && candidate.SourceType != VirtualModelSourceCustom {
		return errors.New("虚拟模型候选来源无效")
	}
	// 喵~防御：脱敏元素必须是白名单里的合法 JSON 数组，避免写入未知键导致读取方误判喵。
	if _, maskFieldsError := ParseVirtualModelMaskFields(candidate.MaskFields); maskFieldsError != nil {
		return maskFieldsError
	}
	// 喵~防御：候选推理强度只接受空值（不覆盖）或六个有效等级，none 表示关闭思考、不能作为覆盖目标喵。
	if effortError := validateVirtualModelCandidateReasoningEffort(candidate.ReasoningEffort); effortError != nil {
		return effortError
	}
	return nil
}

// validateVirtualModelCandidateReasoningEffort 校验候选级推理强度等级喵。
// 输入：候选保存的等级字符串（可能为空或带空白）；输出：非法值时的中文错误喵。
// 边界条件：空串与纯空白都表示「不覆盖请求」；none 虽能被解析器识别，但语义是关闭思考，必须拒绝喵。
func validateVirtualModelCandidateReasoningEffort(reasoningEffort string) error {
	// 喵~防御：空值直接放行，表示该候选不覆盖请求里的推理强度喵。
	if strings.TrimSpace(reasoningEffort) == "" {
		return nil
	}
	parsedEffort, parseError := reasoning.ParseEffort(reasoningEffort)
	// 喵~防御：解析失败说明等级不在枚举内，返回中性中文提示而不回显原始输入喵。
	if parseError != nil {
		return errors.New("虚拟模型候选推理强度无效，只支持 minimal、low、medium、high、xhigh、max")
	}
	// 喵~防御：none 表示关闭思考，与「覆盖推理强度」语义冲突，一律拒绝保存喵。
	if parsedEffort == reasoning.EffortNone {
		return errors.New("虚拟模型候选推理强度不支持 none，请留空表示不覆盖")
	}
	return nil
}

// GetVirtualModelByOwnerName 只按所有者和规范化名称读取资源，防止跨用户枚举喵。
func GetVirtualModelByOwnerName(ownerUserID int, normalizedName string) (*VirtualModel, error) {
	// 喵~防御：查询前强制校验所有者和名称，拒绝空条件查询喵。
	if ownerUserID <= 0 || normalizedName == "" {
		return nil, gorm.ErrRecordNotFound
	}
	virtualModel := &VirtualModel{}
	err := DB.Where("owner_user_id = ? AND normalized_name = ?", ownerUserID, normalizedName).First(virtualModel).Error
	return virtualModel, err
}

// GetVirtualModelsByOwnerToken 查询当前用户通过指定 API Key 显式授权的启用模型喵。
func GetVirtualModelsByOwnerToken(ownerUserID int, tokenID int) ([]VirtualModel, error) {
	// 喵~防御：身份或 API Key 无效时拒绝执行无条件查询，避免越权读取喵。
	if ownerUserID <= 0 || tokenID <= 0 {
		return []VirtualModel{}, nil
	}
	virtualModels := make([]VirtualModel, 0)
	queryError := DB.Model(&VirtualModel{}).
		Joins("JOIN virtual_model_token_bindings ON virtual_model_token_bindings.virtual_model_id = virtual_models.id").
		Where("virtual_models.owner_user_id = ? AND virtual_model_token_bindings.owner_user_id = ? AND virtual_model_token_bindings.token_id = ? AND virtual_models.enabled = ?", ownerUserID, ownerUserID, tokenID, true).
		Order("virtual_models.normalized_name ASC").
		Find(&virtualModels).Error
	return virtualModels, queryError
}

// GetEnabledVirtualModelByOwnerTokenName 查询指定 API Key 可调用的单个启用虚拟模型喵。
func GetEnabledVirtualModelByOwnerTokenName(ownerUserID int, tokenID int, normalizedName string) (*VirtualModel, error) {
	// 喵~防御：拒绝无效身份、API Key 或模型名称，防止空条件命中资源喵。
	if ownerUserID <= 0 || tokenID <= 0 || normalizedName == "" {
		return nil, gorm.ErrRecordNotFound
	}
	virtualModel := &VirtualModel{}
	queryError := DB.Model(&VirtualModel{}).
		Joins("JOIN virtual_model_token_bindings ON virtual_model_token_bindings.virtual_model_id = virtual_models.id").
		Where("virtual_models.owner_user_id = ? AND virtual_model_token_bindings.owner_user_id = ? AND virtual_model_token_bindings.token_id = ? AND virtual_models.enabled = ? AND virtual_models.normalized_name = ?", ownerUserID, ownerUserID, tokenID, true, normalizedName).
		First(virtualModel).Error
	return virtualModel, queryError
}

// GetEnabledVirtualModelByOwnerName 查询会话态用户自己拥有的单个启用虚拟模型喵。
// 会话态请求（如游乐场 /pg 路径）没有 API Key 绑定，只需确认模型属于该用户且已启用喵。
func GetEnabledVirtualModelByOwnerName(ownerUserID int, normalizedName string) (*VirtualModel, error) {
	// 喵~防御：拒绝无效身份或空模型名称，防止空条件命中资源喵。
	if ownerUserID <= 0 || normalizedName == "" {
		return nil, gorm.ErrRecordNotFound
	}
	virtualModel := &VirtualModel{}
	queryError := DB.Where("owner_user_id = ? AND normalized_name = ? AND enabled = ?", ownerUserID, normalizedName, true).First(virtualModel).Error
	return virtualModel, queryError
}

// GetEnabledGlobalVirtualModelByName 按规范化名称读取启用中的系统级全局虚拟模型喵。
// 全局模型不属于任何用户，调用者只需要名字即可定位，因此这里不接收属主参数喵。
func GetEnabledGlobalVirtualModelByName(normalizedName string) (*VirtualModel, error) {
	// 喵~防御：空名称直接拒绝，避免空条件查询命中任意全局模型喵。
	if normalizedName == "" {
		return nil, gorm.ErrRecordNotFound
	}
	virtualModel := &VirtualModel{}
	// 只认系统级属主与启用状态，停用与不存在的模型返回同一种未找到错误，避免枚举喵。
	queryError := DB.Where("owner_user_id = ? AND normalized_name = ? AND enabled = ?", GlobalVirtualModelOwnerID, normalizedName, true).First(virtualModel).Error
	return virtualModel, queryError
}

// GetGlobalVirtualModels 读取全部系统级全局虚拟模型，按编号倒序排列喵。
func GetGlobalVirtualModels() ([]VirtualModel, error) {
	virtualModels := make([]VirtualModel, 0)
	// 只查系统级属主，个人虚拟模型不会出现在管理员的全局列表里喵。
	queryError := DB.Where("owner_user_id = ?", GlobalVirtualModelOwnerID).Order("id desc").Find(&virtualModels).Error
	return virtualModels, queryError
}

// GetGlobalVirtualModelByID 读取单个系统级全局虚拟模型，编号非法或不属于系统级时返回未找到喵。
func GetGlobalVirtualModelByID(virtualModelID int) (*VirtualModel, error) {
	// 喵~防御：非法编号直接拒绝，避免空条件查询喵。
	if virtualModelID <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	virtualModel := &VirtualModel{}
	queryError := DB.Where("id = ? AND owner_user_id = ?", virtualModelID, GlobalVirtualModelOwnerID).First(virtualModel).Error
	return virtualModel, queryError
}

// IsVirtualModelNameTaken 判断规范化名称是否已被任何虚拟模型占用，系统级与个人级都算喵。
// excludeVirtualModelID 用于改名时排除自身，零表示不排除喵。
func IsVirtualModelNameTaken(normalizedName string, excludeVirtualModelID int) (bool, error) {
	// 喵~防御：空名称直接判为未占用，避免空条件把全部模型都算成占用喵。
	if normalizedName == "" {
		return false, nil
	}
	nameQuery := DB.Model(&VirtualModel{}).Where("normalized_name = ?", normalizedName)
	// 改名时必须排除自身，否则模型不改名也会被自己的旧名字挡住喵。
	if excludeVirtualModelID > 0 {
		nameQuery = nameQuery.Where("id <> ?", excludeVirtualModelID)
	}
	var existingModelCount int64
	// 喵~防御：计数查询失败向上返回错误，调用方必须拒绝保存而不是当作未占用喵。
	if countError := nameQuery.Count(&existingModelCount).Error; countError != nil {
		return false, countError
	}
	return existingModelCount > 0, nil
}

// IsGlobalVirtualModelNameTaken 判断规范化名称是否已被系统级全局虚拟模型占用喵。
// excludeVirtualModelID 用于改名时排除自身，零表示不排除喵。
func IsGlobalVirtualModelNameTaken(normalizedName string, excludeVirtualModelID int) (bool, error) {
	// 喵~防御：空名称直接判为未占用，避免空条件把全部全局模型都算成占用喵。
	if normalizedName == "" {
		return false, nil
	}
	nameQuery := DB.Model(&VirtualModel{}).Where("owner_user_id = ? AND normalized_name = ?", GlobalVirtualModelOwnerID, normalizedName)
	// 改名时必须排除自身，否则全局模型不改名也会被自己的旧名字挡住喵。
	if excludeVirtualModelID > 0 {
		nameQuery = nameQuery.Where("id <> ?", excludeVirtualModelID)
	}
	var existingModelCount int64
	// 喵~防御：计数查询失败向上返回错误，调用方必须拒绝保存而不是当作未占用喵。
	if countError := nameQuery.Count(&existingModelCount).Error; countError != nil {
		return false, countError
	}
	return existingModelCount > 0, nil
}

// GetVirtualModelRuleFailureCounters 读取候选的规则级连续失败计数喵。
// 输入：属主编号与候选稳定标识列表；输出：候选标识 -> 规则序号 -> 连续失败次数喵。
// 边界条件：属主 0 表示系统级全局虚拟模型；空标识列表直接返回空映射，避免生成无条件查询喵。
func GetVirtualModelRuleFailureCounters(ownerUserID int, candidateKeys []string) (map[string]map[int]int, error) {
	countersByCandidateKey := make(map[string]map[int]int)
	// 喵~防御：负数属主或空标识列表直接返回空映射，避免生成无条件查询喵。
	if ownerUserID < GlobalVirtualModelOwnerID || len(candidateKeys) == 0 {
		return countersByCandidateKey, nil
	}
	counters := make([]VirtualModelRuleFailureCounter, 0)
	if queryError := DB.Where("owner_user_id = ? AND candidate_key IN ?", ownerUserID, candidateKeys).Find(&counters).Error; queryError != nil {
		return nil, queryError
	}
	for _, counter := range counters {
		// 惰性建表：绝大多数候选没有任何规则计数，能省掉一次 map 分配喵。
		if _, exists := countersByCandidateKey[counter.CandidateKey]; !exists {
			countersByCandidateKey[counter.CandidateKey] = make(map[int]int)
		}
		countersByCandidateKey[counter.CandidateKey][counter.RuleOrder] = counter.ConsecutiveFails
	}
	return countersByCandidateKey, nil
}

// GetVirtualModelInternalFreezeStatesAll 读取内部候选的自动冻结状态（含已过期的连续失败计数）喵。
// 与 GetActiveVirtualModelInternalFreezeStates 的区别：这里不过滤到期时间，用于详情页展示完整计数喵。
func GetVirtualModelInternalFreezeStatesAll(ownerUserID int, candidateIDs []int) (map[int]VirtualModelInternalFreezeState, error) {
	freezeStatesByCandidate := make(map[int]VirtualModelInternalFreezeState)
	// 喵~防御：负数属主或空候选集合直接返回空映射，避免生成无条件查询喵。
	if ownerUserID < GlobalVirtualModelOwnerID || len(candidateIDs) == 0 {
		return freezeStatesByCandidate, nil
	}
	freezeStates := make([]VirtualModelInternalFreezeState, 0)
	if queryError := DB.Where("owner_user_id = ? AND candidate_id IN ?", ownerUserID, candidateIDs).Find(&freezeStates).Error; queryError != nil {
		return nil, queryError
	}
	for _, freezeState := range freezeStates {
		freezeStatesByCandidate[freezeState.CandidateID] = freezeState
	}
	return freezeStatesByCandidate, nil
}

// GetVirtualModelCustomFreezeStatesAll 读取自定义候选的自动冻结状态（含已过期的连续失败计数）喵。
// 与 GetVirtualModelCustomFreezeStates 的区别：这里不过滤到期时间，用于详情页展示完整计数喵。
func GetVirtualModelCustomFreezeStatesAll(ownerUserID int, identityDigests []string) (map[string]VirtualModelCustomFreezeState, error) {
	freezeStatesByIdentity := make(map[string]VirtualModelCustomFreezeState)
	// 喵~防御：负数属主或空身份集合直接返回空映射，避免生成无条件查询喵。
	if ownerUserID < GlobalVirtualModelOwnerID || len(identityDigests) == 0 {
		return freezeStatesByIdentity, nil
	}
	freezeStates := make([]VirtualModelCustomFreezeState, 0)
	if queryError := DB.Where("owner_user_id = ? AND identity_digest IN ?", ownerUserID, identityDigests).Find(&freezeStates).Error; queryError != nil {
		return nil, queryError
	}
	for _, freezeState := range freezeStates {
		freezeStatesByIdentity[freezeState.IdentityDigest] = freezeState
	}
	return freezeStatesByIdentity, nil
}

// VirtualModelCandidateSnapshot 保存一次虚拟模型请求的候选不可变执行配置喵。
type VirtualModelCandidateSnapshot struct {
	CandidateID        int                    // 候选唯一编号，用于冻结、规则和审计关联喵。
	VirtualModelID     int                    // 虚拟模型唯一编号，用于校验候选归属喵。
	StableOrder        int                    // 候选稳定顺序，数值越小越优先喵。
	SourceType         VirtualModelSourceType // 候选来源类型，决定内部 relay 或自定义透传路径喵。
	Enabled            bool                   // 候选是否启用，禁用候选不会进入本请求快照喵。
	MaxRetries         int                    // 自定义候选的最大附加重试次数，单位：次喵。
	TimeoutSeconds     int                    // 单次候选执行超时，单位：秒喵。
	HedgeThreshold     int                    // 连续失败自动避险阈值，达到该次数才冻结退避，零表示关闭喵。
	HedgeFreezeSeconds int                    // 达到连续失败阈值后的退避冻结秒数喵。
	GroupName          string                 // 内部候选目标分组，自定义候选为空喵。
	RealModelName      string                 // 上游或内部实际请求模型名称喵。
	EncryptedBaseURL   string                 // 自定义候选加密后的上游基址，内部候选为空喵。
	BaseURLSummary     string                 // 自定义候选公开地址摘要，仅用于旧记录冻结身份兼容喵。
	BaseURLFingerprint string                 // 自定义候选规范化地址不可逆摘要，用于共享冻结身份喵。
	EncryptedAPIKey    string                 // 自定义候选加密后的认证凭据，内部候选为空喵。
	APIKeyFingerprint  string                 // 自定义候选 API Key 不可逆摘要，用于共享冻结身份喵。
	CredentialVersion  int                    // 自定义候选凭据加密版本喵。
	AuthStyle          VirtualModelAuthStyle  // 自定义候选认证头样式喵。
	// UpstreamModelID 引用用户上游模型条目，自定义候选专用；非空时凭据以条目为准喵。
	UpstreamModelID *int64
	// AllowCrossGroupCall 是候选级跨权限调用开关，开启时调用者没有该候选分组权限也能调用并计价喵。
	AllowCrossGroupCall bool
	// MaskFields 是候选级脱敏元素列表的原始 JSON 文本，执行层与展示层按需解析喵。
	MaskFields string
	// Importable 控制该候选是否允许被普通用户导入到自己名下喵。
	Importable bool
	// ReasoningEffort 是候选级推理强度等级，空串表示不覆盖请求里的推理强度喵。
	ReasoningEffort string
}

// VirtualModelInternalCandidateSnapshot 保留旧名称兼容现有内部候选调用代码喵。
type VirtualModelInternalCandidateSnapshot = VirtualModelCandidateSnapshot

// VirtualModelExecutionSnapshot 保存一次请求所需的候选链和失败规则不可变读取结果喵。
type VirtualModelExecutionSnapshot struct {
	Candidates                []VirtualModelCandidateSnapshot   // 已按稳定顺序排列的启用候选快照喵。
	FailureRulesByCandidateID map[int][]VirtualModelFailureRule // 按候选编号归类且已排序的候选级失败规则快照喵。
	// GlobalFailureRules 保存模型级全局兜底失败规则快照，候选未配置规则时由其兜底喵。
	GlobalFailureRules []VirtualModelFailureRule
}

// GetVirtualModelExecutionSnapshot 的实现在 virtual_model_snapshot_cache.go：
// 命中进程内缓存时返回深拷贝，未命中时用 loadVirtualModelExecutionSnapshot 回源喵。

// GetEnabledVirtualModelCandidateSnapshots 使用给定数据库连接按稳定顺序读取本次请求的所有启用候选快照喵。
func GetEnabledVirtualModelCandidateSnapshotsWithDB(database *gorm.DB, virtualModelID int) ([]VirtualModelCandidateSnapshot, error) {
	// 喵~防御：拒绝无效模型编号，避免候选查询退化为全表扫描喵。
	if virtualModelID <= 0 {
		return []VirtualModelCandidateSnapshot{}, gorm.ErrRecordNotFound
	}
	// 喵~防御：数据库连接为空时拒绝查询，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return nil, errors.New("virtual model database is unavailable")
	}
	candidateSnapshots := make([]VirtualModelCandidateSnapshot, 0)
	queryError := database.Model(&VirtualModelCandidate{}).
		Select("virtual_model_candidates.id AS candidate_id, virtual_model_candidates.virtual_model_id, virtual_model_candidates.stable_order, virtual_model_candidates.source_type, virtual_model_candidates.enabled, virtual_model_candidates.max_retries, virtual_model_candidates.timeout_seconds, virtual_model_candidates.hedge_threshold, virtual_model_candidates.hedge_freeze_seconds, virtual_model_candidates.allow_cross_group_call, virtual_model_candidates.mask_fields, virtual_model_candidates.importable, virtual_model_candidates.reasoning_effort, virtual_model_internal_candidates.group_name, CASE WHEN virtual_model_candidates.source_type = ? THEN virtual_model_internal_candidates.real_model_name ELSE virtual_model_custom_candidates.real_model_name END AS real_model_name, virtual_model_custom_candidates.encrypted_base_url, virtual_model_custom_candidates.base_url_summary, virtual_model_custom_candidates.base_url_fingerprint, virtual_model_custom_candidates.encrypted_api_key, virtual_model_custom_candidates.api_key_fingerprint, virtual_model_custom_candidates.credential_version, virtual_model_custom_candidates.auth_style, virtual_model_custom_candidates.upstream_model_id", VirtualModelSourceInternal).
		Joins("LEFT JOIN virtual_model_internal_candidates ON virtual_model_internal_candidates.candidate_id = virtual_model_candidates.id AND virtual_model_candidates.source_type = ?", VirtualModelSourceInternal).
		Joins("LEFT JOIN virtual_model_custom_candidates ON virtual_model_custom_candidates.candidate_id = virtual_model_candidates.id AND virtual_model_candidates.source_type = ?", VirtualModelSourceCustom).
		Where("virtual_model_candidates.virtual_model_id = ? AND virtual_model_candidates.enabled = ?", virtualModelID, true).
		Order("virtual_model_candidates.stable_order ASC, virtual_model_candidates.id ASC").
		Find(&candidateSnapshots).Error
	// 喵~防御：历史数据库可能含旧认证枚举，读取时统一为稳定值以避免控制面回显内部实现细节喵。
	for candidateIndex := range candidateSnapshots {
		candidateSnapshots[candidateIndex].AuthStyle = VirtualModelAuthStyleFromStorage(candidateSnapshots[candidateIndex].AuthStyle)
	}
	return candidateSnapshots, queryError
}

// GetVirtualModelFailureRulesByCandidateIDsWithDB 使用给定数据库连接按候选和规则顺序读取失败规则快照喵。
func GetVirtualModelFailureRulesByCandidateIDsWithDB(database *gorm.DB, candidateIDs []int) (map[int][]VirtualModelFailureRule, error) {
	// 喵~防御：空候选集合直接返回空映射，避免生成 IN (NULL) 或无条件查询喵。
	if len(candidateIDs) == 0 {
		return map[int][]VirtualModelFailureRule{}, nil
	}
	// 喵~防御：数据库连接为空时拒绝查询，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return nil, errors.New("virtual model database is unavailable")
	}
	failureRules := make([]VirtualModelFailureRule, 0)
	queryError := database.Where("candidate_id IN ?", candidateIDs).Order("candidate_id ASC, rule_order ASC, id ASC").Find(&failureRules).Error
	if queryError != nil {
		return nil, queryError
	}
	failureRulesByCandidateID := make(map[int][]VirtualModelFailureRule, len(candidateIDs))
	for _, failureRule := range failureRules {
		failureRulesByCandidateID[failureRule.CandidateID] = append(failureRulesByCandidateID[failureRule.CandidateID], failureRule)
	}
	return failureRulesByCandidateID, nil
}

// GetVirtualModelGlobalFailureRulesWithDB 使用给定数据库连接按规则顺序读取模型级全局兜底规则喵。
// 返回时统一转换为候选规则结构，使规则决策函数无需区分两种来源喵。
func GetVirtualModelGlobalFailureRulesWithDB(database *gorm.DB, virtualModelID int) ([]VirtualModelFailureRule, error) {
	// 喵~防御：无效模型编号直接返回空列表，避免生成无界查询喵。
	if virtualModelID <= 0 {
		return []VirtualModelFailureRule{}, nil
	}
	// 喵~防御：数据库连接为空时拒绝查询，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return nil, errors.New("virtual model database is unavailable")
	}
	storedGlobalRules := make([]VirtualModelGlobalFailureRule, 0)
	queryError := database.Where("virtual_model_id = ?", virtualModelID).Order("rule_order ASC, id ASC").Find(&storedGlobalRules).Error
	if queryError != nil {
		return nil, queryError
	}
	// 将模型级规则字段复制到候选规则结构，字段语义与候选规则完全一致，含规则级重试次数与连续失败阈值喵。
	globalFailureRules := make([]VirtualModelFailureRule, 0, len(storedGlobalRules))
	for _, storedRule := range storedGlobalRules {
		globalFailureRules = append(globalFailureRules, VirtualModelFailureRule{ID: storedRule.ID, RuleOrder: storedRule.RuleOrder, HTTPStatus: storedRule.HTTPStatus, HTTPStatusMax: storedRule.HTTPStatusMax, ErrorClass: storedRule.ErrorClass, BodyRegex: storedRule.BodyRegex, Action: storedRule.Action, FreezeSeconds: storedRule.FreezeSeconds, FreezeField: storedRule.FreezeField, FreezeUnit: storedRule.FreezeUnit, RetryCount: storedRule.RetryCount, ConsecutiveFailureThreshold: storedRule.ConsecutiveFailureThreshold})
	}
	return globalFailureRules, nil
}

// GetActiveVirtualModelManualFreezeCandidateIDs 使用给定数据库连接读取当前仍处于手动冻结期的候选编号集合喵。
func GetActiveVirtualModelManualFreezeCandidateIDsWithDB(database *gorm.DB, candidateIDs []int, currentTimestamp int64) (map[int]bool, error) {
	// 喵~防御：空候选集合或非法时间戳不执行数据库查询，避免无效条件扩大读取范围喵。
	if len(candidateIDs) == 0 || currentTimestamp <= 0 {
		return map[int]bool{}, nil
	}
	// 喵~防御：数据库连接为空时拒绝查询，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return nil, errors.New("virtual model database is unavailable")
	}
	frozenCandidateIDs := make([]int, 0)
	queryError := database.Model(&VirtualModelManualFreeze{}).Where("candidate_id IN ? AND started_at <= ? AND expires_at > ?", candidateIDs, currentTimestamp, currentTimestamp).Distinct().Pluck("candidate_id", &frozenCandidateIDs).Error
	if queryError != nil {
		return nil, queryError
	}
	frozenCandidateIDSet := make(map[int]bool, len(frozenCandidateIDs))
	for _, candidateID := range frozenCandidateIDs {
		frozenCandidateIDSet[candidateID] = true
	}
	return frozenCandidateIDSet, nil
}

// GetActiveVirtualModelManualFreezeCandidateIDs 返回当前仍处于手动冻结期的候选编号集合喵。
func GetActiveVirtualModelManualFreezeCandidateIDs(candidateIDs []int, currentTimestamp int64) (map[int]bool, error) {
	return GetActiveVirtualModelManualFreezeCandidateIDsWithDB(DB, candidateIDs, currentTimestamp)
}

// GetActiveVirtualModelManualFreezesWithDB 使用给定数据库连接读取当前仍处于手动冻结期的候选到期时间戳映射喵。
func GetActiveVirtualModelManualFreezesWithDB(database *gorm.DB, candidateIDs []int, currentTimestamp int64) (map[int]int64, error) {
	// 喵~防御：空候选集合或非法时间戳不执行数据库查询，避免无效条件扩大读取范围喵。
	if len(candidateIDs) == 0 || currentTimestamp <= 0 {
		return map[int]int64{}, nil
	}
	// 喵~防御：数据库连接为空时拒绝查询，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return nil, errors.New("virtual model database is unavailable")
	}
	var freezeStates []VirtualModelManualFreeze
	queryError := database.Model(&VirtualModelManualFreeze{}).
		Where("candidate_id IN ? AND started_at <= ? AND expires_at > ?", candidateIDs, currentTimestamp, currentTimestamp).
		Find(&freezeStates).Error
	if queryError != nil {
		return nil, queryError
	}
	frozenUntilByCandidate := make(map[int]int64, len(freezeStates))
	for _, freezeState := range freezeStates {
		frozenUntilByCandidate[freezeState.CandidateID] = freezeState.ExpiresAt
	}
	return frozenUntilByCandidate, nil
}

// GetActiveVirtualModelManualFreezes 返回当前仍处于手动冻结期的候选到期时间戳映射喵。
func GetActiveVirtualModelManualFreezes(candidateIDs []int, currentTimestamp int64) (map[int]int64, error) {
	return GetActiveVirtualModelManualFreezesWithDB(DB, candidateIDs, currentTimestamp)
}

// GetVirtualModelCustomFreezeStates 使用给定数据库连接查询当前用户可见自定义候选身份的自动冻结状态喵。
func GetVirtualModelCustomFreezeStatesWithDB(database *gorm.DB, ownerUserID int, identityDigests []string, currentTimestamp int64) (map[string]VirtualModelCustomFreezeState, error) {
	// 喵~防御：负数 owner、空身份集合或非法时间不执行查询，避免跨用户或全表读取；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if ownerUserID < GlobalVirtualModelOwnerID || len(identityDigests) == 0 || currentTimestamp <= 0 {
		return map[string]VirtualModelCustomFreezeState{}, nil
	}
	// 喵~防御：数据库连接为空时拒绝查询，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return nil, errors.New("virtual model database is unavailable")
	}
	freezeStates := make([]VirtualModelCustomFreezeState, 0)
	queryError := database.Where("owner_user_id = ? AND identity_digest IN ? AND frozen_until > ?", ownerUserID, identityDigests, currentTimestamp).Find(&freezeStates).Error
	if queryError != nil {
		return nil, queryError
	}
	freezeStatesByIdentity := make(map[string]VirtualModelCustomFreezeState, len(freezeStates))
	for _, freezeState := range freezeStates {
		freezeStatesByIdentity[freezeState.IdentityDigest] = freezeState
	}
	return freezeStatesByIdentity, nil
}

// GetVirtualModelCustomFreezeStates 查询当前用户可见自定义候选身份的自动冻结状态喵。
func GetVirtualModelCustomFreezeStates(ownerUserID int, identityDigests []string, currentTimestamp int64) (map[string]VirtualModelCustomFreezeState, error) {
	return GetVirtualModelCustomFreezeStatesWithDB(DB, ownerUserID, identityDigests, currentTimestamp)
}

// UpsertVirtualModelCustomFreezeState 使用给定数据库连接在 owner 范围内更新自定义上游自动冻结状态喵。
func UpsertVirtualModelCustomFreezeStateWithDB(database *gorm.DB, ownerUserID int, identityDigest string, frozenUntil int64, failureClass string, currentTimestamp int64) error {
	// 喵~防御：缺少身份、负数所有者或时间时拒绝写入，避免创建无法隔离或永不过期的冻结状态；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if ownerUserID < GlobalVirtualModelOwnerID || strings.TrimSpace(identityDigest) == "" || frozenUntil <= currentTimestamp || currentTimestamp <= 0 {
		return errors.New("virtual model custom freeze state is invalid")
	}
	// 喵~防御：数据库连接为空时拒绝写入，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return errors.New("virtual model database is unavailable")
	}
	// 喵~防御：刻意不用 ON CONFLICT DO UPDATE 引用旧列——PostgreSQL 会把 DO UPDATE 里未限定的旧列判为歧义
	// （SQLSTATE 42702），且该错误在计划分析阶段抛出，表里没有行也照样失败；MySQL 5.7.44 实测接受表限定旧列
	// （仅不接受 INSERT INTO t AS alias 的表别名语法），已合入的多步形态按终审决议不重写喵。
	// 因此拆成「普通 UPDATE → 缺失则 INSERT ... DO NOTHING → 回放一次 UPDATE」三步，三方言都合法喵。
	session := database.Session(&gorm.Session{SkipDefaultTransaction: true})
	trimmedFailureClass := strings.TrimSpace(failureClass)
	updated := session.Model(&VirtualModelCustomFreezeState{}).
		Where("owner_user_id = ? AND identity_digest = ?", ownerUserID, identityDigest).
		Updates(map[string]any{
			// 喵~防御：并发失败不得将更长的既有冻结缩短为较短的新冻结时间喵。
			"frozen_until":       gorm.Expr("CASE WHEN frozen_until > ? THEN frozen_until ELSE ? END", frozenUntil, frozenUntil),
			"consecutive_fails":  gorm.Expr("consecutive_fails + ?", 1),
			"last_failure_class": trimmedFailureClass,
			"updated_time":       currentTimestamp,
		})
	if updated.Error != nil {
		return updated.Error
	}
	// 喵~防御：行已存在时 UPDATE 已完成全部语义，无需再写喵。
	if updated.RowsAffected > 0 {
		return nil
	}
	inserted := session.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_user_id"}, {Name: "identity_digest"}},
		DoNothing: true,
	}).Create(&VirtualModelCustomFreezeState{OwnerUserID: ownerUserID, IdentityDigest: identityDigest, FrozenUntil: frozenUntil, ConsecutiveFails: 1, LastFailureClass: trimmedFailureClass, UpdatedTime: currentTimestamp})
	if inserted.Error != nil {
		return inserted.Error
	}
	// 喵~防御：INSERT 被并发的先到者占掉时，上面那次 UPDATE 的增量丢失，回放一次把它补回来喵。
	if inserted.RowsAffected == 0 {
		replayed := session.Model(&VirtualModelCustomFreezeState{}).
			Where("owner_user_id = ? AND identity_digest = ?", ownerUserID, identityDigest).
			Updates(map[string]any{
				"frozen_until":       gorm.Expr("CASE WHEN frozen_until > ? THEN frozen_until ELSE ? END", frozenUntil, frozenUntil),
				"consecutive_fails":  gorm.Expr("consecutive_fails + ?", 1),
				"last_failure_class": trimmedFailureClass,
				"updated_time":       currentTimestamp,
			})
		if replayed.Error != nil {
			return replayed.Error
		}
	}
	return nil
}

// UpsertVirtualModelCustomFreezeState 在 owner 范围内更新自定义上游自动冻结状态喵。
func UpsertVirtualModelCustomFreezeState(ownerUserID int, identityDigest string, frozenUntil int64, failureClass string, currentTimestamp int64) error {
	return UpsertVirtualModelCustomFreezeStateWithDB(DB, ownerUserID, identityDigest, frozenUntil, failureClass, currentTimestamp)
}

// RecordVirtualModelCustomFailure 在 owner 范围内原子累计一次自定义候选失败，达到连续失败阈值时设置冻结时间喵。
// 返回本次失败后是否达到阈值触发了冻结；阈值非正或参数非法时视为无操作并返回 false喵。
func RecordVirtualModelCustomFailure(ownerUserID int, identityDigest string, threshold int, freezeUntil int64, failureClass string, currentTimestamp int64) (bool, error) {
	return RecordVirtualModelCustomFailureWithDB(DB, ownerUserID, identityDigest, threshold, freezeUntil, failureClass, currentTimestamp)
}

// RecordVirtualModelCustomFailureWithDB 使用给定数据库连接累计自定义候选失败并条件冻结喵。
func RecordVirtualModelCustomFailureWithDB(database *gorm.DB, ownerUserID int, identityDigest string, threshold int, freezeUntil int64, failureClass string, currentTimestamp int64) (bool, error) {
	// 喵~防御：数据库连接为空时拒绝写入，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return false, errors.New("virtual model database is unavailable")
	}
	// 喵~防御：缺少身份、负数所有者或非正阈值时按无操作处理，调用方按普通失败路径继续；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if ownerUserID < GlobalVirtualModelOwnerID || strings.TrimSpace(identityDigest) == "" || threshold <= 0 || currentTimestamp <= 0 {
		return false, nil
	}
	// 喵~防御：先尝试"未达阈值"的那条 UPDATE，再用"已达阈值"的 UPDATE 兜底，
	// 全程不开启事务、不取行锁。两次 UPDATE 的 WHERE 条件都基于**原始计数列**而非 CASE 结果：
	// MySQL 默认只把"值实际改变"的行计入 RowsAffected（未开 ClientFoundRows），
	// 若用钳制后的 CASE 做条件，同一秒内的重复触发会变成空更新并误判为 0 行喵。
	// 两条语句的 SET 值都必然与匹配值不同，因此 matched == changed，三方言下都可依赖 RowsAffected喵。
	session := database.Session(&gorm.Session{SkipDefaultTransaction: true})
	// 阈值 1 表示每次计数都触发：无需读计数，一条 upsert 直接落地并返回 true喵。
	if threshold <= 1 {
		// 喵~防御：刻意不用 ON CONFLICT DO UPDATE 引用旧列——PostgreSQL 会判歧义（42702），
		// 表限定写法三方言可用，此处沿用已合入的多步形态喵；拆成普通 UPDATE + 按需 INSERT 则三方言都合法喵。
		updated := session.Model(&VirtualModelCustomFreezeState{}).
			Where("owner_user_id = ? AND identity_digest = ?", ownerUserID, identityDigest).
			Updates(map[string]any{
				"frozen_until":       gorm.Expr("CASE WHEN frozen_until > ? THEN frozen_until ELSE ? END", freezeUntil, freezeUntil),
				"consecutive_fails":  int64(0),
				"last_failure_class": strings.TrimSpace(failureClass),
				"updated_time":       currentTimestamp,
			})
		if updated.Error != nil {
			return false, updated.Error
		}
		if updated.RowsAffected == 1 {
			return true, nil
		}
		inserted := session.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "owner_user_id"}, {Name: "identity_digest"}},
			DoNothing: true,
		}).Create(&VirtualModelCustomFreezeState{OwnerUserID: ownerUserID, IdentityDigest: identityDigest, FrozenUntil: freezeUntil, ConsecutiveFails: 0, LastFailureClass: strings.TrimSpace(failureClass), UpdatedTime: currentTimestamp})
		if inserted.Error != nil {
			return false, inserted.Error
		}
		return true, nil
	}
	// 第一步：计数未达阈值前只累加，并清掉旧的冻结时间（与原实现"未触发即写 0"的行为一致）喵。
	notYetReached := session.Model(&VirtualModelCustomFreezeState{}).
		Where("owner_user_id = ? AND identity_digest = ?", ownerUserID, identityDigest).
		Where("consecutive_fails < ?", threshold-1).
		Updates(map[string]any{
			"consecutive_fails":  gorm.Expr("CASE WHEN consecutive_fails < 0 THEN 1 ELSE consecutive_fails + 1 END"),
			"frozen_until":       int64(0),
			"last_failure_class": strings.TrimSpace(failureClass),
			"updated_time":       currentTimestamp,
		})
	if notYetReached.Error != nil {
		return false, notYetReached.Error
	}
	if notYetReached.RowsAffected == 1 {
		return false, nil
	}
	// 第二步：计数已达阈值边界，累加后触发冻结并把计数清零喵。
	reached := session.Model(&VirtualModelCustomFreezeState{}).
		Where("owner_user_id = ? AND identity_digest = ?", ownerUserID, identityDigest).
		Where("consecutive_fails >= ?", threshold-1).
		Updates(map[string]any{
			"consecutive_fails":  int64(0),
			"frozen_until":       freezeUntil,
			"last_failure_class": strings.TrimSpace(failureClass),
			"updated_time":       currentTimestamp,
		})
	if reached.Error != nil {
		return false, reached.Error
	}
	if reached.RowsAffected == 1 {
		return true, nil
	}
	// 第三步：两条件都没命中说明该 (owner, identity) 还没有计数行。
	// 用 DoNothing 先占位，再由"谁真正插入了"决定本次是否触发，避免并发重复建行喵。
	inserted := session.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_user_id"}, {Name: "identity_digest"}},
		DoNothing: true,
	}).Create(&VirtualModelCustomFreezeState{OwnerUserID: ownerUserID, IdentityDigest: identityDigest, FrozenUntil: 0, ConsecutiveFails: 1, LastFailureClass: strings.TrimSpace(failureClass), UpdatedTime: currentTimestamp})
	if inserted.Error != nil {
		return false, inserted.Error
	}
	if inserted.RowsAffected == 1 {
		return 1 >= threshold, nil
	}
	// 并发对手抢先建了行：重放第一步与第二步一次，谁命中谁决定结果喵。
	replayNotYetReached := session.Model(&VirtualModelCustomFreezeState{}).
		Where("owner_user_id = ? AND identity_digest = ?", ownerUserID, identityDigest).
		Where("consecutive_fails < ?", threshold-1).
		Updates(map[string]any{
			"consecutive_fails":  gorm.Expr("CASE WHEN consecutive_fails < 0 THEN 1 ELSE consecutive_fails + 1 END"),
			"frozen_until":       int64(0),
			"last_failure_class": strings.TrimSpace(failureClass),
			"updated_time":       currentTimestamp,
		})
	if replayNotYetReached.Error != nil {
		return false, replayNotYetReached.Error
	}
	if replayNotYetReached.RowsAffected == 1 {
		return false, nil
	}
	replayReached := session.Model(&VirtualModelCustomFreezeState{}).
		Where("owner_user_id = ? AND identity_digest = ?", ownerUserID, identityDigest).
		Where("consecutive_fails >= ?", threshold-1).
		Updates(map[string]any{
			"consecutive_fails":  int64(0),
			"frozen_until":       freezeUntil,
			"last_failure_class": strings.TrimSpace(failureClass),
			"updated_time":       currentTimestamp,
		})
	if replayReached.Error != nil {
		return false, replayReached.Error
	}
	return replayReached.RowsAffected == 1, nil
}

// RecordVirtualModelRuleFailureWithDB 累计一次"命中某条失败规则"的连续失败次数，达到阈值时返回 true 喵。
// 输入：数据库连接、用户编号、候选稳定标识、规则序号、阈值与当前时间戳喵。
// 输出：本次是否达到阈值触发冻结，以及写库错误喵。
// 边界：阈值非正表示关闭该功能，直接返回 false 且不落库；调用方应只把"匹配该规则"的失败传进来喵。
func RecordVirtualModelRuleFailureWithDB(database *gorm.DB, ownerUserID int, candidateKey string, ruleOrder int, threshold int, currentTimestamp int64) (bool, error) {
	// 喵~防御：数据库连接为空时拒绝写入，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return false, errors.New("virtual model database is unavailable")
	}
	// 喵~防御：非法参数按无操作处理，保持与调用方既有失败路径兼容；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if ownerUserID < GlobalVirtualModelOwnerID || strings.TrimSpace(candidateKey) == "" || ruleOrder < 0 || threshold <= 0 || currentTimestamp <= 0 {
		return false, nil
	}
	session := database.Session(&gorm.Session{SkipDefaultTransaction: true})
	// 阈值 1 表示每次命中都触发；该表没有 frozen_until 列，只记计数与时间喵。
	if threshold <= 1 {
		upsertError := session.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "owner_user_id"}, {Name: "candidate_key"}, {Name: "rule_order"}},
			DoUpdates: clause.Assignments(map[string]any{
				"consecutive_fails": int64(0),
				"updated_time":      currentTimestamp,
			}),
		}).Create(&VirtualModelRuleFailureCounter{OwnerUserID: ownerUserID, CandidateKey: candidateKey, RuleOrder: ruleOrder, ConsecutiveFails: 0, UpdatedTime: currentTimestamp}).Error
		if upsertError != nil {
			return false, upsertError
		}
		return true, nil
	}
	// 与自定义/内部候选同一套匹配口径：WHERE 用原始计数列，保证 RowsAffected 在 MySQL 上可信喵。
	notYetReached := session.Model(&VirtualModelRuleFailureCounter{}).
		Where("owner_user_id = ? AND candidate_key = ? AND rule_order = ?", ownerUserID, candidateKey, ruleOrder).
		Where("consecutive_fails < ?", threshold-1).
		Updates(map[string]any{
			"consecutive_fails": gorm.Expr("CASE WHEN consecutive_fails < 0 THEN 1 ELSE consecutive_fails + 1 END"),
			"updated_time":      currentTimestamp,
		})
	if notYetReached.Error != nil {
		return false, notYetReached.Error
	}
	if notYetReached.RowsAffected == 1 {
		return false, nil
	}
	reached := session.Model(&VirtualModelRuleFailureCounter{}).
		Where("owner_user_id = ? AND candidate_key = ? AND rule_order = ?", ownerUserID, candidateKey, ruleOrder).
		Where("consecutive_fails >= ?", threshold-1).
		Updates(map[string]any{
			"consecutive_fails": int64(0),
			"updated_time":      currentTimestamp,
		})
	if reached.Error != nil {
		return false, reached.Error
	}
	if reached.RowsAffected == 1 {
		return true, nil
	}
	// 计数行尚不存在：先 DoNothing 占位，插入成功即本次为首次命中喵。
	inserted := session.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_user_id"}, {Name: "candidate_key"}, {Name: "rule_order"}},
		DoNothing: true,
	}).Create(&VirtualModelRuleFailureCounter{OwnerUserID: ownerUserID, CandidateKey: candidateKey, RuleOrder: ruleOrder, ConsecutiveFails: 1, UpdatedTime: currentTimestamp})
	if inserted.Error != nil {
		return false, inserted.Error
	}
	if inserted.RowsAffected == 1 {
		return 1 >= threshold, nil
	}
	// 并发对手抢先建行：重放一次两步 UPDATE喵。
	replayNotYetReached := session.Model(&VirtualModelRuleFailureCounter{}).
		Where("owner_user_id = ? AND candidate_key = ? AND rule_order = ?", ownerUserID, candidateKey, ruleOrder).
		Where("consecutive_fails < ?", threshold-1).
		Updates(map[string]any{
			"consecutive_fails": gorm.Expr("CASE WHEN consecutive_fails < 0 THEN 1 ELSE consecutive_fails + 1 END"),
			"updated_time":      currentTimestamp,
		})
	if replayNotYetReached.Error != nil {
		return false, replayNotYetReached.Error
	}
	if replayNotYetReached.RowsAffected == 1 {
		return false, nil
	}
	replayReached := session.Model(&VirtualModelRuleFailureCounter{}).
		Where("owner_user_id = ? AND candidate_key = ? AND rule_order = ?", ownerUserID, candidateKey, ruleOrder).
		Where("consecutive_fails >= ?", threshold-1).
		Updates(map[string]any{"consecutive_fails": int64(0), "updated_time": currentTimestamp})
	if replayReached.Error != nil {
		return false, replayReached.Error
	}
	return replayReached.RowsAffected == 1, nil
}

// RecordVirtualModelRuleFailure 在全局连接上累计一次规则级连续失败计数喵。
func RecordVirtualModelRuleFailure(ownerUserID int, candidateKey string, ruleOrder int, threshold int, currentTimestamp int64) (bool, error) {
	return RecordVirtualModelRuleFailureWithDB(DB, ownerUserID, candidateKey, ruleOrder, threshold, currentTimestamp)
}

// ClearVirtualModelRuleFailureCountersWithDB 清除某候选的全部规则连续失败计数，供候选调用成功时打断连续序列喵。
// 喵~防御：参数非法或未命中任何行都按成功处理——清理失败不应影响已提交的成功响应喵。
func ClearVirtualModelRuleFailureCountersWithDB(database *gorm.DB, ownerUserID int, candidateKey string) error {
	// 喵~防御：数据库连接为空时不做任何事，调用方成功路径可安全忽略该空操作喵。
	if database == nil {
		return nil
	}
	// 喵~防御：非法参数无需触发写库；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if ownerUserID < GlobalVirtualModelOwnerID || strings.TrimSpace(candidateKey) == "" {
		return nil
	}
	return database.Where("owner_user_id = ? AND candidate_key = ?", ownerUserID, candidateKey).Delete(&VirtualModelRuleFailureCounter{}).Error
}

// ClearVirtualModelRuleFailureCounters 清除某候选的全部规则连续失败计数喵。
func ClearVirtualModelRuleFailureCounters(ownerUserID int, candidateKey string) error {
	return ClearVirtualModelRuleFailureCountersWithDB(DB, ownerUserID, candidateKey)
}

// ClearVirtualModelCustomFreezeState 使用给定数据库连接仅清除本次调用开始前已存在的自动冻结状态喵。
func ClearVirtualModelCustomFreezeStateWithDB(database *gorm.DB, ownerUserID int, identityDigest string, expectedUpdatedTime int64, currentTimestamp int64) error {
	// 喵~防御：无效输入无需触发写库，调用方成功路径可安全忽略该空操作；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if ownerUserID < GlobalVirtualModelOwnerID || strings.TrimSpace(identityDigest) == "" || expectedUpdatedTime <= 0 || currentTimestamp <= 0 {
		return nil
	}
	// 喵~防御：数据库连接为空时拒绝写入，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return errors.New("virtual model database is unavailable")
	}
	// 喵~防御：仅匹配请求启动时观察到的版本，避免成功请求清除并发失败刚写入的新冻结喵。
	// 主人注意：这里必须显式绑定 Model，否则 GORM 无法从 map 推断表名并直接返回 "Table not set" 错误喵。
	return database.Model(&VirtualModelCustomFreezeState{}).Where("owner_user_id = ? AND identity_digest = ? AND updated_time = ?", ownerUserID, identityDigest, expectedUpdatedTime).Updates(map[string]any{"frozen_until": 0, "consecutive_fails": 0, "last_failure_class": "", "updated_time": currentTimestamp}).Error
}

// ClearVirtualModelCustomFreezeState 清除一次成功调用对应的自动冻结失败计数喵。
func ClearVirtualModelCustomFreezeState(ownerUserID int, identityDigest string, expectedUpdatedTime int64, currentTimestamp int64) error {
	return ClearVirtualModelCustomFreezeStateWithDB(DB, ownerUserID, identityDigest, expectedUpdatedTime, currentTimestamp)
}

// GetActiveVirtualModelInternalFreezeStatesWithDB 使用给定数据库连接查询当前用户可见内部候选的自动冻结状态喵。
func GetActiveVirtualModelInternalFreezeStatesWithDB(database *gorm.DB, ownerUserID int, candidateIDs []int, currentTimestamp int64) (map[int]VirtualModelInternalFreezeState, error) {
	// 喵~防御：负数 owner、空候选集合或非法时间不执行查询，避免跨用户或全表读取；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if ownerUserID < GlobalVirtualModelOwnerID || len(candidateIDs) == 0 || currentTimestamp <= 0 {
		return map[int]VirtualModelInternalFreezeState{}, nil
	}
	// 喵~防御：数据库连接为空时拒绝查询，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return nil, errors.New("virtual model database is unavailable")
	}
	freezeStates := make([]VirtualModelInternalFreezeState, 0)
	queryError := database.Where("owner_user_id = ? AND candidate_id IN ? AND frozen_until > ?", ownerUserID, candidateIDs, currentTimestamp).Find(&freezeStates).Error
	if queryError != nil {
		return nil, queryError
	}
	freezeStatesByCandidate := make(map[int]VirtualModelInternalFreezeState, len(freezeStates))
	for _, freezeState := range freezeStates {
		freezeStatesByCandidate[freezeState.CandidateID] = freezeState
	}
	return freezeStatesByCandidate, nil
}

// GetActiveVirtualModelInternalFreezeStates 查询当前用户可见内部候选的自动冻结状态喵。
func GetActiveVirtualModelInternalFreezeStates(ownerUserID int, candidateIDs []int, currentTimestamp int64) (map[int]VirtualModelInternalFreezeState, error) {
	return GetActiveVirtualModelInternalFreezeStatesWithDB(DB, ownerUserID, candidateIDs, currentTimestamp)
}

// UpsertVirtualModelInternalFreezeStateWithDB 使用给定数据库连接在 owner 范围内更新内部候选的自动冻结状态喵。
func UpsertVirtualModelInternalFreezeStateWithDB(database *gorm.DB, ownerUserID int, candidateID int, frozenUntil int64, failureClass string, currentTimestamp int64) error {
	// 喵~防御：缺少负数所有者、候选编号或时间时拒绝写入，避免创建无法隔离或永不过期的冻结状态；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if ownerUserID < GlobalVirtualModelOwnerID || candidateID <= 0 || frozenUntil <= currentTimestamp || currentTimestamp <= 0 {
		return errors.New("virtual model internal freeze state is invalid")
	}
	// 喵~防御：数据库连接为空时拒绝写入，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return errors.New("virtual model database is unavailable")
	}
	// 喵~防御：与本文件自定义候选同一口径，不用 ON CONFLICT DO UPDATE 引用旧列，避免 PostgreSQL 42702 喵。
	session := database.Session(&gorm.Session{SkipDefaultTransaction: true})
	trimmedFailureClass := strings.TrimSpace(failureClass)
	updated := session.Model(&VirtualModelInternalFreezeState{}).
		Where("owner_user_id = ? AND candidate_id = ?", ownerUserID, candidateID).
		Updates(map[string]any{
			// 喵~防御：并发失败不得将更长的既有冻结缩短为较短的新冻结时间喵。
			"frozen_until":       gorm.Expr("CASE WHEN frozen_until > ? THEN frozen_until ELSE ? END", frozenUntil, frozenUntil),
			"consecutive_fails":  gorm.Expr("consecutive_fails + ?", 1),
			"last_failure_class": trimmedFailureClass,
			"updated_time":       currentTimestamp,
		})
	if updated.Error != nil {
		return updated.Error
	}
	// 喵~防御：行已存在时 UPDATE 已完成全部语义，无需再写喵。
	if updated.RowsAffected > 0 {
		return nil
	}
	inserted := session.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_user_id"}, {Name: "candidate_id"}},
		DoNothing: true,
	}).Create(&VirtualModelInternalFreezeState{OwnerUserID: ownerUserID, CandidateID: candidateID, FrozenUntil: frozenUntil, ConsecutiveFails: 1, LastFailureClass: trimmedFailureClass, UpdatedTime: currentTimestamp})
	if inserted.Error != nil {
		return inserted.Error
	}
	// 喵~防御：INSERT 被并发的先到者占掉时，上面那次 UPDATE 的增量丢失，回放一次把它补回来喵。
	if inserted.RowsAffected == 0 {
		replayed := session.Model(&VirtualModelInternalFreezeState{}).
			Where("owner_user_id = ? AND candidate_id = ?", ownerUserID, candidateID).
			Updates(map[string]any{
				"frozen_until":       gorm.Expr("CASE WHEN frozen_until > ? THEN frozen_until ELSE ? END", frozenUntil, frozenUntil),
				"consecutive_fails":  gorm.Expr("consecutive_fails + ?", 1),
				"last_failure_class": trimmedFailureClass,
				"updated_time":       currentTimestamp,
			})
		if replayed.Error != nil {
			return replayed.Error
		}
	}
	return nil
}

// UpsertVirtualModelInternalFreezeState 在 owner 范围内更新内部候选的自动冻结状态喵。
func UpsertVirtualModelInternalFreezeState(ownerUserID int, candidateID int, frozenUntil int64, failureClass string, currentTimestamp int64) error {
	return UpsertVirtualModelInternalFreezeStateWithDB(DB, ownerUserID, candidateID, frozenUntil, failureClass, currentTimestamp)
}

// RecordVirtualModelInternalFailure 在 owner 范围内原子累计一次内部候选失败，达到连续失败阈值时设置冻结时间喵。
// 返回本次失败后是否达到阈值触发了冻结；阈值非正或参数非法时视为无操作并返回 false，调用方按普通失败处理喵。
// 达到阈值时冻结时间置为 freezeUntil 且连续失败计数清零，触发后需重新攒满一轮（对齐 autoapi 语义）喵。
func RecordVirtualModelInternalFailure(ownerUserID int, candidateID int, threshold int, freezeUntil int64, failureClass string, currentTimestamp int64) (bool, error) {
	return RecordVirtualModelInternalFailureWithDB(DB, ownerUserID, candidateID, threshold, freezeUntil, failureClass, currentTimestamp)
}

// RecordVirtualModelInternalFailureWithDB 使用给定数据库连接累计内部候选失败并条件冻结喵。
func RecordVirtualModelInternalFailureWithDB(database *gorm.DB, ownerUserID int, candidateID int, threshold int, freezeUntil int64, failureClass string, currentTimestamp int64) (bool, error) {
	// 喵~防御：数据库连接为空时拒绝写入，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return false, errors.New("virtual model database is unavailable")
	}
	// 喵~防御：非正阈值或非法参数按无操作处理，保持与调用方既有失败路径兼容；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if ownerUserID < GlobalVirtualModelOwnerID || candidateID <= 0 || threshold <= 0 || currentTimestamp <= 0 {
		return false, nil
	}
	session := database.Session(&gorm.Session{SkipDefaultTransaction: true})
	// 阈值 1 表示每次计数都触发：一条 upsert 落地并返回 true喵。
	if threshold <= 1 {
		// 喵~防御：同自定义候选，ON CONFLICT DO UPDATE 里引用旧列在 PostgreSQL 上会歧义，故拆成两步喵。
		updated := session.Model(&VirtualModelInternalFreezeState{}).
			Where("owner_user_id = ? AND candidate_id = ?", ownerUserID, candidateID).
			Updates(map[string]any{
				"frozen_until":       gorm.Expr("CASE WHEN frozen_until > ? THEN frozen_until ELSE ? END", freezeUntil, freezeUntil),
				"consecutive_fails":  int64(0),
				"last_failure_class": strings.TrimSpace(failureClass),
				"updated_time":       currentTimestamp,
			})
		if updated.Error != nil {
			return false, updated.Error
		}
		if updated.RowsAffected == 1 {
			return true, nil
		}
		inserted := session.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "owner_user_id"}, {Name: "candidate_id"}},
			DoNothing: true,
		}).Create(&VirtualModelInternalFreezeState{OwnerUserID: ownerUserID, CandidateID: candidateID, FrozenUntil: freezeUntil, ConsecutiveFails: 0, LastFailureClass: strings.TrimSpace(failureClass), UpdatedTime: currentTimestamp})
		if inserted.Error != nil {
			return false, inserted.Error
		}
		return true, nil
	}
	// 第一步：未达阈值前只累加计数；内部候选在未触发时**保留**既有冻结时间（与原实现一致）喵。
	notYetReached := session.Model(&VirtualModelInternalFreezeState{}).
		Where("owner_user_id = ? AND candidate_id = ?", ownerUserID, candidateID).
		Where("consecutive_fails < ?", threshold-1).
		Updates(map[string]any{
			"consecutive_fails":  gorm.Expr("CASE WHEN consecutive_fails < 0 THEN 1 ELSE consecutive_fails + 1 END"),
			"last_failure_class": strings.TrimSpace(failureClass),
			"updated_time":       currentTimestamp,
		})
	if notYetReached.Error != nil {
		return false, notYetReached.Error
	}
	if notYetReached.RowsAffected == 1 {
		return false, nil
	}
	// 第二步：已达阈值边界，累加后触发冻结并清零计数喵。
	reached := session.Model(&VirtualModelInternalFreezeState{}).
		Where("owner_user_id = ? AND candidate_id = ?", ownerUserID, candidateID).
		Where("consecutive_fails >= ?", threshold-1).
		Updates(map[string]any{
			"consecutive_fails":  int64(0),
			"frozen_until":       freezeUntil,
			"last_failure_class": strings.TrimSpace(failureClass),
			"updated_time":       currentTimestamp,
		})
	if reached.Error != nil {
		return false, reached.Error
	}
	if reached.RowsAffected == 1 {
		return true, nil
	}
	// 第三步：计数行尚不存在，先 DoNothing 占位喵。
	inserted := session.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_user_id"}, {Name: "candidate_id"}},
		DoNothing: true,
	}).Create(&VirtualModelInternalFreezeState{OwnerUserID: ownerUserID, CandidateID: candidateID, FrozenUntil: 0, ConsecutiveFails: 1, LastFailureClass: strings.TrimSpace(failureClass), UpdatedTime: currentTimestamp})
	if inserted.Error != nil {
		return false, inserted.Error
	}
	if inserted.RowsAffected == 1 {
		return 1 >= threshold, nil
	}
	// 并发对手抢先建行：重放一次两步 UPDATE喵。
	replayNotYetReached := session.Model(&VirtualModelInternalFreezeState{}).
		Where("owner_user_id = ? AND candidate_id = ?", ownerUserID, candidateID).
		Where("consecutive_fails < ?", threshold-1).
		Updates(map[string]any{
			"consecutive_fails":  gorm.Expr("CASE WHEN consecutive_fails < 0 THEN 1 ELSE consecutive_fails + 1 END"),
			"last_failure_class": strings.TrimSpace(failureClass),
			"updated_time":       currentTimestamp,
		})
	if replayNotYetReached.Error != nil {
		return false, replayNotYetReached.Error
	}
	if replayNotYetReached.RowsAffected == 1 {
		return false, nil
	}
	replayReached := session.Model(&VirtualModelInternalFreezeState{}).
		Where("owner_user_id = ? AND candidate_id = ?", ownerUserID, candidateID).
		Where("consecutive_fails >= ?", threshold-1).
		Updates(map[string]any{
			"consecutive_fails":  int64(0),
			"frozen_until":       freezeUntil,
			"last_failure_class": strings.TrimSpace(failureClass),
			"updated_time":       currentTimestamp,
		})
	if replayReached.Error != nil {
		return false, replayReached.Error
	}
	return replayReached.RowsAffected == 1, nil
}

// ClearVirtualModelInternalFreezeStateWithDB 使用给定数据库连接仅清除本次调用开始前已存在的内部候选自动冻结状态喵。
func ClearVirtualModelInternalFreezeStateWithDB(database *gorm.DB, ownerUserID int, candidateID int, expectedUpdatedTime int64, currentTimestamp int64) error {
	// 喵~防御：无效输入无需触发写库，调用方成功路径可安全忽略该空操作；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if ownerUserID < GlobalVirtualModelOwnerID || candidateID <= 0 || expectedUpdatedTime <= 0 || currentTimestamp <= 0 {
		return nil
	}
	// 喵~防御：数据库连接为空时拒绝写入，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return errors.New("virtual model database is unavailable")
	}
	// 喵~防御：仅匹配请求启动时观察到的版本，避免成功请求清除并发失败刚写入的新冻结喵。
	return database.Model(&VirtualModelInternalFreezeState{}).Where("owner_user_id = ? AND candidate_id = ? AND updated_time = ?", ownerUserID, candidateID, expectedUpdatedTime).Updates(map[string]any{"frozen_until": 0, "consecutive_fails": 0, "last_failure_class": "", "updated_time": currentTimestamp}).Error
}

// ClearVirtualModelInternalFreezeState 清除一次成功调用对应的内部候选自动冻结失败计数喵。
func ClearVirtualModelInternalFreezeState(ownerUserID int, candidateID int, expectedUpdatedTime int64, currentTimestamp int64) error {
	return ClearVirtualModelInternalFreezeStateWithDB(DB, ownerUserID, candidateID, expectedUpdatedTime, currentTimestamp)
}

// DeleteVirtualModelByOwnerWithVersion 在版本匹配时事务删除所有关联数据并写入不可还原审计喵。
func DeleteVirtualModelByOwnerWithVersion(virtualModelID int, ownerUserID int, operatorID int, expectedVersion int64) error {
	// 喵~防御：无效身份、资源编号或版本拒绝执行，避免误删或陈旧页面删除新配置；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if virtualModelID <= 0 || ownerUserID < GlobalVirtualModelOwnerID || operatorID <= 0 || expectedVersion <= 0 {
		return gorm.ErrRecordNotFound
	}
	transactionError := DB.Transaction(func(tx *gorm.DB) error {
		virtualModel := &VirtualModel{}
		if err := tx.Where("id = ? AND owner_user_id = ?", virtualModelID, ownerUserID).First(virtualModel).Error; err != nil {
			return gorm.ErrRecordNotFound
		}
		// 喵~防御：读取后再次比较事务内版本，确保删除不会覆盖在并发窗口内发生的配置更新喵。
		if virtualModel.Version != expectedVersion {
			return errors.New("virtual_model_version_conflict")
		}
		var candidateIDs []int
		if err := tx.Model(&VirtualModelCandidate{}).Where("virtual_model_id = ?", virtualModelID).Pluck("id", &candidateIDs).Error; err != nil {
			return err
		}
		if len(candidateIDs) > 0 {
			if err := tx.Unscoped().Where("candidate_id IN ?", candidateIDs).Delete(&VirtualModelFailureRule{}).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Where("candidate_id IN ?", candidateIDs).Delete(&VirtualModelInternalCandidate{}).Error; err != nil {
				return err
			}
			// 喵~防御：自定义候选含加密密文，模型删除时必须硬删除，避免残留可被未来代码误解密喵。
			if err := tx.Unscoped().Where("candidate_id IN ?", candidateIDs).Delete(&VirtualModelCustomCandidate{}).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Where("candidate_id IN ?", candidateIDs).Delete(&VirtualModelManualFreeze{}).Error; err != nil {
				return err
			}
			// 喵~防御：内部候选自动冻结状态键控 owner+candidate，删除候选时必须硬删除避免残留孤儿冻结喵。
			if err := tx.Unscoped().Where("owner_user_id = ? AND candidate_id IN ?", ownerUserID, candidateIDs).Delete(&VirtualModelInternalFreezeState{}).Error; err != nil {
				return err
			}
			// 喵~防御：候选使用硬删除，避免软删除记录占用模型候选顺序唯一索引喵。
			if err := tx.Unscoped().Where("id IN ?", candidateIDs).Delete(&VirtualModelCandidate{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Unscoped().Where("virtual_model_id = ?", virtualModelID).Delete(&VirtualModelTokenBinding{}).Error; err != nil {
			return err
		}
		// 模型级全局兜底规则随模型一并硬删除，避免残留无主规则喵。
		if err := tx.Unscoped().Where("virtual_model_id = ?", virtualModelID).Delete(&VirtualModelGlobalFailureRule{}).Error; err != nil {
			return err
		}
		if err := tx.Create(&VirtualModelAuditLog{VirtualModelID: virtualModelID, OwnerUserID: ownerUserID, OperatorID: operatorID, Action: "delete", SummaryDigest: fmt.Sprintf("model:%d", virtualModelID), CreatedTime: time.Now().Unix()}).Error; err != nil {
			return err
		}
		// 喵~防御：主模型必须通过版本条件实际删除，否则整个事务回滚，避免留下伪造的删除审计喵。
		deleteResult := tx.Unscoped().Where("id = ? AND owner_user_id = ? AND version = ?", virtualModelID, ownerUserID, expectedVersion).Delete(&VirtualModel{})
		if deleteResult.Error != nil {
			return deleteResult.Error
		}
		if deleteResult.RowsAffected != 1 {
			return errors.New("virtual_model_version_conflict")
		}
		// 实体状态检测：模型删除后联动清理整体与候选节点的状态行，避免残留孤儿数据喵。
		if err := tx.Where("(scope = ? AND entity_id = ?) OR (scope = ? AND virtual_id = ?)",
			EntityProbeScopeVirtual, virtualModelID, EntityProbeScopeVirtualCandidate, virtualModelID).
			Delete(&EntityProbeState{}).Error; err != nil {
			return err
		}
		return nil
	})
	if transactionError != nil {
		return transactionError
	}
	// 删除提交成功后才让执行快照缓存失效，避免已删除的模型在 TTL 内继续被服务喵。
	InvalidateVirtualModelExecutionSnapshot(virtualModelID)
	return nil
}

// DeleteVirtualModelCandidateRuntimeState 删除候选路由目标变更后应作废的全部运行态喵。
// 候选编辑（如内部候选把真实模型从 A 改成 B）不改变候选 id，旧目标累积的冻结与探测状态若不清除，
// 会继续按候选 id 命中新目标，导致请求误跳过健康候选、面板误显示旧模型历史喵。
// 清理范围：内部自动冻结(owner,candidate)、手动冻结(candidate)、候选探测行(virtual_candidate,entity=candidate)、
// 以及 perf 候选桶(model=virtual/<模型id>/candidate/<候选id>, group=自用探测分组)喵。
// 失败规则与 hedge 参数属于用户配置，刻意保留，不在本函数清理范围内喵。
// 自定义候选的 identity 摘要冻结（VirtualModelCustomFreezeState）也刻意不清：改目标后摘要已变自动失效，
// 且该摘要可能与同 owner 其它候选共享同一上游身份，误删会伤及健康候选喵。
func DeleteVirtualModelCandidateRuntimeState(database *gorm.DB, ownerUserID int, virtualModelID int, candidateID int) error {
	// 喵~防御：数据库连接为空时拒绝执行，避免运行时空指针或绕过调用方事务边界喵。
	if database == nil {
		return errors.New("virtual model database is unavailable")
	}
	// 喵~防御：负数所有者、模型编号或候选编号无效时按无操作处理，避免空条件生成全表删除；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if ownerUserID < GlobalVirtualModelOwnerID || virtualModelID <= 0 || candidateID <= 0 {
		return nil
	}
	// 候选节点在 perf_metrics 的探测键与 distributor.go 记录口径一致：virtual/<模型id>/candidate/<候选id>喵。
	probeModelName := VirtualModelCandidateProbeKey(virtualModelID, candidateID)
	// 喵~防御：键构造失败时只清状态行、不生成无键删除，避免误删全表统计喵。
	if probeModelName == "" {
		return nil
	}
	// 清除按 (owner,candidate_id) 键存的内部候选自动冻结（旧目标 5xx/网络失败攒出的退避）喵。
	if err := database.Where("owner_user_id = ? AND candidate_id = ?", ownerUserID, candidateID).Delete(&VirtualModelInternalFreezeState{}).Error; err != nil {
		return err
	}
	// 清除按 candidate_id 键存的手动冻结，与内部自动冻结语义一致：目标已更换则旧冻结不再适用喵。
	if err := database.Where("candidate_id = ?", candidateID).Delete(&VirtualModelManualFreeze{}).Error; err != nil {
		return err
	}
	// 清除候选节点的探测状态行（成功率/最近错误），避免旧模型的最近一次失败继续显示在新目标下喵。
	if err := database.Where("scope = ? AND entity_id = ?", EntityProbeScopeVirtualCandidate, candidateID).Delete(&EntityProbeState{}).Error; err != nil {
		return err
	}
	// group 是保留字，必须用 commonGroupCol 做方言安全引用；分组常量与 perfmetrics.EntityProbeGroupSelf 对齐喵。
	if err := database.Where("model_name = ? AND "+commonGroupCol+" = ?", probeModelName, EntityProbeSelfGroupName).Delete(&PerfMetric{}).Error; err != nil {
		return err
	}
	return nil
}

// DeleteVirtualModelByOwner 在事务内删除所有关联数据并写入不可还原审计喵。
func DeleteVirtualModelByOwner(virtualModelID int, ownerUserID int, operatorID int) error {
	// 喵~防御：兼容旧调用方时先按当前版本读取再执行版本化删除，避免复制一套删除逻辑；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if virtualModelID <= 0 || ownerUserID < GlobalVirtualModelOwnerID || operatorID <= 0 {
		return gorm.ErrRecordNotFound
	}
	virtualModel := &VirtualModel{}
	if err := DB.Where("id = ? AND owner_user_id = ?", virtualModelID, ownerUserID).First(virtualModel).Error; err != nil {
		return gorm.ErrRecordNotFound
	}
	return DeleteVirtualModelByOwnerWithVersion(virtualModelID, ownerUserID, operatorID, virtualModel.Version)
}

// DeleteOrphanVirtualModelInternalCandidatesByModel 清理已无任何启用渠道支撑的内部候选喵。
// 当某 (分组, 真实模型) 在 abilities 表中不再有启用能力时，删除所有引用它的候选及其关联数据喵。
func DeleteOrphanVirtualModelInternalCandidatesByModel(modelName string) (int, error) {
	// 喵~防御：空模型名直接跳过，避免生成无条件关联删除喵。
	if strings.TrimSpace(modelName) == "" {
		return 0, nil
	}
	// 读取所有引用该模型的内部候选快照喵。
	var internalCandidates []VirtualModelInternalCandidate
	if err := DB.Where("real_model_name = ?", modelName).Find(&internalCandidates).Error; err != nil {
		return 0, err
	}
	if len(internalCandidates) == 0 {
		return 0, nil
	}
	// 收集已经没有任何启用渠道能力支撑的孤儿候选编号喵。
	orphanCandidateIDs := make([]int, 0, len(internalCandidates))
	for _, candidate := range internalCandidates {
		// 喵~防御：未指定分组的候选无法判定可用性，保守跳过不误删喵。
		if strings.TrimSpace(candidate.GroupName) == "" {
			continue
		}
		var enabledAbilityCount int64
		if err := DB.Model(&Ability{}).Where(commonGroupCol+" = ? AND model = ? AND enabled = ?", candidate.GroupName, candidate.RealModelName, true).Count(&enabledAbilityCount).Error; err != nil {
			return 0, err
		}
		if enabledAbilityCount == 0 {
			orphanCandidateIDs = append(orphanCandidateIDs, candidate.CandidateID)
		}
	}
	if len(orphanCandidateIDs) == 0 {
		return 0, nil
	}
	// 喵~防御：必须在删除之前取回归属模型编号，删除后这些行已不存在、查不到归属喵。
	var owningModelIDs []int
	if pluckError := DB.Model(&VirtualModelCandidate{}).Where("id IN ?", orphanCandidateIDs).Pluck("virtual_model_id", &owningModelIDs).Error; pluckError != nil {
		return 0, pluckError
	}
	// 事务内级联删除孤儿候选及其规则、冻结和加密配置，保证一致性喵。
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Unscoped().Where("candidate_id IN ?", orphanCandidateIDs).Delete(&VirtualModelFailureRule{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("candidate_id IN ?", orphanCandidateIDs).Delete(&VirtualModelInternalCandidate{}).Error; err != nil {
			return err
		}
		// 喵~防御：自定义候选含加密密文，候选删除时必须硬删除，避免残留可被未来代码误解密喵。
		if err := tx.Unscoped().Where("candidate_id IN ?", orphanCandidateIDs).Delete(&VirtualModelCustomCandidate{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("candidate_id IN ?", orphanCandidateIDs).Delete(&VirtualModelManualFreeze{}).Error; err != nil {
			return err
		}
		// 喵~防御：候选使用硬删除，避免软删除记录占用模型候选顺序唯一索引喵。
		return tx.Unscoped().Where("id IN ?", orphanCandidateIDs).Delete(&VirtualModelCandidate{}).Error
	})
	if err != nil {
		return 0, err
	}
	for _, owningModelID := range owningModelIDs {
		InvalidateVirtualModelExecutionSnapshot(owningModelID)
	}
	return len(orphanCandidateIDs), nil
}
