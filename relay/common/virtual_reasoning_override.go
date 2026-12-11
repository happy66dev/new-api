package common

import (
	// json 只用于引用 RawMessage 类型，实际序列化都走 common 封装与 sjson/gjson 喵。
	"encoding/json"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// virtualReasoningMinBudget 是数值预算的下限，单位：token，与推理层手工思考的最小预算保持一致喵。
const virtualReasoningMinBudget = 1024

// virtualReasoningMaxTokensBudgetThreshold 是使用百分比换算预算时 max_tokens 的最低门槛，单位：token喵。
// 预算至少 1024 且必须严格小于 max_tokens，因此 max_tokens 不超过 1024 时无法表达任何合法预算喵。
const virtualReasoningMaxTokensBudgetThreshold = 1024

// virtualReasoningOpenAIReasoningEffortPath 是 OpenAI Chat 协议里等级字段的 JSON 路径喵。
const virtualReasoningOpenAIReasoningEffortPath = "reasoning_effort"

// virtualReasoningResponsesEffortPath 是 Responses 协议里等级字段的 JSON 路径喵。
const virtualReasoningResponsesEffortPath = "reasoning.effort"

// virtualReasoningClaudeThinkingPath 是 Claude 协议里思考配置的 JSON 路径喵。
const virtualReasoningClaudeThinkingPath = "thinking"

// virtualReasoningClaudeOutputEffortPath 是 Claude 协议里 output_config.effort 的 JSON 路径喵。
const virtualReasoningClaudeOutputEffortPath = "output_config.effort"

// virtualReasoningClaudeOutputConfigPath 是 Claude 协议里 output_config 对象的 JSON 路径喵。
const virtualReasoningClaudeOutputConfigPath = "output_config"

// virtualReasoningGeminiThinkingConfigPath 是 Gemini 协议里思考配置的 JSON 路径喵。
const virtualReasoningGeminiThinkingConfigPath = "generationConfig.thinkingConfig"

// virtualReasoningGeminiThinkingBudgetPath 是 Gemini 协议里思考预算的 JSON 路径喵。
const virtualReasoningGeminiThinkingBudgetPath = "generationConfig.thinkingConfig.thinkingBudget"

// virtualReasoningOpenAIReasoningBudgetPaths 是 OpenAI 兼容协议里用数值预算表达强度的字段路径喵。
// 这些字段都是厂商扩展，值以数字形式出现时才需要按等级重新换算喵。
var virtualReasoningOpenAIReasoningBudgetPaths = []string{
	"reasoning.max_tokens",
	"thinking_budget",
	"thinking_token_budget",
}

// virtualReasoningOpenAIThinkingKeywordFields 是 OpenAI Chat 请求里以布尔或字符串表达「是否开启思考」的厂商字段喵。
var virtualReasoningOpenAIThinkingKeywordFields = []string{
	"enable_thinking",
	"chat_template_kwargs.enable_thinking",
	"think",
}

// virtualReasoningOpenAIThinkingBudgetFields 是 OpenAI Chat 请求里以数字表达思考预算的厂商字段喵。
var virtualReasoningOpenAIThinkingBudgetFields = []string{
	"thinking_budget",
	"thinking_token_budget",
}

// virtualReasoningOpenAIThinkingTypeFields 是 OpenAI Chat 请求里以 type 字段表达思考开关的厂商字段喵。
// 豆包与智谱都用 disabled 表示关闭思考喵。
var virtualReasoningOpenAIThinkingTypeFields = []string{
	"thinking.type",
}

// RequestDisablesThinking 判断请求是否明确关闭了思考喵。
// 输入：客户端请求 DTO；输出：true 表示请求显式关闭思考，候选级推理强度必须整段跳过喵。
// 边界条件：DTO 里没有原始 JSON，因此只看标准字段；带原始请求体的调用方请使用 requestBodyDisablesThinking喵。
func RequestDisablesThinking(req dto.Request) bool {
	switch typedRequest := req.(type) {
	case *dto.ClaudeRequest:
		return claudeRequestDisablesThinking(typedRequest)
	case *dto.GeminiChatRequest:
		return geminiRequestDisablesThinking(typedRequest)
	case *dto.GeneralOpenAIRequest:
		return openAIChatRequestDisablesThinking(typedRequest)
	case *dto.OpenAIResponsesRequest:
		return openAIResponsesRequestDisablesThinking(typedRequest)
	default:
		return false
	}
}

// requestBodyDisablesThinking 判断原始 JSON 请求体是否明确关闭了思考喵。
// 输入：原始请求体与协议格式；输出：true 表示请求显式关闭思考喵。
// 边界条件：厂商字段不在 DTO 里，必须读原始 JSON 才能看到；解析失败时按未关闭处理喵。
func requestBodyDisablesThinking(body []byte, format types.RelayFormat) bool {
	parsedRequest := parseVirtualReasoningRequest(body, format)
	// 喵~防御：无法解析成对应 DTO 时不做关闭判定，避免误跳过候选覆盖喵。
	if parsedRequest == nil {
		return false
	}
	// 先按 DTO 里的标准字段判定，命中即可返回喵。
	if RequestDisablesThinking(parsedRequest) {
		return true
	}
	// Claude 的 budget_tokens 为 0 会让意图解析直接报错，因此额外在原始 JSON 上判定喵。
	if format == types.RelayFormatClaude && claudeBodyDisablesThinking(body) {
		return true
	}
	// 只有 OpenAI Chat 协议存在厂商扩展字段，其它协议的关闭表达都在 DTO 里喵。
	if format != types.RelayFormatOpenAI {
		return false
	}
	return openAIChatBodyDisablesThinking(body)
}

// claudeBodyDisablesThinking 从原始 JSON 里识别 Claude 的关闭表达喵。
// 覆盖 thinking.type 为 disabled 与 thinking.budget_tokens 为 0 两种写法喵。
func claudeBodyDisablesThinking(body []byte) bool {
	thinkingType := gjson.GetBytes(body, "thinking.type")
	// 喵~防御：字段不存在时不参与判定，避免把缺省值当成关闭喵。
	if thinkingType.Exists() && thinkingType.Type == gjson.String && strings.EqualFold(strings.TrimSpace(thinkingType.String()), "disabled") {
		return true
	}
	thinkingBudget := gjson.GetBytes(body, "thinking.budget_tokens")
	// 喵~防御：只有字段真实存在且是数字时才按预算判定喵。
	if thinkingBudget.Exists() && thinkingBudget.Type == gjson.Number && thinkingBudget.Float() == 0 {
		return true
	}
	return false
}

// openAIChatBodyDisablesThinking 从原始 JSON 里识别 OpenAI Chat 的厂商关闭表达喵。
// 覆盖：enable_thinking、chat_template_kwargs.enable_thinking、think、thinking_budget、
// thinking_token_budget、thinking.type（豆包/智谱用 disabled）喵。
func openAIChatBodyDisablesThinking(body []byte) bool {
	// 布尔或字符串开关字段：false / 0 / off / disabled / none 都表示关闭思考喵。
	for _, keywordFieldPath := range virtualReasoningOpenAIThinkingKeywordFields {
		keywordValue := gjson.GetBytes(body, keywordFieldPath)
		// 喵~防御：字段不存在时不参与判定，避免把缺省值当成关闭喵。
		if !keywordValue.Exists() {
			continue
		}
		if gjsonScalarExpressesDisabled(keywordValue) {
			return true
		}
	}
	// 数字预算字段：为 0 表示不给思考分配 token，等价于关闭思考喵。
	for _, budgetFieldPath := range virtualReasoningOpenAIThinkingBudgetFields {
		budgetValue := gjson.GetBytes(body, budgetFieldPath)
		// 喵~防御：字段不存在或不是数字时不参与判定喵。
		if !budgetValue.Exists() || budgetValue.Type != gjson.Number {
			continue
		}
		if budgetValue.Float() == 0 {
			return true
		}
	}
	// type 开关字段：豆包与智谱用 disabled 表示关闭思考喵。
	for _, typeFieldPath := range virtualReasoningOpenAIThinkingTypeFields {
		typeValue := gjson.GetBytes(body, typeFieldPath)
		// 喵~防御：字段不存在时不参与判定喵。
		if !typeValue.Exists() {
			continue
		}
		if gjsonScalarExpressesDisabled(typeValue) {
			return true
		}
	}
	return false
}

// gjsonScalarExpressesDisabled 判断一个 JSON 标量是否表达了「关闭」喵。
// 布尔 false、数字 0、以及 off / disabled / none / false / 0 这些字符串都算关闭喵。
func gjsonScalarExpressesDisabled(scalarValue gjson.Result) bool {
	switch scalarValue.Type {
	case gjson.False:
		return true
	case gjson.Number:
		return scalarValue.Float() == 0
	case gjson.String:
		switch strings.ToLower(strings.TrimSpace(scalarValue.String())) {
		case "false", "0", "off", "disabled", "none", "no":
			return true
		}
	}
	return false
}

// openAIChatRequestDisablesThinking 判断 OpenAI Chat 请求是否关闭了思考喵。
// 标准字段交给推理意图层解析；厂商扩展字段在 DTO 里以原始 JSON 片段保存，由 openAIChatRawFieldsDisableThinking 逐个判定喵。
func openAIChatRequestDisablesThinking(request *dto.GeneralOpenAIRequest) bool {
	// 喵~防御：空请求没有任何关闭表达，直接按未关闭处理喵。
	if request == nil {
		return false
	}
	// 标准字段：reasoning_effort、reasoning.enabled、reasoning.effort、reasoning.max_tokens 任一项表达关闭即算关闭喵。
	intent, intentError := reasoning.FromOpenAIChat(request)
	// 解析成功且意图表达关闭时直接返回；解析失败（字段互相矛盾或取值非法）时不能放行覆盖，改为在原始片段上重新识别喵。
	if intentError == nil && intentDisablesThinking(intent) {
		return true
	}
	// 标准字段未关闭或解析失败时，继续检查原始片段与厂商扩展字段喵。
	return openAIChatRawFieldsDisableThinking(request)
}

// openAIChatRawFieldsDisableThinking 在 OpenAI Chat 请求 DTO 的原始 JSON 片段上识别关闭思考的表达喵。
// 输入：已解析的请求 DTO；输出：任一标准或厂商字段表达关闭时为 true 喵。
// 边界条件：片段为空时跳过；标准字段互相矛盾导致解析器报错时，这里仍以「任一字段表达关闭」为准，尊重请求的关闭意图喵。
func openAIChatRawFieldsDisableThinking(request *dto.GeneralOpenAIRequest) bool {
	// 标准等级字段为 none 表示关闭思考喵。
	if strings.EqualFold(strings.TrimSpace(request.ReasoningEffort), string(reasoning.EffortNone)) {
		return true
	}
	// reasoning 对象里的 enabled、effort、max_tokens 任一表达关闭即算关闭喵。
	if len(request.Reasoning) > 0 {
		reasoningObject := gjson.ParseBytes(request.Reasoning)
		// 喵~防御：只有对象形态才按字段判定，其它形态保持原样不参与喵。
		if reasoningObject.IsObject() {
			if gjsonScalarExpressesDisabled(reasoningObject.Get("enabled")) || gjsonScalarExpressesDisabled(reasoningObject.Get("effort")) {
				return true
			}
			maxTokensBudget := reasoningObject.Get("max_tokens")
			if maxTokensBudget.Type == gjson.Number && maxTokensBudget.Float() == 0 {
				return true
			}
		}
	}
	// 布尔或字符串开关字段：enable_thinking、think 为 false / 0 / off / disabled / none 都算关闭喵。
	for _, keywordRawField := range []json.RawMessage{request.EnableThinking, request.Think} {
		// 喵~防御：片段为空表示请求没带该字段，跳过避免把缺省值当成关闭喵。
		if len(keywordRawField) == 0 {
			continue
		}
		if gjsonScalarExpressesDisabled(gjson.ParseBytes(keywordRawField)) {
			return true
		}
	}
	// chat_template_kwargs.enable_thinking 同样表达思考开关喵。
	if len(request.ChatTemplateKwargs) > 0 && gjsonScalarExpressesDisabled(gjson.GetBytes(request.ChatTemplateKwargs, "enable_thinking")) {
		return true
	}
	// 豆包与智谱的 thinking 字段：字符串 disabled 或对象 type 为 disabled 都算关闭喵。
	if len(request.THINKING) > 0 {
		thinkingValue := gjson.ParseBytes(request.THINKING)
		if thinkingValue.IsObject() {
			if gjsonScalarExpressesDisabled(thinkingValue.Get("type")) {
				return true
			}
		} else if gjsonScalarExpressesDisabled(thinkingValue) {
			return true
		}
	}
	// 数值预算字段为 0 表示不给思考分配 token，等价于关闭思考喵。
	for _, budgetRawField := range []json.RawMessage{request.ThinkingBudget, request.ThinkingTokenBudget} {
		// 喵~防御：片段为空表示请求没带该字段，跳过喵。
		if len(budgetRawField) == 0 {
			continue
		}
		budgetValue := gjson.ParseBytes(budgetRawField)
		if budgetValue.Type == gjson.Number && budgetValue.Float() == 0 {
			return true
		}
	}
	return false
}

// openAIResponsesRequestDisablesThinking 判断 Responses 请求是否关闭了思考喵。
func openAIResponsesRequestDisablesThinking(request *dto.OpenAIResponsesRequest) bool {
	// 喵~防御：空请求没有任何关闭表达，直接按未关闭处理喵。
	if request == nil {
		return false
	}
	// Responses 只认 reasoning.effort 等标准字段，解析失败时按未关闭处理喵。
	intent, intentError := reasoning.FromOpenAIResponses(request)
	if intentError != nil {
		return false
	}
	return intentDisablesThinking(intent)
}

// claudeRequestDisablesThinking 判断 Claude 请求是否关闭了思考喵。
func claudeRequestDisablesThinking(request *dto.ClaudeRequest) bool {
	// 喵~防御：空请求没有任何关闭表达，直接按未关闭处理喵。
	if request == nil {
		return false
	}
	// Claude 的关闭表达是 thinking.type 为 disabled 或 budget_tokens 为 0，解析失败时按未关闭处理喵。
	intent, intentError := reasoning.FromClaude(request)
	if intentError != nil {
		return false
	}
	return intentDisablesThinking(intent)
}

// geminiRequestDisablesThinking 判断 Gemini 请求是否关闭了思考喵。
func geminiRequestDisablesThinking(request *dto.GeminiChatRequest) bool {
	// 喵~防御：空请求或没有 thinkingConfig 时没有任何关闭表达喵。
	if request == nil || request.GenerationConfig.ThinkingConfig == nil {
		return false
	}
	// Gemini 的关闭表达是 thinkingBudget 为 0，解析失败时按未关闭处理喵。
	intent, intentError := reasoning.FromGemini(request)
	if intentError != nil {
		return false
	}
	return intentDisablesThinking(intent)
}

// intentDisablesThinking 判断推理意图是否表达了「关闭思考」喵。
func intentDisablesThinking(intent reasoning.Intent) bool {
	// 喵~防御：mode 为 disabled 表示显式关闭喵。
	if intent.Mode == reasoning.ModeDisabled {
		return true
	}
	// 喵~防御：effort 为 none 同样表示关闭思考喵。
	if intent.Effort == reasoning.EffortNone {
		return true
	}
	// 喵~防御：预算为 0 表示不给思考分配 token，等价于关闭喵。
	if intent.BudgetTokens != nil && *intent.BudgetTokens == 0 {
		return true
	}
	return false
}

// ApplyVirtualModelReasoningEffortToJSON 按候选级推理强度改写 JSON 请求体喵。
// 输入：原始请求体、协议格式、上游真实模型名、候选等级、渠道思考适配预算百分比。
// 输出：改写后的请求体与是否成功改写；失败时返回原请求体与 false，绝不返回半成品喵。
// 边界条件：请求体非法 JSON、请求明确关闭思考、等级为空或非法时都原样返回喵。
func ApplyVirtualModelReasoningEffortToJSON(body []byte, format types.RelayFormat, upstreamModel string, effort reasoning.Effort, adapterBudgetPercentage float64) ([]byte, bool) {
	// 喵~防御：空请求体或非法 JSON 一律原样返回，避免破坏客户端原始请求喵。
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return body, false
	}
	// 喵~防御：空等级表示候选没有配置覆盖，原样返回喵。
	if strings.TrimSpace(string(effort)) == "" {
		return body, false
	}
	parsedEffort, effortError := reasoning.ParseEffort(string(effort))
	// 喵~防御：none 或非法等级都不允许覆盖，原样返回以免把请求改成关闭思考喵。
	if effortError != nil || parsedEffort == "" || parsedEffort == reasoning.EffortNone {
		return body, false
	}
	// 按协议解析请求 DTO，用于判定请求是否已经关闭思考喵。
	parsedRequest := parseVirtualReasoningRequest(body, format)
	// 喵~防御：无法解析成对应 DTO 时不做覆盖，避免改写形态未知的请求体喵。
	if parsedRequest == nil {
		return body, false
	}
	// 喵~防御：请求明确关闭思考时尊重请求，整段跳过覆盖喵（厂商字段在原始 JSON 上判定）喵。
	if requestBodyDisablesThinking(body, format) {
		return body, false
	}
	// 按协议分派到各自的 JSON 改写逻辑喵。
	switch typedRequest := parsedRequest.(type) {
	case *dto.GeneralOpenAIRequest:
		return applyVirtualReasoningEffortToOpenAIChat(body, typedRequest, parsedEffort)
	case *dto.OpenAIResponsesRequest:
		return applyVirtualReasoningEffortToResponses(body, typedRequest, parsedEffort)
	case *dto.ClaudeRequest:
		return applyVirtualReasoningEffortToClaude(body, typedRequest, upstreamModel, parsedEffort, adapterBudgetPercentage)
	case *dto.GeminiChatRequest:
		return applyVirtualReasoningEffortToGemini(body, typedRequest, upstreamModel, parsedEffort, adapterBudgetPercentage)
	default:
		return body, false
	}
}

// parseVirtualReasoningRequest 按协议格式把请求体解析成对应 DTO，无法识别时返回 nil喵。
func parseVirtualReasoningRequest(body []byte, format types.RelayFormat) dto.Request {
	switch format {
	case types.RelayFormatOpenAI:
		request := &dto.GeneralOpenAIRequest{}
		// 喵~防御：解析失败时返回 nil，由调用方保持原始请求体喵。
		if unmarshalError := common.Unmarshal(body, request); unmarshalError != nil {
			return nil
		}
		return request
	case types.RelayFormatOpenAIResponses:
		request := &dto.OpenAIResponsesRequest{}
		// 喵~防御：解析失败时返回 nil，由调用方保持原始请求体喵。
		if unmarshalError := common.Unmarshal(body, request); unmarshalError != nil {
			return nil
		}
		return request
	case types.RelayFormatClaude:
		request := &dto.ClaudeRequest{}
		// 喵~防御：解析失败时返回 nil，由调用方保持原始请求体喵。
		if unmarshalError := common.Unmarshal(body, request); unmarshalError != nil {
			return nil
		}
		return request
	case types.RelayFormatGemini:
		request := &dto.GeminiChatRequest{}
		// 喵~防御：解析失败时返回 nil，由调用方保持原始请求体喵。
		if unmarshalError := common.Unmarshal(body, request); unmarshalError != nil {
			return nil
		}
		return request
	default:
		// 其它协议（音频、图片、rerank 等）没有推理强度概念，不参与覆盖喵。
		return nil
	}
}

// applyVirtualReasoningEffortToOpenAIChat 改写 OpenAI Chat 请求里的推理强度喵。
func applyVirtualReasoningEffortToOpenAIChat(body []byte, request *dto.GeneralOpenAIRequest, effort reasoning.Effort) ([]byte, bool) {
	// 等级字段直接替换成候选配置的等级喵。
	rewrittenBody, rewriteError := sjson.SetBytes(body, virtualReasoningOpenAIReasoningEffortPath, string(effort))
	// 喵~防御：写入失败时保持原请求体，避免返回半成品喵。
	if rewriteError != nil {
		return body, false
	}
	// 请求里带 reasoning 对象时同步其中的 effort，避免两处等级互相矛盾喵。
	if len(request.Reasoning) > 0 {
		reasoningEffortValue := gjson.GetBytes(rewrittenBody, virtualReasoningOpenAIReasoningEffortPath)
		// 喵~防御：reasoning 字段不是对象时不改写它，保持客户端原始结构喵。
		if reasoningEffortValue.Exists() && gjson.GetBytes(rewrittenBody, "reasoning").IsObject() {
			rewrittenBody, rewriteError = sjson.SetBytes(rewrittenBody, "reasoning.effort", string(effort))
			// 喵~防御：写入失败时保持原请求体喵。
			if rewriteError != nil {
				return body, false
			}
		}
	}
	// 请求里存在用数值预算表达强度的字段时，按等级换算成预算后替换喵。
	for _, budgetFieldPath := range virtualReasoningOpenAIReasoningBudgetPaths {
		budgetFieldValue := gjson.GetBytes(body, budgetFieldPath)
		// 只有字段真实存在且是数字时才换算，避免凭空新增字段喵。
		if !budgetFieldValue.Exists() || budgetFieldValue.Type != gjson.Number {
			continue
		}
		convertedBudget := virtualReasoningBudgetForEffort(effort, request.MaxTokens, request.MaxCompletionTokens, 0)
		rewrittenBody, rewriteError = sjson.SetBytes(rewrittenBody, budgetFieldPath, convertedBudget)
		// 喵~防御：写入失败时保持原请求体喵。
		if rewriteError != nil {
			return body, false
		}
	}
	return rewrittenBody, true
}

// applyVirtualReasoningEffortToResponses 改写 Responses 请求里的推理强度喵。
func applyVirtualReasoningEffortToResponses(body []byte, request *dto.OpenAIResponsesRequest, effort reasoning.Effort) ([]byte, bool) {
	// 只替换 reasoning.effort，保留 reasoning.summary 等其它推理设置喵。
	rewrittenBody, rewriteError := sjson.SetBytes(body, virtualReasoningResponsesEffortPath, string(effort))
	// 喵~防御：写入失败时保持原请求体喵。
	if rewriteError != nil {
		return body, false
	}
	return rewrittenBody, true
}

// applyVirtualReasoningEffortToClaude 改写 Claude 请求里的思考预算与 effort喵。
func applyVirtualReasoningEffortToClaude(body []byte, request *dto.ClaudeRequest, upstreamModel string, effort reasoning.Effort, adapterBudgetPercentage float64) ([]byte, bool) {
	// 先取请求已有的思考摘要可见性，候选覆盖只改强度、不改「摘要是否可见」喵。
	requestIntent, intentError := reasoning.FromClaude(request)
	// 喵~防御：请求意图解析失败时按没有显式摘要偏好处理，不阻断覆盖喵。
	if intentError != nil {
		requestIntent = reasoning.Intent{}
	}
	// 组装候选覆盖意图：模式为开启，等级来自候选，摘要可见性沿用请求喵。
	candidateIntent := reasoning.Intent{Mode: reasoning.ModeEnabled, Effort: effort, IncludeThoughts: requestIntent.IncludeThoughts}
	rendered, renderError := reasoning.RenderClaude(upstreamModel, candidateIntent, request.MaxTokens, adapterBudgetPercentage)
	// 喵~防御：max_tokens 缺失或过小时渲染会失败，此时不让请求失败，原样返回并记一条诊断日志喵。
	if renderError != nil {
		logVirtualReasoningOverrideSkipped(upstreamModel, "claude", renderError)
		return body, false
	}
	rewrittenBody := body
	var rewriteError error
	// 渲染出思考配置时整体替换 thinking，等级换算成预算的工作由推理层完成喵。
	if rendered.Thinking != nil {
		rewrittenBody, rewriteError = sjson.SetBytes(rewrittenBody, virtualReasoningClaudeThinkingPath, rendered.Thinking)
		// 喵~防御：写入失败时保持原请求体喵。
		if rewriteError != nil {
			return body, false
		}
	}
	// 渲染出 output_config.effort 时写回；没有渲染结果但请求原本有该字段时要删掉，避免旧等级残留喵。
	if rendered.OutputEffort != "" {
		rewrittenBody, rewriteError = sjson.SetBytes(rewrittenBody, virtualReasoningClaudeOutputEffortPath, string(rendered.OutputEffort))
		// 喵~防御：写入失败时保持原请求体喵。
		if rewriteError != nil {
			return body, false
		}
	} else if gjson.GetBytes(rewrittenBody, virtualReasoningClaudeOutputEffortPath).Exists() {
		rewrittenBody, rewriteError = sjson.DeleteBytes(rewrittenBody, virtualReasoningClaudeOutputEffortPath)
		// 喵~防御：删除失败时保持原请求体喵。
		if rewriteError != nil {
			return body, false
		}
	}
	// 按推理层的采样规则处理 temperature/top_p/top_k，与原生转换保持完全一致喵。
	rewrittenBody, rewriteError = applyClaudeThinkingSamplingRules(rewrittenBody, rendered.ClearSampling, rendered.ConstrainThinkingSampling)
	// 喵~防御：采样改写失败时保持原请求体喵。
	if rewriteError != nil {
		return body, false
	}
	return rewrittenBody, true
}

// applyClaudeThinkingSamplingRules 按推理层给出的规则清理 Claude 采样参数喵。
// 规则来源与原生转换一致：strictSampling 时清空 temperature/top_p/top_k；
// 手工思考时清空 temperature/top_k，并删除不在 [0.95, 1] 区间内的 top_p喵。
func applyClaudeThinkingSamplingRules(body []byte, clearSampling bool, constrainThinkingSampling bool) ([]byte, error) {
	rewrittenBody := body
	var rewriteError error
	if clearSampling {
		// 严格采样模型不接受任何采样参数，三个字段全部删除喵。
		for _, samplingFieldPath := range []string{"temperature", "top_p", "top_k"} {
			rewrittenBody, rewriteError = sjson.DeleteBytes(rewrittenBody, samplingFieldPath)
			// 喵~防御：删除失败时把错误交回调用方，由调用方保持原请求体喵。
			if rewriteError != nil {
				return body, rewriteError
			}
		}
		return rewrittenBody, nil
	}
	if !constrainThinkingSampling {
		return rewrittenBody, nil
	}
	// 手工思考只允许 top_p 落在 [0.95, 1] 区间，其余采样参数一律删除喵。
	for _, samplingFieldPath := range []string{"temperature", "top_k"} {
		rewrittenBody, rewriteError = sjson.DeleteBytes(rewrittenBody, samplingFieldPath)
		// 喵~防御：删除失败时把错误交回调用方喵。
		if rewriteError != nil {
			return body, rewriteError
		}
	}
	topPValue := gjson.GetBytes(rewrittenBody, "top_p")
	// 只有 top_p 真实存在且越界时才删除，区间内的 top_p 原样保留喵。
	if topPValue.Exists() && topPValue.Type == gjson.Number && (topPValue.Float() < 0.95 || topPValue.Float() > 1) {
		rewrittenBody, rewriteError = sjson.DeleteBytes(rewrittenBody, "top_p")
		// 喵~防御：删除失败时把错误交回调用方喵。
		if rewriteError != nil {
			return body, rewriteError
		}
	}
	return rewrittenBody, nil
}

// applyVirtualReasoningEffortToGemini 改写 Gemini 请求里的思考配置喵。
func applyVirtualReasoningEffortToGemini(body []byte, request *dto.GeminiChatRequest, upstreamModel string, effort reasoning.Effort, adapterBudgetPercentage float64) ([]byte, bool) {
	// 先取请求已有的思考摘要可见性，候选覆盖只改强度、不改「摘要是否可见」喵。
	requestIntent, intentError := reasoning.FromGemini(request)
	// 喵~防御：请求意图解析失败时按没有显式摘要偏好处理，不阻断覆盖喵。
	if intentError != nil {
		requestIntent = reasoning.Intent{}
	}
	// 组装候选覆盖意图：模式为开启，等级来自候选，摘要可见性沿用请求喵。
	candidateIntent := reasoning.Intent{Mode: reasoning.ModeEnabled, Effort: effort, IncludeThoughts: requestIntent.IncludeThoughts}
	rendered, renderError := reasoning.RenderGemini(upstreamModel, candidateIntent, request.GenerationConfig.MaxOutputTokens, adapterBudgetPercentage)
	// 喵~防御：模型不支持配置思考或参数越界时渲染会失败，此时原样返回并记一条诊断日志喵。
	if renderError != nil {
		logVirtualReasoningOverrideSkipped(upstreamModel, "gemini", renderError)
		return body, false
	}
	// 喵~防御：没有渲染结果时说明无需改写，原样返回喵。
	if rendered.Config == nil {
		return body, false
	}
	rewrittenBody, rewriteError := sjson.SetBytes(body, virtualReasoningGeminiThinkingConfigPath, rendered.Config)
	// 喵~防御：写入失败时保持原请求体喵。
	if rewriteError != nil {
		return body, false
	}
	return rewrittenBody, true
}

// virtualReasoningBudgetForEffort 按等级换算数值预算，单位：token喵。
// 输入：等级、请求的 max_tokens、max_completion_tokens（可能为 nil）与渠道思考适配预算百分比。
// 输出：符合「至少 1024 且严格小于 max_tokens」约束的预算喵。
// 边界条件：没有 max_tokens 或 max_tokens 过小时使用固定等级表，保证预算始终可用喵。
func virtualReasoningBudgetForEffort(effort reasoning.Effort, maxTokens *uint, maxCompletionTokens *uint, adapterBudgetPercentage float64) int {
	// 优先使用 max_tokens，缺失时回退 max_completion_tokens，两者都没有就走固定表喵。
	effectiveMaxTokens := uint64(0)
	if maxTokens != nil {
		effectiveMaxTokens = uint64(*maxTokens)
	} else if maxCompletionTokens != nil {
		effectiveMaxTokens = uint64(*maxCompletionTokens)
	}
	// 喵~防御：没有可用的 max_tokens 或低于门槛时无法按比例换算，改用固定等级表喵。
	if effectiveMaxTokens <= virtualReasoningMaxTokensBudgetThreshold {
		return virtualReasoningFixedBudgetForEffort(effort)
	}
	percentage := virtualReasoningEffortPercentage(effort, adapterBudgetPercentage)
	budget := int(effectiveMaxTokens * uint64(percentage) / 100)
	// 预算不能低于 1024，否则部分上游会直接拒绝请求喵。
	budget = max(budget, virtualReasoningMinBudget)
	// 预算必须严格小于 max_tokens，留出至少一个 token 给正文输出喵。
	if uint64(budget) >= effectiveMaxTokens {
		budget = int(effectiveMaxTokens) - 1
	}
	return budget
}

// virtualReasoningEffortPercentage 返回等级对应的预算百分比，单位：百分比喵。
// 规则与推理层的 Claude effortPercentage 完全一致，等级未知时回退渠道配置的百分比喵。
func virtualReasoningEffortPercentage(effort reasoning.Effort, adapterBudgetPercentage float64) int {
	switch effort {
	case reasoning.EffortMinimal:
		return 5
	case reasoning.EffortLow:
		return 20
	case reasoning.EffortMedium:
		return 50
	case reasoning.EffortHigh:
		return 80
	case reasoning.EffortXHigh, reasoning.EffortMax:
		return 95
	}
	percentage := int(math.Round(adapterBudgetPercentage * 100))
	// 喵~防御：渠道未配置或配成非法值时回退 80%，与推理层的默认值保持一致喵。
	if percentage <= 0 {
		return 80
	}
	// 百分比必须小于 100，否则预算会顶满 max_tokens 被上游拒绝喵。
	if percentage >= 100 {
		return 99
	}
	return percentage
}

// virtualReasoningFixedBudgetForEffort 返回没有 max_tokens 时使用的固定预算表，单位：token喵。
// 数值与推理层 Gemini 2.5 的等级预算表保持一致喵。
func virtualReasoningFixedBudgetForEffort(effort reasoning.Effort) int {
	switch effort {
	case reasoning.EffortMinimal, reasoning.EffortLow:
		return 1024
	case reasoning.EffortMedium:
		return 8192
	case reasoning.EffortHigh, reasoning.EffortXHigh, reasoning.EffortMax:
		return 24576
	default:
		return 0
	}
}

// logVirtualReasoningOverrideSkipped 记录候选推理强度覆盖被跳过的诊断日志喵。
// 日志走后台协程写入，避免在请求关键路径上阻塞喵。
func logVirtualReasoningOverrideSkipped(upstreamModel string, protocol string, cause error) {
	// 喵~防御：错误为空时没有可记录的信息，直接返回喵。
	if cause == nil {
		return
	}
	// 主人注意：日志统一交给后台协程，避免高并发下写日志拖慢请求主路径喵。
	gopool.Go(func() {
		logger.LogWarn(nil, "virtual model candidate reasoning effort skipped: protocol=%s model=%s reason=%s", protocol, upstreamModel, cause.Error())
	})
}
