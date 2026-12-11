package common

import (
	"testing"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestApplyVirtualModelReasoningEffortToOpenAIChat(t *testing.T) {
	body := []byte(`{"model":"gpt-test","messages":[],"reasoning_effort":"low","reasoning":{"effort":"low","summary":"detailed"},"max_tokens":8000}`)

	rewrittenBody, overridden := ApplyVirtualModelReasoningEffortToJSON(body, types.RelayFormatOpenAI, "gpt-test", reasoning.EffortHigh, 0)
	require.True(t, overridden)
	// 等级字段直接替换成候选等级喵。
	assert.Equal(t, "high", gjson.GetBytes(rewrittenBody, "reasoning_effort").String())
	// 请求里的 reasoning 对象要同步等级，避免两处互相矛盾喵。
	assert.Equal(t, "high", gjson.GetBytes(rewrittenBody, "reasoning.effort").String())
	// 摘要可见性属于其它推理设置，必须保持请求原样喵。
	assert.Equal(t, "detailed", gjson.GetBytes(rewrittenBody, "reasoning.summary").String())
	// 请求体里没有数值预算字段时不能凭空新增喵。
	assert.False(t, gjson.GetBytes(rewrittenBody, "reasoning.max_tokens").Exists())
}

func TestApplyVirtualModelReasoningEffortToOpenAIChatConvertsNumericBudget(t *testing.T) {
	testCases := []struct {
		// name 是用例名，描述被测的预算字段喵。
		name string
		// body 是请求体原文，含一个数值预算字段喵。
		body string
		// budgetFieldPath 是被换算的预算字段路径喵。
		budgetFieldPath string
		// expectedBudget 是 low 等级换算后的预算，单位：token喵。
		expectedBudget int64
	}{
		// max_tokens 缺失时使用固定表，low 等级固定为 1024喵。
		{name: "openrouter_max_tokens", body: `{"model":"m","messages":[],"reasoning":{"max_tokens":2048}}`, budgetFieldPath: "reasoning.max_tokens", expectedBudget: 1024},
		// 厂商思考预算字段同样按固定表换算喵。
		{name: "vendor_thinking_budget", body: `{"model":"m","messages":[],"thinking_budget":1024}`, budgetFieldPath: "thinking_budget", expectedBudget: 1024},
		// 豆包系的 thinking_token_budget 也按同一规则换算喵。
		{name: "vendor_thinking_token_budget", body: `{"model":"m","messages":[],"thinking_token_budget":1024}`, budgetFieldPath: "thinking_token_budget", expectedBudget: 1024},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rewrittenBody, overridden := ApplyVirtualModelReasoningEffortToJSON([]byte(testCase.body), types.RelayFormatOpenAI, "m", reasoning.EffortLow, 0)
			require.True(t, overridden)
			// 等级字段同步为候选等级喵。
			assert.Equal(t, "low", gjson.GetBytes(rewrittenBody, "reasoning_effort").String())
			// 数值预算按等级换算后替换，固定表下 low 为 1024喵。
			assert.Equal(t, testCase.expectedBudget, gjson.GetBytes(rewrittenBody, testCase.budgetFieldPath).Int())
		})
	}
}

func TestApplyVirtualModelReasoningEffortToOpenAIChatScalesBudgetByMaxTokens(t *testing.T) {
	// 有 max_tokens 时按百分比换算：8000 × 20% = 1600喵。
	body := []byte(`{"model":"m","messages":[],"max_tokens":8000,"reasoning":{"max_tokens":1024}}`)

	rewrittenBody, overridden := ApplyVirtualModelReasoningEffortToJSON(body, types.RelayFormatOpenAI, "m", reasoning.EffortLow, 0)
	require.True(t, overridden)
	assert.Equal(t, int64(1600), gjson.GetBytes(rewrittenBody, "reasoning.max_tokens").Int())
}

func TestApplyVirtualModelReasoningEffortToResponses(t *testing.T) {
	body := []byte(`{"model":"gpt-5","input":"hi","reasoning":{"effort":"low","summary":"auto"}}`)

	rewrittenBody, overridden := ApplyVirtualModelReasoningEffortToJSON(body, types.RelayFormatOpenAIResponses, "gpt-5", reasoning.EffortMax, 0)
	require.True(t, overridden)
	assert.Equal(t, "max", gjson.GetBytes(rewrittenBody, "reasoning.effort").String())
	// summary 等其它推理设置保持请求原样喵。
	assert.Equal(t, "auto", gjson.GetBytes(rewrittenBody, "reasoning.summary").String())
}

func TestApplyVirtualModelReasoningEffortToClaude(t *testing.T) {
	body := []byte(`{"model":"claude-3-7-sonnet","max_tokens":8000,"thinking":{"type":"enabled","budget_tokens":2048},"temperature":0.5,"top_p":0.7}`)

	rewrittenBody, overridden := ApplyVirtualModelReasoningEffortToJSON(body, types.RelayFormatClaude, "claude-3-7-sonnet", reasoning.EffortMedium, 0.5)
	require.True(t, overridden)
	// 手工思考模型按百分比换算预算：8000 × 50% = 4000喵。
	assert.Equal(t, int64(4000), gjson.GetBytes(rewrittenBody, "thinking.budget_tokens").Int())
	assert.Equal(t, "enabled", gjson.GetBytes(rewrittenBody, "thinking.type").String())
	// 手工思考时采样参数按推理层规则被清理喵。
	assert.False(t, gjson.GetBytes(rewrittenBody, "temperature").Exists())
	assert.False(t, gjson.GetBytes(rewrittenBody, "top_p").Exists())
}

func TestApplyVirtualModelReasoningEffortToClaudeKeepsModelOnRenderFailure(t *testing.T) {
	// 缺少 max_tokens 时 RenderClaude 会报错，此时必须原样返回而不是下发半成品喵。
	body := []byte(`{"model":"claude-3-7-sonnet","thinking":{"type":"enabled","budget_tokens":2048}}`)

	rewrittenBody, overridden := ApplyVirtualModelReasoningEffortToJSON(body, types.RelayFormatClaude, "claude-3-7-sonnet", reasoning.EffortHigh, 0.5)
	assert.False(t, overridden)
	assert.Equal(t, string(body), string(rewrittenBody))
}

func TestApplyVirtualModelReasoningEffortToGemini(t *testing.T) {
	body := []byte(`{"contents":[{"parts":[{"text":"hi"}]}],"generationConfig":{"maxOutputTokens":8000,"thinkingConfig":{"thinkingBudget":2048,"includeThoughts":true}}}`)

	rewrittenBody, overridden := ApplyVirtualModelReasoningEffortToJSON(body, types.RelayFormatGemini, "gemini-2.5-flash", reasoning.EffortHigh, 0.6)
	require.True(t, overridden)
	// 等级换算成预算后写回 thinkingConfig，摘要可见性保持请求原样喵。
	assert.True(t, gjson.GetBytes(rewrittenBody, "generationConfig.thinkingConfig.thinkingBudget").Exists())
	assert.True(t, gjson.GetBytes(rewrittenBody, "generationConfig.thinkingConfig.includeThoughts").Bool())
}

func TestApplyVirtualModelReasoningEffortToGeminiKeepsModelOnRenderFailure(t *testing.T) {
	// 未知 Gemini 模型不支持配置思考，渲染失败时必须原样返回喵。
	body := []byte(`{"contents":[],"generationConfig":{"thinkingConfig":{"thinkingBudget":0}}}`)

	rewrittenBody, overridden := ApplyVirtualModelReasoningEffortToJSON(body, types.RelayFormatGemini, "unknown-gemini-model", reasoning.EffortHigh, 0.6)
	assert.False(t, overridden)
	assert.Equal(t, string(body), string(rewrittenBody))
}

func TestApplyVirtualModelReasoningEffortSkipsWhenRequestDisablesThinking(t *testing.T) {
	testCases := []struct {
		name   string
		format types.RelayFormat
		body   string
	}{
		{name: "chat_reasoning_effort_none", format: types.RelayFormatOpenAI, body: `{"model":"m","messages":[],"reasoning_effort":"none"}`},
		{name: "chat_reasoning_enabled_false", format: types.RelayFormatOpenAI, body: `{"model":"m","messages":[],"reasoning":{"enabled":false}}`},
		{name: "chat_reasoning_effort_none_nested", format: types.RelayFormatOpenAI, body: `{"model":"m","messages":[],"reasoning":{"effort":"none"}}`},
		{name: "chat_reasoning_max_tokens_zero", format: types.RelayFormatOpenAI, body: `{"model":"m","messages":[],"reasoning":{"max_tokens":0}}`},
		{name: "chat_enable_thinking_false", format: types.RelayFormatOpenAI, body: `{"model":"m","messages":[],"enable_thinking":false}`},
		{name: "chat_template_kwargs_enable_thinking_false", format: types.RelayFormatOpenAI, body: `{"model":"m","messages":[],"chat_template_kwargs":{"enable_thinking":false}}`},
		{name: "chat_thinking_budget_zero", format: types.RelayFormatOpenAI, body: `{"model":"m","messages":[],"thinking_budget":0}`},
		{name: "chat_think_false", format: types.RelayFormatOpenAI, body: `{"model":"m","messages":[],"think":false}`},
		{name: "chat_thinking_type_disabled", format: types.RelayFormatOpenAI, body: `{"model":"m","messages":[],"thinking":{"type":"disabled"}}`},
		{name: "chat_thinking_token_budget_zero", format: types.RelayFormatOpenAI, body: `{"model":"m","messages":[],"thinking_token_budget":0}`},
		{name: "responses_reasoning_effort_none", format: types.RelayFormatOpenAIResponses, body: `{"model":"m","input":"hi","reasoning":{"effort":"none"}}`},
		{name: "claude_thinking_disabled", format: types.RelayFormatClaude, body: `{"model":"m","max_tokens":8000,"thinking":{"type":"disabled"}}`},
		{name: "claude_thinking_budget_zero", format: types.RelayFormatClaude, body: `{"model":"m","max_tokens":8000,"thinking":{"type":"enabled","budget_tokens":0}}`},
		{name: "gemini_thinking_budget_zero", format: types.RelayFormatGemini, body: `{"contents":[],"generationConfig":{"thinkingConfig":{"thinkingBudget":0}}}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rewrittenBody, overridden := ApplyVirtualModelReasoningEffortToJSON([]byte(testCase.body), testCase.format, "m", reasoning.EffortHigh, 0.5)
			assert.False(t, overridden)
			// 请求明确关闭思考时整段跳过，请求体必须逐字节保持不变喵。
			assert.Equal(t, testCase.body, string(rewrittenBody))
		})
	}
}

func TestApplyVirtualModelReasoningEffortAcceptsEnabledVendorFields(t *testing.T) {
	// 厂商字段表达「开启思考」时不算关闭，候选等级必须照常覆盖喵。
	body := []byte(`{"model":"m","messages":[],"enable_thinking":true,"thinking":{"type":"enabled"}}`)

	rewrittenBody, overridden := ApplyVirtualModelReasoningEffortToJSON(body, types.RelayFormatOpenAI, "m", reasoning.EffortLow, 0)
	require.True(t, overridden)
	assert.Equal(t, "low", gjson.GetBytes(rewrittenBody, "reasoning_effort").String())
}

func TestApplyVirtualModelReasoningEffortRejectsInvalidInput(t *testing.T) {
	invalidJSONBody := []byte(`{"model":"m",`)
	validBody := []byte(`{"model":"m","messages":[],"reasoning_effort":"low"}`)

	// 非法 JSON 必须原样返回，绝不返回半成品喵。
	rewrittenBody, overridden := ApplyVirtualModelReasoningEffortToJSON(invalidJSONBody, types.RelayFormatOpenAI, "m", reasoning.EffortHigh, 0)
	assert.False(t, overridden)
	assert.Equal(t, string(invalidJSONBody), string(rewrittenBody))

	// 空等级表示候选没有配置覆盖喵。
	rewrittenBody, overridden = ApplyVirtualModelReasoningEffortToJSON(validBody, types.RelayFormatOpenAI, "m", reasoning.Effort(""), 0)
	assert.False(t, overridden)
	assert.Equal(t, string(validBody), string(rewrittenBody))

	// none 等级不允许作为覆盖目标喵。
	rewrittenBody, overridden = ApplyVirtualModelReasoningEffortToJSON(validBody, types.RelayFormatOpenAI, "m", reasoning.EffortNone, 0)
	assert.False(t, overridden)
	assert.Equal(t, string(validBody), string(rewrittenBody))

	// 非法等级同样不允许覆盖喵。
	rewrittenBody, overridden = ApplyVirtualModelReasoningEffortToJSON(validBody, types.RelayFormatOpenAI, "m", reasoning.Effort("turbo"), 0)
	assert.False(t, overridden)
	assert.Equal(t, string(validBody), string(rewrittenBody))

	// 没有推理强度概念的协议（如 embedding）不参与覆盖喵。
	rewrittenBody, overridden = ApplyVirtualModelReasoningEffortToJSON(validBody, types.RelayFormatEmbedding, "m", reasoning.EffortHigh, 0)
	assert.False(t, overridden)
	assert.Equal(t, string(validBody), string(rewrittenBody))
}

func TestRequestDisablesThinkingFromDTO(t *testing.T) {
	// 标准字段 reasoning_effort:none 属于明确关闭思考喵。
	assert.True(t, RequestDisablesThinking(&dto.GeneralOpenAIRequest{Model: "m", ReasoningEffort: "none"}))
	// 其它等级不算关闭喵。
	assert.False(t, RequestDisablesThinking(&dto.GeneralOpenAIRequest{Model: "m", ReasoningEffort: "high"}))
	// 空请求没有任何关闭表达喵。
	assert.False(t, RequestDisablesThinking(nil))
}

// TestRequestDisablesThinkingFromDTOVendorFields 验证 DTO 里的厂商扩展字段同样能识别出「关闭思考」喵。
// 主路径（relay 层）只看 DTO，因此 Qwen、ollama、豆包、智谱、vLLM 的关闭表达必须在这里被识别喵。
func TestRequestDisablesThinkingFromDTOVendorFields(t *testing.T) {
	testCases := []struct {
		name string
		// request 是带厂商字段的 OpenAI Chat 请求 DTO 喵。
		request *dto.GeneralOpenAIRequest
		// expectedDisabled 是该请求是否明确关闭了思考喵。
		expectedDisabled bool
	}{
		{name: "enable_thinking_false", request: &dto.GeneralOpenAIRequest{Model: "m", EnableThinking: []byte(`false`)}, expectedDisabled: true},
		{name: "enable_thinking_string_false", request: &dto.GeneralOpenAIRequest{Model: "m", EnableThinking: []byte(`"false"`)}, expectedDisabled: true},
		{name: "enable_thinking_true", request: &dto.GeneralOpenAIRequest{Model: "m", EnableThinking: []byte(`true`)}, expectedDisabled: false},
		{name: "chat_template_kwargs_disabled", request: &dto.GeneralOpenAIRequest{Model: "m", ChatTemplateKwargs: []byte(`{"enable_thinking":false}`)}, expectedDisabled: true},
		{name: "chat_template_kwargs_enabled", request: &dto.GeneralOpenAIRequest{Model: "m", ChatTemplateKwargs: []byte(`{"enable_thinking":true}`)}, expectedDisabled: false},
		{name: "think_false", request: &dto.GeneralOpenAIRequest{Model: "m", Think: []byte(`false`)}, expectedDisabled: true},
		{name: "thinking_type_disabled", request: &dto.GeneralOpenAIRequest{Model: "m", THINKING: []byte(`{"type":"disabled"}`)}, expectedDisabled: true},
		{name: "thinking_string_disabled", request: &dto.GeneralOpenAIRequest{Model: "m", THINKING: []byte(`"disabled"`)}, expectedDisabled: true},
		{name: "thinking_type_enabled", request: &dto.GeneralOpenAIRequest{Model: "m", THINKING: []byte(`{"type":"enabled"}`)}, expectedDisabled: false},
		{name: "thinking_budget_zero", request: &dto.GeneralOpenAIRequest{Model: "m", ThinkingBudget: []byte(`0`)}, expectedDisabled: true},
		{name: "thinking_budget_positive", request: &dto.GeneralOpenAIRequest{Model: "m", ThinkingBudget: []byte(`2048`)}, expectedDisabled: false},
		{name: "thinking_token_budget_zero", request: &dto.GeneralOpenAIRequest{Model: "m", ThinkingTokenBudget: []byte(`0`)}, expectedDisabled: true},
		{name: "conflicting_standard_fields_respect_disable", request: &dto.GeneralOpenAIRequest{Model: "m", ReasoningEffort: "none", Reasoning: []byte(`{"enabled":true}`)}, expectedDisabled: true},
		{name: "no_reasoning_fields", request: &dto.GeneralOpenAIRequest{Model: "m"}, expectedDisabled: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expectedDisabled, RequestDisablesThinking(testCase.request))
		})
	}
}
