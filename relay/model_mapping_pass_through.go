package relay

import (
	"io"
	"strings"

	"github.com/QuantumNous/new-api/common"
	// constant 提供虚拟模型候选推理强度的上下文键名喵。
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	// reasoning 提供等级解析，用于在改写前拒绝非法等级喵。
	"github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/sjson"
)

func prepareMappedPassThroughBody(
	c *gin.Context,
	storage common.BodyStorage,
	info *relaycommon.RelayInfo,
	applyCacheControl bool,
) (io.Reader, io.Closer, error) {
	// 候选级推理强度：虚拟模型请求在候选激活时写入该键，非空时即使不改模型名也要改写请求体喵。
	candidateReasoningEffort := ""
	if c != nil {
		candidateReasoningEffort = common.GetContextKeyString(c, constant.ContextKeyVirtualModelReasoningEffort)
	}
	shouldMapModel := info != nil &&
		info.ChannelMeta != nil &&
		info.OriginModelName != "" &&
		info.UpstreamModelName != "" &&
		info.UpstreamModelName != info.OriginModelName &&
		c != nil &&
		strings.HasPrefix(strings.ToLower(c.GetHeader("Content-Type")), "application/json")
	// 只有候选配置了推理强度时才需要额外改写请求体喵。
	// 喵~防御：info 为空时没有协议与上游模型信息，跳过覆盖，避免空指针喵。
	shouldOverrideReasoningEffort := strings.TrimSpace(candidateReasoningEffort) != "" && c != nil && info != nil &&
		strings.HasPrefix(strings.ToLower(c.GetHeader("Content-Type")), "application/json")
	if !shouldMapModel && !shouldOverrideReasoningEffort && !(applyCacheControl && shouldApplyClaudeCacheControl(info)) {
		return common.NewReplayableBodyReader(storage), nil, nil
	}

	jsonData, err := storage.Bytes()
	if err != nil {
		return nil, nil, err
	}
	if shouldMapModel {
		jsonData, err = sjson.SetBytes(jsonData, "model", info.UpstreamModelName)
		if err != nil {
			return nil, nil, err
		}
	}
	// 模型映射完成后再做候选推理强度覆盖，让候选设置优先于模型名后缀、请求字段喵。
	if shouldOverrideReasoningEffort {
		parsedEffort, effortError := reasoning.ParseEffort(candidateReasoningEffort)
		// 喵~防御：等级非法或为 none 时不覆盖，保持请求体原样喵。
		if effortError == nil && parsedEffort != "" && parsedEffort != reasoning.EffortNone {
			// 协议取本次请求的最终格式，模型取上游真实模型名，预算百分比取渠道的思考适配配置喵。
			overriddenBody, overridden := relaycommon.ApplyVirtualModelReasoningEffortToJSON(
				jsonData,
				info.GetFinalRequestRelayFormat(),
				info.UpstreamModelName,
				parsedEffort,
				info.ConvOptions().Claude.ThinkingAdapterBudgetTokensPercentage,
			)
			// 喵~防御：改写失败时保持原请求体，绝不下发半成品喵。
			if overridden {
				jsonData = overriddenBody
			}
		}
	}
	if applyCacheControl {
		jsonData, err = applyClaudeCacheControl(info, jsonData)
		if err != nil {
			return nil, nil, err
		}
	}
	return relaycommon.NewOutboundJSONBody(jsonData)
}
