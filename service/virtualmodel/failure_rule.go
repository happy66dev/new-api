package virtualmodel

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/model"
	relaykitypes "github.com/QuantumNous/new-api/relaykit/types"
)

// CandidateFailure 描述一次尚未向客户端提交响应的候选失败结果喵。
type CandidateFailure struct {
	HTTPStatus  int    // 上游 HTTP 状态码，网络错误时为零喵。
	ErrorClass  string // 稳定错误分类，用于失败规则匹配喵。
	BodyPreview string // 受限响应体摘要，仅用于规则匹配，不得写入客户端或日志喵。
	RetryAfter  int    // 上游建议冻结秒数，单位：秒，未知时为零喵。
}

// NormalizeCandidateFailure 将候选失败规范为可安全匹配规则的受限结构喵。
func NormalizeCandidateFailure(statusCode int, responseHeaders http.Header, responseBody []byte, executionError error) CandidateFailure {
	// 创建默认失败结果，避免空指针或零值状态被遗漏喵。
	failure := CandidateFailure{HTTPStatus: statusCode, ErrorClass: "upstream_error"}
	// 喵~防御：网络或 TLS 失败没有可信 HTTP 状态，必须与 HTTP 响应故障区分喵。
	if executionError != nil {
		// 流转伪流断流哨兵优先识别：上游未完整返回即中断，独立分类供 stream_cut 处理措施匹配喵。
		if errors.Is(executionError, relaykitypes.ErrStreamCut) {
			failure.ErrorClass = "stream_cut"
			return failure
		}
		// 卡流哨兵优先识别：静默超时没有 HTTP 状态码可依赖，必须独立分类供 stalled_stream 规则匹配喵。
		if errors.Is(executionError, relaykitypes.ErrStalledStream) {
			failure.ErrorClass = "stalled_stream"
			return failure
		}
		// 区分超时：context deadline 超时归为 timeout 错误分类，其余网络错误归 network_error 喵。
		if errors.Is(executionError, context.DeadlineExceeded) {
			failure.ErrorClass = "timeout"
		} else {
			failure.ErrorClass = "network_error"
		}
		return failure
	}
	// 根据常见 HTTP 状态建立稳定分类，规则仍可通过精确状态码覆盖喵。
	switch {
	case statusCode == http.StatusTooManyRequests:
		failure.ErrorClass = "rate_limited"
	case statusCode == http.StatusRequestTimeout || statusCode == http.StatusGatewayTimeout:
		failure.ErrorClass = "timeout"
	case statusCode >= http.StatusInternalServerError:
		failure.ErrorClass = "upstream_server_error"
	case statusCode >= http.StatusBadRequest:
		failure.ErrorClass = "upstream_client_error"
	case statusCode > 0:
		failure.ErrorClass = "upstream_error"
	default:
		failure.ErrorClass = "network_error"
	}
	// 喵~防御：规则匹配只保留最多 64 KiB 响应文本，避免异常上游消耗无界内存喵。
	const maxFailureBodyPreviewBytes = 64 * 1024
	if len(responseBody) > maxFailureBodyPreviewBytes {
		responseBody = responseBody[:maxFailureBodyPreviewBytes]
	}
	failure.BodyPreview = string(responseBody)
	failure.RetryAfter = ParseRetryAfterSeconds(responseHeaders)
	return failure
}

// ParseRetryAfterSeconds 解析秒数格式的 Retry-After 响应头喵。
func ParseRetryAfterSeconds(responseHeaders http.Header) int {
	// 喵~防御：空响应头或非正数重试时间都不可信，必须回退为零喵。
	if responseHeaders == nil {
		return 0
	}
	retryAfterText := strings.TrimSpace(responseHeaders.Get("Retry-After"))
	retryAfterSeconds, parseError := strconv.Atoi(retryAfterText)
	if parseError != nil || retryAfterSeconds <= 0 {
		return 0
	}
	// 喵~防御：冻结时间不能超过一天，避免恶意上游通过响应头造成长期拒绝服务喵。
	const maximumFreezeSeconds = 24 * 60 * 60
	if retryAfterSeconds > maximumFreezeSeconds {
		return maximumFreezeSeconds
	}
	return retryAfterSeconds
}

// CandidateFailureDecision 描述一次候选失败命中的完整规则决策结果喵。
// 比三返回值版本多带命中规则的序号与连续失败阈值，供调用方累计规则级连续失败喵。
type CandidateFailureDecision struct {
	// Action 是命中规则要求的编排动作；未命中任何规则时为 next 喵。
	Action model.VirtualModelFailureAction
	// FreezeSeconds 是按规则配置解析出的冻结秒数，单位：秒喵。
	FreezeSeconds int
	// RetryCount 是规则级最大重试次数，零表示未配置、沿用候选 MaxRetries 喵。
	RetryCount int
	// RuleOrder 是命中规则的排序序号，用于把连续失败计数按规则隔离喵。
	RuleOrder int
	// Matched 表示是否真有规则命中；false 时其余字段均为零值喵。
	Matched bool
	// ConsecutiveFailureThreshold 是命中规则的连续失败阈值，零表示该规则未启用该功能喵。
	ConsecutiveFailureThreshold int
}

// DecideCandidateFailureAction 按规则顺序决定候选失败后的编排动作喵。
// 返回命中规则的动作、冻结秒数与规则级最大重试次数（retryCount 仅在动作 retry 时有意义，零表示未配置）喵。
func DecideCandidateFailureAction(rules []model.VirtualModelFailureRule, failure CandidateFailure) (model.VirtualModelFailureAction, int, int) {
	decision := DecideCandidateFailure(rules, failure)
	return decision.Action, decision.FreezeSeconds, decision.RetryCount
}

// DecideCandidateFailure 按规则顺序返回完整的失败决策结果喵。
// 规则已由查询层稳定排序；第一条命中规则拥有唯一决策权，全部未命中时默认切换下一候选喵。
func DecideCandidateFailure(rules []model.VirtualModelFailureRule, failure CandidateFailure) CandidateFailureDecision {
	for _, rule := range rules {
		if !candidateFailureRuleMatches(rule, failure) {
			continue
		}
		return CandidateFailureDecision{
			Action:                      rule.Action,
			FreezeSeconds:               candidateFreezeSeconds(rule, failure),
			RetryCount:                  rule.RetryCount,
			RuleOrder:                   rule.RuleOrder,
			Matched:                     true,
			ConsecutiveFailureThreshold: rule.ConsecutiveFailureThreshold,
		}
	}
	// 喵~防御：不存在匹配规则时默认切换下一候选，避免无限重试不可预期故障喵。
	return CandidateFailureDecision{Action: model.VirtualModelActionNext}
}

// DecideVirtualModelFailureAction 决定一次候选失败后的编排动作，并在候选未配置规则时回退到模型级全局兜底规则喵。
// 返回命中规则的动作、冻结秒数与规则级最大重试次数（retryCount 仅在动作 retry 时有意义，零表示未配置）喵。
// 候选配置了自己的失效规则时仍按候选规则决策；候选规则集为空时采用模型级全局兜底规则喵。
func DecideVirtualModelFailureAction(executionSnapshot *model.VirtualModelExecutionSnapshot, candidateID int, failure CandidateFailure) (model.VirtualModelFailureAction, int, int) {
	decision := DecideVirtualModelFailure(executionSnapshot, candidateID, failure)
	return decision.Action, decision.FreezeSeconds, decision.RetryCount
}

// DecideVirtualModelFailure 返回候选失败的完整决策结果，含命中规则的序号与连续失败阈值喵。
func DecideVirtualModelFailure(executionSnapshot *model.VirtualModelExecutionSnapshot, candidateID int, failure CandidateFailure) CandidateFailureDecision {
	// 喵~防御：快照为空时按无规则处理，默认切换下一候选喵。
	if executionSnapshot == nil {
		return CandidateFailureDecision{Action: model.VirtualModelActionNext}
	}
	// 读取候选自己的规则，候选没有配置任何规则时为空喵。
	candidateRules := executionSnapshot.FailureRulesByCandidateID[candidateID]
	// 候选未配置规则时回退到模型级全局兜底规则，保证任何失败都有明确策略喵。
	if len(candidateRules) == 0 {
		candidateRules = executionSnapshot.GlobalFailureRules
	}
	return DecideCandidateFailure(candidateRules, failure)
}

// IsHedgeExemptFailure 判断失败是否豁免于自动避险的连续失败计数喵。
// 用户侧 4xx 客户端错误（如上下文超限、参数错误）不属于上游故障，不应触发候选自动避险冻结喵。
// 豁免语义：被豁免的失败既不参与连续计数（不 +1），也不打断连续序列（不清零），
// 因此 [5xx, 4xx, 5xx, 5xx] 仍视为连续 4 次 5xx 中计 3 次，配合阈值 3 可在第 4 次触发冻结喵。
func IsHedgeExemptFailure(failure CandidateFailure) bool {
	return failure.ErrorClass == "upstream_client_error"
}

// RecordCandidateRuleConsecutiveFailure 累计一次"命中带连续失败阈值的失败规则"的失败，达阈值时冻结候选喵。
// 输入：候选所属用户、候选快照、本次命中的规则决策、当前秒级时间戳喵。
// 输出：本次是否达阈值触发冻结，以及写库错误喵。
// 语义要点：
// 1. 只有命中的规则配置了 ConsecutiveFailureThreshold 才计数，否则直接返回 false；
// 2. 计数按「用户 + 候选 + 规则序号」隔离，不同失败规则互不影响；
// 3. 冻结时长复用该规则的 FreezeSeconds，与 action=freeze 的时长口径一致；
// 4. 未命中该规则的失败根本不会进入本函数，因此既不计数也不清零（直接忽略）喵。
func RecordCandidateRuleConsecutiveFailure(ownerUserID int, candidate model.VirtualModelCandidateSnapshot, decision CandidateFailureDecision, currentTimestamp int64) (bool, error) {
	// 喵~防御：没有命中规则或该规则未启用连续失败阈值时不需要计数，直接按普通失败继续喵。
	if !decision.Matched || decision.ConsecutiveFailureThreshold <= 0 {
		return false, nil
	}
	// 喵~防御：该规则没有可复用的冻结时长时阈值无实际效果，直接跳过计数，避免"冻结 0 秒"这种空操作喵。
	if decision.FreezeSeconds <= 0 {
		return false, nil
	}
	// 喵~防御：负数用户、非法候选或时间戳一律不落库，避免产生无法归属的计数行；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if ownerUserID < model.GlobalVirtualModelOwnerID || candidate.CandidateID <= 0 || currentTimestamp <= 0 {
		return false, nil
	}
	return model.RecordVirtualModelRuleFailure(ownerUserID, RuleFailureCandidateKey(candidate), decision.RuleOrder, decision.ConsecutiveFailureThreshold, currentTimestamp)
}

// ClearCandidateRuleConsecutiveFailures 在候选调用成功后清除其全部规则连续失败计数喵。
// 成功即打断连续序列，语义与自动避险的成功清理保持一致喵。
func ClearCandidateRuleConsecutiveFailures(ownerUserID int, candidate model.VirtualModelCandidateSnapshot) error {
	return model.ClearVirtualModelRuleFailureCounters(ownerUserID, RuleFailureCandidateKey(candidate))
}

// RuleFailureCandidateKey 生成规则连续失败计数表内的候选稳定标识喵。
// 输入：候选快照喵。输出：内部候选为 "internal:<编号>"，自定义候选为 "custom:<身份摘要>"喵。
func RuleFailureCandidateKey(candidate model.VirtualModelCandidateSnapshot) string {
	// 自定义候选按身份摘要隔离，与冻结状态表口径一致喵。
	if candidate.SourceType == model.VirtualModelSourceCustom {
		return "custom:" + CustomCandidateIdentityDigest(candidate)
	}
	// 内部候选按候选编号隔离，避免同编号跨用户冲突（表中已带 owner_user_id）喵。
	return "internal:" + strconv.Itoa(candidate.CandidateID)
}

// RecordCandidateAutoHedge 独立于失效规则累计候选自动避险连续失败，达到阈值时冻结退避喵。
// 候选未配置阈值（HedgeThreshold <= 0）或参数非法时不累计并返回 false；
// 4xx 豁免失败同样直接返回 false：被豁免的失败不参与连续计数（不 +1）也不打断连续序列（不清零）喵；
// 达到阈值时按候选来源写入对应冻结状态并返回 true，未达阈值仅累计计数返回 false喵。
func RecordCandidateAutoHedge(ownerUserID int, candidate model.VirtualModelCandidateSnapshot, failure CandidateFailure, currentTimestamp int64) (bool, error) {
	// 喵~防御：候选未配置连续失败阈值或参数非法时视为无操作，保持既有失败语义；属主 0 表示系统级全局虚拟模型，是合法值喵。
	if ownerUserID < model.GlobalVirtualModelOwnerID || candidate.CandidateID <= 0 || candidate.HedgeThreshold <= 0 || currentTimestamp <= 0 {
		return false, nil
	}
	// 4xx 客户端错误属于用户侧问题，豁免不计入连续失败喵。
	// 豁免 = 完全忽略：直接返回而不触碰连续计数，因此既不累计也不清零，连续序列保持不变喵。
	if IsHedgeExemptFailure(failure) {
		return false, nil
	}
	frozenUntil := currentTimestamp + int64(candidate.HedgeFreezeSeconds)
	// 自定义候选按身份摘要共享冻结，内部候选按候选编号隔离冻结喵。
	if candidate.SourceType == model.VirtualModelSourceCustom {
		return model.RecordVirtualModelCustomFailure(ownerUserID, CustomCandidateIdentityDigest(candidate), candidate.HedgeThreshold, frozenUntil, failure.ErrorClass, currentTimestamp)
	}
	return model.RecordVirtualModelInternalFailure(ownerUserID, candidate.CandidateID, candidate.HedgeThreshold, frozenUntil, failure.ErrorClass, currentTimestamp)
}

// candidateFailureRuleMatches 判断单条规则是否命中喵。
// 失败条件二选一：配置了 ErrorClass 时按错误分类（超时/网络等）匹配，否则按 HTTP 状态码（单值或范围）匹配；
// 两种条件都与可选响应体正则做 AND 组合喵。
func candidateFailureRuleMatches(rule model.VirtualModelFailureRule, failure CandidateFailure) bool {
	errorClass := strings.TrimSpace(rule.ErrorClass)
	if errorClass != "" {
		// 错误分类条件：失败分类必须精确匹配，HTTP 状态码不参与喵。
		if failure.ErrorClass != errorClass {
			return false
		}
	} else {
		// HTTP 状态已配置时必须匹配；带范围上界时落在闭区间内喵。
		if rule.HTTPStatus != 0 {
			if rule.HTTPStatusMax > 0 {
				// 范围匹配：失败状态码必须落在 [HTTPStatus, HTTPStatusMax] 闭区间内喵。
				if failure.HTTPStatus < rule.HTTPStatus || failure.HTTPStatus > rule.HTTPStatusMax {
					return false
				}
			} else {
				// 单值匹配：失败状态码必须精确等于配置值喵。
				if failure.HTTPStatus != rule.HTTPStatus {
					return false
				}
			}
		}
	}
	bodyPattern := strings.TrimSpace(rule.BodyRegex)
	if bodyPattern == "" {
		return true
	}
	// 喵~防御：数据库中的正则可能因历史错误配置而失效，失效规则只能视为不匹配喵。
	compiledPattern := compileFailureBodyPattern(bodyPattern)
	if compiledPattern == nil {
		return false
	}
	return compiledPattern.MatchString(failureRuleMatchBody(failure.BodyPreview))
}

// failureRuleBodyScanLimit 限制失败规则正则实际扫描的响应体字节数。
// 上游错误文本总出现在响应体开头，而一次 64 KiB 大小写不敏感匹配实测约 8-10ms，
// 会被"规则数 × 尝试次数"放大成秒级 CPU 占用，因此只扫描前 4 KiB喵。
const failureRuleBodyScanLimit = 4 * 1024

// failureRulePatternCache 缓存已编译的失败规则正则，避免每次失败对每条规则重复编译喵。
// 非法模式缓存为 nil 表示"永不匹配"，防止坏配置被反复编译喵。
var failureRulePatternCache sync.Map // map[string]*regexp.Regexp

// compileFailureBodyPattern 返回缓存中的已编译正则；非法模式返回 nil 并缓存该结果喵。
func compileFailureBodyPattern(bodyPattern string) *regexp.Regexp {
	if cached, found := failureRulePatternCache.Load(bodyPattern); found {
		compiledPattern, _ := cached.(*regexp.Regexp)
		return compiledPattern
	}
	compiledPattern, compileError := regexp.Compile(bodyPattern)
	if compileError != nil {
		compiledPattern = nil
	}
	// 并发写入同一模式是良性的：两者编译结果等价喵。
	failureRulePatternCache.Store(bodyPattern, compiledPattern)
	return compiledPattern
}

// failureRuleMatchBody 截取参与正则匹配的受限响应体前缀喵。
func failureRuleMatchBody(bodyPreview string) string {
	if len(bodyPreview) <= failureRuleBodyScanLimit {
		return bodyPreview
	}
	return bodyPreview[:failureRuleBodyScanLimit]
}

// candidateFreezeSeconds 综合规则固定时长、响应体字段解析与上游 Retry-After 三者取安全有效值喵。
func candidateFreezeSeconds(rule model.VirtualModelFailureRule, failure CandidateFailure) int {
	freezeSeconds := rule.FreezeSeconds
	// auto 单位无条件调用响应体解析：内部按全文扫描自然语言时间，不依赖 FreezeField 是否配置喵。
	if rule.FreezeUnit == model.VirtualModelFreezeUnitAuto {
		bodyFreezeSeconds := parseBodyFreezeSeconds(rule.FreezeField, rule.FreezeUnit, failure.BodyPreview)
		if bodyFreezeSeconds > freezeSeconds {
			freezeSeconds = bodyFreezeSeconds
		}
	} else if strings.TrimSpace(rule.FreezeField) != "" {
		// FreezeField 非空时从响应体指定字段解析冻结时间，与固定时长取较大值避免过度放宽冷却喵。
		bodyFreezeSeconds := parseBodyFreezeSeconds(rule.FreezeField, rule.FreezeUnit, failure.BodyPreview)
		if bodyFreezeSeconds > freezeSeconds {
			freezeSeconds = bodyFreezeSeconds
		}
	}
	// 上游 Retry-After 响应头同样参与决策，取其中最大冻结时长喵。
	if failure.RetryAfter > freezeSeconds {
		freezeSeconds = failure.RetryAfter
	}
	// 喵~防御：负数和超长冻结配置不可信，统一夹紧至零到一天喵。
	if freezeSeconds < 0 {
		return 0
	}
	const maximumFreezeSeconds = 24 * 60 * 60
	if freezeSeconds > maximumFreezeSeconds {
		return maximumFreezeSeconds
	}
	return freezeSeconds
}

// naturalLanguagePattern 识别响应体中的自然语言时间，如 "in 22 minutes"、"after 5 seconds" 喵。
// 必须带 in/after/within/wait 触发词，避免误匹配 "1h usage" 这类窗口描述喵。
var naturalLanguagePattern = regexp.MustCompile(`(?i)\b(?:in|after|within|wait)\s+(\d+(?:\.\d+)?)\s*(hours?|hrs?|h|minutes?|mins?|m|seconds?|secs?|s)\b`)

// valueNaturalUnitPattern 识别值文本开头的自然语言单位，如 "22 minutes" 喵。
var valueNaturalUnitPattern = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*(hours?|hrs?|h|minutes?|mins?|m|seconds?|secs?|s)\b`)

// valueMixedPattern 识别 1m30s、2m、45s 复合格式喵。
var valueMixedPattern = regexp.MustCompile(`^(\d+)\s*(m(?:\s*(\d+)\s*s)?|s)`)

// valueNumericPattern 识别纯数字开头的值喵。
var valueNumericPattern = regexp.MustCompile(`^(\d+)`)

// parseBodyFreezeSeconds 从响应体文本查找冻结时间，并按单位换算冻结秒数喵。
// field 是响应体中的字段名；unit 决定解读方式：seconds 直接按秒、minutes 按分钟乘以 60、
// mixed 支持 "1m30s" 复合格式、auto 自动在响应体全文扫描自然语言时间喵。
func parseBodyFreezeSeconds(field string, unit model.VirtualModelFreezeUnit, body string) int {
	// 喵~防御：响应体为空时无法解析，直接返回零喵。
	if body == "" {
		return 0
	}
	// auto 单位自动全文扫描自然语言时间（如 "refreshes in 22 minutes"），无需用户指定字段名喵。
	if unit == model.VirtualModelFreezeUnitAuto {
		return scanNaturalLanguageFreezeSeconds(body)
	}
	// 喵~防御：非 auto 单位但字段名为空时无法定位值，直接返回零喵。
	if strings.TrimSpace(field) == "" {
		return 0
	}
	// 转义字段名中的正则元字符，避免用户输入破坏匹配结构喵。
	escapedField := regexp.QuoteMeta(strings.TrimSpace(field))
	// 同时支持 JSON 冒号分隔与 URL 风格等号分隔两种形态，并兼容带引号与裸字段名喵。
	fieldPattern := regexp.MustCompile(`(?i)"` + escapedField + `"\s*[:=]|\b` + escapedField + `\b\s*[:=]`)
	// 找到字段在响应体中的位置，不存在则无法解析喵。
	fieldIndexes := fieldPattern.FindStringIndex(body)
	if fieldIndexes == nil {
		return 0
	}
	// 从字段值起点截取有限长度文本，避免恶意超长值消耗内存喵。
	valueStart := fieldIndexes[1]
	const maxFieldValueBytes = 64
	valueEnd := valueStart + maxFieldValueBytes
	if valueEnd > len(body) {
		valueEnd = len(body)
	}
	// 交给按单位换算的纯函数处理原始值文本喵。
	return parseFreezeValue(body[valueStart:valueEnd], unit)
}

// scanNaturalLanguageFreezeSeconds 在响应体全文查找第一处自然语言时间并换算秒数喵。
func scanNaturalLanguageFreezeSeconds(body string) int {
	const maximumFreezeSeconds = 24 * 60 * 60
	// 找到第一处触发词引导的时间（如 "in 22 minutes"），避免重复扫描误匹配喵。
	match := naturalLanguagePattern.FindStringSubmatch(body)
	if match == nil {
		return 0
	}
	// 换算数字与单位到秒，并对超界值做饱和夹紧喵。
	return convertDurationMatch(match[1], match[2], maximumFreezeSeconds)
}

// parseFreezeValue 按单位解析字段原始值文本并返回夹紧后的冻结秒数喵。
func parseFreezeValue(rawValue string, unit model.VirtualModelFreezeUnit) int {
	const maximumFreezeSeconds = 24 * 60 * 60
	// 去除值文本首尾空白，并剥离 JSON 字符串值可能带的一层引号喵。
	rawValue = strings.TrimPrefix(strings.TrimSpace(rawValue), `"`)
	// mixed 单位优先识别复合格式，避免 1m30s 被自然语言模式截断成 1m 喵。
	if unit == model.VirtualModelFreezeUnitMixed {
		if mixedSeconds := parseMixedValue(rawValue, maximumFreezeSeconds); mixedSeconds > 0 {
			return mixedSeconds
		}
	}
	// 值文本自带自然语言单位（如 "22 minutes"、"1 hour"）时按文本单位换算喵。
	if naturalSeconds := parseValueWithNaturalUnit(rawValue, maximumFreezeSeconds); naturalSeconds > 0 {
		return naturalSeconds
	}
	// 纯数字按用户选择的单位换算：秒单位乘 1、分钟单位乘 60、auto 视为秒喵。
	multiplier := 1
	if unit == model.VirtualModelFreezeUnitMinutes {
		multiplier = 60
	}
	return parseNumericValue(rawValue, multiplier, maximumFreezeSeconds)
}

// parseValueWithNaturalUnit 解析值文本开头的自然语言单位，如 "22 minutes"、"1.5 hours" 喵。
func parseValueWithNaturalUnit(rawValue string, maximumFreezeSeconds int) int {
	match := valueNaturalUnitPattern.FindStringSubmatch(rawValue)
	if match == nil {
		return 0
	}
	return convertDurationMatch(match[1], match[2], maximumFreezeSeconds)
}

// parseMixedValue 解析 1m30s、2m、45s 复合格式的冻结时间喵。
func parseMixedValue(rawValue string, maximumFreezeSeconds int) int {
	mixedMatch := valueMixedPattern.FindStringSubmatch(rawValue)
	// 喵~防御：无法匹配复合格式时返回零，拒绝错误解读分钟喵。
	if mixedMatch == nil {
		return 0
	}
	firstValue, _ := strconv.Atoi(mixedMatch[1])
	// 纯秒格式直接作为秒数，带分钟标记时换算并累加可选秒段喵。
	if mixedMatch[2] == "s" {
		return clampFreezeSeconds(firstValue, maximumFreezeSeconds)
	}
	// 喵~防御：分钟数先夹紧再换算，避免超大分钟数乘法溢出喵。
	if firstValue > maximumFreezeSeconds/60 {
		return maximumFreezeSeconds
	}
	totalSeconds := firstValue * 60
	if mixedMatch[3] != "" {
		secondsValue, _ := strconv.Atoi(mixedMatch[3])
		totalSeconds += secondsValue
	}
	return clampFreezeSeconds(totalSeconds, maximumFreezeSeconds)
}

// parseNumericValue 解析纯数字开头的值，并按倍率换算为秒喵。
func parseNumericValue(rawValue string, multiplier int, maximumFreezeSeconds int) int {
	numberMatch := valueNumericPattern.FindStringSubmatch(rawValue)
	// 喵~防御：找不到数字时无法换算，返回零喵。
	if numberMatch == nil {
		return 0
	}
	numericValue, _ := strconv.Atoi(numberMatch[1])
	// 喵~防御：带倍率的数字先夹紧再换算，避免乘法溢出喵。
	if multiplier > 1 && numericValue > maximumFreezeSeconds/multiplier {
		return maximumFreezeSeconds
	}
	return clampFreezeSeconds(numericValue*multiplier, maximumFreezeSeconds)
}

// convertDurationMatch 将数字文本与单位词换算为夹紧后的冻结秒数喵。
func convertDurationMatch(valueText string, unitText string, maximumFreezeSeconds int) int {
	// 解析浮点数值，解析失败时安全回退为零喵。
	value, parseError := strconv.ParseFloat(valueText, 64)
	if parseError != nil {
		return 0
	}
	factor := naturalUnitFactor(unitText)
	if factor <= 0 {
		return 0
	}
	// 喵~防御：数值超出单日上界时饱和到最大值，避免浮点乘积溢出喵。
	if value > float64(maximumFreezeSeconds/factor) {
		return maximumFreezeSeconds
	}
	return clampFreezeSeconds(int(value*float64(factor)), maximumFreezeSeconds)
}

// naturalUnitFactor 返回自然语言单位词的秒数换算系数，未知单位返回零喵。
func naturalUnitFactor(unit string) int {
	switch unit {
	case "s", "sec", "secs", "second", "seconds":
		return 1
	case "m", "min", "mins", "minute", "minutes":
		return 60
	case "h", "hr", "hrs", "hour", "hours":
		return 3600
	}
	return 0
}

// clampFreezeSeconds 将冻结秒数夹紧到零到一天的安全区间喵。
func clampFreezeSeconds(freezeSeconds int, maximumFreezeSeconds int) int {
	if freezeSeconds <= 0 {
		return 0
	}
	if freezeSeconds > maximumFreezeSeconds {
		return maximumFreezeSeconds
	}
	return freezeSeconds
}

// RetryBackoffSeconds 计算候选重试前的指数退避秒数喵。
// 语义：第 n 次重试等待 base×2^n 秒，base 为管理员配置的「最低重试间隔」（默认 1 秒）喵。
// 即 base=1 时为 1、2、4、8、16、30…；base=3 时为 3、6、12、24、30…，保证任何配置下首次重试都不早于最低间隔喵。
func RetryBackoffSeconds(retryIndex int) int {
	// 喵~防御：负数重试序号回退到首次重试，避免位移或指数计算异常喵。
	if retryIndex < 0 {
		retryIndex = 0
	}
	// 最低重试间隔由管理员在系统设置里配置，非法值已在读取处回退默认 1 秒喵。
	minimumIntervalSeconds := model.VirtualModelRetryMinIntervalSeconds()
	// 主人注意：指数退避会快速增长，因此固定上限 30 秒（同时是最低间隔上界）避免单候选长期占用请求预算喵。
	const maximumRetryBackoffSeconds = 30
	// 喵~防御：位移指数超过上限量级时直接返回硬顶，避免 1<<retryIndex 溢出喵。
	if retryIndex >= 5 {
		return maximumRetryBackoffSeconds
	}
	// 退避倍数按 2 的 retryIndex 次方增长喵。
	backoffSeconds := minimumIntervalSeconds << retryIndex
	if backoffSeconds > maximumRetryBackoffSeconds {
		return maximumRetryBackoffSeconds
	}
	return backoffSeconds
}

// validCandidateErrorClass 判断错误分类是否在稳定白名单内喵。
// 与 NormalizeCandidateFailure 产出的分类一一对应，保证规则能命中真实失败喵。
func validCandidateErrorClass(errorClass string) bool {
	switch errorClass {
	case "timeout", "network_error", "rate_limited", "upstream_server_error", "upstream_client_error", "upstream_error", "stalled_stream", "stream_cut":
		return true
	}
	return false
}

// 流式探测参数默认值，对齐 autoapi 的探测语义喵。
const (
	// DefaultProbeStallTimeoutSeconds 静默多久判定流式卡流，收到字节后计时重置喵。
	DefaultProbeStallTimeoutSeconds = 60
	// DefaultProbeMinContentChars 放流前需累积的内容字符数门槛喵。
	DefaultProbeMinContentChars = 10
	// DefaultProbeTotalTimeoutSeconds 探测阶段总预算，只管放流前的健康确认喵。
	DefaultProbeTotalTimeoutSeconds = 300
	// CandidateRequestTimeoutHardCapSeconds 单候选单次上游请求的墙钟硬超时上限，单位：秒喵。
	// 用户未配置或配置值超出硬顶时统一按此值执行，超过该值无论是否仍在产出流式数据都强制断开喵。
	CandidateRequestTimeoutHardCapSeconds = 600
)

// NormalizeCandidateTimeoutSeconds 把候选配置的请求超时（秒）规整到合法范围喵。
// 未配置（<=0）或超出硬顶时统一回退 600s 硬顶，保证长推理/连续流式最迟在硬顶被强制断开喵。
func NormalizeCandidateTimeoutSeconds(configuredTimeoutSeconds int) int {
	if configuredTimeoutSeconds > 0 && configuredTimeoutSeconds <= CandidateRequestTimeoutHardCapSeconds {
		return configuredTimeoutSeconds
	}
	return CandidateRequestTimeoutHardCapSeconds
}

// ProbeParameters 描述流式候选放流前的健康探测参数喵。
type ProbeParameters struct {
	StallTimeoutSeconds      int // 静默超时，单位：秒；零表示使用默认值喵。
	MinContentChars          int // 放流前需累积的内容字符门槛，零表示使用默认值喵。
	ProbeTotalTimeoutSeconds int // 探测阶段总预算，单位：秒；零表示使用默认值喵。
}

// ResolveProbeParameters 从候选级与模型级全局失败规则中解析流式探测参数喵。
// 候选规则优先于全局规则，每个字段取第一条非零配置，全部未配置时回退内置默认值喵。
func ResolveProbeParameters(candidateRules []model.VirtualModelFailureRule, globalRules []model.VirtualModelFailureRule) ProbeParameters {
	// 逐字段按规则顺序取第一个非零值，保证用户在不同规则上分散配置也能生效喵。
	return ProbeParameters{
		StallTimeoutSeconds:      resolveProbeParameter(candidateRules, globalRules, func(rule model.VirtualModelFailureRule) int { return rule.StallTimeoutSeconds }, DefaultProbeStallTimeoutSeconds),
		MinContentChars:          resolveProbeParameter(candidateRules, globalRules, func(rule model.VirtualModelFailureRule) int { return rule.MinContentChars }, DefaultProbeMinContentChars),
		ProbeTotalTimeoutSeconds: resolveProbeParameter(candidateRules, globalRules, func(rule model.VirtualModelFailureRule) int { return rule.ProbeTotalTimeoutSeconds }, DefaultProbeTotalTimeoutSeconds),
	}
}

// resolveProbeParameter 按候选再到全局的顺序返回第一个非零参数值，全部为零时回退默认喵。
func resolveProbeParameter(candidateRules []model.VirtualModelFailureRule, globalRules []model.VirtualModelFailureRule, pick func(rule model.VirtualModelFailureRule) int, fallback int) int {
	// 候选级规则优先，用户可按候选差异配置探测行为喵。
	for _, rule := range candidateRules {
		if value := pick(rule); value > 0 {
			return value
		}
	}
	// 候选未配置时回退模型级全局兜底规则喵。
	for _, rule := range globalRules {
		if value := pick(rule); value > 0 {
			return value
		}
	}
	return fallback
}

// ResolveFailureTimeoutSeconds 从候选级与模型级全局失败规则中解析超时条件判定阈值喵。
// 候选规则优先于全局规则，取第一条非零值；全部未配置时回退到调用方传入的候选级执行超时喵。
func ResolveFailureTimeoutSeconds(candidateRules []model.VirtualModelFailureRule, globalRules []model.VirtualModelFailureRule, fallback int) int {
	// 候选级超时阈值优先，用户可按候选差异配置判定阈值喵。
	for _, rule := range candidateRules {
		if rule.TimeoutSeconds > 0 {
			return rule.TimeoutSeconds
		}
	}
	// 候选未配置时回退模型级全局兜底规则喵。
	for _, rule := range globalRules {
		if rule.TimeoutSeconds > 0 {
			return rule.TimeoutSeconds
		}
	}
	return fallback
}

// ValidateCandidateFailureRule 校验控制面写入的候选级失败规则边界喵。
func ValidateCandidateFailureRule(rule *model.VirtualModelFailureRule) error {
	// 喵~防御：空规则或非法候选编号必须拒绝持久化喵。
	if rule == nil || rule.CandidateID <= 0 {
		return errors.New("virtual model failure rule is invalid")
	}
	// 规则字段边界由共享校验函数统一把关喵。
	return validateFailureRuleFields(rule.RuleOrder, rule.HTTPStatus, rule.HTTPStatusMax, rule.FreezeSeconds, rule.ErrorClass, rule.BodyRegex, rule.Action, rule.FreezeField, rule.FreezeUnit, rule.StallTimeoutSeconds, rule.MinContentChars, rule.ProbeTotalTimeoutSeconds, rule.TimeoutSeconds, rule.RetryCount, rule.ConsecutiveFailureThreshold)
}

// ValidateGlobalFailureRule 校验控制面写入的模型级全局兜底失败规则边界喵。
func ValidateGlobalFailureRule(rule *model.VirtualModelGlobalFailureRule) error {
	// 喵~防御：空规则或非法模型编号必须拒绝持久化，防止无主规则污染全局兜底喵。
	if rule == nil || rule.VirtualModelID <= 0 {
		return errors.New("virtual model failure rule is invalid")
	}
	// 模型级与候选级规则的字段约束一致，直接复用共享校验喵。
	return validateFailureRuleFields(rule.RuleOrder, rule.HTTPStatus, rule.HTTPStatusMax, rule.FreezeSeconds, rule.ErrorClass, rule.BodyRegex, rule.Action, rule.FreezeField, rule.FreezeUnit, rule.StallTimeoutSeconds, rule.MinContentChars, rule.ProbeTotalTimeoutSeconds, rule.TimeoutSeconds, rule.RetryCount, rule.ConsecutiveFailureThreshold)
}

// validateFailureRuleFields 校验失败规则字段的通用边界喵。
func validateFailureRuleFields(ruleOrder int, httpStatus int, httpStatusMax int, freezeSeconds int, errorClass string, bodyRegex string, action model.VirtualModelFailureAction, freezeField string, freezeUnit model.VirtualModelFreezeUnit, stallTimeoutSeconds int, minContentChars int, probeTotalTimeoutSeconds int, timeoutSeconds int, retryCount int, consecutiveFailureThreshold int) error {
	// 喵~防御：非法序号、越界状态码、范围上界越界和超长冻结配置必须拒绝持久化喵。
	if ruleOrder < 0 || httpStatus < 0 || httpStatus > 599 || httpStatusMax < 0 || httpStatusMax > 599 || freezeSeconds < 0 || freezeSeconds > 24*60*60 {
		return errors.New("virtual model failure rule is invalid")
	}
	// 喵~防御：流式探测参数必须在安全范围内，零表示未配置使用默认值喵。
	if stallTimeoutSeconds < 0 || stallTimeoutSeconds > 600 || minContentChars < 0 || minContentChars > 1024 || probeTotalTimeoutSeconds < 0 || probeTotalTimeoutSeconds > 3600 {
		return errors.New("virtual model failure rule probe parameters are invalid")
	}
	// 喵~防御：超时条件判定阈值必须在候选超时安全范围内，零表示沿用候选级执行超时喵。
	if timeoutSeconds < 0 || timeoutSeconds > 600 {
		return errors.New("virtual model failure rule timeout is invalid")
	}
	// 喵~防御：规则级最大重试次数必须在零到二十之间，零表示未配置沿用候选 MaxRetries，过大重试会耗尽请求预算喵。
	if retryCount < 0 || retryCount > 20 {
		return errors.New("virtual model failure rule retry count is invalid")
	}
	// 喵~防御：规则级连续失败阈值必须在零到一千之间，零表示关闭该功能；阈值过大等于永不冻结，徒增无效写库喵。
	if consecutiveFailureThreshold < 0 || consecutiveFailureThreshold > 1000 {
		return errors.New("virtual model failure rule consecutive failure threshold is invalid")
	}
	// 喵~防御：范围上界非零时不得小于下界，否则产生永远无法命中的空范围喵。
	if httpStatusMax > 0 && httpStatusMax < httpStatus {
		return errors.New("virtual model failure rule is invalid")
	}
	// 喵~防御：只接受四种稳定动作枚举，拒绝未知动作破坏编排状态机喵。
	if action != model.VirtualModelActionRetry && action != model.VirtualModelActionNext && action != model.VirtualModelActionFreeze && action != model.VirtualModelActionPassthrough {
		return errors.New("virtual model failure rule action is invalid")
	}
	// 喵~防御：错误分类不得超过可检索长度，避免恶意长文本占用规则存储喵。
	errorClass = strings.TrimSpace(errorClass)
	if errorClass != "" && len(errorClass) > 64 {
		return errors.New("virtual model failure rule error class is invalid")
	}
	// 喵~防御：HTTP 状态码与错误分类必须二选一，同时配置会让匹配语义歧义喵。
	if httpStatus != 0 && errorClass != "" {
		return errors.New("virtual model failure rule is invalid")
	}
	// 喵~防御：错误分类只接受稳定白名单，拒绝拼写错误导致规则永不命中喵。
	if errorClass != "" && !validCandidateErrorClass(errorClass) {
		return errors.New("virtual model failure rule error class is invalid")
	}
	// 喵~防御：响应体正则必须能在运行时编译，超长正则直接拒绝喵。
	if len(bodyRegex) > 2048 {
		return errors.New("virtual model failure rule body regex is too long")
	}
	if strings.TrimSpace(bodyRegex) != "" {
		if _, compileError := regexp.Compile(bodyRegex); compileError != nil {
			return errors.New("virtual model failure rule body regex is invalid")
		}
	}
	// 喵~防御：响应体冻结字段名不得超过数据库列宽，避免截断造成歧义喵。
	if len(freezeField) > 64 {
		return errors.New("virtual model failure rule freeze field is too long")
	}
	// 喵~防御：配置了单位时必须是合法枚举，未知单位无法安全换算冻结秒数喵。
	// auto 单位允许字段名为空，用于全文扫描自然语言时间喵。
	if freezeUnit != "" &&
		freezeUnit != model.VirtualModelFreezeUnitSeconds &&
		freezeUnit != model.VirtualModelFreezeUnitMinutes &&
		freezeUnit != model.VirtualModelFreezeUnitMixed &&
		freezeUnit != model.VirtualModelFreezeUnitAuto {
		return errors.New("virtual model failure rule freeze unit is invalid")
	}
	return nil
}
