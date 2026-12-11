package helper

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	kitreasoning "github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/model_setting"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func mustApplyReasoningModelSuffix(t *testing.T, info *relaycommon.RelayInfo, outbound ...dto.Request) {
	t.Helper()
	require.NoError(t, ApplyReasoningModelSuffix(nil, info, outbound...))
}

func TestApplyReasoningModelSuffixTrimsUpstreamAndAttachesState(t *testing.T) {
	info := &relaycommon.RelayInfo{
		OriginModelName: "claude-3-7-sonnet-thinking",
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "claude-3-7-sonnet-thinking",
		},
	}

	mustApplyReasoningModelSuffix(t, info)
	assert.Equal(t, "claude-3-7-sonnet", info.UpstreamModelName)
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, "enabled", info.ReasoningConversion.Mode)
}

func TestApplyReasoningModelSuffixRetryKeepsEquivalentState(t *testing.T) {
	info := &relaycommon.RelayInfo{
		OriginModelName: "claude-opus-4-8-high",
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "claude-opus-4-8-high",
		},
	}

	mustApplyReasoningModelSuffix(t, info)
	require.NotNil(t, info.ReasoningConversion)
	firstMode := info.ReasoningConversion.Mode
	firstEffort := info.ReasoningConversion.Effort

	info.UpstreamModelName = info.OriginModelName
	mustApplyReasoningModelSuffix(t, info)
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, firstMode, info.ReasoningConversion.Mode)
	assert.Equal(t, firstEffort, info.ReasoningConversion.Effort)
	assert.Equal(t, "claude-opus-4-8", info.UpstreamModelName)
}

func TestApplyReasoningModelSuffixRetryClearsStateWhenNewChannelHasNoSuffix(t *testing.T) {
	gin.SetMode(gin.TestMode)
	req := &dto.ClaudeRequest{Model: "claude-3-7-sonnet"}
	info := &relaycommon.RelayInfo{
		OriginModelName: "claude-3-7-sonnet",
		Request:         req,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "claude-3-7-sonnet-thinking",
			IsModelMapped:     true,
		},
	}
	mustApplyReasoningModelSuffix(t, info)
	require.NotNil(t, info.ReasoningState())

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	common.SetContextKey(ctx, constant.ContextKeyOriginalModel, "claude-3-7-sonnet")
	common.SetContextKey(ctx, constant.ContextKeyChannelType, constant.ChannelTypeAnthropic)
	info.InitChannelMeta(ctx)
	assert.Nil(t, info.ReasoningState())

	mustApplyReasoningModelSuffix(t, info)
	assert.Nil(t, info.ReasoningState())
}

func TestApplyReasoningModelSuffixPassThroughDoesNotTrim(t *testing.T) {
	settings := model_setting.GetGlobalSettings()
	original := settings.PassThroughRequestEnabled
	t.Cleanup(func() { settings.PassThroughRequestEnabled = original })
	settings.PassThroughRequestEnabled = true

	info := &relaycommon.RelayInfo{
		OriginModelName: "claude-3-7-sonnet-thinking",
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "claude-3-7-sonnet-thinking",
		},
	}

	mustApplyReasoningModelSuffix(t, info)
	assert.Equal(t, "claude-3-7-sonnet-thinking", info.UpstreamModelName)
	assert.Nil(t, info.ReasoningConversion)
}

func TestApplyReasoningModelSuffixBlacklistDoesNotTrim(t *testing.T) {
	settings := model_setting.GetGlobalSettings()
	original := append([]string(nil), settings.ThinkingModelBlacklist...)
	t.Cleanup(func() { settings.ThinkingModelBlacklist = original })
	settings.ThinkingModelBlacklist = append(settings.ThinkingModelBlacklist, "claude-3-7-sonnet-thinking")

	info := &relaycommon.RelayInfo{
		OriginModelName: "claude-3-7-sonnet-thinking",
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "claude-3-7-sonnet-thinking",
		},
	}

	mustApplyReasoningModelSuffix(t, info)
	assert.Equal(t, "claude-3-7-sonnet-thinking", info.UpstreamModelName)
	assert.Nil(t, info.ReasoningConversion)
}

func TestApplyReasoningModelSuffixModifierOverridesExplicitConflict(t *testing.T) {
	info := &relaycommon.RelayInfo{
		OriginModelName: "claude-3-7-sonnet-thinking",
		Request: &dto.ClaudeRequest{
			Model:    "claude-3-7-sonnet-thinking",
			Thinking: &dto.Thinking{Type: "disabled"},
		},
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "claude-3-7-sonnet-thinking",
		},
	}

	mustApplyReasoningModelSuffix(t, info, info.Request)
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, "enabled", info.ReasoningConversion.Mode)
	assert.Nil(t, info.Request.(*dto.ClaudeRequest).Thinking)
	diagnostics := info.ConversionDiagnostics()
	require.NotEmpty(t, diagnostics)
	assert.Equal(t, "model_modifier_overrode_request", diagnostics[0].Code)
}

func TestApplyReasoningModelSuffixGeminiNoThinkingWhenAdapterEnabled(t *testing.T) {
	settings := model_setting.GetGeminiSettings()
	original := settings.ThinkingAdapterEnabled
	t.Cleanup(func() { settings.ThinkingAdapterEnabled = original })
	settings.ThinkingAdapterEnabled = true

	info := &relaycommon.RelayInfo{
		OriginModelName: "gemini-2.5-flash-nothinking",
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gemini-2.5-flash-nothinking",
		},
	}

	mustApplyReasoningModelSuffix(t, info)
	assert.Equal(t, "gemini-2.5-flash", info.UpstreamModelName)
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, "disabled", info.ReasoningConversion.Mode)
	assert.Equal(t, "none", info.ReasoningConversion.Effort)
}

func TestApplyReasoningModelSuffixPreservesEffortTailModelID(t *testing.T) {
	info := &relaycommon.RelayInfo{
		OriginModelName: "qwen-max",
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "qwen-max",
		},
	}

	mustApplyReasoningModelSuffix(t, info)
	assert.Equal(t, "qwen-max", info.UpstreamModelName)
	assert.Nil(t, info.ReasoningConversion)
}

func TestApplyReasoningModelSuffixLeavesDeepSeekV4SuffixForAdaptor(t *testing.T) {
	info := &relaycommon.RelayInfo{
		OriginModelName: "deepseek-v4-chat-max",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeDeepSeek,
			UpstreamModelName: "deepseek-v4-chat-max",
		},
	}

	mustApplyReasoningModelSuffix(t, info)
	assert.Equal(t, "deepseek-v4-chat-max", info.UpstreamModelName)
	assert.Nil(t, info.ReasoningConversion)
}

func TestApplyReasoningModelSuffixLeavesVolcengineDeepSeekThinkingForAdaptor(t *testing.T) {
	info := &relaycommon.RelayInfo{
		OriginModelName: "deepseek-r1-thinking",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeVolcEngine,
			UpstreamModelName: "deepseek-r1-thinking",
		},
	}

	mustApplyReasoningModelSuffix(t, info)
	assert.Equal(t, "deepseek-r1-thinking", info.UpstreamModelName)
	assert.Nil(t, info.ReasoningConversion)
}

func TestApplyReasoningModelSuffixStillParsesOpenAIEffortTail(t *testing.T) {
	info := &relaycommon.RelayInfo{
		OriginModelName: "gpt-5.1-high",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			UpstreamModelName: "gpt-5.1-high",
		},
	}

	mustApplyReasoningModelSuffix(t, info)
	assert.Equal(t, "gpt-5.1", info.UpstreamModelName)
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, "enabled", info.ReasoningConversion.Mode)
	assert.Equal(t, "high", info.ReasoningConversion.Effort)
}

func TestApplyReasoningModelSuffixLeavesUnknownOpenRouterThinkingModel(t *testing.T) {
	openRouter := &relaycommon.RelayInfo{
		OriginModelName: "some-model-thinking",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenRouter,
			UpstreamModelName: "some-model-thinking",
		},
	}
	mustApplyReasoningModelSuffix(t, openRouter)
	assert.Equal(t, "some-model-thinking", openRouter.UpstreamModelName)
	assert.Nil(t, openRouter.ReasoningConversion)
}

func TestApplyReasoningModelSuffixLeavesVersionedQwenMaxUntouched(t *testing.T) {
	info := &relaycommon.RelayInfo{
		OriginModelName: "qwen3.8-max",
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "qwen3.8-max",
		},
	}

	mustApplyReasoningModelSuffix(t, info)
	assert.Equal(t, "qwen3.8-max", info.UpstreamModelName)
	assert.Empty(t, info.BillingModelName)
	assert.Nil(t, info.ReasoningConversion)
}

func TestApplyReasoningModelSuffixTreatsCloudflareAtAsModelName(t *testing.T) {
	const model = "@cf/meta/llama-3.1-8b-instruct"
	info := &relaycommon.RelayInfo{
		OriginModelName: model,
		ChannelMeta:     &relaycommon.ChannelMeta{UpstreamModelName: model},
	}

	mustApplyReasoningModelSuffix(t, info)
	assert.Equal(t, model, info.UpstreamModelName)
	assert.Nil(t, info.ReasoningConversion)
}

func TestApplyReasoningModelSuffixAppliesExplicitModifierChain(t *testing.T) {
	temperature := 0.9
	topP := 1.0
	request := &dto.GeneralOpenAIRequest{
		Model:           "qwen3.8-max@thinking:on@effort:high@temperature:0.2@topp:0.8",
		ReasoningEffort: "low",
		Temperature:     &temperature,
		TopP:            &topP,
	}
	info := &relaycommon.RelayInfo{
		OriginModelName: request.Model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: request.Model,
		},
	}

	mustApplyReasoningModelSuffix(t, info, request)
	assert.Equal(t, "qwen3.8-max", info.UpstreamModelName)
	assert.Empty(t, info.BillingModelName)
	assert.Equal(t, "qwen3.8-max", request.Model)
	assert.Equal(t, 0.2, *request.Temperature)
	assert.Equal(t, 0.8, *request.TopP)
	assert.Equal(t, "high", request.ReasoningEffort)
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, "enabled", info.ReasoningConversion.Mode)
	assert.Equal(t, "high", info.ReasoningConversion.Effort)
	assert.Contains(t, info.ConversionDiagnostics(), types.ConversionDiagnostic{
		Code:     "model_modifier_overrode_request",
		Path:     "model.@temperature",
		Message:  "model temperature modifier overrides request temperature 0.9",
		Severity: types.ConversionDiagnosticWarning,
	})
}

func TestApplyReasoningModelSuffixRejectsUnknownModifierKey(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{Model: "m@thinkin:on"}
	info := &relaycommon.RelayInfo{
		OriginModelName: request.Model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: request.Model,
		},
	}

	err := ApplyReasoningModelSuffix(nil, info, request)
	require.Error(t, err)
	assert.True(t, kitreasoning.IsClientError(err))
	assert.Contains(t, err.Error(), `unsupported model modifier "thinkin"`)
	assert.Contains(t, err.Error(), "Models that skip thinking suffix processing")
	assert.Contains(t, err.Error(), "re:")
	assert.Equal(t, "m@thinkin:on", info.UpstreamModelName)
	assert.Nil(t, info.ReasoningConversion)
}

func TestApplyReasoningModelSuffixThinkingOnOnly(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{Model: "qwen3.8-max@thinking:on"}
	info := &relaycommon.RelayInfo{
		OriginModelName: request.Model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: request.Model,
		},
	}

	mustApplyReasoningModelSuffix(t, info, request)
	assert.Equal(t, "qwen3.8-max", info.UpstreamModelName)
	assert.Equal(t, "", request.ReasoningEffort)
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, "enabled", info.ReasoningConversion.Mode)
	assert.Equal(t, "", info.ReasoningConversion.Effort)
}

func TestApplyReasoningModelSuffixThinkingOff(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{Model: "qwen3.8-max@thinking:off"}
	info := &relaycommon.RelayInfo{
		OriginModelName: request.Model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: request.Model,
		},
	}

	mustApplyReasoningModelSuffix(t, info, request)
	assert.Equal(t, "none", request.ReasoningEffort)
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, "disabled", info.ReasoningConversion.Mode)
	assert.Equal(t, "none", info.ReasoningConversion.Effort)
}

func TestApplyReasoningModelSuffixThinkingLegacyValuesRejected(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{Model: "qwen3.8-max@thinking:enabled"}
	info := &relaycommon.RelayInfo{
		OriginModelName: request.Model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: request.Model,
		},
	}

	err := ApplyReasoningModelSuffix(nil, info, request)
	require.Error(t, err)
	assert.True(t, kitreasoning.IsClientError(err))
	assert.Contains(t, err.Error(), `invalid thinking modifier value "enabled"`)
	assert.Contains(t, err.Error(), "Models that skip thinking suffix processing")
	assert.Equal(t, "qwen3.8-max@thinking:enabled", info.UpstreamModelName)
	assert.Equal(t, "qwen3.8-max@thinking:enabled", request.Model)
	assert.Nil(t, info.ReasoningConversion)
	assert.Empty(t, info.ConversionDiagnostics())
}

func TestApplyReasoningModelSuffixDuplicateModifierLastWins(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{Model: "qwen3.8-max@thinking:on@thinking:off"}
	info := &relaycommon.RelayInfo{
		OriginModelName: request.Model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: request.Model,
		},
	}

	mustApplyReasoningModelSuffix(t, info, request)
	assert.Equal(t, "qwen3.8-max", info.UpstreamModelName)
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, "disabled", info.ReasoningConversion.Mode)
	assert.Contains(t, info.ConversionDiagnostics(), types.ConversionDiagnostic{
		Code:     "duplicate_model_modifier",
		Path:     "model.@thinking",
		Message:  "model modifier \"thinking\" is repeated; the rightmost value is used",
		Severity: types.ConversionDiagnosticWarning,
	})
}

func TestApplyReasoningModelSuffixExactExemptionKeepsOpaqueName(t *testing.T) {
	const model = "opaque@sha256:abc"
	settings := model_setting.GetGlobalSettings()
	original := append([]string(nil), settings.ThinkingModelBlacklist...)
	t.Cleanup(func() { settings.ThinkingModelBlacklist = original })
	settings.ThinkingModelBlacklist = append(original, model)

	request := &dto.GeneralOpenAIRequest{Model: model}
	info := &relaycommon.RelayInfo{
		OriginModelName: model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: model,
		},
	}

	mustApplyReasoningModelSuffix(t, info, request)
	assert.Equal(t, model, info.UpstreamModelName)
	assert.Equal(t, model, request.Model)
	assert.Nil(t, info.ReasoningConversion)
	assert.Empty(t, info.ConversionDiagnostics())
}

func TestApplyReasoningModelSuffixRegexExemptionKeepsOpaqueName(t *testing.T) {
	const model = "m@sha256:abc"
	settings := model_setting.GetGlobalSettings()
	original := append([]string(nil), settings.ThinkingModelBlacklist...)
	t.Cleanup(func() { settings.ThinkingModelBlacklist = original })
	settings.ThinkingModelBlacklist = append(original, "re:.*@sha256:.*")

	request := &dto.GeneralOpenAIRequest{Model: model}
	info := &relaycommon.RelayInfo{
		OriginModelName: model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: model,
		},
	}

	mustApplyReasoningModelSuffix(t, info, request)
	assert.Equal(t, model, info.UpstreamModelName)
	assert.Equal(t, model, request.Model)
	assert.Nil(t, info.ReasoningConversion)
	assert.Empty(t, info.ConversionDiagnostics())
}

func TestApplyReasoningModelSuffixEffortNoneDisables(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{Model: "qwen3.8-max@effort:none"}
	info := &relaycommon.RelayInfo{
		OriginModelName: request.Model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: request.Model,
		},
	}

	mustApplyReasoningModelSuffix(t, info, request)
	assert.Equal(t, "none", request.ReasoningEffort)
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, "disabled", info.ReasoningConversion.Mode)
	assert.Equal(t, "none", info.ReasoningConversion.Effort)
}

func TestApplyReasoningModelSuffixPassThroughKeepsModifierBodyVerbatim(t *testing.T) {
	settings := model_setting.GetGlobalSettings()
	original := settings.PassThroughRequestEnabled
	t.Cleanup(func() { settings.PassThroughRequestEnabled = original })
	settings.PassThroughRequestEnabled = true

	gin.SetMode(gin.TestMode)
	const model = "qwen3.8-max@thinking:on@effort:high@temperature:0.2@topp:0.8"
	body := `{"model":"` + model + `","messages":[],"vendor_extension":{"keep":true}}`
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	request := &dto.GeneralOpenAIRequest{Model: model}
	info := &relaycommon.RelayInfo{
		OriginModelName: model,
		Request:         request,
		RelayFormat:     types.RelayFormatOpenAI,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: model,
		},
	}

	require.NoError(t, ApplyReasoningModelSuffix(c, info, request))
	assert.Equal(t, model, info.UpstreamModelName)
	assert.Equal(t, model, request.Model)
	assert.Nil(t, info.ReasoningConversion)
	assert.Empty(t, info.ConversionDiagnostics())
	storage, err := common.GetBodyStorage(c)
	require.NoError(t, err)
	got, err := storage.Bytes()
	require.NoError(t, err)
	assert.Equal(t, body, string(got))
}

func TestApplyReasoningModelSuffixChannelPassThroughKeepsModifierBodyVerbatim(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const model = "qwen3.8-max@thinking:on"
	body := `{"model":"` + model + `","messages":[]}`
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	request := &dto.GeneralOpenAIRequest{Model: model}
	info := &relaycommon.RelayInfo{
		OriginModelName: model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: model,
			ChannelSetting:    dto.ChannelSettings{PassThroughBodyEnabled: true},
		},
	}

	require.NoError(t, ApplyReasoningModelSuffix(c, info, request))
	assert.Equal(t, model, info.UpstreamModelName)
	assert.Nil(t, info.ReasoningConversion)
	storage, err := common.GetBodyStorage(c)
	require.NoError(t, err)
	got, err := storage.Bytes()
	require.NoError(t, err)
	assert.Equal(t, body, string(got))
}

func TestApplyReasoningModelSuffixPassThroughAllowsUnknownModifier(t *testing.T) {
	settings := model_setting.GetGlobalSettings()
	original := settings.PassThroughRequestEnabled
	t.Cleanup(func() { settings.PassThroughRequestEnabled = original })
	settings.PassThroughRequestEnabled = true

	const model = "m@sha256:abc"
	request := &dto.GeneralOpenAIRequest{Model: model}
	info := &relaycommon.RelayInfo{
		OriginModelName: model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: model,
		},
	}

	mustApplyReasoningModelSuffix(t, info, request)
	assert.Equal(t, model, info.UpstreamModelName)
	assert.Nil(t, info.ReasoningConversion)
}

func TestApplyReasoningModelSuffixAppliesModifiersWhenPassThroughOff(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{Model: "qwen3.8-max@thinking:on@effort:high"}
	info := &relaycommon.RelayInfo{
		OriginModelName: request.Model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: request.Model,
		},
	}

	mustApplyReasoningModelSuffix(t, info, request)
	assert.Equal(t, "qwen3.8-max", info.UpstreamModelName)
	assert.Equal(t, "high", request.ReasoningEffort)
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, "enabled", info.ReasoningConversion.Mode)
}

func TestApplyReasoningModelSuffixThinkingMinusOnePassthrough(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{Model: "m@thinking:-1"}
	info := &relaycommon.RelayInfo{
		OriginModelName: request.Model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: request.Model,
		},
	}

	require.NotPanics(t, func() {
		mustApplyReasoningModelSuffix(t, info, request)
	})
	assert.Equal(t, "m", info.UpstreamModelName)
	require.NotNil(t, info.ReasoningConversion)
	require.NotNil(t, info.ReasoningConversion.BudgetTokens)
	assert.Equal(t, -1, *info.ReasoningConversion.BudgetTokens)
	require.NotEmpty(t, request.Reasoning)
	assert.Equal(t, float64(-1), gjson.GetBytes(request.Reasoning, "max_tokens").Num)
}

func TestApplyReasoningModelSuffixPreservesGpt51CodexMax(t *testing.T) {
	info := &relaycommon.RelayInfo{
		OriginModelName: "gpt-5.1-codex-max",
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gpt-5.1-codex-max",
		},
	}

	mustApplyReasoningModelSuffix(t, info)
	assert.Equal(t, "gpt-5.1-codex-max", info.UpstreamModelName)
	assert.Nil(t, info.ReasoningConversion)
	assert.Equal(t, "gpt-5.1-codex-max", hostreasoning.BaseModelName("gpt-5.1-codex-max"))
}

// newVirtualModelReasoningTestContext 构造带候选推理强度上下文键的测试上下文喵。
// 输入：测试对象与候选等级字符串（空串表示候选没有配置覆盖）喵。
// 输出：可直接传给 ApplyReasoningModelSuffix 的 Gin 上下文喵。
func newVirtualModelReasoningTestContext(t *testing.T, candidateEffort string) *gin.Context {
	t.Helper()
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelReasoningEffort, candidateEffort)
	return ctx
}

func TestApplyReasoningModelSuffixCandidateEffortOverridesRequestAndSuffix(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{Model: "qwen3.8-max@effort:low", ReasoningEffort: "medium"}
	info := &relaycommon.RelayInfo{
		OriginModelName: request.Model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: request.Model,
		},
	}
	ctx := newVirtualModelReasoningTestContext(t, "xhigh")

	require.NoError(t, ApplyReasoningModelSuffix(ctx, info, request))
	// 候选等级优先于模型名后缀与请求字段，最终写进出站 DTO 的等级必须是候选配置喵。
	assert.Equal(t, "xhigh", request.ReasoningEffort)
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, "enabled", info.ReasoningConversion.Mode)
	assert.Equal(t, "xhigh", info.ReasoningConversion.Effort)
}

func TestApplyReasoningModelSuffixCandidateEffortAppliesWithoutSuffix(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{Model: "qwen3.8-max"}
	info := &relaycommon.RelayInfo{
		OriginModelName: request.Model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: request.Model,
		},
	}
	ctx := newVirtualModelReasoningTestContext(t, "low")

	require.NoError(t, ApplyReasoningModelSuffix(ctx, info, request))
	// 模型名没有任何推理后缀时，候选等级同样要生效喵。
	assert.Equal(t, "low", request.ReasoningEffort)
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, "enabled", info.ReasoningConversion.Mode)
}

func TestApplyReasoningModelSuffixCandidateEffortKeepsRequestSummaryVisibility(t *testing.T) {
	request := &dto.ClaudeRequest{Model: "claude-3-7-sonnet", Thinking: &dto.Thinking{Type: "enabled", BudgetTokens: new(int)}}
	*request.Thinking.BudgetTokens = 2048
	request.Thinking.Display = "omitted"
	info := &relaycommon.RelayInfo{
		OriginModelName: request.Model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: request.Model,
		},
	}
	ctx := newVirtualModelReasoningTestContext(t, "high")

	require.NoError(t, ApplyReasoningModelSuffix(ctx, info, request))
	require.NotNil(t, info.ReasoningConversion)
	assert.Equal(t, "high", info.ReasoningConversion.Effort)
	// 摘要可见性来自请求本身，候选覆盖只改强度，不能把「不返回思考摘要」改成返回喵。
	require.NotNil(t, info.ReasoningConversion.IncludeThoughts)
	assert.False(t, *info.ReasoningConversion.IncludeThoughts)
}

func TestApplyReasoningModelSuffixCandidateEffortSkipsWhenRequestDisablesThinking(t *testing.T) {
	testCases := []struct {
		name string
		// request 是本次请求体，关闭表达各不相同喵。
		request *dto.GeneralOpenAIRequest
		// expectedReasoning 是请求体里 reasoning 字段的原文，必须保持不变喵。
		expectedReasoning string
		// expectedReasoningEffort 是请求体里 reasoning_effort 的原文，必须保持不变喵。
		expectedReasoningEffort string
	}{
		{name: "reasoning_effort_none", request: &dto.GeneralOpenAIRequest{Model: "qwen3.8-max", ReasoningEffort: "none"}, expectedReasoning: "", expectedReasoningEffort: "none"},
		{name: "reasoning_enabled_false", request: &dto.GeneralOpenAIRequest{Model: "qwen3.8-max", Reasoning: []byte(`{"enabled":false}`)}, expectedReasoning: `{"enabled":false}`},
		{name: "reasoning_max_tokens_zero", request: &dto.GeneralOpenAIRequest{Model: "qwen3.8-max", Reasoning: []byte(`{"max_tokens":0}`)}, expectedReasoning: `{"max_tokens":0}`},
		// 厂商扩展字段的关闭表达同样必须被尊重，候选等级不得把已关闭的思考重新打开喵。
		{name: "enable_thinking_false", request: &dto.GeneralOpenAIRequest{Model: "qwen3.8-max", EnableThinking: []byte(`false`)}},
		{name: "chat_template_kwargs_disabled", request: &dto.GeneralOpenAIRequest{Model: "qwen3.8-max", ChatTemplateKwargs: []byte(`{"enable_thinking":false}`)}},
		{name: "think_false", request: &dto.GeneralOpenAIRequest{Model: "qwen3.8-max", Think: []byte(`false`)}},
		{name: "thinking_type_disabled", request: &dto.GeneralOpenAIRequest{Model: "qwen3.8-max", THINKING: []byte(`{"type":"disabled"}`)}},
		{name: "thinking_budget_zero", request: &dto.GeneralOpenAIRequest{Model: "qwen3.8-max", ThinkingBudget: []byte(`0`)}},
		{name: "thinking_token_budget_zero", request: &dto.GeneralOpenAIRequest{Model: "qwen3.8-max", ThinkingTokenBudget: []byte(`0`)}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{
				OriginModelName: testCase.request.Model,
				Request:         testCase.request,
				ChannelMeta: &relaycommon.ChannelMeta{
					UpstreamModelName: testCase.request.Model,
				},
			}
			ctx := newVirtualModelReasoningTestContext(t, "max")

			require.NoError(t, ApplyReasoningModelSuffix(ctx, info, testCase.request))
			// 请求明确关闭思考时尊重请求，候选等级与后缀都不干预，请求里的推理字段必须原样保留喵。
			assert.Equal(t, testCase.expectedReasoningEffort, testCase.request.ReasoningEffort)
			assert.Equal(t, testCase.expectedReasoning, string(testCase.request.Reasoning))
			assert.Nil(t, info.ReasoningConversion)
		})
	}
}

func TestApplyReasoningModelSuffixCandidateEffortIgnoresInvalidValue(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{Model: "qwen3.8-max"}
	info := &relaycommon.RelayInfo{
		OriginModelName: request.Model,
		Request:         request,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: request.Model,
		},
	}
	ctx := newVirtualModelReasoningTestContext(t, "turbo")

	require.NoError(t, ApplyReasoningModelSuffix(ctx, info, request))
	// 非法等级不能让请求失败，也不能改写请求里的推理强度喵。
	assert.Empty(t, request.ReasoningEffort)
	assert.Nil(t, info.ReasoningConversion)
}
