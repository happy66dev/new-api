package virtualmodel

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaykitypes "github.com/QuantumNous/new-api/relaykit/types"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestDecideCandidateFailureAction 验证规则顺序、默认 next 与冻结时长边界喵。
func TestDecideCandidateFailureAction(t *testing.T) {
	// 定义第一条命中、后续规则和无规则命中的测试场景喵。
	testCases := []struct {
		name           string
		rules          []model.VirtualModelFailureRule
		failure        CandidateFailure
		expectedAction model.VirtualModelFailureAction
		expectedFreeze int
	}{
		{
			name: "first matching rule wins",
			rules: []model.VirtualModelFailureRule{
				{HTTPStatus: http.StatusTooManyRequests, Action: model.VirtualModelActionFreeze, FreezeSeconds: 30},
				{HTTPStatus: http.StatusTooManyRequests, Action: model.VirtualModelActionPassthrough},
			},
			failure:        CandidateFailure{HTTPStatus: http.StatusTooManyRequests, ErrorClass: "rate_limited", RetryAfter: 60},
			expectedAction: model.VirtualModelActionFreeze,
			expectedFreeze: 60,
		},
		{
			name:           "unmatched rule defaults next",
			rules:          []model.VirtualModelFailureRule{{HTTPStatus: http.StatusBadRequest, Action: model.VirtualModelActionPassthrough}},
			failure:        CandidateFailure{HTTPStatus: http.StatusBadGateway, ErrorClass: "upstream_server_error"},
			expectedAction: model.VirtualModelActionNext,
			expectedFreeze: 0,
		},
		{
			name: "response body regex must match",
			rules: []model.VirtualModelFailureRule{
				{BodyRegex: "capacity", Action: model.VirtualModelActionRetry},
			},
			failure:        CandidateFailure{HTTPStatus: http.StatusServiceUnavailable, ErrorClass: "upstream_server_error", BodyPreview: "temporary capacity exhaustion"},
			expectedAction: model.VirtualModelActionRetry,
			expectedFreeze: 0,
		},
		{
			name: "status code range matches inside interval",
			rules: []model.VirtualModelFailureRule{
				{HTTPStatus: http.StatusInternalServerError, HTTPStatusMax: 524, Action: model.VirtualModelActionPassthrough},
			},
			failure:        CandidateFailure{HTTPStatus: http.StatusBadGateway},
			expectedAction: model.VirtualModelActionPassthrough,
			expectedFreeze: 0,
		},
		{
			name: "status code range rejects outside interval",
			rules: []model.VirtualModelFailureRule{
				{HTTPStatus: http.StatusInternalServerError, HTTPStatusMax: 524, Action: model.VirtualModelActionPassthrough},
			},
			failure:        CandidateFailure{HTTPStatus: 525},
			expectedAction: model.VirtualModelActionNext,
			expectedFreeze: 0,
		},
		{
			name: "exact status code still matches when max is unset",
			rules: []model.VirtualModelFailureRule{
				{HTTPStatus: http.StatusTooManyRequests, Action: model.VirtualModelActionFreeze},
			},
			failure:        CandidateFailure{HTTPStatus: http.StatusTooManyRequests},
			expectedAction: model.VirtualModelActionFreeze,
			expectedFreeze: 0,
		},
		{
			name: "matching ignores error class entirely",
			rules: []model.VirtualModelFailureRule{
				{HTTPStatus: http.StatusServiceUnavailable, Action: model.VirtualModelActionRetry},
			},
			failure:        CandidateFailure{HTTPStatus: http.StatusServiceUnavailable, ErrorClass: "unrelated_class"},
			expectedAction: model.VirtualModelActionRetry,
			expectedFreeze: 0,
		},
	}
	// 逐项确认失败规则不会因后续规则或不匹配条件改变决策喵。
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			action, freezeSeconds, ruleRetryCount := DecideCandidateFailureAction(testCase.rules, testCase.failure)
			if action != testCase.expectedAction || freezeSeconds != testCase.expectedFreeze {
				t.Fatalf("DecideCandidateFailureAction() = (%q, %d), want (%q, %d)", action, freezeSeconds, testCase.expectedAction, testCase.expectedFreeze)
			}
			// 规则未配置重试次数时返回零，表示沿用候选 MaxRetries 喵。
			if ruleRetryCount != 0 {
				t.Fatalf("DecideCandidateFailureAction() retry count = %d, want 0", ruleRetryCount)
			}
		})
	}
}

// TestDecideVirtualModelFailureActionGlobalFallback 验证候选无规则时回退模型级全局兜底规则喵。
func TestDecideVirtualModelFailureActionGlobalFallback(t *testing.T) {
	// 构造同时含候选级规则与模型级全局规则的执行快照喵。
	executionSnapshot := &model.VirtualModelExecutionSnapshot{
		FailureRulesByCandidateID: map[int][]model.VirtualModelFailureRule{
			11: {
				{HTTPStatus: http.StatusTooManyRequests, Action: model.VirtualModelActionFreeze, FreezeSeconds: 30},
			},
		},
		GlobalFailureRules: []model.VirtualModelFailureRule{
			{HTTPStatus: http.StatusInternalServerError, Action: model.VirtualModelActionPassthrough},
		},
	}
	// 场景一：候选配置了规则时优先按候选规则决策，不受全局规则影响喵。
	action, _, _ := DecideVirtualModelFailureAction(executionSnapshot, 11, CandidateFailure{HTTPStatus: http.StatusTooManyRequests})
	require.Equal(t, model.VirtualModelActionFreeze, action)
	// 场景二：候选未配置规则时回退到模型级全局兜底规则喵。
	action, _, _ = DecideVirtualModelFailureAction(executionSnapshot, 22, CandidateFailure{HTTPStatus: http.StatusInternalServerError})
	require.Equal(t, model.VirtualModelActionPassthrough, action)
	// 场景三：全局规则也未命中时保持默认切换下一候选喵。
	action, _, _ = DecideVirtualModelFailureAction(executionSnapshot, 22, CandidateFailure{HTTPStatus: http.StatusBadGateway})
	require.Equal(t, model.VirtualModelActionNext, action)
	// 场景四：快照为空时保守回退默认切换下一候选喵。
	action, _, _ = DecideVirtualModelFailureAction(nil, 1, CandidateFailure{HTTPStatus: http.StatusInternalServerError})
	require.Equal(t, model.VirtualModelActionNext, action)
}

// TestNormalizeCandidateFailure 验证 HTTP、网络错误和 Retry-After 的稳定分类喵。
func TestNormalizeCandidateFailure(t *testing.T) {
	// 构造包含可解析 Retry-After 的限流响应头喵。
	responseHeaders := make(http.Header)
	responseHeaders.Set("Retry-After", "75")
	// HTTP 限流必须分类为 rate_limited 并保留受限冻结建议喵。
	rateLimitedFailure := NormalizeCandidateFailure(http.StatusTooManyRequests, responseHeaders, []byte("rate limited"), nil)
	if rateLimitedFailure.ErrorClass != "rate_limited" || rateLimitedFailure.RetryAfter != 75 || rateLimitedFailure.BodyPreview != "rate limited" {
		t.Fatalf("unexpected rate-limited failure: %#v", rateLimitedFailure)
	}
	// 网络失败不能伪造 HTTP 状态或采纳上游响应头喵。
	networkFailure := NormalizeCandidateFailure(0, responseHeaders, nil, http.ErrHandlerTimeout)
	if networkFailure.ErrorClass != "network_error" || networkFailure.RetryAfter != 0 {
		t.Fatalf("unexpected network failure: %#v", networkFailure)
	}
	// 非法 Retry-After 必须安全回退为零喵。
	invalidHeaders := make(http.Header)
	invalidHeaders.Set("Retry-After", "invalid")
	if retryAfterSeconds := ParseRetryAfterSeconds(invalidHeaders); retryAfterSeconds != 0 {
		t.Fatalf("ParseRetryAfterSeconds(invalid) = %d, want 0", retryAfterSeconds)
	}
}

// TestParseRetryAfterSeconds 验证 Retry-After 响应头的解析边界喵。
func TestParseRetryAfterSeconds(t *testing.T) {
	// 定义响应头文本、空头与预期秒数的表格测试喵。
	testCases := []struct {
		name            string
		responseHeaders http.Header
		expectedSeconds int
	}{
		{name: "nil headers fall back to zero", responseHeaders: nil, expectedSeconds: 0},
		{name: "empty header text falls back to zero", responseHeaders: func() http.Header { headers := make(http.Header); headers.Set("Retry-After", ""); return headers }(), expectedSeconds: 0},
		{name: "valid seconds header", responseHeaders: func() http.Header { headers := make(http.Header); headers.Set("Retry-After", "75"); return headers }(), expectedSeconds: 75},
		{name: "non numeric text falls back to zero", responseHeaders: func() http.Header { headers := make(http.Header); headers.Set("Retry-After", "later"); return headers }(), expectedSeconds: 0},
		{name: "zero value falls back to zero", responseHeaders: func() http.Header { headers := make(http.Header); headers.Set("Retry-After", "0"); return headers }(), expectedSeconds: 0},
		{name: "negative value falls back to zero", responseHeaders: func() http.Header { headers := make(http.Header); headers.Set("Retry-After", "-30"); return headers }(), expectedSeconds: 0},
		{name: "caps above one day", responseHeaders: func() http.Header { headers := make(http.Header); headers.Set("Retry-After", "90000"); return headers }(), expectedSeconds: 24 * 60 * 60},
		{name: "keeps exact one day bound", responseHeaders: func() http.Header { headers := make(http.Header); headers.Set("Retry-After", "86400"); return headers }(), expectedSeconds: 24 * 60 * 60},
	}
	// 逐项断言响应头不会泄漏负数、无界时长或解析错误喵。
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if actualSeconds := ParseRetryAfterSeconds(testCase.responseHeaders); actualSeconds != testCase.expectedSeconds {
				t.Fatalf("ParseRetryAfterSeconds() = %d, want %d", actualSeconds, testCase.expectedSeconds)
			}
		})
	}
}

// TestRetryBackoffSeconds 验证指数退避、负值处理与最大等待上限喵。
func TestRetryBackoffSeconds(t *testing.T) {
	// 默认最低重试间隔为 1 秒：退避序列应为 1、2、4、8、16、30… 喵。
	testCases := []struct {
		retryIndex      int
		expectedSeconds int
	}{
		{retryIndex: -1, expectedSeconds: 1},
		{retryIndex: 0, expectedSeconds: 1},
		{retryIndex: 1, expectedSeconds: 2},
		{retryIndex: 4, expectedSeconds: 16},
		{retryIndex: 5, expectedSeconds: 30},
		{retryIndex: 99, expectedSeconds: 30},
	}
	// 逐项断言退避不会负数、溢出或超过系统上限喵。
	for _, testCase := range testCases {
		if actualSeconds := RetryBackoffSeconds(testCase.retryIndex); actualSeconds != testCase.expectedSeconds {
			t.Fatalf("RetryBackoffSeconds(%d) = %d, want %d", testCase.retryIndex, actualSeconds, testCase.expectedSeconds)
		}
	}
}

// TestRetryBackoffSecondsFollowsConfiguredMinimum 验证管理员配置的最低重试间隔会按倍数放大退避喵。
// 语义：第 n 次重试等待 base×2^n 秒，任何配置下首次重试都不早于最低间隔，且始终 30 秒封顶喵。
func TestRetryBackoffSecondsFollowsConfiguredMinimum(t *testing.T) {
	// 覆盖选项表：最低间隔 3 秒时退避序列为 3、6、12、24、30 喵。
	// 本包没有 TestMain，选项表默认是 nil，必须先建一张只含本键的临时表再断言喵。
	previousOptionMap := common.OptionMap
	common.OptionMap = map[string]string{model.VirtualModelRetryMinIntervalSecondsOptionKey: "3"}
	t.Cleanup(func() { common.OptionMap = previousOptionMap })
	require.Equal(t, 3, RetryBackoffSeconds(0))
	require.Equal(t, 6, RetryBackoffSeconds(1))
	require.Equal(t, 12, RetryBackoffSeconds(2))
	require.Equal(t, 24, RetryBackoffSeconds(3))
	// 32 秒超过硬顶，必须夹紧为 30 秒喵。
	require.Equal(t, 30, RetryBackoffSeconds(4))
	require.Equal(t, 30, RetryBackoffSeconds(9))

	// 非法配置（越界、非整数、空值）必须回退默认 1 秒，避免退避变成忙重试或零等待喵。
	for _, invalidValue := range []string{"0", "-1", "31", "1s", ""} {
		common.OptionMap[model.VirtualModelRetryMinIntervalSecondsOptionKey] = invalidValue
		require.Equal(t, 1, RetryBackoffSeconds(0), "invalid minimum interval %q should fall back to 1s", invalidValue)
	}
}

// TestValidateVirtualModelRetryMinIntervalSeconds 验证最低重试间隔设置项的取值边界喵。
func TestValidateVirtualModelRetryMinIntervalSeconds(t *testing.T) {
	// 合法区间 1~30 秒必须允许保存喵。
	require.NoError(t, model.ValidateVirtualModelRetryMinIntervalSeconds("1"))
	require.NoError(t, model.ValidateVirtualModelRetryMinIntervalSeconds("30"))
	// 零、负数、越界与非整数都必须拒绝，否则退避会退化成无等待或被无限拉长喵。
	for _, invalidValue := range []string{"", "0", "-3", "31", "1.5", "1s"} {
		require.Error(t, model.ValidateVirtualModelRetryMinIntervalSeconds(invalidValue), "value %q should be rejected", invalidValue)
	}
}

// TestValidateCandidateFailureRule 验证失败规则拒绝非法动作、正则和冻结配置喵。
func TestValidateCandidateFailureRule(t *testing.T) {
	// 合法规则必须允许保存喵。
	validRule := &model.VirtualModelFailureRule{CandidateID: 1, RuleOrder: 0, HTTPStatus: http.StatusBadGateway, BodyRegex: "unavailable", Action: model.VirtualModelActionNext}
	if validationError := ValidateCandidateFailureRule(validRule); validationError != nil {
		t.Fatalf("valid rule rejected: %v", validationError)
	}
	// 非法动作不能落库，避免运行时产生未定义编排语义喵。
	invalidActionRule := *validRule
	invalidActionRule.Action = "invalid"
	if validationError := ValidateCandidateFailureRule(&invalidActionRule); validationError == nil {
		t.Fatal("invalid action should be rejected")
	}
	// 非法正则不能落库，避免请求执行时重复发生编译错误喵。
	invalidRegexRule := *validRule
	invalidRegexRule.BodyRegex = "["
	if validationError := ValidateCandidateFailureRule(&invalidRegexRule); validationError == nil {
		t.Fatal("invalid regex should be rejected")
	}
}

// TestParseBodyFreezeSeconds 验证从响应体字段解析冻结时间的三种单位与换算边界喵。
func TestParseBodyFreezeSeconds(t *testing.T) {
	// 定义字段名、单位、响应体与预期冻结秒数的表格测试喵。
	testCases := []struct {
		name            string
		field           string
		unit            model.VirtualModelFreezeUnit
		body            string
		expectedSeconds int
	}{
		{name: "seconds from json number", field: "retry_after", unit: model.VirtualModelFreezeUnitSeconds, body: `{"error":"busy","retry_after":120}`, expectedSeconds: 120},
		{name: "seconds from quoted string", field: "retry_after", unit: model.VirtualModelFreezeUnitSeconds, body: `{"retry_after":"45"}`, expectedSeconds: 45},
		{name: "minutes multiply by sixty", field: "wait_minutes", unit: model.VirtualModelFreezeUnitMinutes, body: `{"wait_minutes":2}`, expectedSeconds: 120},
		{name: "mixed one minute thirty seconds", field: "retry", unit: model.VirtualModelFreezeUnitMixed, body: `{"retry":"1m30s"}`, expectedSeconds: 90},
		{name: "mixed minutes only", field: "retry", unit: model.VirtualModelFreezeUnitMixed, body: `{"retry":"2m"}`, expectedSeconds: 120},
		{name: "mixed seconds only", field: "retry", unit: model.VirtualModelFreezeUnitMixed, body: `{"retry":"40s"}`, expectedSeconds: 40},
		{name: "equals separated query style", field: "cooldown", unit: model.VirtualModelFreezeUnitSeconds, body: `cooldown=30&reason=busy`, expectedSeconds: 30},
		{name: "caps at one day", field: "retry_after", unit: model.VirtualModelFreezeUnitSeconds, body: `{"retry_after":99999999}`, expectedSeconds: 24 * 60 * 60},
	}
	// 逐项断言解析结果与换算单位完全符合预期喵。
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if actualSeconds := parseBodyFreezeSeconds(testCase.field, testCase.unit, testCase.body); actualSeconds != testCase.expectedSeconds {
				t.Fatalf("parseBodyFreezeSeconds() = %d, want %d", actualSeconds, testCase.expectedSeconds)
			}
		})
	}
}

// TestParseBodyFreezeSecondsDefensive 验证空字段、缺失字段与畸形值的零值安全回退喵。
func TestParseBodyFreezeSecondsDefensive(t *testing.T) {
	// 字段名为空时无法定位值，必须回退为零喵。
	if seconds := parseBodyFreezeSeconds("", model.VirtualModelFreezeUnitSeconds, `{"retry_after":1}`); seconds != 0 {
		t.Fatalf("empty field parsed to %d, want 0", seconds)
	}
	// 响应体不存在该字段时回退为零喵。
	if seconds := parseBodyFreezeSeconds("missing", model.VirtualModelFreezeUnitSeconds, `{"retry_after":1}`); seconds != 0 {
		t.Fatalf("missing field parsed to %d, want 0", seconds)
	}
	// 非数字值不能安全换算，必须回退为零喵。
	if seconds := parseBodyFreezeSeconds("retry_after", model.VirtualModelFreezeUnitSeconds, `{"retry_after":"later"}`); seconds != 0 {
		t.Fatalf("non-numeric value parsed to %d, want 0", seconds)
	}
	// mixed 单位遇到纯数字时按秒兜底，不会误读为分钟喵。
	if seconds := parseBodyFreezeSeconds("retry_after", model.VirtualModelFreezeUnitMixed, `{"retry_after":5}`); seconds != 5 {
		t.Fatalf("mixed unit with plain number parsed to %d, want 5", seconds)
	}
	// 负值文本不得解析为负冻结时长喵。
	if seconds := parseBodyFreezeSeconds("retry_after", model.VirtualModelFreezeUnitSeconds, `{"retry_after":-30}`); seconds != 0 {
		t.Fatalf("negative value parsed to %d, want 0", seconds)
	}
}

// TestCandidateFreezeSecondsBodyField 验证响应体字段冻结与固定时长、Retry-After 的取值优先级喵。
func TestCandidateFreezeSecondsBodyField(t *testing.T) {
	// 响应体字段换算值大于固定时长时采用响应体值喵。
	rule := model.VirtualModelFailureRule{Action: model.VirtualModelActionFreeze, FreezeSeconds: 10, FreezeField: "retry_after", FreezeUnit: model.VirtualModelFreezeUnitMinutes}
	if seconds := candidateFreezeSeconds(rule, CandidateFailure{BodyPreview: `{"retry_after":3}`}); seconds != 180 {
		t.Fatalf("body field freeze = %d, want 180", seconds)
	}
	// 固定时长大于响应体解析值时保留固定时长喵。
	if seconds := candidateFreezeSeconds(rule, CandidateFailure{BodyPreview: `{"retry_after":1}`}); seconds != 60 {
		t.Fatalf("body field freeze = %d, want 60", seconds)
	}
	// Retry-After 响应头仍然参与比较，三者取最大值喵。
	if seconds := candidateFreezeSeconds(rule, CandidateFailure{BodyPreview: `{"retry_after":2}`, RetryAfter: 300}); seconds != 300 {
		t.Fatalf("retry-after head = %d, want 300", seconds)
	}
	// FreezeField 为空时退化为纯固定时长逻辑，不触碰响应体喵。
	if seconds := candidateFreezeSeconds(model.VirtualModelFailureRule{FreezeSeconds: 5}, CandidateFailure{BodyPreview: `{"retry_after":999}`}); seconds != 5 {
		t.Fatalf("no field freeze = %d, want 5", seconds)
	}
}

// TestCandidateFreezeSecondsAutoUnitEmptyField 验证 auto 单位 + 空 FreezeField 仍能全文扫描响应体喵。
// 校验层允许 auto 单位字段名为空，此处必须无条件调用响应体解析，否则该配置成为死路径喵。
func TestCandidateFreezeSecondsAutoUnitEmptyField(t *testing.T) {
	// auto 单位无需字段名：全文扫描 "in 22 minutes" 换算为 1320 秒喵。
	rule := model.VirtualModelFailureRule{Action: model.VirtualModelActionFreeze, FreezeSeconds: 0, FreezeUnit: model.VirtualModelFreezeUnitAuto}
	seconds := candidateFreezeSeconds(rule, CandidateFailure{BodyPreview: `{"error":"quota exceeded, retry in 22 minutes"}`})
	require.Equal(t, 22*60, seconds)
	// 固定时长与全文扫描取较大值，避免过度放宽冷却喵。
	largerRule := model.VirtualModelFailureRule{Action: model.VirtualModelActionFreeze, FreezeSeconds: 100, FreezeUnit: model.VirtualModelFreezeUnitAuto}
	require.Equal(t, 300, candidateFreezeSeconds(largerRule, CandidateFailure{BodyPreview: `retry in 5 minutes`}))
	// 响应体无自然语言时间时保持固定时长喵。
	plainRule := model.VirtualModelFailureRule{Action: model.VirtualModelActionFreeze, FreezeSeconds: 45, FreezeUnit: model.VirtualModelFreezeUnitAuto}
	require.Equal(t, 45, candidateFreezeSeconds(plainRule, CandidateFailure{BodyPreview: `status_code=429`}))
}

// TestValidateFailureRuleFreezeField 验证响应体冻结字段名与单位的控制面校验喵。
func TestValidateFailureRuleFreezeField(t *testing.T) {
	// 合法字段名与合法单位必须允许保存喵。
	validRule := &model.VirtualModelFailureRule{CandidateID: 1, RuleOrder: 0, FreezeField: "retry_after", FreezeUnit: model.VirtualModelFreezeUnitSeconds, Action: model.VirtualModelActionFreeze}
	if validationError := ValidateCandidateFailureRule(validRule); validationError != nil {
		t.Fatalf("valid freeze field rejected: %v", validationError)
	}
	// 未知单位必须拒绝，避免运行时无法换算冻结秒数喵。
	invalidUnitRule := *validRule
	invalidUnitRule.FreezeUnit = "fortnights"
	if validationError := ValidateCandidateFailureRule(&invalidUnitRule); validationError == nil {
		t.Fatal("unknown freeze unit should be rejected")
	}
	// 超长字段名必须拒绝，避免数据库列截断产生歧义喵。
	longFieldRule := *validRule
	longFieldRule.FreezeField = strings.Repeat("x", 65)
	if validationError := ValidateCandidateFailureRule(&longFieldRule); validationError == nil {
		t.Fatal("overlong freeze field should be rejected")
	}
}

// TestParseBodyFreezeSecondsAuto 验证 auto 单位在响应体全文扫描自然语言时间的语义喵。
func TestParseBodyFreezeSecondsAuto(t *testing.T) {
	// 定义响应体、字段名与预期冻结秒数的表格测试，auto 应忽略字段名喵。
	testCases := []struct {
		name            string
		field           string
		body            string
		expectedSeconds int
	}{
		{name: "user quota sample", field: "ignored", body: `status_code=429, key sk-a2b*** has reached its rolling 1h usage quota; refreshes in 22 minutes`, expectedSeconds: 22 * 60},
		{name: "try again in minutes", field: "", body: `Try again in 5 minutes.`, expectedSeconds: 5 * 60},
		{name: "retry after seconds", field: "", body: `Rate limit exceeded. Retry after 30 seconds.`, expectedSeconds: 30},
		{name: "please wait minutes", field: "", body: `Please wait 2 minutes before trying again.`, expectedSeconds: 2 * 60},
		{name: "hours unit", field: "", body: `Try again in 1 hour.`, expectedSeconds: 3600},
		{name: "no trigger word ignores window description", field: "", body: `rolling 1h usage quota exceeded`, expectedSeconds: 0},
		{name: "status code alone is not a duration", field: "", body: `status_code=429, try again later`, expectedSeconds: 0},
	}
	// 逐项断言 auto 全文扫描不会漏掉自然语言或误匹配窗口描述喵。
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if actualSeconds := parseBodyFreezeSeconds(testCase.field, model.VirtualModelFreezeUnitAuto, testCase.body); actualSeconds != testCase.expectedSeconds {
				t.Fatalf("parseBodyFreezeSeconds(auto) = %d, want %d", actualSeconds, testCase.expectedSeconds)
			}
		})
	}
}

// TestParseFreezeValueNaturalLanguage 验证值文本自带自然语言单位的换算喵。
func TestParseFreezeValueNaturalLanguage(t *testing.T) {
	// 定义值文本、单位与预期秒数的表格测试喵。
	testCases := []struct {
		name            string
		rawValue        string
		unit            model.VirtualModelFreezeUnit
		expectedSeconds int
	}{
		{name: "minutes word with seconds unit", rawValue: `"22 minutes"`, unit: model.VirtualModelFreezeUnitSeconds, expectedSeconds: 22 * 60},
		{name: "hour word", rawValue: `1 hour`, unit: model.VirtualModelFreezeUnitSeconds, expectedSeconds: 3600},
		{name: "fractional hour", rawValue: `1.5 hours`, unit: model.VirtualModelFreezeUnitSeconds, expectedSeconds: 5400},
		{name: "minutes word with minutes unit", rawValue: `22 minutes`, unit: model.VirtualModelFreezeUnitMinutes, expectedSeconds: 22 * 60},
		{name: "mixed compound not truncated", rawValue: `1m30s`, unit: model.VirtualModelFreezeUnitMixed, expectedSeconds: 90},
		{name: "mixed seconds only", rawValue: `45s`, unit: model.VirtualModelFreezeUnitMixed, expectedSeconds: 45},
		{name: "plain number keeps unit meaning", rawValue: `2`, unit: model.VirtualModelFreezeUnitMinutes, expectedSeconds: 120},
		{name: "plain number seconds", rawValue: `120`, unit: model.VirtualModelFreezeUnitSeconds, expectedSeconds: 120},
	}
	// 逐项断言自然语言单位优先且不会破坏复合格式喵。
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if actualSeconds := parseFreezeValue(testCase.rawValue, testCase.unit); actualSeconds != testCase.expectedSeconds {
				t.Fatalf("parseFreezeValue(%q, %q) = %d, want %d", testCase.rawValue, testCase.unit, actualSeconds, testCase.expectedSeconds)
			}
		})
	}
}

// TestValidateFailureRuleAutoUnit 验证 auto 单位在字段名可空场景下的校验语义喵。
func TestValidateFailureRuleAutoUnit(t *testing.T) {
	// auto 单位允许字段名为空，用于全文扫描自然语言时间喵。
	autoRule := &model.VirtualModelFailureRule{CandidateID: 1, RuleOrder: 0, FreezeUnit: model.VirtualModelFreezeUnitAuto, Action: model.VirtualModelActionFreeze}
	if validationError := ValidateCandidateFailureRule(autoRule); validationError != nil {
		t.Fatalf("auto unit with empty field rejected: %v", validationError)
	}
	// 带字段名的 auto 单位同样合法喵。
	autoFieldRule := &model.VirtualModelFailureRule{CandidateID: 1, RuleOrder: 0, FreezeField: "retry_after", FreezeUnit: model.VirtualModelFreezeUnitAuto, Action: model.VirtualModelActionFreeze}
	if validationError := ValidateCandidateFailureRule(autoFieldRule); validationError != nil {
		t.Fatalf("auto unit with field rejected: %v", validationError)
	}
}

// TestDecideCandidateFailureActionErrorClass 验证失败规则按错误分类匹配的二选一语义喵。
// 配置了 ErrorClass 时只按分类匹配并忽略 HTTP 状态码，未命中时保持默认切换下一候选喵。
func TestDecideCandidateFailureActionErrorClass(t *testing.T) {
	// 定义错误分类规则、失败载荷与预期动作的测试场景，动作用非默认值标记命中喵。
	testCases := []struct {
		name           string
		rule           model.VirtualModelFailureRule
		failure        CandidateFailure
		expectedAction model.VirtualModelFailureAction
	}{
		{
			name:           "timeout class matches a timeout failure",
			rule:           model.VirtualModelFailureRule{ErrorClass: "timeout", Action: model.VirtualModelActionFreeze},
			failure:        CandidateFailure{HTTPStatus: 0, ErrorClass: "timeout"},
			expectedAction: model.VirtualModelActionFreeze,
		},
		{
			name:           "timeout class ignores http status when class differs",
			rule:           model.VirtualModelFailureRule{ErrorClass: "timeout", Action: model.VirtualModelActionFreeze},
			failure:        CandidateFailure{HTTPStatus: 504, ErrorClass: "upstream_server_error"},
			expectedAction: model.VirtualModelActionNext,
		},
		{
			name:           "network class matches a network failure",
			rule:           model.VirtualModelFailureRule{ErrorClass: "network_error", Action: model.VirtualModelActionRetry},
			failure:        CandidateFailure{HTTPStatus: 0, ErrorClass: "network_error"},
			expectedAction: model.VirtualModelActionRetry,
		},
		{
			name:           "rate limited class matches an http 429 failure",
			rule:           model.VirtualModelFailureRule{ErrorClass: "rate_limited", Action: model.VirtualModelActionFreeze},
			failure:        CandidateFailure{HTTPStatus: 429, ErrorClass: "rate_limited"},
			expectedAction: model.VirtualModelActionFreeze,
		},
		{
			name:           "error class is trimmed before comparison",
			rule:           model.VirtualModelFailureRule{ErrorClass: " timeout ", Action: model.VirtualModelActionFreeze},
			failure:        CandidateFailure{HTTPStatus: 0, ErrorClass: "timeout"},
			expectedAction: model.VirtualModelActionFreeze,
		},
	}
	// 逐项断言错误分类规则不会误命中其它分类或退化为任意状态匹配喵。
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			action, _, _ := DecideCandidateFailureAction([]model.VirtualModelFailureRule{testCase.rule}, testCase.failure)
			require.Equal(t, testCase.expectedAction, action)
		})
	}
}

// TestDecideCandidateFailureActionErrorClassBodyRegex 验证错误分类条件仍与响应体正则 AND 组合喵。
func TestDecideCandidateFailureActionErrorClassBodyRegex(t *testing.T) {
	// 超时规则同时限定响应体包含 deadline 字样喵。
	rule := model.VirtualModelFailureRule{ErrorClass: "timeout", BodyRegex: "deadline", Action: model.VirtualModelActionRetry}
	// 分类命中且响应体正则命中时按规则动作执行喵。
	action, _, _ := DecideCandidateFailureAction([]model.VirtualModelFailureRule{rule}, CandidateFailure{HTTPStatus: 0, ErrorClass: "timeout", BodyPreview: "request deadline exceeded"})
	require.Equal(t, model.VirtualModelActionRetry, action)
	// 响应体正则不命中时整条规则视为不匹配，回退默认切换下一候选喵。
	action, _, _ = DecideCandidateFailureAction([]model.VirtualModelFailureRule{rule}, CandidateFailure{HTTPStatus: 0, ErrorClass: "timeout", BodyPreview: "slow but alive"})
	require.Equal(t, model.VirtualModelActionNext, action)
}

// TestDecideCandidateFailureActionRetryCount 验证规则级最大重试次数随决策返回喵。
func TestDecideCandidateFailureActionRetryCount(t *testing.T) {
	// 命中 retry 规则时返回规则级重试次数，供调用方覆盖候选 MaxRetries 喵。
	rule := model.VirtualModelFailureRule{HTTPStatus: http.StatusTooManyRequests, Action: model.VirtualModelActionRetry, RetryCount: 3}
	action, _, retryCount := DecideCandidateFailureAction([]model.VirtualModelFailureRule{rule}, CandidateFailure{HTTPStatus: http.StatusTooManyRequests})
	require.Equal(t, model.VirtualModelActionRetry, action)
	require.Equal(t, 3, retryCount)
	// 未命中时回退默认切换下一候选，并返回零重试次数表示沿用候选 MaxRetries 喵。
	action, _, retryCount = DecideCandidateFailureAction([]model.VirtualModelFailureRule{rule}, CandidateFailure{HTTPStatus: http.StatusBadGateway})
	require.Equal(t, model.VirtualModelActionNext, action)
	require.Equal(t, 0, retryCount)
}

// TestNormalizeCandidateFailureTimeout 验证 context 超时被独立分类为 timeout 而非 network_error 喵。
func TestNormalizeCandidateFailureTimeout(t *testing.T) {
	// 空响应头保证超时路径不采纳任何上游冻结建议喵。
	timeoutFailure := NormalizeCandidateFailure(0, nil, nil, context.DeadlineExceeded)
	require.Equal(t, "timeout", timeoutFailure.ErrorClass)
	require.Equal(t, 0, timeoutFailure.HTTPStatus)
	// HTTP 408 与 504 仍归为 timeout，兼容旧的上游超时信号喵。
	require.Equal(t, "timeout", NormalizeCandidateFailure(http.StatusRequestTimeout, nil, nil, nil).ErrorClass)
	require.Equal(t, "timeout", NormalizeCandidateFailure(http.StatusGatewayTimeout, nil, nil, nil).ErrorClass)
	// 非超时的执行错误仍归为网络错误，不与 timeout 混淆喵。
	require.Equal(t, "network_error", NormalizeCandidateFailure(0, nil, nil, http.ErrHandlerTimeout).ErrorClass)
}

// TestValidateFailureRuleErrorClass 验证错误分类与 HTTP 状态码二选一及白名单校验喵。
func TestValidateFailureRuleErrorClass(t *testing.T) {
	// 合法分类、无状态码的规则必须允许保存喵。
	validRule := &model.VirtualModelFailureRule{CandidateID: 1, RuleOrder: 0, ErrorClass: "timeout", Action: model.VirtualModelActionNext}
	require.NoError(t, ValidateCandidateFailureRule(validRule))
	// 喵~防御：HTTP 状态码与错误分类同时配置会让匹配语义歧义，必须拒绝喵。
	bothRule := *validRule
	bothRule.HTTPStatus = http.StatusBadGateway
	require.Error(t, ValidateCandidateFailureRule(&bothRule))
	// 喵~防御：白名单之外的分类会因拼写错误而永不命中，必须拒绝喵。
	unknownClassRule := *validRule
	unknownClassRule.ErrorClass = "upstream_custom_gateway"
	require.Error(t, ValidateCandidateFailureRule(&unknownClassRule))
	// 喵~防御：超长错误分类文本必须拒绝，避免无界存储喵。
	longClassRule := *validRule
	longClassRule.ErrorClass = strings.Repeat("x", 65)
	require.Error(t, ValidateCandidateFailureRule(&longClassRule))
	// 模型级全局规则同样遵守二选一与白名单语义喵。
	globalRule := &model.VirtualModelGlobalFailureRule{VirtualModelID: 1, RuleOrder: 0, ErrorClass: "network_error", Action: model.VirtualModelActionRetry}
	require.NoError(t, ValidateGlobalFailureRule(globalRule))
}

// TestNormalizeCandidateFailureStalledStream 验证卡流哨兵被独立分类为 stalled_stream 喵。
func TestNormalizeCandidateFailureStalledStream(t *testing.T) {
	// 包装哨兵的错误必须识别为 stalled_stream，与 timeout/network_error 区分喵。
	stalledFailure := NormalizeCandidateFailure(0, nil, nil, fmt.Errorf("%w: upstream silent", relaykitypes.ErrStalledStream))
	require.Equal(t, "stalled_stream", stalledFailure.ErrorClass)
	// 直接传入哨兵同样命中，HTTP 状态码不参与卡流分类喵。
	require.Equal(t, "stalled_stream", NormalizeCandidateFailure(http.StatusBadGateway, nil, nil, relaykitypes.ErrStalledStream).ErrorClass)
	// 普通网络错误不得被误归为卡流喵。
	require.Equal(t, "network_error", NormalizeCandidateFailure(0, nil, nil, http.ErrHandlerTimeout).ErrorClass)
}

// TestNormalizeCandidateFailureStreamCut 验证流转伪流断流哨兵被独立分类为 stream_cut 喵。
func TestNormalizeCandidateFailureStreamCut(t *testing.T) {
	// 包装哨兵的错误必须识别为 stream_cut，与 stalled_stream/timeout 区分喵。
	cutFailure := NormalizeCandidateFailure(0, nil, nil, fmt.Errorf("%w: stream cut before [DONE]", relaykitypes.ErrStreamCut))
	require.Equal(t, "stream_cut", cutFailure.ErrorClass)
	// 直接传入哨兵同样命中，HTTP 状态码不参与断流分类喵。
	require.Equal(t, "stream_cut", NormalizeCandidateFailure(http.StatusBadGateway, nil, nil, relaykitypes.ErrStreamCut).ErrorClass)
	// 断流分类必须在稳定白名单内，供失败规则保存与匹配喵。
	require.True(t, validCandidateErrorClass("stream_cut"))
	// 卡流与断流互不误归喵。
	require.NotEqual(t, "stalled_stream", NormalizeCandidateFailure(0, nil, nil, relaykitypes.ErrStreamCut).ErrorClass)
	require.NotEqual(t, "stream_cut", NormalizeCandidateFailure(0, nil, nil, relaykitypes.ErrStalledStream).ErrorClass)
}

// TestValidateFailureRuleProbeParameters 验证流式探测参数的范围边界喵。
func TestValidateFailureRuleProbeParameters(t *testing.T) {
	baseRule := &model.VirtualModelFailureRule{CandidateID: 1, RuleOrder: 0, ErrorClass: "stalled_stream", Action: model.VirtualModelActionNext}
	// 零值表示未配置，必须允许保存喵。
	require.NoError(t, ValidateCandidateFailureRule(baseRule))
	// 合法范围内的探测参数允许保存喵。
	configuredRule := *baseRule
	configuredRule.StallTimeoutSeconds = 45
	configuredRule.MinContentChars = 20
	configuredRule.ProbeTotalTimeoutSeconds = 240
	require.NoError(t, ValidateCandidateFailureRule(&configuredRule))
	// 喵~防御：超过上界的静默秒数必须拒绝喵。
	oversizeStallRule := *baseRule
	oversizeStallRule.StallTimeoutSeconds = 601
	require.Error(t, ValidateCandidateFailureRule(&oversizeStallRule))
	// 喵~防御：负数内容门槛必须拒绝喵。
	negativeContentRule := *baseRule
	negativeContentRule.MinContentChars = -1
	require.Error(t, ValidateCandidateFailureRule(&negativeContentRule))
	// 模型级全局规则同样校验探测参数喵。
	globalRule := &model.VirtualModelGlobalFailureRule{VirtualModelID: 1, RuleOrder: 0, ErrorClass: "stalled_stream", Action: model.VirtualModelActionRetry, StallTimeoutSeconds: 600}
	require.NoError(t, ValidateGlobalFailureRule(globalRule))
}

// TestResolveProbeParameters 验证探测参数按候选再到全局取首个非零并回退默认喵。
func TestResolveProbeParameters(t *testing.T) {
	// 空规则回退内置默认值喵。
	defaults := ResolveProbeParameters(nil, nil)
	require.Equal(t, DefaultProbeStallTimeoutSeconds, defaults.StallTimeoutSeconds)
	require.Equal(t, DefaultProbeMinContentChars, defaults.MinContentChars)
	require.Equal(t, DefaultProbeTotalTimeoutSeconds, defaults.ProbeTotalTimeoutSeconds)
	// 候选规则优先于全局规则，缺省字段从全局补齐喵。
	candidateRules := []model.VirtualModelFailureRule{{StallTimeoutSeconds: 30}}
	globalRules := []model.VirtualModelFailureRule{{StallTimeoutSeconds: 90, MinContentChars: 25}}
	resolved := ResolveProbeParameters(candidateRules, globalRules)
	require.Equal(t, 30, resolved.StallTimeoutSeconds)
	require.Equal(t, 25, resolved.MinContentChars)
	require.Equal(t, DefaultProbeTotalTimeoutSeconds, resolved.ProbeTotalTimeoutSeconds)
	// 逐字段独立：第一条非零字段只影响该字段，不影响其他字段喵。
	secondCandidateRules := []model.VirtualModelFailureRule{{MinContentChars: 8}, {StallTimeoutSeconds: 5}}
	secondResolved := ResolveProbeParameters(secondCandidateRules, globalRules)
	require.Equal(t, 5, secondResolved.StallTimeoutSeconds)
	require.Equal(t, 8, secondResolved.MinContentChars)
}

// TestResolveFailureTimeoutSeconds 验证超时判定阈值按候选再到全局取首个非零并回退调用方超时喵。
func TestResolveFailureTimeoutSeconds(t *testing.T) {
	// 无规则配置时回退候选级执行超时喵。
	require.Equal(t, 30, ResolveFailureTimeoutSeconds(nil, nil, 30))
	// 候选规则优先于全局规则喵。
	candidateRules := []model.VirtualModelFailureRule{{ErrorClass: "timeout", TimeoutSeconds: 120}}
	globalRules := []model.VirtualModelFailureRule{{TimeoutSeconds: 300}}
	require.Equal(t, 120, ResolveFailureTimeoutSeconds(candidateRules, globalRules, 60))
	// 候选未配置时回退全局规则喵。
	require.Equal(t, 300, ResolveFailureTimeoutSeconds(nil, globalRules, 60))
	// 零值表示未配置，跳过后继续找非零值喵。
	zeroFirstRules := []model.VirtualModelFailureRule{{TimeoutSeconds: 0}, {TimeoutSeconds: 90}}
	require.Equal(t, 90, ResolveFailureTimeoutSeconds(zeroFirstRules, nil, 60))
}

// TestValidateFailureRuleTimeoutSeconds 验证超时判定阈值的范围边界喵。
func TestValidateFailureRuleTimeoutSeconds(t *testing.T) {
	baseRule := &model.VirtualModelFailureRule{CandidateID: 1, RuleOrder: 0, ErrorClass: "timeout", Action: model.VirtualModelActionNext}
	// 零值表示沿用候选级执行超时，必须允许保存喵。
	require.NoError(t, ValidateCandidateFailureRule(baseRule))
	// 合法上界内的判定阈值允许保存喵。
	configuredRule := *baseRule
	configuredRule.TimeoutSeconds = 600
	require.NoError(t, ValidateCandidateFailureRule(&configuredRule))
	// 喵~防御：超过候选超时上界的阈值必须拒绝，避免永不触发的判定喵。
	oversizeRule := *baseRule
	oversizeRule.TimeoutSeconds = 601
	require.Error(t, ValidateCandidateFailureRule(&oversizeRule))
	// 喵~防御：负数阈值必须拒绝喵。
	negativeRule := *baseRule
	negativeRule.TimeoutSeconds = -1
	require.Error(t, ValidateCandidateFailureRule(&negativeRule))
	// 模型级全局规则同样校验超时阈值喵。
	globalRule := &model.VirtualModelGlobalFailureRule{VirtualModelID: 1, RuleOrder: 0, ErrorClass: "timeout", Action: model.VirtualModelActionRetry, TimeoutSeconds: 120}
	require.NoError(t, ValidateGlobalFailureRule(globalRule))
}

// TestIsHedgeExemptFailure 验证用户侧 4xx 客户端错误豁免于自动避险计数喵。
func TestIsHedgeExemptFailure(t *testing.T) {
	// upstream_client_error（如上下文超限、参数错误）属于用户侧问题，不计入连续失败喵。
	require.True(t, IsHedgeExemptFailure(CandidateFailure{HTTPStatus: http.StatusBadRequest, ErrorClass: "upstream_client_error"}))
	// 服务器侧错误（5xx）、限流、网络与超时都必须计入连续失败，重点防护喵。
	require.False(t, IsHedgeExemptFailure(CandidateFailure{HTTPStatus: http.StatusInternalServerError, ErrorClass: "upstream_server_error"}))
	require.False(t, IsHedgeExemptFailure(CandidateFailure{HTTPStatus: http.StatusTooManyRequests, ErrorClass: "rate_limited"}))
	require.False(t, IsHedgeExemptFailure(CandidateFailure{ErrorClass: "network_error"}))
	require.False(t, IsHedgeExemptFailure(CandidateFailure{ErrorClass: "timeout"}))
}

// TestRecordCandidateAutoHedgeExemptDoesNotBreakSequence 锁定 4xx 豁免语义喵。
// 被豁免的失败不参与连续计数也不打断连续序列：[5xx,4xx,5xx,5xx] 计 3 次 5xx，
// 阈值 3 在第 4 次失败（5xx）触发冻结；若 4xx 打断序列，第 4 次只累计 2 次不会触发喵。
func TestRecordCandidateAutoHedgeExemptDoesNotBreakSequence(t *testing.T) {
	// 测试库没有 TestMain，为计数断言临时准备独立数据库喵。
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	oldDB := model.DB
	model.DB = testDB
	defer func() { model.DB = oldDB }()
	require.NoError(t, testDB.AutoMigrate(&model.VirtualModelInternalFreezeState{}))

	candidate := model.VirtualModelCandidateSnapshot{CandidateID: 71, SourceType: model.VirtualModelSourceInternal, HedgeThreshold: 3, HedgeFreezeSeconds: 30}
	serverFailure := CandidateFailure{HTTPStatus: http.StatusInternalServerError, ErrorClass: "upstream_server_error"}
	clientFailure := CandidateFailure{HTTPStatus: http.StatusBadRequest, ErrorClass: "upstream_client_error"}

	// 第 1 次 5xx：累计 1，未达阈值喵。
	froze, recordError := RecordCandidateAutoHedge(7, candidate, serverFailure, 1000)
	require.NoError(t, recordError)
	require.False(t, froze)
	// 第 2 次 4xx：豁免不计入也不清零，计数保持 1 喵。
	froze, recordError = RecordCandidateAutoHedge(7, candidate, clientFailure, 2000)
	require.NoError(t, recordError)
	require.False(t, froze)
	// 第 3 次 5xx：累计 2，未达阈值喵。
	froze, recordError = RecordCandidateAutoHedge(7, candidate, serverFailure, 3000)
	require.NoError(t, recordError)
	require.False(t, froze)
	// 第 4 次 5xx：累计 3 达到阈值 3，触发冻结喵。
	froze, recordError = RecordCandidateAutoHedge(7, candidate, serverFailure, 4000)
	require.NoError(t, recordError)
	require.True(t, froze)
}

// TestValidateGlobalFailureRuleThreshold 验证模型级全局规则不再持有自动避险阈值字段喵。
// 连续失败自动避险已下沉为候选级独立配置，全局规则校验不再涉及阈值喵。
func TestValidateGlobalFailureRuleThreshold(t *testing.T) {
	// 规则不含阈值字段，只要普通字段合法即可保存喵。
	require.NoError(t, ValidateGlobalFailureRule(&model.VirtualModelGlobalFailureRule{VirtualModelID: 1, RuleOrder: 0, HTTPStatus: http.StatusInternalServerError, Action: model.VirtualModelActionFreeze, FreezeSeconds: 60}))
	// 非冻结动作同样不再受阈值约束，正常允许保存喵。
	require.NoError(t, ValidateGlobalFailureRule(&model.VirtualModelGlobalFailureRule{VirtualModelID: 1, RuleOrder: 0, HTTPStatus: http.StatusInternalServerError, Action: model.VirtualModelActionNext}))
}

// TestDecideCandidateFailureCarriesRuleThreshold 验证决策结果带回命中规则的序号与连续失败阈值喵。
func TestDecideCandidateFailureCarriesRuleThreshold(t *testing.T) {
	// 第一条规则状态码不匹配，第二条规则才命中并启用连续失败阈值 2 喵。
	rules := []model.VirtualModelFailureRule{
		{RuleOrder: 0, HTTPStatus: http.StatusTooManyRequests, Action: model.VirtualModelActionRetry, ConsecutiveFailureThreshold: 5},
		{RuleOrder: 1, HTTPStatus: http.StatusBadGateway, Action: model.VirtualModelActionFreeze, FreezeSeconds: 90, ConsecutiveFailureThreshold: 2},
	}
	decision := DecideCandidateFailure(rules, CandidateFailure{HTTPStatus: http.StatusBadGateway, ErrorClass: "upstream_server_error"})
	require.True(t, decision.Matched)
	require.Equal(t, model.VirtualModelActionFreeze, decision.Action)
	require.Equal(t, 90, decision.FreezeSeconds)
	require.Equal(t, 1, decision.RuleOrder)
	require.Equal(t, 2, decision.ConsecutiveFailureThreshold)

	// 全部未命中时不应带走任何规则信息，避免调用方误以为要计数喵。
	unmatched := DecideCandidateFailure(rules, CandidateFailure{HTTPStatus: http.StatusNotFound, ErrorClass: "upstream_client_error"})
	require.False(t, unmatched.Matched)
	require.Equal(t, model.VirtualModelActionNext, unmatched.Action)
	require.Zero(t, unmatched.RuleOrder)
	require.Zero(t, unmatched.ConsecutiveFailureThreshold)
}

// TestRecordCandidateRuleConsecutiveFailure 验证规则级连续失败阈值：只统计命中该规则的失败，达阈值才冻结喵。
// 语义要点：非匹配失败直接忽略（既不计数也不清零），冻结秒数复用该规则配置，计数按候选独立喵。
func TestRecordCandidateRuleConsecutiveFailure(t *testing.T) {
	// 测试库没有 TestMain，为计数断言临时准备独立数据库喵。
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	oldDB := model.DB
	model.DB = testDB
	defer func() { model.DB = oldDB }()
	require.NoError(t, testDB.AutoMigrate(&model.VirtualModelRuleFailureCounter{}))

	candidate := model.VirtualModelCandidateSnapshot{CandidateID: 91, SourceType: model.VirtualModelSourceInternal}
	// 规则级决策：命中第 2 条规则（序号 1），连续失败阈值 2，冻结 45 秒喵。
	matchedDecision := CandidateFailureDecision{Action: model.VirtualModelActionNext, FreezeSeconds: 45, RuleOrder: 1, Matched: true, ConsecutiveFailureThreshold: 2}
	// 表示"这次失败没命中任何规则"：必须完全不计数喵。
	unmatchedDecision := CandidateFailureDecision{Action: model.VirtualModelActionNext}

	// 未命中规则的失败：忽略且不落库，保证"非该类型失败既不计数也不清零"喵。
	froze, recordError := RecordCandidateRuleConsecutiveFailure(7, candidate, unmatchedDecision, 1000)
	require.NoError(t, recordError)
	require.False(t, froze)
	var counterRows []model.VirtualModelRuleFailureCounter
	require.NoError(t, testDB.Find(&counterRows).Error)
	require.Empty(t, counterRows)

	// 第 1 次命中：计数 1，未达阈值 2 不冻结喵。
	froze, recordError = RecordCandidateRuleConsecutiveFailure(7, candidate, matchedDecision, 1001)
	require.NoError(t, recordError)
	require.False(t, froze)
	// 中间插入一次未命中的失败：计数保持 1，不被清零喵。
	froze, recordError = RecordCandidateRuleConsecutiveFailure(7, candidate, unmatchedDecision, 1002)
	require.NoError(t, recordError)
	require.False(t, froze)
	// 第 2 次命中：计数 2 达到阈值，触发冻结喵。
	froze, recordError = RecordCandidateRuleConsecutiveFailure(7, candidate, matchedDecision, 1003)
	require.NoError(t, recordError)
	require.True(t, froze)
	// 触发后计数清零，供冻结到期后重新攒满一轮喵。
	counterRows = nil
	require.NoError(t, testDB.Where("owner_user_id = ? AND candidate_key = ? AND rule_order = ?", 7, "internal:91", 1).Find(&counterRows).Error)
	require.Len(t, counterRows, 1)
	require.Zero(t, counterRows[0].ConsecutiveFails)

	// 成功调用清除全部规则计数，打断连续序列喵。
	require.NoError(t, ClearCandidateRuleConsecutiveFailures(7, candidate))
	counterRows = nil
	require.NoError(t, testDB.Find(&counterRows).Error)
	require.Empty(t, counterRows)
}

// TestRecordCandidateRuleConsecutiveFailureIsolation 验证不同规则序号与不同候选之间计数互不干扰喵。
func TestRecordCandidateRuleConsecutiveFailureIsolation(t *testing.T) {
	// 使用独立内存库，避免与其它测试共享全局连接喵。
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	oldDB := model.DB
	model.DB = testDB
	defer func() { model.DB = oldDB }()
	require.NoError(t, testDB.AutoMigrate(&model.VirtualModelRuleFailureCounter{}))

	firstCandidate := model.VirtualModelCandidateSnapshot{CandidateID: 92, SourceType: model.VirtualModelSourceInternal}
	secondCandidate := model.VirtualModelCandidateSnapshot{CandidateID: 93, SourceType: model.VirtualModelSourceInternal}
	// 同一候选的两条规则各自阈值 2，序号不同喵。
	firstRuleDecision := CandidateFailureDecision{RuleOrder: 0, Matched: true, ConsecutiveFailureThreshold: 2, FreezeSeconds: 10}
	secondRuleDecision := CandidateFailureDecision{RuleOrder: 1, Matched: true, ConsecutiveFailureThreshold: 2, FreezeSeconds: 20}

	// 候选 1 命中规则 0 一次、规则 1 一次：两条规则各自计数 1，都不该触发冻结喵。
	froze, recordError := RecordCandidateRuleConsecutiveFailure(7, firstCandidate, firstRuleDecision, 2000)
	require.NoError(t, recordError)
	require.False(t, froze)
	froze, recordError = RecordCandidateRuleConsecutiveFailure(7, firstCandidate, secondRuleDecision, 2001)
	require.NoError(t, recordError)
	require.False(t, froze)
	// 候选 2 命中规则 0 一次：不能复用候选 1 的计数喵。
	froze, recordError = RecordCandidateRuleConsecutiveFailure(7, secondCandidate, firstRuleDecision, 2002)
	require.NoError(t, recordError)
	require.False(t, froze)
	// 候选 1 再命中规则 0 一次：达到自己的阈值 2 才冻结喵。
	froze, recordError = RecordCandidateRuleConsecutiveFailure(7, firstCandidate, firstRuleDecision, 2003)
	require.NoError(t, recordError)
	require.True(t, froze)

	var counterRows []model.VirtualModelRuleFailureCounter
	require.NoError(t, testDB.Order("candidate_key asc, rule_order asc").Find(&counterRows).Error)
	require.Len(t, counterRows, 3)
	// 排序后依次为：候选 1 规则 0、候选 1 规则 1、候选 2 规则 0 喵。
	require.Equal(t, "internal:92", counterRows[0].CandidateKey)
	require.Equal(t, 0, counterRows[0].RuleOrder)
	// 候选 1 的规则 0 已触发冻结并清零计数喵。
	require.Zero(t, counterRows[0].ConsecutiveFails)
	require.Equal(t, "internal:92", counterRows[1].CandidateKey)
	require.Equal(t, 1, counterRows[1].RuleOrder)
	// 候选 1 的规则 1 只累计过一次，仍保持 1 喵。
	require.Equal(t, 1, counterRows[1].ConsecutiveFails)
	require.Equal(t, "internal:93", counterRows[2].CandidateKey)
	require.Equal(t, 0, counterRows[2].RuleOrder)
	// 候选 2 的规则 0 独立计数，仍是 1，没有被候选 1 的触发连带清零喵。
	require.Equal(t, 1, counterRows[2].ConsecutiveFails)
}

// TestValidateCandidateFailureRuleConsecutiveThreshold 验证规则级连续失败阈值的内存校验边界喵。
func TestValidateCandidateFailureRuleConsecutiveThreshold(t *testing.T) {
	baseRule := func() *model.VirtualModelFailureRule {
		return &model.VirtualModelFailureRule{CandidateID: 1, RuleOrder: 0, HTTPStatus: http.StatusInternalServerError, Action: model.VirtualModelActionFreeze, FreezeSeconds: 30}
	}
	// 零表示关闭该功能，合法喵。
	rule := baseRule()
	require.NoError(t, ValidateCandidateFailureRule(rule))
	// 一千是允许的上界喵。
	rule = baseRule()
	rule.ConsecutiveFailureThreshold = 1000
	require.NoError(t, ValidateCandidateFailureRule(rule))
	// 负数与超过一千的阈值必须拒绝持久化喵。
	rule = baseRule()
	rule.ConsecutiveFailureThreshold = -1
	require.Error(t, ValidateCandidateFailureRule(rule))
	rule = baseRule()
	rule.ConsecutiveFailureThreshold = 1001
	require.Error(t, ValidateCandidateFailureRule(rule))
}

// TestFailureRuleBodyRegexScanBound 验证失败规则正则只扫描响应体前 4 KiB 喵。
// 上游错误文本总在开头；一次 64 KiB 大小写不敏感匹配约 8-10ms，会随"规则数 × 尝试次数"放大成秒级 CPU 喵。
func TestFailureRuleBodyRegexScanBound(t *testing.T) {
	rule := model.VirtualModelFailureRule{HTTPStatus: http.StatusBadGateway, BodyRegex: "overloaded", Action: model.VirtualModelActionRetry}

	// 命中位置在限制内：正常匹配喵。
	nearHead := "overloaded_error: retry later" + strings.Repeat("x", failureRuleBodyScanLimit)
	require.True(t, candidateFailureRuleMatches(rule, CandidateFailure{HTTPStatus: http.StatusBadGateway, ErrorClass: "upstream_server_error", BodyPreview: nearHead}))

	// 唯一命中位置在限制之外：按新口径不再扫描，视为不匹配喵。
	beyondBound := strings.Repeat("x", failureRuleBodyScanLimit) + "overloaded_error"
	require.False(t, candidateFailureRuleMatches(rule, CandidateFailure{HTTPStatus: http.StatusBadGateway, ErrorClass: "upstream_server_error", BodyPreview: beyondBound}))
}

// TestFailureRuleBodyRegexCompileCache 验证非法正则被缓存为"永不匹配"，且合法正则重复调用不再重新编译喵。
func TestFailureRuleBodyRegexCompileCache(t *testing.T) {
	// 非法模式：candidateFailureRuleMatches 必须返回 false，且缓存中记录为 nil 喵。
	invalidPattern := "invalid-[regexp"
	require.Nil(t, compileFailureBodyPattern(invalidPattern))
	cached, found := failureRulePatternCache.Load(invalidPattern)
	require.True(t, found)
	require.Nil(t, cached)

	// 合法模式：两次取回同一个已编译对象，证明命中了缓存喵。
	validPattern := `(?i)rate_limit`
	first := compileFailureBodyPattern(validPattern)
	require.NotNil(t, first)
	second := compileFailureBodyPattern(validPattern)
	require.Same(t, first, second)
}
