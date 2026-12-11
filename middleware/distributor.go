package middleware

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	virtualmodelservice "github.com/QuantumNous/new-api/service/virtualmodel"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/virtual_model_setting"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type ModelRequest struct {
	Model string `json:"model"`
	Group string `json:"group,omitempty"`
}

func Distribute() func(c *gin.Context) {
	return func(c *gin.Context) {
		var channel *model.Channel
		selectedModel := ""
		constraints := service.GetChannelConstraints(c)
		constraints.AddFilter(taskdto.ChannelFilter{
			Kind:        taskdto.FilterRequestPath,
			RequestPath: c.Request.URL.Path,
		})
		service.AppendTaskPluginIdentityFilter(c, c.GetString("expected_task_plugin_key"))
		modelRequest, shouldSelectChannel, err := getModelRequest(c)
		if err != nil {
			abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
			return
		}
		// 回环自递归拦截：本实例发出的回环请求若再次命中 user/ 或 virtual/ 命名空间，极可能构成无限递归风暴，
		// 在预扣与转发前直接拒绝；再入的是普通模型则视为「导入本实例模型单跳即终止」的合法调用，放行正常服务喵。
		if shouldRejectSelfRecursionLoop(c, modelRequest.Model) {
			logger.LogWarn(c.Request.Context(), fmt.Sprintf("request loop detected (self-recursion), guard=%s model=%s remote=%s", loopGuardValueOf(c), modelRequest.Model, c.ClientIP()))
			abortWithOpenAiMessage(c, http.StatusTooManyRequests, "request loop detected", types.ErrorCode("request_loop_detected"))
			return
		}
		// 虚拟模型请求（virtual/ 命名空间）：进入独立执行链管理候选/失败重试/计费，多数情况在内部完成路由喵。
		if shouldSelectChannel && isVirtualModelRequest(modelRequest.Model) {
			// 喵~防御：聚合刷写必须注册在 handleVirtualModelRequest 之前，才能连带覆盖它内部 panic 的展开路径；
			// defer 后进先出，因此它实际在 ExitVirtualModelInflight 之后执行，不把刷写耗时算进活跃请求喵。
			defer flushVirtualModelProbeAggregate(c)
			handled := handleVirtualModelRequest(c, modelRequest)
			// 活跃请求退出：请求链完成（含 custom 候选同步结束）后统一清理注册表喵。
			if executionState, foundState := getVirtualModelExecutionState(c); foundState && executionState.inflightRequestID != "" {
				defer ExitVirtualModelInflight(int64(executionState.virtualModelID), executionState.inflightRequestID)
			}
			if !handled {
				return
			}
			// 虚拟模型 user/xxx 内部候选：首候选指向 user/xxx 时走透传链执行（含上游失败按规则推进出的后续 user/ 候选），
			// 返回 false 表示已被透传收尾（请求终结），返回 true 表示已落到普通内部候选，继续走下方普通 channel 选择喵。
			if shouldSelectChannel && isUserUpstreamModelRequest(modelRequest.Model) {
				if !driveActivatedUserUpstreamCandidates(c, modelRequest) {
					return
				}
			}
		}
		// 用户上游模型直接调用：注入 relay 后继续，否则终止喵。
		if shouldSelectChannel && isUserUpstreamModelRequest(modelRequest.Model) {
			if !handleUserUpstreamModelRequest(c, modelRequest) {
				if !IsUpstreamModelRelayRequest(c) {
					return
				}
			}
		}
		// 自定义上游已注入临时渠道：跳过普通渠道选择，注册退款兜底后直接进入 relay 路由 handler 喵。
		if IsUpstreamModelRelayRequest(c) {
			// 注册兜底退款：c.Next()（relay 执行）完成后仍未结算时退还预扣，避免异常路径锁定额度喵。
			if relayCtx := getUserUpstreamModelRelayContext(c); relayCtx != nil && relayCtx.preConsumedCents > 0 {
				defer func() {
					if !relayCtx.settled {
						if refundError := model.AdjustUserUpstreamModelCharge(relayCtx.upstreamModel.ID, relayCtx.ownerUserID, -relayCtx.preConsumedCents, relayCtx.isShared); refundError != nil {
							common.SysError("user upstream model relay refund guard failed: " + refundError.Error())
						}
						relayCtx.settled = true
					}
				}()
			}
			common.SetContextKey(c, constant.ContextKeyRequestStartTime, time.Now())
			if shouldSelectChannel {
				common.SetContextKey(c, constant.ContextKeySelectedModel, selectedModel)
			}
			c.Next()
			// relay 请求链执行完成：退出自定义上游活跃计数（handle 阶段注册）喵。
			if relayCtx := getUserUpstreamModelRelayContext(c); relayCtx != nil && relayCtx.upstreamModel != nil {
				ExitUpstreamModelInflight(relayCtx.upstreamModel.ID, relayCtx.isShared)
			}
			// relay 链已结束：释放硬超时取消函数，避免请求级定时器悬挂到 600s 才释放喵。
			if relayCtx := getUserUpstreamModelRelayContext(c); relayCtx != nil && relayCtx.requestCancelFunc != nil {
				relayCtx.requestCancelFunc()
			}
			return
		}
		// 渠道固定（pin）机制（上游引入）：token 指定渠道 / 任务来源等统一经 constraints.ResolvedPin() 解析，命中即用该渠道喵。
		if pin, found, overridden := constraints.ResolvedPin(); found {
			for _, lost := range overridden {
				logger.LogWarn(c, fmt.Sprintf(
					"channel pin overridden: winning_source=%s winning_channel_id=%d overridden_source=%s overridden_channel_id=%d",
					pin.Source, pin.ChannelId, lost.Source, lost.ChannelId,
				))
			}
			channel, err = model.CacheGetChannel(pin.ChannelId)
			if err != nil {
				if pin.Source == taskdto.PinSourceOriginTask {
					abortWithOpenAiMessage(c, http.StatusBadRequest, "origin_task_channel_disabled", types.ErrorCode("origin_task_channel_disabled"))
				} else {
					abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidChannelId))
				}
				return
			}
			if channel.Status != common.ChannelStatusEnabled {
				if pin.Source == taskdto.PinSourceOriginTask {
					abortWithOpenAiMessage(c, http.StatusBadRequest, "origin_task_channel_disabled", types.ErrorCode("origin_task_channel_disabled"))
				} else {
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorChannelDisabled))
				}
				return
			}
			if ok, kind := model.ChannelSatisfiesFilters(channel, modelRequest.Model, constraints.Filters); !ok {
				if kind == taskdto.FilterTaskPluginIdentity {
					logTaskPluginChannelDecision(c, channel, modelRequest.Model, "channel_rejected", "identity_mismatch")
				}
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorNoAvailableChannel, map[string]any{"Group": common.GetContextKeyString(c, constant.ContextKeyUsingGroup), "Model": modelRequest.Model}), types.ErrorCode(kind))
				return
			}
		} else {
			// Select a channel for the user
			// check token model mapping
			modelLimitEnable := common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled)
			if modelLimitEnable {
				s, ok := common.GetContextKey(c, constant.ContextKeyTokenModelLimit)
				if !ok {
					// token model limit is empty, all models are not allowed
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenNoModelAccess))
					return
				}
				var tokenModelLimit map[string]bool
				tokenModelLimit, ok = s.(map[string]bool)
				if !ok {
					tokenModelLimit = map[string]bool{}
				}
				if !tokenModelLimitAllows(tokenModelLimit, modelRequest.Model) {
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenModelForbidden, map[string]any{"Model": modelRequest.Model}))
					return
				}
			}

			selectedModel = modelRequest.Model
			if shouldSelectChannel {
				if modelRequest.Model == "" {
					abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorModelNameRequired))
					return
				}
				var selectGroup string
				usingGroup := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
				if strings.HasPrefix(c.Request.URL.Path, "/pg/") && modelRequest.Group != "" {
					if !service.GetRequestUserGroupAccess(c).Allows(modelRequest.Group) && modelRequest.Group != usingGroup {
						abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorGroupAccessDenied))
						return
					}
					usingGroup = modelRequest.Group
					common.SetContextKey(c, constant.ContextKeyUsingGroup, usingGroup)
				}

				if preferredChannelID, found := service.GetPreferredChannelByAffinity(c, modelRequest.Model, usingGroup); found {
					affinityUsable := false
					affinityModel := modelRequest.Model
					preferred, err := model.CacheGetChannel(preferredChannelID)
					affinitySatisfied := false
					if err == nil && preferred != nil && preferred.Status == common.ChannelStatusEnabled {
						affinitySatisfied, _ = model.ChannelSatisfiesFilters(preferred, modelRequest.Model, constraints.Filters)
						affinitySatisfied = affinitySatisfied && channelSupportsRequestPath(preferred, canonicalRelayPath(c.Request.URL.Path), affinityModel)
					}
					if affinitySatisfied {
						if usingGroup == "auto" {
							userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
							autoGroups := service.GetRequestAutoGroups(c, userGroup)
							for _, g := range autoGroups {
								if model.IsChannelEnabledForGroupModel(g, affinityModel, preferred.Id) {
									selectGroup = g
									common.SetContextKey(c, constant.ContextKeyAutoGroup, g)
									channel = preferred
									affinityUsable = true
									service.MarkChannelAffinityUsed(c, g, preferred.Id)
									break
								}
							}
						} else if model.IsChannelEnabledForGroupModel(usingGroup, modelRequest.Model, preferred.Id) {
							channel = preferred
							selectGroup = usingGroup
							affinityUsable = true
							service.MarkChannelAffinityUsed(c, usingGroup, preferred.Id)
						}
					}
					if !affinityUsable && !service.ShouldKeepChannelAffinityOnChannelDisabled() {
						service.ClearCurrentChannelAffinityCache(c)
					}
				}

				if channel == nil {
					retryParam := &service.RetryParam{
						Ctx:         c,
						ModelName:   modelRequest.Model,
						TokenGroup:  usingGroup,
						RequestPath: canonicalRelayPath(c.Request.URL.Path),
						Retry:       common.GetPointer(0),
					}
					channel, selectGroup, err = service.CacheGetRandomSatisfiedChannel(retryParam)
					if retryParam.SelectedModel != "" {
						selectedModel = retryParam.SelectedModel
					}
					if err != nil {
						showGroup := usingGroup
						if usingGroup == "auto" {
							showGroup = fmt.Sprintf("auto(%s)", selectGroup)
						}
						message := i18n.T(c, i18n.MsgDistributorGetChannelFailed, map[string]any{"Group": showGroup, "Model": modelRequest.Model, "Error": err.Error()})
						// 如果错误，但是渠道不为空，说明是数据库一致性问题
						//if channel != nil {
						//	common.SysError(fmt.Sprintf("渠道不存在：%d", channel.Id))
						//	message = "数据库一致性已被破坏，请联系管理员"
						//}
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, message, types.ErrorCodeModelNotFound)
						return
					}
					if channel == nil {
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, noAvailableChannelMessage(c, usingGroup, modelRequest.Model), types.ErrorCodeModelNotFound)
						return
					}
				}
				common.SetContextKey(c, constant.ContextKeySelectedModel, selectedModel)
			}
		}
		if channel != nil {
			if ok, kind := model.ChannelSatisfiesFilters(channel, modelRequest.Model, constraints.Filters); !ok {
				if kind == taskdto.FilterTaskPluginIdentity {
					logTaskPluginChannelDecision(c, channel, modelRequest.Model, "channel_rejected", "identity_mismatch")
				}
				abortWithOpenAiMessage(c, http.StatusServiceUnavailable, noAvailableChannelMessage(c, common.GetContextKeyString(c, constant.ContextKeyUsingGroup), modelRequest.Model), types.ErrorCodeModelNotFound)
				return
			}
		}
		common.SetContextKey(c, constant.ContextKeyRequestStartTime, time.Now())
		// 内部模型活跃请求计数：virtual/ 与 user/ 命名空间已单独计数，这里只统计普通内部模型喵。
		// 虚拟模型内部候选会把 modelRequest.Model 改写为真实模型名，因此同样计入对应内部模型的活跃请求喵。
		relayModelName := strings.TrimSpace(modelRequest.Model)
		if shouldSelectChannel && relayModelName != "" && !isVirtualModelRequest(relayModelName) && !isUserUpstreamModelRequest(relayModelName) {
			EnterInternalModelInflight(relayModelName)
			defer ExitInternalModelInflight(relayModelName)
		}
		SetupContextForSelectedChannel(c, channel, modelRequest.Model)
		if shouldSelectChannel {
			common.SetContextKey(c, constant.ContextKeySelectedModel, selectedModel)
		}
		c.Next()
		if channel != nil && c.Writer != nil && c.Writer.Status() < http.StatusBadRequest {
			service.RecordChannelAffinity(c, channel.Id)
		}
	}
}

// isVirtualModelRequest 判断请求模型是否进入独立虚拟模型命名空间喵。
func isVirtualModelRequest(modelName string) bool {
	return strings.HasPrefix(strings.TrimSpace(modelName), "virtual/")
}

// shouldRejectSelfRecursionLoop 判断一次携带本实例回环标记的再入请求是否构成真实递归风暴喵。
// 只有再入模型仍是 user/ 或 virtual/（具备继续向本实例转发的可能）才需要拦截；
// 再入的是普通模型（导入本实例站点模型、单跳即终止）时放行，避免误伤合法的同实例共享/引用喵。
func shouldRejectSelfRecursionLoop(c *gin.Context, modelName string) bool {
	// 喵~防御：未携带本实例标记或缺少上下文时不拦截喵。
	if !isLoopGuardFromSelfRequest(c) {
		return false
	}
	return isVirtualModelRequest(modelName) || isUserUpstreamModelRequest(modelName)
}

// virtualModelExecutionState 保存单个请求不可变的候选、规则、冻结和原始 JSON 请求体喵。
// 主人注意：虚拟模型会保留原始请求体以便跨内部候选重写 model；请求体上限仍受全局 BodyStorage 限制喵。
type virtualModelExecutionState struct {
	virtualModelName                string
	virtualModelID                  int
	ownerUserID                     int
	executionSnapshot               *model.VirtualModelExecutionSnapshot
	manualFrozenCandidateIDs        map[int]bool
	automaticFreezeStatesByIdentity map[string]model.VirtualModelCustomFreezeState
	// internalFreezeStatesByCandidate 保存请求启动时观察到的内部候选自动冻结状态，成功清除时用其版本防并发喵。
	internalFreezeStatesByCandidate map[int]model.VirtualModelInternalFreezeState
	// ruleRetryCounts 记录失败规则对内部候选的重试次数，防止规则 retry 无限重放候选喵。
	ruleRetryCounts           map[int]int
	originalRequestBody       []byte
	modelRequest              *ModelRequest
	requestDeadline           time.Time
	loopEnabled               bool
	loopRoundsCompleted       int
	maximumLoopRounds         int
	currentCandidateIndex     int
	skippedCandidateIDs       map[int]bool
	candidateAttemptSequence  int    // 请求内已分配的候选尝试序号，单调递增，单位：次喵。
	currentCandidateAttemptID string // 当前已激活候选尝试的请求内唯一标识，未激活时为空喵。
	// startTime 虚拟模型请求的整体开始时间，用于整体状态检测延迟（含失败候选尝试）喵。
	startTime time.Time
	// currentCandidateStartedAt 当前激活候选的开始时间，用于候选级状态检测延迟喵。
	currentCandidateStartedAt time.Time
	// overallProbeRecorded 防止整体状态样本重复记录喵。
	overallProbeRecorded bool
	// attemptErrorBodyBytes 累计本次请求已留存的候选尝试错误正文字节数，受总预算约束喵。
	attemptErrorBodyBytes int
	// upstreamAttemptBudgetEnabled 标记本请求是否启用上游尝试预算喵。
	// 只有真实虚拟请求会打开它；零值状态（例如单元测试直接构造）保持既有不限次语义喵。
	upstreamAttemptBudgetEnabled bool
	// upstreamAttemptsRemaining 本次请求剩余可用的上游尝试次数，跨候选/规则重试/循环轮共享喵。
	// 每次真正进入上游分发前扣减，归零即停止继续重试，把"配置乘积"变成固定上限喵。
	upstreamAttemptsRemaining int
	// upstreamAttemptsUsed 本次请求已消耗的上游尝试次数，仅用于耗尽诊断日志喵。
	upstreamAttemptsUsed int
	// successExtras 最近一次成功调用的吞吐/TTFT 样本，供整体与候选探测记录填充 token 喵。
	successExtras perfmetrics.EntityProbeExtras
	// inflightRequestID 活跃请求注册表里的请求唯一标识，首个候选激活时登记喵。
	inflightRequestID string
	// fakeStreamEnabled 流转伪流开关：开启后上游流式全量缓存到 [DONE] 再一次性伪流发出喵。
	fakeStreamEnabled bool
	// streamCutAction 流转伪流断流时的处理措施，空表示跟随失败规则喵。
	streamCutAction model.VirtualModelFailureAction
	// streamCutRetries 流转伪流断流时对当前候选的重试次数喵。
	streamCutRetries int
	// streamCutRetryCounts 记录断流处理措施对候选的重试次数，防止断流 retry 无限重放喵。
	streamCutRetryCounts map[int]int
	// groupAccessSkippedCandidateIDs 记录因调用者失去分组权限而被摘除的内部候选喵。
	// 用途：整条候选链都是"分组无权被跳过"时，收尾要给「你没有访问该分组的权限」而不是笼统的模型不可用喵。
	groupAccessSkippedCandidateIDs map[int]bool
	// statsScope 标记统计口径来源：global_virtual 表示全局虚拟模型，空表示个人模型喵。
	statsScope string
	// statsModelName 是全局虚拟模型日志行使用的模型名（别名或 virtual/<名字>）喵。
	statsModelName string
	// statsLevel 是全局虚拟模型的统计级别：virtual 按虚拟模型本身，candidate 按命中候选喵。
	statsLevel model.VirtualModelStatsLevel
	// probeAggregate 累积本次请求的实体状态样本，在请求收尾一次性落库喵。
	// 不能让每个候选尝试各自 upsert：同一候选行的唯一索引会让并发请求串行化喵。
	probeAggregate virtualModelProbeAggregate
}

// virtualModelProbeFlushTimeout 是收尾批量写实体状态的超时时间喵。
// 取 30 秒与 SQLite 的 busy_timeout(30000) 对齐：收尾发生在响应字节已写出之后，
// 只占用连接回收时间、不拖慢客户端；比 30 秒更短会把"排队等写锁"误判成失败并丢样本喵。
const virtualModelProbeFlushTimeout = 30 * time.Second

// virtualModelProbeKey 是实体状态行的唯一标识喵。
type virtualModelProbeKey struct {
	scope    string
	entityID int64
}

// virtualModelProbeEntry 是同一实体在一批样本内的折合结果喵。
type virtualModelProbeEntry struct {
	virtualID        int64
	ownerUserID      int
	requestCount     int64
	successCount     int64
	lastAt           int64
	lastSuccess      bool
	lastLatencyMs    int64
	lastError        string
	hasFailure       bool
	lastFailureAt    int64
	lastFailureError string
}

// virtualModelProbeAggregate 把一次虚拟模型请求内的全部实体状态样本折合成一批喵。
// 折合口径与逐次调用 model.RecordEntityProbeCounted 完全等价：
// 计数累加，最近一次值取最后一条样本，失败信息只在失败样本上更新喵。
type virtualModelProbeAggregate struct {
	mu      sync.Mutex
	order   []virtualModelProbeKey
	entries map[virtualModelProbeKey]*virtualModelProbeEntry
	samples []perfmetrics.Sample
	flushed bool
}

// record 折合一条实体状态样本喵。
func (aggregate *virtualModelProbeAggregate) record(scope string, entityID int64, virtualID int64, ownerUserID int, now int64, success bool, latencyMs int64, lastError string) {
	aggregate.mu.Lock()
	if aggregate.flushed {
		aggregate.mu.Unlock()
		// 喵~防御：收尾之后仍有写入时退回逐条直写，宁可多一次写也不静默丢样本喵。
		_ = model.RecordEntityProbeCounted(scope, entityID, virtualID, ownerUserID, now, success, latencyMs, lastError)
		return
	}
	if aggregate.entries == nil {
		aggregate.entries = make(map[virtualModelProbeKey]*virtualModelProbeEntry, 4)
	}
	key := virtualModelProbeKey{scope: scope, entityID: entityID}
	entry, exists := aggregate.entries[key]
	if !exists {
		entry = &virtualModelProbeEntry{virtualID: virtualID, ownerUserID: ownerUserID}
		aggregate.entries[key] = entry
		aggregate.order = append(aggregate.order, key)
	}
	entry.requestCount++
	if success {
		entry.successCount++
	}
	entry.lastAt = now
	entry.lastSuccess = success
	entry.lastLatencyMs = latencyMs
	entry.lastError = lastError
	// 失败历史只在失败样本上更新，成功后保留上次失败信息喵。
	if !success {
		entry.hasFailure = true
		entry.lastFailureAt = now
		entry.lastFailureError = lastError
	}
	aggregate.mu.Unlock()
}

// recordSample 累积一条性能统计样本喵。
func (aggregate *virtualModelProbeAggregate) recordSample(sample perfmetrics.Sample) {
	aggregate.mu.Lock()
	if aggregate.flushed {
		aggregate.mu.Unlock()
		// 喵~防御：收尾之后仍有样本时直接走单条入口，避免丢失喵。
		perfmetrics.Record(sample)
		return
	}
	aggregate.samples = append(aggregate.samples, sample)
	aggregate.mu.Unlock()
}

// flush 把累积的样本与实体状态各写一次，并标记已收尾喵。
// 重复调用是幂等的：第二次起直接返回，不会重复累加计数喵。
func (aggregate *virtualModelProbeAggregate) flush() {
	aggregate.mu.Lock()
	if aggregate.flushed {
		aggregate.mu.Unlock()
		return
	}
	aggregate.flushed = true
	order := aggregate.order
	entries := aggregate.entries
	samples := aggregate.samples
	aggregate.order = nil
	aggregate.entries = nil
	aggregate.samples = nil
	aggregate.mu.Unlock()

	if len(samples) > 0 {
		perfmetrics.RecordBatch(samples)
	}
	if len(entries) == 0 {
		return
	}
	counts := make([]model.EntityProbeCount, 0, len(order))
	for _, key := range order {
		entry := entries[key]
		if entry == nil {
			continue
		}
		counts = append(counts, model.EntityProbeCount{
			Scope:            key.scope,
			EntityID:         key.entityID,
			VirtualID:        entry.virtualID,
			OwnerUserID:      entry.ownerUserID,
			RequestCount:     entry.requestCount,
			SuccessCount:     entry.successCount,
			LastAt:           entry.lastAt,
			LastSuccess:      entry.lastSuccess,
			LastLatencyMs:    entry.lastLatencyMs,
			LastError:        entry.lastError,
			HasFailure:       entry.hasFailure,
			LastFailureAt:    entry.lastFailureAt,
			LastFailureError: entry.lastFailureError,
		})
	}
	// 喵~防御：这里不能用 c.Request.Context()：收尾时客户端可能已断开、上下文已取消，
	// 会让本该落库的统计被静默丢弃喵。
	ctx, cancel := context.WithTimeout(context.Background(), virtualModelProbeFlushTimeout)
	defer cancel()
	if flushError := model.RecordEntityProbeCounts(ctx, counts); flushError != nil {
		common.SysError("virtual model entity probe flush failed: " + flushError.Error())
	}
}

// flushVirtualModelProbeAggregate 在虚拟模型请求收尾时一次性落库累积的实体状态喵。
func flushVirtualModelProbeAggregate(c *gin.Context) {
	if c == nil {
		return
	}
	executionState, foundState := getVirtualModelExecutionState(c)
	if !foundState || executionState == nil {
		return
	}
	// 喵~防御：收尾可能在 panic 展开过程中执行，二次 panic 会覆盖原始错误，这里自行兜住喵。
	defer func() {
		if recovered := recover(); recovered != nil {
			common.SysError(fmt.Sprintf("virtual model entity probe flush panicked: %v", recovered))
		}
	}()
	executionState.probeAggregate.flush()
}

// handleVirtualModelRequest 验证虚拟模型授权、构造请求级快照并激活首个可执行候选喵。
// allowsAnyVirtualModelSquareGroup 判断调用者能否访问注册地分组中的任意一个喵。
// 输入：Gin 上下文与注册地分组列表；输出：命中任意一个分组时为 true喵。
// 边界条件：空列表返回 false，全局虚拟模型没有注册地分组时不允许任何调用喵。
func allowsAnyVirtualModelSquareGroup(c *gin.Context, squareGroups []string) bool {
	// 喵~防御：空列表直接判否，避免把"没有注册地"当成"允许所有人"喵。
	if len(squareGroups) == 0 {
		return false
	}
	groupAccess := service.GetRequestUserGroupAccess(c)
	for _, groupName := range squareGroups {
		// 调用者能访问任意一个注册地分组即视为有权调用该全局虚拟模型喵。
		if groupAccess.Allows(groupName) {
			return true
		}
	}
	return false
}

// isGlobalVirtualModelRequest 判断当前请求是否在执行系统级全局虚拟模型喵。
// 判断依据是执行状态里的模型属主：全局模型的属主固定为系统级 0，个人模型永远是正数用户编号喵。
func isGlobalVirtualModelRequest(c *gin.Context) bool {
	executionState, foundState := getVirtualModelExecutionState(c)
	// 喵~防御：取不到执行状态时按个人模型处理，避免把普通请求误判成全局模型而放宽权限喵。
	return foundState && executionState != nil && executionState.ownerUserID == model.GlobalVirtualModelOwnerID
}

// resolveVirtualModelStatsScope 返回全局虚拟模型的统计口径标记，个人模型返回空串喵。
func resolveVirtualModelStatsScope(virtualModel *model.VirtualModel) string {
	// 喵~防御：空模型或个人模型一律返回空串，统计行为与改造前完全一致喵。
	if virtualModel == nil || !virtualModel.IsGlobalVirtualModel() {
		return ""
	}
	return model.GlobalVirtualModelStatsScope
}

// resolveVirtualModelStatsModelName 返回全局虚拟模型日志与统计使用的模型名（别名或 virtual/<名字>）喵。
func resolveVirtualModelStatsModelName(virtualModel *model.VirtualModel) string {
	// 喵~防御：空模型或个人模型返回空串，调用方据此保持原有模型名口径喵。
	if virtualModel == nil || !virtualModel.IsGlobalVirtualModel() {
		return ""
	}
	return virtualModel.VirtualModelStatsModelName()
}

// resolveVirtualModelStatsLevel 返回全局虚拟模型的统计级别，个人模型返回空值喵。
func resolveVirtualModelStatsLevel(virtualModel *model.VirtualModel) model.VirtualModelStatsLevel {
	// 喵~防御：空模型或个人模型返回空值，调用方据此保持原有统计口径喵。
	if virtualModel == nil || !virtualModel.IsGlobalVirtualModel() {
		return ""
	}
	// 只有显式配置为按候选聚合时才按候选统计，其余一律按虚拟模型本身喵。
	if virtualModel.StatsLevel == model.VirtualModelStatsCandidate {
		return model.VirtualModelStatsCandidate
	}
	return model.VirtualModelStatsVirtual
}

// virtualModelStateOwnerUserID 返回当前虚拟模型执行状态的模型属主喵。
// 冻结与失败计数必须按模型属主归属：全局虚拟模型归系统级属主 0，所有调用者共用同一份计数喵。
func virtualModelStateOwnerUserID(c *gin.Context) int {
	executionState, foundState := getVirtualModelExecutionState(c)
	// 喵~防御：取不到执行状态时回退为调用者编号，避免把计数写到不存在的属主上喵。
	if !foundState || executionState == nil {
		return c.GetInt("id")
	}
	return executionState.ownerUserID
}

func handleVirtualModelRequest(c *gin.Context, modelRequest *ModelRequest) bool {
	// 喵~防御：空 Gin 上下文无法安全写出 API 错误，直接终止以避免空指针喵。
	if c == nil {
		return false
	}
	// 喵~防御：空请求对象或功能关闭时立即拒绝，避免控制面数据意外进入既有 Channel 分发链喵。
	if modelRequest == nil {
		abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid virtual model request", types.ErrorCode("virtual_model_invalid_request"))
		return false
	}
	if !model.VirtualModelFunctionEnabled() {
		abortWithOpenAiMessage(c, http.StatusNotFound, "virtual model execution is disabled", types.ErrorCode("virtual_model_disabled"))
		return false
	}
	// custom 模式下"虚拟模型分组"必须在可用分组白名单里（或留空时的默认放行位），否则整条链都不允许执行喵。
	if !service.GetRequestUserGroupAccess(c).AllowsBuiltinGroup(constant.GroupVirtual) {
		abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorGroupAccessDenied), types.ErrorCode("group_access_denied"))
		return false
	}
	normalizedName, normalizeError := model.NormalizeVirtualModelName(modelRequest.Model)
	// 喵~防御：无效名称不触发数据库查询，避免异常输入扩大资源占用或泄露校验细节喵。
	if normalizeError != nil {
		abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid virtual model request", types.ErrorCode("virtual_model_invalid_request"))
		return false
	}
	callerUserID := c.GetInt("id")
	tokenID := common.GetContextKeyInt(c, constant.ContextKeyTokenId)
	// 系统级全局虚拟模型优先：调用名全站唯一，先按名字查系统级模型，查不到再走个人级逻辑喵。
	globalVirtualModel, globalQueryError := model.GetEnabledGlobalVirtualModelByName(normalizedName)
	// 喵~防御：全局模型查询失败时按未命中处理，避免数据库故障时把请求错误地落到个人级查询喵。
	if globalQueryError != nil {
		globalVirtualModel = nil
	}
	var virtualModel *model.VirtualModel
	var queryError error
	if globalVirtualModel != nil {
		virtualModel = globalVirtualModel
		// 全局模型必须至少注册了一个分组且调用者能访问其中之一，否则视为不存在以避免资源枚举喵。
		squareGroups, squareGroupsError := model.ParseVirtualModelSquareGroups(globalVirtualModel.SquareGroups)
		if squareGroupsError != nil || len(squareGroups) == 0 || !allowsAnyVirtualModelSquareGroup(c, squareGroups) {
			abortWithOpenAiMessage(c, http.StatusNotFound, "virtual model not found", types.ErrorCode("virtual_model_not_found"))
			return false
		}
		// 叠加限流：全站限流与用户/分组级模型请求限流之后、首个候选激活之前检查全局虚拟模型的模型级与用户级 RPM 喵。
		// 返回 false 表示已写出 429 并中止，此时既不产生候选尝试记录，也不写虚拟模型整体失败日志喵。
		if !enforceGlobalVirtualModelRateLimit(c, globalVirtualModel) {
			return false
		}
	} else if !model.UserVirtualModelFunctionEnabled() {
		// 用户虚拟模型开关关闭时，个人虚拟模型一律按资源不存在处理，避免泄露是否存在喵。
		abortWithOpenAiMessage(c, http.StatusNotFound, "virtual model not found", types.ErrorCode("virtual_model_not_found"))
		return false
	} else if tokenID > 0 {
		// API Key 请求按 token 绑定授权用户自己的虚拟模型喵。
		virtualModel, queryError = model.GetEnabledVirtualModelByOwnerTokenName(callerUserID, tokenID, normalizedName)
	} else {
		// 会话态请求（如游乐场 /pg 路径）没有 token_id，按 owner 授权用户自己的虚拟模型喵。
		virtualModel, queryError = model.GetEnabledVirtualModelByOwnerName(callerUserID, normalizedName)
	}
	// 喵~防御：未绑定、停用、跨用户和查询失败统一隐藏资源存在性，避免模型枚举喵。
	if queryError != nil || virtualModel == nil {
		abortWithOpenAiMessage(c, http.StatusNotFound, "virtual model not found", types.ErrorCode("virtual_model_not_found"))
		return false
	}
	// 计数与冻结一律按模型属主归属：全局虚拟模型归系统级属主 0，所有调用者共用同一份冻结与失败计数喵。
	ownerUserID := virtualModel.OwnerUserID
	// 提前写入虚拟模型名上下文，使早期 abort（快照/冻结检查失败）与 custom 候选路径都能被整体失败日志钩子识别喵。
	// 后续 applyInternalVirtualModelCandidate 会再次写入同值，重复设置无副作用喵。
	common.SetContextKey(c, constant.ContextKeyVirtualModelName, virtualModel.VirtualModelName())
	executionSnapshot, snapshotError := model.GetVirtualModelExecutionSnapshot(virtualModel.ID)
	// 喵~防御：无法构造候选和规则的一致快照时安全拒绝，避免执行混合版本配置喵。
	if snapshotError != nil || executionSnapshot == nil || len(executionSnapshot.Candidates) == 0 {
		abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
		return false
	}
	bodyStorage, bodyError := common.GetBodyStorage(c)
	// 喵~防御：无法读取原始 JSON 请求体时不允许候选切换，避免把已改写请求发给后备候选喵。
	if bodyError != nil {
		abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid virtual model request", types.ErrorCode("virtual_model_invalid_request"))
		return false
	}
	originalRequestBody, bodyError := bodyStorage.Bytes()
	// 喵~防御：虚拟模型只支持可安全重放的有效 JSON 请求，防止重写 multipart 或损坏的请求体喵。
	if bodyError != nil || !gjson.ValidBytes(originalRequestBody) {
		abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid virtual model request", types.ErrorCode("virtual_model_invalid_request"))
		return false
	}
	candidateIDs := make([]int, 0, len(executionSnapshot.Candidates))
	customIdentityDigests := make([]string, 0, len(executionSnapshot.Candidates))
	for _, candidateSnapshot := range executionSnapshot.Candidates {
		candidateIDs = append(candidateIDs, candidateSnapshot.CandidateID)
		if candidateSnapshot.SourceType == model.VirtualModelSourceCustom {
			customIdentityDigests = append(customIdentityDigests, virtualmodelservice.CustomCandidateIdentityDigest(candidateSnapshot))
		}
	}
	manualFrozenCandidateIDs, manualFreezeError := model.GetActiveVirtualModelManualFreezeCandidateIDs(candidateIDs, common.GetTimestamp())
	// 喵~防御：无法确认冻结状态时保守拒绝，避免冻结候选因数据库故障被执行喵。
	if manualFreezeError != nil {
		abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
		return false
	}
	automaticFreezeStatesByIdentity, automaticFreezeError := model.GetVirtualModelCustomFreezeStates(ownerUserID, customIdentityDigests, common.GetTimestamp())
	// 喵~防御：无法确认自动冻结状态时保守拒绝，避免冻结候选因数据库故障被执行喵。
	if automaticFreezeError != nil {
		abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
		return false
	}
	internalFreezeStatesByCandidate, internalFreezeError := model.GetActiveVirtualModelInternalFreezeStates(ownerUserID, candidateIDs, common.GetTimestamp())
	// 喵~防御：无法确认内部候选冻结状态时保守拒绝，避免冻结候选因数据库故障被执行喵。
	if internalFreezeError != nil {
		abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
		return false
	}
	// 喵~防御：内存候选快照必须与原始请求体完全隔离，避免调用方意外复用或修改底层缓存喵。
	originalRequestBodySnapshot := append([]byte(nil), originalRequestBody...)
	executionState := &virtualModelExecutionState{
		virtualModelName:                virtualModel.VirtualModelName(),
		virtualModelID:                  virtualModel.ID,
		ownerUserID:                     ownerUserID,
		executionSnapshot:               executionSnapshot,
		manualFrozenCandidateIDs:        manualFrozenCandidateIDs,
		automaticFreezeStatesByIdentity: automaticFreezeStatesByIdentity,
		internalFreezeStatesByCandidate: internalFreezeStatesByCandidate,
		ruleRetryCounts:                 make(map[int]int),
		originalRequestBody:             originalRequestBodySnapshot,
		modelRequest:                    modelRequest,
		requestDeadline:                 time.Now().Add(time.Duration(virtualModel.TotalTimeoutSeconds) * time.Second),
		loopEnabled:                     virtualModel.LoopEnabled,
		maximumLoopRounds:               virtualModel.MaxLoopRounds,
		currentCandidateIndex:           -1,
		skippedCandidateIDs:             make(map[int]bool),
		fakeStreamEnabled:               virtualModel.FakeStreamEnabled,
		streamCutAction:                 virtualModel.StreamCutAction,
		streamCutRetries:                virtualModel.StreamCutRetries,
		streamCutRetryCounts:            make(map[int]int),
		// 分组无权跳过的候选集合初始化为空，收尾据此判定是否需要报"你没有访问该分组的权限"喵。
		groupAccessSkippedCandidateIDs: make(map[int]bool),
		// 统计口径只对全局虚拟模型生效，个人模型保持空值，统计行为完全不变喵。
		statsScope:     resolveVirtualModelStatsScope(virtualModel),
		statsModelName: resolveVirtualModelStatsModelName(virtualModel),
		statsLevel:     resolveVirtualModelStatsLevel(virtualModel),
		// 整体与候选延迟都从请求进入虚拟层开始计时喵。
		startTime:                 time.Now(),
		currentCandidateStartedAt: time.Now(),
		// 上游尝试预算：候选数 × 规则重试 × 循环轮 × 原生重试会相乘成数千次尝试，
		// 必须在请求级设硬上限，否则低配机被重试风暴打崩喵。
		// 上限取系统设置值，管理员可在「Virtual Models」设置分类内调整喵。
		upstreamAttemptBudgetEnabled: true,
		upstreamAttemptsRemaining:    virtual_model_setting.GetUpstreamAttemptLimit(),
	}
	common.SetContextKey(c, constant.ContextKeyVirtualModelExecutionState, executionState)
	// 虚拟模型请求进入虚拟层的时刻写入 context，供日志/候选序列耗时改请求级口径（所有候选时间总和）喵。
	common.SetContextKey(c, constant.ContextKeyVirtualModelStartTime, executionState.startTime)
	// 虚拟模型请求日志统一归入「虚拟模型」类型（internal 候选走消费日志时覆盖 type 为 9）喵。
	common.SetContextKey(c, constant.ContextKeyVirtualLogType, model.LogTypeVirtualModel)
	// 全局虚拟模型的统计口径写入上下文：日志行写统计模型名，统计聚合按级别取虚拟模型名或命中候选名喵。
	// 个人虚拟模型不写这些键，日志与统计行为保持不变喵。
	if executionState.statsScope != "" {
		common.SetContextKey(c, constant.ContextKeyVirtualModelStatsScope, executionState.statsScope)
		common.SetContextKey(c, constant.ContextKeyVirtualModelLogModelName, executionState.statsModelName)
		common.SetContextKey(c, constant.ContextKeyVirtualModelStatsModelName, executionState.statsModelName)
	}
	// 候选级与请求级计费累计容器：跳过候选的估算计费与全候选累计额度都写在这里，供日志与结算读取喵。
	common.SetContextKey(c, constant.ContextKeyVirtualBilling, relaycommon.NewVirtualBilling())
	// 全局虚拟模型开启独立定价时把管理员填写的金额写进上下文，供 relay 层取价覆盖使用喵。
	// 个人虚拟模型与按候选价格计费的请求不会写入该键，计费行为完全不变喵。
	if virtualModel.IsGlobalVirtualModel() && virtualModel.PricingMode == model.VirtualModelPricingFixed {
		common.SetContextKey(c, constant.ContextKeyVirtualModelFixedPricing, &relaycommon.VirtualModelFixedPricing{
			InputPrice:      virtualModel.InputPrice,
			OutputPrice:     virtualModel.OutputPrice,
			CacheReadPrice:  virtualModel.CacheReadPrice,
			CacheWritePrice: virtualModel.CacheWritePrice,
			PerCallPrice:    virtualModel.PerCallPrice,
		})
	}
	// 初始化候选尝试记录切片，供请求生命周期内各候选追加，最终随日志落库喵。
	candidateAttempts := make([]model.VirtualModelCandidateAttemptRecord, 0, len(executionSnapshot.Candidates))
	common.SetContextKey(c, constant.ContextKeyVirtualCandidateAttempts, &candidateAttempts)
	if activateNextVirtualModelCandidate(c, executionState) {
		return true
	}
	// 喵~防御：自定义候选已提交响应或错误时不得继续原生 Channel 分发，避免重复写响应喵。
	if c.Writer != nil && c.Writer.Written() {
		return false
	}
	// 实体状态检测：首个候选激活即失败且无响应写出，记录虚拟模型整体失败喵。
	RecordVirtualModelOverallProbe(c, false, "virtual_model_unavailable")
	// 诊断日志：候选链耗尽时输出各候选失败原因，供定位上游/配置问题喵。
	if attempts, found := common.GetContextKeyType[*[]model.VirtualModelCandidateAttemptRecord](c, constant.ContextKeyVirtualCandidateAttempts); found && attempts != nil && len(*attempts) > 0 {
		failureSummaries := make([]string, 0, len(*attempts))
		for _, attempt := range *attempts {
			// 喵~防御：错误正文可能很长，只截取前 160 字符避免刷屏喵。
			errorBodyPreview := attempt.ErrorBody
			if len(errorBodyPreview) > 160 {
				errorBodyPreview = errorBodyPreview[:160]
			}
			failureSummaries = append(failureSummaries, fmt.Sprintf("seq=%d src=%s status=%d class=%s msg=%s body=%q", attempt.Seq, attempt.Source, attempt.StatusCode, attempt.ErrorClass, attempt.ErrorMessage, errorBodyPreview))
		}
		common.SysError("virtual model candidate chain exhausted: " + strings.Join(failureSummaries, "; "))
	}
	// 候选链全部是因为"调用者失去分组权限"被摘除时，返回明确的 403 分组权限提示喵。
	// 判定口径：至少有一个候选因无权被摘除，且完全没有产生过任何候选尝试（尝试记录只有真正执行过的候选才有）喵。
	if executionState, foundState := getVirtualModelExecutionState(c); foundState && len(executionState.groupAccessSkippedCandidateIDs) > 0 {
		attemptCount := 0
		if attempts, foundAttempts := common.GetContextKeyType[*[]model.VirtualModelCandidateAttemptRecord](c, constant.ContextKeyVirtualCandidateAttempts); foundAttempts && attempts != nil {
			attemptCount = len(*attempts)
		}
		// 零尝试才代表"一个候选都没跑"，此时无权是最准确的失败原因喵。
		if attemptCount == 0 {
			abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorGroupAccessDenied), types.ErrorCode("group_access_denied"))
			return false
		}
	}
	abortWithOpenAiMessage(c, http.StatusBadGateway, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
	return false
}

// VirtualModelNativeFailureDecision 描述内部候选原生失败后应采取的编排动作喵。
type VirtualModelNativeFailureDecision struct {
	// RetryCurrentCandidate 表示失败规则要求重试当前内部候选，调用方应重新走原生分发喵。
	RetryCurrentCandidate bool
	// NextCandidateActivated 表示已激活下一个候选，调用方应切换独立 RelayInfo 喵。
	NextCandidateActivated bool
	// CustomCandidateCommitted 表示已有自定义候选提交最终响应，调用方不得再追加错误正文喵。
	CustomCandidateCommitted bool
}

// WaitVirtualModelNativeRetryBackoff 在内部候选失败规则 retry 真正重放之前执行指数退避等待喵。
// 退避基数取系统设置 VirtualModelRetryMinIntervalSeconds（默认 1 秒），按当前候选已记录的重试次数翻倍，30 秒封顶喵。
// 返回 true 表示等待结束可以重放；false 表示客户端已取消或请求总 deadline 已耗尽，调用方必须终止候选链喵。
func WaitVirtualModelNativeRetryBackoff(c *gin.Context) bool {
	executionState, foundState := getVirtualModelExecutionState(c)
	// 喵~防御：状态缺失、上下文缺失或候选越界时都不允许重放，避免无界重试喵。
	if !foundState || executionState == nil || c.Request == nil || executionState.currentCandidateIndex < 0 || executionState.currentCandidateIndex >= len(executionState.executionSnapshot.Candidates) {
		return false
	}
	candidateID := executionState.executionSnapshot.Candidates[executionState.currentCandidateIndex].CandidateID
	// 退避按已记录的重试次数增长：决策函数在返回 retry 前已把计数 +1，因此首轮等待 2 倍最低间隔喵。
	retryDelay := time.Duration(virtualmodelservice.RetryBackoffSeconds(executionState.ruleRetryCounts[candidateID])) * time.Second
	// 喵~防御：退避不得越过总 deadline，剩余时间不足时截断到剩余时间，剩余时间为零则直接终止喵。
	if !executionState.requestDeadline.IsZero() {
		remainingDuration := time.Until(executionState.requestDeadline)
		if remainingDuration <= 0 {
			return false
		}
		retryDelay = min(retryDelay, remainingDuration)
	}
	// 喵~防御：等待期间必须同时响应客户端取消，避免断开请求仍占用 goroutine 与上游连接喵。
	select {
	case <-time.After(retryDelay):
		return true
	case <-c.Request.Context().Done():
		return false
	}
}

// virtualModelCandidateDisplayGroup 返回候选尝试记录应携带的显示分组名喵。
// 输入：Gin 上下文、当前执行状态与候选来源类型；输出：个人虚拟模型内部候选的分组名，其余情况返回空串喵。
// 边界条件：全局虚拟模型（属主为系统级 0）与自定义候选一律返回空串，避免跨权限泄露分组名喵。
func virtualModelCandidateDisplayGroup(c *gin.Context, executionState *virtualModelExecutionState, sourceType model.VirtualModelSourceType) string {
	// 喵~防御：状态缺失或候选不是内部候选时没有可展示的分组，直接返回空串喵。
	if executionState == nil || sourceType != model.VirtualModelSourceInternal {
		return ""
	}
	// 喵~防御：全局虚拟模型不写分组名，保证全局模型日志保持原有形态喵。
	if executionState.ownerUserID == model.GlobalVirtualModelOwnerID {
		return ""
	}
	// 读取候选激活时写入的分组名；缺失时返回空串，前端回退显示原来源喵。
	return common.GetContextKeyString(c, constant.ContextKeyVirtualCandidateGroup)
}

// AdvanceVirtualModelAfterNativeFailure 在一个内部候选完成全部原生 Channel 重试后按失败规则编排喵。
func AdvanceVirtualModelAfterNativeFailure(c *gin.Context, nativeError *types.NewAPIError) VirtualModelNativeFailureDecision {
	decision := VirtualModelNativeFailureDecision{}
	// 喵~防御：响应已提交、错误为空或不存在虚拟执行状态时绝不能重新选择候选喵。
	if c == nil || nativeError == nil || c.Request == nil || (c.Writer != nil && c.Writer.Written()) {
		return decision
	}
	executionState, foundState := getVirtualModelExecutionState(c)
	if !foundState || executionState.currentCandidateIndex < 0 || executionState.currentCandidateIndex >= len(executionState.executionSnapshot.Candidates) {
		return decision
	}
	// 喵~防御：总请求 deadline 到期后不得继续后备候选，避免每个候选 timeout 相加造成无界执行喵。
	if !executionState.requestDeadline.IsZero() && !time.Now().Before(executionState.requestDeadline) {
		return decision
	}
	currentCandidate := executionState.executionSnapshot.Candidates[executionState.currentCandidateIndex]
	// 喵~防御：只允许 JSON body 路径进行内部候选重写，避免 WebSocket、路径模型或表单请求在失败后被错误重放喵。
	if !strings.HasPrefix(strings.ToLower(c.Request.Header.Get("Content-Type")), "application/json") {
		return decision
	}
	// 喵~防御：仅当前内部候选才可从原生 relay 失败回切候选链，防止错误状态使 custom 候选被重复执行喵。
	if currentCandidate.SourceType != model.VirtualModelSourceInternal {
		return decision
	}
	// 仅识别到卡流或断流哨兵时才把执行错误传入分类，避免普通失败因 NewAPIError.Err 非空被误归 network_error 喵。
	var probeExecutionError error
	if errors.Is(nativeError, types.ErrStalledStream) || errors.Is(nativeError, types.ErrStreamCut) {
		probeExecutionError = nativeError
	}
	// 规范化失败规则可匹配的受限结果，候选未配置规则时自动回退模型级全局兜底规则喵。
	nativeFailure := virtualmodelservice.NormalizeCandidateFailure(nativeError.StatusCode, nil, nil, probeExecutionError)
	// 记录该 internal 候选的失败尝试摘要，供最终日志展示候选链故障转移过程喵。
	// 喵~防御：错误消息需受限截断，避免恶意超长消息撑大日志喵。
	internalErrorBody := nativeError.Error()
	const maxInternalErrorBodyBytes = 4096
	if len(internalErrorBody) > maxInternalErrorBodyBytes {
		internalErrorBody = internalErrorBody[:maxInternalErrorBodyBytes]
	}
	// 候选在放流前被跳过时仍按原生口径产生计费：取本次尝试登记的额度与 token，供候选记录对账喵。
	attemptBilling := pendingInternalAttemptBilling(c)
	appendVirtualModelCandidateAttempt(c, model.VirtualModelCandidateAttemptRecord{
		Seq:          currentVirtualModelCandidateSeq(c),
		CandidateID:  currentCandidate.CandidateID,
		Source:       "internal",
		Label:        buildVirtualModelAttemptLabel(&currentCandidate, currentCandidate.RealModelName),
		Success:      false,
		StatusCode:   nativeFailure.HTTPStatus,
		ErrorClass:   nativeFailure.ErrorClass,
		ErrorMessage: nativeFailure.ErrorClass,
		// internal 候选错误返回体取错误对象消息（受限），原生 relay 不保留完整上游响应体喵。
		ErrorBody:  internalErrorBody,
		ElapsedMs:  time.Since(executionState.currentCandidateStartedAt).Milliseconds(),
		RetryCount: executionState.ruleRetryCounts[currentCandidate.CandidateID],
		// 内部候选的显示分组：仅个人虚拟模型写入，全局模型与自定义候选保持空串避免泄露分组名喵。
		GroupName: virtualModelCandidateDisplayGroup(c, executionState, currentCandidate.SourceType),
		// 本次尝试按原生口径登记的额度与 token：非零即表示该候选被跳过但仍会计费喵。
		Quota:            attemptBilling.Quota,
		PromptTokens:     attemptBilling.PromptTokens,
		CompletionTokens: attemptBilling.CompletionTokens,
		BilledOnSkip:     !attemptBilling.IsZero(),
	})
	// 规则级连续失败阈值：只统计"匹配当前选中规则"的失败，其它错误类型既不计数也不清零喵。
	// 必须先于自动避险判定，因为达阈值冻结后本次请求不得再重试该候选喵。
	failureDecision := virtualmodelservice.DecideVirtualModelFailure(executionState.executionSnapshot, currentCandidate.CandidateID, nativeFailure)
	ruleFroze, ruleFreezeError := virtualmodelservice.RecordCandidateRuleConsecutiveFailure(executionState.ownerUserID, currentCandidate, failureDecision, common.GetTimestamp())
	// 喵~防御：规则级计数写入失败时保守中止候选链，避免上游故障扩大为循环请求喵。
	if ruleFreezeError != nil {
		abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
		return decision
	}
	// 规则级阈值命中：按该规则的冻结秒数冻结候选，并同步内存快照让后续候选激活立即跳过喵。
	if ruleFroze {
		ruleFrozenUntil := common.GetTimestamp() + int64(failureDecision.FreezeSeconds)
		freezeError := model.UpsertVirtualModelInternalFreezeState(executionState.ownerUserID, currentCandidate.CandidateID, ruleFrozenUntil, nativeFailure.ErrorClass, common.GetTimestamp())
		// 喵~防御：冻结状态写入失败时保守中止候选链，与 action=freeze 的失败处理保持一致喵。
		if freezeError != nil {
			abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
			return decision
		}
		executionState.internalFreezeStatesByCandidate[currentCandidate.CandidateID] = model.VirtualModelInternalFreezeState{CandidateID: currentCandidate.CandidateID, FrozenUntil: ruleFrozenUntil}
	}
	// 自动避险独立于失效规则：候选配置了连续失败阈值时，无论失效规则决策为何都累计连续失败，达阈值即冻结退避喵。
	hedgeFroze, hedgeError := virtualmodelservice.RecordCandidateAutoHedge(executionState.ownerUserID, currentCandidate, nativeFailure, common.GetTimestamp())
	// 喵~防御：连续失败计数写入失败时保守中止候选链，避免上游故障扩大为循环请求喵。
	if hedgeError != nil {
		abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
		return decision
	}
	// 同步内存快照：自动避险达阈值冻结后，本次请求后续候选激活立即跳过刚冻结的内部候选喵。
	if hedgeFroze {
		executionState.internalFreezeStatesByCandidate[currentCandidate.CandidateID] = model.VirtualModelInternalFreezeState{CandidateID: currentCandidate.CandidateID, FrozenUntil: common.GetTimestamp() + int64(currentCandidate.HedgeFreezeSeconds)}
	}
	// 任一阈值（规则级或自动避险）本次触发冻结时都不再重试当前候选，直接进入候选切换喵。
	candidateFroze := hedgeFroze || ruleFroze
	// 请求级尝试预算耗尽时不再授予任何重试/回链首，直接按最后一次上游错误收尾喵。
	// 放在这里统一判定，避免"规则 retry 授予 + 预算不足"组合仍然多跑一轮空分发喵。
	attemptBudgetExhausted := virtualModelUpstreamAttemptsExhausted(c)
	action, freezeSeconds, ruleRetryCount := failureDecision.Action, failureDecision.FreezeSeconds, failureDecision.RetryCount
	if action == model.VirtualModelActionPassthrough {
		// 实体状态检测：内部候选失败按规则透传错误，记录候选失败与虚拟模型整体失败喵。
		RecordActiveVirtualModelCandidateProbe(c, false, nativeFailure.ErrorClass)
		RecordVirtualModelOverallProbe(c, false, nativeFailure.ErrorClass)
		return decision
	}
	// 失败规则 retry：规则级最大重试次数优先，未配置时回退候选 MaxRetries 重放当前内部候选喵。
	// 喵~防御：规则级或自动避险阈值刚触发冻结该候选时不得再重试，直接进入候选切换退避喵。
	maxInternalRetries := currentCandidate.MaxRetries
	if ruleRetryCount > 0 {
		maxInternalRetries = ruleRetryCount
	}
	internalRetryCount := executionState.ruleRetryCounts[currentCandidate.CandidateID]
	if action == model.VirtualModelActionRetry && internalRetryCount < maxInternalRetries && !candidateFroze && !attemptBudgetExhausted {
		executionState.ruleRetryCounts[currentCandidate.CandidateID]++
		// 恢复客户端原始请求体后重新改写为当前候选，供 relay 循环再次走原生分发喵。
		if restoreVirtualModelOriginalRequest(c, executionState.originalRequestBody) && applyInternalVirtualModelCandidate(c, executionState.modelRequest, executionState.virtualModelName, &currentCandidate) {
			// 实体状态检测：规则 retry 也是一次独立 try，先记录本次候选失败，
			// 否则最终成功会把中间所有失败 try 从候选节点可用性里洗掉喵。
			RecordActiveVirtualModelCandidateProbe(c, false, nativeFailure.ErrorClass)
			decision.RetryCurrentCandidate = true
			return decision
		}
	}
	// 实体状态检测：内部候选完成全部原生重试且不再重试，记录该候选失败样本喵。
	RecordActiveVirtualModelCandidateProbe(c, false, nativeFailure.ErrorClass)
	// 失败规则 freeze：命中规则时单次失败立即在 owner 范围内冻结指定时长，随后跳过该候选喵。
	if action == model.VirtualModelActionFreeze && freezeSeconds > 0 {
		frozenUntil := common.GetTimestamp() + int64(freezeSeconds)
		freezeError := model.UpsertVirtualModelInternalFreezeState(executionState.ownerUserID, currentCandidate.CandidateID, frozenUntil, nativeFailure.ErrorClass, common.GetTimestamp())
		// 喵~防御：冻结状态写入失败时保守中止候选链，避免上游故障扩大为循环请求喵。
		if freezeError != nil {
			abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
			return decision
		}
		// 同步内存快照，使本次请求后续候选激活立即跳过刚冻结的内部候选喵。
		executionState.internalFreezeStatesByCandidate[currentCandidate.CandidateID] = model.VirtualModelInternalFreezeState{CandidateID: currentCandidate.CandidateID, FrozenUntil: frozenUntil}
	}
	// next 与不可继续 retry/freeze 都交由候选链尝试后续候选喵。
	if activateNextVirtualModelCandidate(c, executionState) {
		// 刚激活的若是指向 user/xxx 的内部候选，就地走透传链执行；否则维持原生 relay 切换语义喵。
		return resolveActivatedCandidateDecision(c, executionState)
	}
	// 喵~防御：只有显式启用循环、尚未超出轮数、预算未耗尽且响应未提交时才允许回到链首，避免默认无限重试喵。
	if executionState.loopEnabled && !attemptBudgetExhausted && executionState.loopRoundsCompleted+1 < executionState.maximumLoopRounds && (executionState.requestDeadline.IsZero() || time.Now().Before(executionState.requestDeadline)) {
		executionState.loopRoundsCompleted++
		executionState.currentCandidateIndex = -1
		executionState.skippedCandidateIDs = make(map[int]bool)
		if activateNextVirtualModelCandidate(c, executionState) {
			// 回链首重跑后同样可能激活 user/xxx 内部候选：就地走透传链执行喵。
			return resolveActivatedCandidateDecision(c, executionState)
		}
	}
	if c.Writer != nil && c.Writer.Written() {
		decision.CustomCandidateCommitted = true
	}
	// 实体状态检测：候选链彻底耗尽且无后备候选接管时，记录虚拟模型整体失败喵。
	if !decision.RetryCurrentCandidate && !decision.NextCandidateActivated && !decision.CustomCandidateCommitted {
		RecordVirtualModelOverallProbe(c, false, nativeFailure.ErrorClass)
	}
	return decision
}

// maxVirtualModelUpstreamAttempts 是单次虚拟模型请求可发起的上游尝试总次数上限的**回退值**喵。
// 实际生效值由系统设置 VirtualModelUpstreamAttemptLimit 提供（见 virtual_model_setting 包）；
// 这里只保留常量用于默认值对齐与既有测试引用喵。
const maxVirtualModelUpstreamAttempts = 32

// ConsumeVirtualModelUpstreamAttempt 在真正发起一次上游分发前扣减请求级尝试预算喵。
// 非虚拟请求没有执行状态，直接放行并返回 true，原生 relay 语义逐字节不变喵。
func ConsumeVirtualModelUpstreamAttempt(c *gin.Context) bool {
	executionState, foundState := getVirtualModelExecutionState(c)
	if !foundState || executionState == nil || !executionState.upstreamAttemptBudgetEnabled {
		return true
	}
	if executionState.upstreamAttemptsRemaining <= 0 {
		return false
	}
	executionState.upstreamAttemptsRemaining--
	executionState.upstreamAttemptsUsed++
	return true
}

// virtualModelUpstreamAttemptsExhausted 判断本次虚拟请求的尝试预算是否已耗尽喵。
func virtualModelUpstreamAttemptsExhausted(c *gin.Context) bool {
	executionState, foundState := getVirtualModelExecutionState(c)
	if !foundState || executionState == nil || !executionState.upstreamAttemptBudgetEnabled {
		return false
	}
	return executionState.upstreamAttemptsRemaining <= 0
}

// VirtualModelUpstreamAttemptsUsed 返回本次虚拟请求已消耗的上游尝试次数，供耗尽时的诊断日志使用喵。
func VirtualModelUpstreamAttemptsUsed(c *gin.Context) int {
	executionState, foundState := getVirtualModelExecutionState(c)
	if !foundState || executionState == nil || !executionState.upstreamAttemptBudgetEnabled {
		return 0
	}
	return executionState.upstreamAttemptsUsed
}

// ClearCurrentVirtualModelCandidateAutomaticFreeze 在内部候选成功后清除其请求启动时观察到的自动冻结状态喵。
// 成功清除失败只记录日志，不影响已提交的成功响应喵。
func ClearCurrentVirtualModelCandidateAutomaticFreeze(c *gin.Context) {
	// 喵~防御：缺少上下文时直接返回，普通请求无需任何处理喵。
	if c == nil {
		return
	}
	executionState, foundState := getVirtualModelExecutionState(c)
	// 喵~防御：候选索引越界说明候选尚未激活或已耗尽，不做任何清理喵。
	if !foundState || executionState.currentCandidateIndex < 0 || executionState.currentCandidateIndex >= len(executionState.executionSnapshot.Candidates) {
		return
	}
	currentCandidate := executionState.executionSnapshot.Candidates[executionState.currentCandidateIndex]
	// 成功即打断规则级连续失败序列：清除该候选在所有失败规则下的计数喵。
	if clearError := virtualmodelservice.ClearCandidateRuleConsecutiveFailures(executionState.ownerUserID, currentCandidate); clearError != nil {
		common.SysError("failed to clear virtual model rule failure counters: " + clearError.Error())
	}
	// 只清除内部候选的自动冻结，自定义候选由透传执行成功路径自行清理喵。
	if currentCandidate.SourceType != model.VirtualModelSourceInternal {
		return
	}
	freezeState, wasFrozen := executionState.internalFreezeStatesByCandidate[currentCandidate.CandidateID]
	if !wasFrozen {
		return
	}
	// 喵~防御：只清除请求启动时观察到的冻结版本，避免成功请求清除并发失败刚写入的新冻结喵。
	if clearError := model.ClearVirtualModelInternalFreezeState(executionState.ownerUserID, currentCandidate.CandidateID, freezeState.UpdatedTime, common.GetTimestamp()); clearError != nil {
		common.SysError("failed to clear virtual model internal freeze state: " + clearError.Error())
	}
}

// VirtualModelCandidateAttempt 描述当前已激活候选尝试的身份与关联标识喵。
// 该结构只暴露可安全写入日志的字段，禁止携带上游凭据、完整 URL 或请求正文喵。
type VirtualModelCandidateAttempt struct {
	CandidateID         int                          // 候选编号，用于冻结、失败规则与审计关联喵。
	CandidateAttemptID  string                       // 请求内唯一的候选尝试标识喵。
	AttemptSequence     int                          // 请求内候选尝试序号，从 1 开始递增，单位：次喵。
	CandidateIndex      int                          // 候选在稳定顺序中的下标，从 0 开始喵。
	SourceType          model.VirtualModelSourceType // 候选来源类型，决定内部 relay 或自定义透传路径喵。
	RealModelName       string                       // 候选真实上游模型名称喵。
	GroupName           string                       // 候选固定分组名称，自定义候选为空喵。
	LoopRoundsCompleted int                          // 已完成的循环轮数，单位：轮喵。
}

// GetActiveVirtualModelCandidateAttempt 返回当前已激活候选尝试的身份摘要喵。
// 普通模型请求以及候选尚未激活时都返回 false，
// 调用方必须在该情况下保留原有的请求级计费与日志语义喵。
func GetActiveVirtualModelCandidateAttempt(c *gin.Context) (VirtualModelCandidateAttempt, bool) {
	executionState, foundState := getVirtualModelExecutionState(c)
	// 喵~防御：缺少执行状态时说明这是普通请求，绝不返回候选身份喵。
	if !foundState {
		return VirtualModelCandidateAttempt{}, false
	}
	// 喵~防御：候选索引越界说明候选尚未激活或已耗尽，不返回可能过期的身份喵。
	if executionState.currentCandidateIndex < 0 || executionState.currentCandidateIndex >= len(executionState.executionSnapshot.Candidates) {
		return VirtualModelCandidateAttempt{}, false
	}
	// 喵~防御：尝试标识为空说明上一次候选切换未完成，不允许调用方据此建立计费喵。
	if executionState.currentCandidateAttemptID == "" {
		return VirtualModelCandidateAttempt{}, false
	}
	candidateSnapshot := executionState.executionSnapshot.Candidates[executionState.currentCandidateIndex]
	return VirtualModelCandidateAttempt{
		CandidateID:         candidateSnapshot.CandidateID,
		CandidateAttemptID:  executionState.currentCandidateAttemptID,
		AttemptSequence:     executionState.candidateAttemptSequence,
		CandidateIndex:      executionState.currentCandidateIndex,
		SourceType:          candidateSnapshot.SourceType,
		RealModelName:       candidateSnapshot.RealModelName,
		GroupName:           candidateSnapshot.GroupName,
		LoopRoundsCompleted: executionState.loopRoundsCompleted,
	}, true
}

// getVirtualModelExecutionState 从请求上下文安全读取私有执行状态喵。
func getVirtualModelExecutionState(c *gin.Context) (*virtualModelExecutionState, bool) {
	// 喵~防御：上下文或类型不匹配时不进行断言访问，避免中间件组合导致 panic 喵。
	if c == nil {
		return nil, false
	}
	value, found := common.GetContextKey(c, constant.ContextKeyVirtualModelExecutionState)
	if !found {
		return nil, false
	}
	executionState, validState := value.(*virtualModelExecutionState)
	return executionState, validState && executionState != nil && executionState.executionSnapshot != nil
}

// activateNextVirtualModelCandidate 按请求快照顺序跳过冻结候选并激活下一个内部或自定义候选喵。
func activateNextVirtualModelCandidate(c *gin.Context, executionState *virtualModelExecutionState) bool {
	// 喵~防御：状态不完整时拒绝候选切换，避免使用控制面后续修改后的数据喵。
	if c == nil || executionState == nil || executionState.executionSnapshot == nil {
		return false
	}
	// 喵~防御：候选推进必须服从总 deadline 与客户端取消，避免失效请求继续访问上游喵。
	if (!executionState.requestDeadline.IsZero() && !time.Now().Before(executionState.requestDeadline)) || (c.Request != nil && c.Request.Context().Err() != nil) {
		return false
	}
	// 进入候选选择前先清空上一个候选的尝试标识，避免切换失败后仍留下错误关联喵。
	executionState.currentCandidateAttemptID = ""
	for candidateIndex := executionState.currentCandidateIndex + 1; candidateIndex < len(executionState.executionSnapshot.Candidates); candidateIndex++ {
		candidateSnapshot := &executionState.executionSnapshot.Candidates[candidateIndex]
		if executionState.skippedCandidateIDs[candidateSnapshot.CandidateID] || executionState.manualFrozenCandidateIDs[candidateSnapshot.CandidateID] {
			continue
		}
		// 内部候选按候选编号检查自动冻结状态，与手动冻结一样在激活前跳过喵。
		if _, internalFrozen := executionState.internalFreezeStatesByCandidate[candidateSnapshot.CandidateID]; internalFrozen {
			continue
		}
		// 善后：用户分组改变（如特殊可用分组规则不再命中）后，引用已失去分组的内部候选应视为
		// 从本次请求的调用链上摘除（跳过），交由后续仍有权限的候选接管，而不是 403 中断整条链喵。
		// 喵~防御：仅对真实存在但已无权访问的分组做跳过；空分组与 auto 等非法配置仍交给
		// applyInternalVirtualModelCandidate 保守拒绝，避免掩盖候选配置错误喵。
		if candidateSnapshot.SourceType == model.VirtualModelSourceInternal &&
			!candidateSnapshot.AllowCrossGroupCall &&
			strings.TrimSpace(candidateSnapshot.GroupName) != "" && candidateSnapshot.GroupName != "auto" &&
			!service.GetRequestUserGroupAccess(c).Allows(candidateSnapshot.GroupName) {
			// 记下被摘除的候选，供候选链全部因无权而耗尽时给出明确的分组权限提示喵。
			executionState.groupAccessSkippedCandidateIDs[candidateSnapshot.CandidateID] = true
			continue
		}
		if candidateSnapshot.SourceType == model.VirtualModelSourceCustom {
			// 系统总开关(UserUpstreamEnabled)关闭时，自定义候选（直填或引用上游）一律视为不可用跳过，
			// 让候选链前进到内部候选；存量候选仅拦截不删除，重新开启后恢复可用喵。
			if !model.UserUpstreamFeatureEnabled() {
				continue
			}
			// 全局虚拟模型只允许直填凭据的自定义候选，引用用户上游条目的候选一律跳过（系统级属主没有用户上游账户）喵。
			if isGlobalVirtualModelRequest(c) && candidateSnapshot.UpstreamModelID != nil && *candidateSnapshot.UpstreamModelID > 0 {
				continue
			}
			// custom 模式下"自定上游分组"未授权时，自定义候选同样从调用链上摘除，并记入无权跳过集合喵。
			// 候选级跨权限开关开启时跳过这道检查：全局模型的自定义候选用的是管理员凭据，与调用者自己的上游权限无关喵。
			if !candidateSnapshot.AllowCrossGroupCall && !service.GetRequestUserGroupAccess(c).AllowsBuiltinGroup(constant.GroupUserUpstream) {
				executionState.groupAccessSkippedCandidateIDs[candidateSnapshot.CandidateID] = true
				continue
			}
			identityDigest := virtualmodelservice.CustomCandidateIdentityDigest(*candidateSnapshot)
			if _, automaticallyFrozen := executionState.automaticFreezeStatesByIdentity[identityDigest]; automaticallyFrozen {
				continue
			}
		}
		executionState.currentCandidateIndex = candidateIndex
		// 为本次候选尝试分配请求内唯一序号，供候选级计费幂等键与结构化日志隔离使用喵。
		candidateAttemptSequence := executionState.candidateAttemptSequence + 1
		candidateAttemptID, attemptIDError := virtualmodelservice.FormatCandidateAttemptID(candidateSnapshot.CandidateID, candidateAttemptSequence)
		// 喵~防御：无法分配唯一尝试标识时立即停止候选链，避免两个候选共享同一个计费幂等键喵。
		if attemptIDError != nil {
			return false
		}
		executionState.candidateAttemptSequence = candidateAttemptSequence
		executionState.currentCandidateAttemptID = candidateAttemptID
		// 候选序号 = 链上位置（1 起），供日志渠道字段展示「候选n」喵。
		candidateSeq := candidateIndex + 1
		common.SetContextKey(c, constant.ContextKeyVirtualCandidateSeq, candidateSeq)
		// 候选级推理强度：每次激活都整体覆盖写入，候选没配置时写空串，避免上一个候选的设置泄漏到下一个候选喵。
		common.SetContextKey(c, constant.ContextKeyVirtualModelReasoningEffort, candidateSnapshot.ReasoningEffort)
		// 候选显示分组：只有个人虚拟模型的内部候选才写分组名，供日志详情把 internal 换成显示分组喵。
		// 全局虚拟模型与自定义候选一律写空串，既避免跨权限泄露分组名，也覆盖掉上一个候选的分组避免残留喵。
		candidateDisplayGroup := ""
		if candidateSnapshot.SourceType == model.VirtualModelSourceInternal && executionState.ownerUserID != model.GlobalVirtualModelOwnerID {
			candidateDisplayGroup = candidateSnapshot.GroupName
		}
		common.SetContextKey(c, constant.ContextKeyVirtualCandidateGroup, candidateDisplayGroup)
		// 活跃请求注册：首个候选激活时进入注册表，候选切换时更新当前调用链喵。
		executionState.inflightRequestID = TrackVirtualModelCandidateInflight(int64(executionState.virtualModelID), executionState.virtualModelName, executionState.inflightRequestID, candidateSeq, candidateSnapshot.RealModelName)
		if candidateSnapshot.SourceType == model.VirtualModelSourceInternal {
			if restoreVirtualModelOriginalRequest(c, executionState.originalRequestBody) && applyInternalVirtualModelCandidate(c, executionState.modelRequest, executionState.virtualModelName, candidateSnapshot) {
				// 实体状态检测：候选激活成功，标记该候选延迟起点喵。
				executionState.currentCandidateStartedAt = time.Now()
				return true
			}
			// 喵~防御：内部候选无法安全接入原生 relay 时立即终止本次选择，避免把鉴权或配置错误误伪装为候选故障喵。
			executionState.currentCandidateAttemptID = ""
			return false
		}
		if candidateSnapshot.SourceType == model.VirtualModelSourceCustom {
			// 传入完整执行快照，让自定义候选执行内部按需回退模型级全局兜底规则喵。
			executeCustomVirtualModelCandidate(c, candidateSnapshot, executionState.executionSnapshot)
			// 自定义候选已提交响应时保留其尝试标识，便于最终日志定位真正写出响应的候选喵。
			if c.Writer != nil && c.Writer.Written() {
				return false
			}
			executionState.skippedCandidateIDs[candidateSnapshot.CandidateID] = true
		}
	}
	// 候选链耗尽时清空当前尝试标识，避免外层误判仍存在活动候选喵。
	executionState.currentCandidateAttemptID = ""
	return false
}

// driveActivatedUserUpstreamCandidates 在"刚激活的候选其真实模型为 user/xxx"时，用用户上游透传链执行该候选喵。
// 它复刻 Distribute 首候选处理循环的语义，使 user/ 内部候选在链上任意位置都能执行（修 bug3"仅排首位才能跑"）喵。
// 返回值：
//
//	true  —— 透传链已把当前激活候选推进到一个普通内部候选(非 user/)，调用方应按原生 relay 执行它；
//	false —— 本次请求已被透传完全处理（成功放流 / passthrough 错误 / 候选链耗尽并写出错误 / 或 deadline 耗尽未写）喵。
func driveActivatedUserUpstreamCandidates(c *gin.Context, modelRequest *ModelRequest) bool {
	// 喵~防御：缺上下文或请求对象时无法安全透传，按"已终结"交上层兜底喵。
	if c == nil || modelRequest == nil {
		return false
	}
	// handleUserUpstreamModelRequest 在虚拟上下文返回 true=失败规则已推进到新候选，false=本次请求已被完全处理喵。
	// 虚拟上下文下它恒走透传分支、绝不注入 relay 临时渠道，故无需再判 IsUpstreamModelRelayRequest 喵。
	for isUserUpstreamModelRequest(modelRequest.Model) {
		if !handleUserUpstreamModelRequest(c, modelRequest) {
			return false
		}
	}
	// 循环退出代表当前激活的是普通内部候选，交回原生 relay 执行喵。
	return true
}

// resolveActivatedCandidateDecision 在候选激活成功后，决定原生失败编排动作喵。
// 普通内部候选维持原语义（交 relay 走原生分发）；user/ 内部候选改走透传链就地执行，使其在任意链位置都能跑喵。
func resolveActivatedCandidateDecision(c *gin.Context, executionState *virtualModelExecutionState) VirtualModelNativeFailureDecision {
	decision := VirtualModelNativeFailureDecision{}
	// 普通内部候选：维持原语义，交调用方切换独立 RelayInfo 后走原生 relay 喵。
	if executionState == nil || executionState.modelRequest == nil || !isUserUpstreamModelRequest(executionState.modelRequest.Model) {
		decision.NextCandidateActivated = true
		return decision
	}
	// user/ 内部候选：用透传链执行（允许连跳多个 user/ 候选）；落到普通候选时交原生 relay 喵。
	if driveActivatedUserUpstreamCandidates(c, executionState.modelRequest) {
		decision.NextCandidateActivated = true
		return decision
	}
	// 透传已把响应写给客户端：只允许调用方做结算+退款，绝不再追加第二段错误正文喵。
	if c.Writer != nil && c.Writer.Written() {
		decision.CustomCandidateCommitted = true
	}
	// 否则(总 deadline 在退避中耗尽、未写任何响应)：三标志全 false，由调用方写出原生失败错误兜底喵。
	return decision
}

// restoreVirtualModelOriginalRequest 在每次内部候选激活前恢复客户端原始 JSON，再由候选替换顶层 model 喵。
func restoreVirtualModelOriginalRequest(c *gin.Context, originalRequestBody []byte) bool {
	// 喵~防御：空请求体或非 JSON 内容不得恢复，防止用错误数据覆盖当前请求喵。
	if c == nil || c.Request == nil || len(originalRequestBody) == 0 || !gjson.ValidBytes(originalRequestBody) || !strings.HasPrefix(strings.ToLower(c.Request.Header.Get("Content-Type")), "application/json") {
		return false
	}
	return common.ReplaceRequestBody(c, originalRequestBody) == nil
}

// virtualModelAttemptErrorBodyLimit 限制单条候选尝试记录留存的上游错误正文长度喵。
// 与内部候选路径的 4096 上限对齐；自定义候选此前按 64 KiB 存，重试多次会把单请求留存放大到兆级喵。
const virtualModelAttemptErrorBodyLimit = 4096

// virtualModelAttemptErrorBodyTotalLimit 限制单次请求内全部候选尝试记录的错误正文总留存喵。
// 超出后新记录只保留状态码与错误分类，避免高重试次数在高并发下把堆内存打满喵。
const virtualModelAttemptErrorBodyTotalLimit = 256 * 1024

// appendVirtualModelCandidateAttempt 把一次候选尝试的可审计摘要追加到请求级候选尝试切片喵。
func appendVirtualModelCandidateAttempt(c *gin.Context, attempt model.VirtualModelCandidateAttemptRecord) {
	// 喵~防御：空上下文时直接返回，避免空指针喵。
	if c == nil {
		return
	}
	attempts, found := common.GetContextKeyType[*[]model.VirtualModelCandidateAttemptRecord](c, constant.ContextKeyVirtualCandidateAttempts)
	// 喵~防御：切片未初始化时静默跳过，候选尝试记录是日志增强，不阻塞请求主流程喵。
	if !found || attempts == nil || *attempts == nil {
		return
	}
	// 喵~防御：错误正文按单条上限与请求级总上限双重截断，只影响日志详情，不影响计费对账字段喵。
	executionState, foundState := getVirtualModelExecutionState(c)
	attempt.ErrorBody = truncateVirtualModelAttemptErrorBody(executionState, attempt.ErrorBody, foundState)
	*attempts = append(*attempts, attempt)
}

// truncateVirtualModelAttemptErrorBody 按单条与请求级总预算截断错误正文喵。
func truncateVirtualModelAttemptErrorBody(executionState *virtualModelExecutionState, errorBody string, trackBudget bool) string {
	if len(errorBody) == 0 {
		return errorBody
	}
	if len(errorBody) > virtualModelAttemptErrorBodyLimit {
		errorBody = errorBody[:virtualModelAttemptErrorBodyLimit]
	}
	// 无执行状态时只做单条截断，保持既有行为喵。
	if !trackBudget || executionState == nil {
		return errorBody
	}
	if executionState.attemptErrorBodyBytes+len(errorBody) > virtualModelAttemptErrorBodyTotalLimit {
		// 预算耗尽：只保留状态码与错误分类，后续尝试不再留存正文喵。
		return ""
	}
	executionState.attemptErrorBodyBytes += len(errorBody)
	return errorBody
}

// buildVirtualModelAttemptLabel 构造候选尝试的可辨识标识喵。
// custom 引用上游时优先显示调用方传入的真实上游模型名（fallback），internal 与纯直填候选显示候选模型名喵。
func buildVirtualModelAttemptLabel(candidate *model.VirtualModelInternalCandidateSnapshot, fallbackModelName string) string {
	// 喵~防御：调用方明确传入的真实模型名优先（custom 引用上游时为上游条目的真实模型名），避免显示候选占位名喵。
	if strings.TrimSpace(fallbackModelName) != "" {
		return fallbackModelName
	}
	// 喵~防御：候选为空且无真实模型名时回退空标识，避免空指针喵。
	if candidate == nil {
		return ""
	}
	return candidate.RealModelName
}

// currentVirtualModelCandidateSeq 返回当前激活候选在链上的序号（1 起），未激活时返回 0 喵。
func currentVirtualModelCandidateSeq(c *gin.Context) int {
	executionState, foundState := getVirtualModelExecutionState(c)
	// 喵~防御：无执行状态或候选未激活时返回 0，避免越界访问喵。
	if !foundState || executionState.currentCandidateIndex < 0 {
		return 0
	}
	return executionState.currentCandidateIndex + 1
}

// mergeCustomFailureUsage 把一轮候选失败尝试的 usage 累加进候选级待结算 usage 喵。
//
// 用途喵：同一自定义候选按失败规则重试时，每次尝试都真实消耗了上游额度，
// 因此候选级结算要把这些尝试的 token 累加，而不是只保留最后一次喵。
// 输入：候选级待结算 usage（可为 nil）与本次尝试的 usage 喵。
// 输出：累加后的 usage；本次没有 usage 时原样返回已有值，两者都没有时返回 nil 喵。
func mergeCustomFailureUsage(baseUsage *dto.Usage, attemptUsage *dto.Usage) *dto.Usage {
	// 喵~防御：本次没有计费素材时不改动已有累计喵。
	if attemptUsage == nil {
		return baseUsage
	}
	// 首次登记：复制一份，避免后续累加污染调用方持有的 usage 对象喵。
	if baseUsage == nil {
		copiedUsage := *attemptUsage
		return &copiedUsage
	}
	// 逐侧累加 token，保证缓存读/写与多模态分类同样进入候选级计费口径喵。
	baseUsage.PromptTokens += attemptUsage.PromptTokens
	baseUsage.CompletionTokens += attemptUsage.CompletionTokens
	baseUsage.TotalTokens += attemptUsage.TotalTokens
	baseUsage.InputTokens += attemptUsage.InputTokens
	baseUsage.OutputTokens += attemptUsage.OutputTokens
	baseUsage.PromptTokensDetails.CachedTokens += attemptUsage.PromptTokensDetails.CachedTokens
	baseUsage.PromptTokensDetails.CachedCreationTokens += attemptUsage.PromptTokensDetails.CachedCreationTokens
	baseUsage.PromptTokensDetails.CacheWriteTokens += attemptUsage.PromptTokensDetails.CacheWriteTokens
	baseUsage.PromptTokensDetails.CacheCreationInputTokens += attemptUsage.PromptTokensDetails.CacheCreationInputTokens
	baseUsage.PromptTokensDetails.CacheReadInputTokens += attemptUsage.PromptTokensDetails.CacheReadInputTokens
	baseUsage.PromptTokensDetails.TextTokens += attemptUsage.PromptTokensDetails.TextTokens
	baseUsage.PromptTokensDetails.AudioTokens += attemptUsage.PromptTokensDetails.AudioTokens
	baseUsage.PromptTokensDetails.ImageTokens += attemptUsage.PromptTokensDetails.ImageTokens
	baseUsage.ClaudeCacheCreation5mTokens += attemptUsage.ClaudeCacheCreation5mTokens
	baseUsage.ClaudeCacheCreation1hTokens += attemptUsage.ClaudeCacheCreation1hTokens
	return baseUsage
}

// attachVirtualModelCandidateCustomBilling 把自定义候选实际产生的 RMB 计费回填到它的候选尝试记录上喵。
//
// 说明喵：候选尝试记录在候选失败或成功分支就已经追加，而失败候选的结算发生在函数退出时的 defer，
// 因此这里从后往前找最后一次属于该候选、且尚未写入计费的记录回填；找不到记录只留系统日志，
// 已经完成的扣费不受影响（日志展示缺失不改变账目）喵。
func attachVirtualModelCandidateCustomBilling(c *gin.Context, candidateID int, costCents int64, usage *dto.Usage) {
	// 喵~防御：缺少上下文或候选编号时无法定位记录喵。
	if c == nil || candidateID <= 0 {
		return
	}
	candidateAttempts, foundAttempts := common.GetContextKeyType[*[]model.VirtualModelCandidateAttemptRecord](c, constant.ContextKeyVirtualCandidateAttempts)
	// 喵~防御：没有候选尝试序列时只留日志，不影响已经完成的计费喵。
	if !foundAttempts || candidateAttempts == nil {
		common.SysError(fmt.Sprintf("virtual model candidate billing record unavailable: candidate=%d cost_cents=%d", candidateID, costCents))
		return
	}
	// 从后往前找：同一候选的最后一条记录才是本次结算对应的尝试摘要喵。
	for index := len(*candidateAttempts) - 1; index >= 0; index-- {
		candidateAttempt := &(*candidateAttempts)[index]
		if candidateAttempt.CandidateID != candidateID || candidateAttempt.CustomCostCents != 0 {
			continue
		}
		candidateAttempt.CustomCostCents = costCents
		// 失败候选被计费时打上「跳过仍计费」标记，供日志详情区分「白送的候选」与「计费的候选」喵。
		candidateAttempt.BilledOnSkip = !candidateAttempt.Success
		// 估算出的 token 一并落记录，便于管理员核对费用构成喵。
		if usage != nil {
			candidateAttempt.PromptTokens = usage.PromptTokens
			candidateAttempt.CompletionTokens = usage.CompletionTokens
			// 缓存读写同样回填，供日志详情逐候选展示缓存命中与写入喵。
			candidateAttempt.CachedTokens, candidateAttempt.CacheCreationTokens = extractUsageCacheTokens(usage)
		}
		return
	}
	common.SysError(fmt.Sprintf("virtual model candidate billing record not found: candidate=%d cost_cents=%d", candidateID, costCents))
}

// pendingInternalAttemptBilling 读取当前内部候选最近一次尝试按原生口径登记的计费额度喵。
//
// 用途喵：内部候选在放流前被跳过时，service 层已把估算额度登记进请求上下文的计费累计，
// 候选尝试记录需要展示「这一次尝试算了多少」，因此这里取最近一次登记的金额而不是累计值喵。
// 输出：最近一次尝试的额度与 token；没有登记时返回零值（IsZero 为真），记录里就不会出现计费字段喵。
func pendingInternalAttemptBilling(c *gin.Context) relaycommon.VirtualBillingAmount {
	// 喵~防御：缺少上下文时没有登记可读喵。
	if c == nil {
		return relaycommon.VirtualBillingAmount{}
	}
	billing, foundBilling := common.GetContextKeyType[*relaycommon.VirtualBilling](c, constant.ContextKeyVirtualBilling)
	// 喵~防御：普通请求没有计费累计容器，按无登记处理，绝不产生额外计费信息喵。
	if !foundBilling || billing == nil {
		return relaycommon.VirtualBillingAmount{}
	}
	return billing.LastAttempt()
}

// recordVirtualModelCustomSuccess 纯直填 custom 候选成功时写虚拟模型日志喵。
// usage 为候选透传解析出的上游计费信息（可能为 nil），token 计真实值喵。
// requestFirstByteMs 为请求级首字耗时（毫秒），供日志 Timing 展示，未测到时为零喵。
func recordVirtualModelCustomSuccess(c *gin.Context, useTimeSeconds int, usage *dto.Usage, requestFirstByteMs int64) {
	// 喵~防御：缺少上下文时跳过日志，避免空指针喵。
	if c == nil {
		return
	}
	executionState, foundState := getVirtualModelExecutionState(c)
	// 喵~防御：缺少执行状态或模型名时跳过日志，避免脏数据喵。
	if !foundState || executionState == nil || executionState.virtualModelName == "" {
		return
	}
	group := ""
	if executionState.modelRequest != nil {
		group = executionState.modelRequest.Group
	}
	// 喵~防御：空 usage 按零 token 处理，避免空指针喵。
	promptTokens := 0
	completionTokens := 0
	cachedTokens := 0
	cacheCreationTokens := 0
	cacheCreation5mTokens := 0
	cacheCreation1hTokens := 0
	if usage != nil {
		// 缓存读写与 type=8 自定上游共用同一提取口径，usage-logs 的 Tokens 列据此展示喵。
		promptTokens, completionTokens, cachedTokens, cacheCreationTokens, _, _, _, _, cacheCreation5mTokens, cacheCreation1hTokens = splitUpstreamModelUsage(usage)
	}
	// 纯直填 custom 候选以解析出的 usage 填 token；候选尝试序列由日志 Other 承载喵。
	other := map[string]interface{}{
		"virtual_model":    executionState.virtualModelName,
		"final_success":    true,
		"estimated_tokens": usage != nil && usage.BillingUsage != nil && usage.BillingUsage.Estimated,
	}
	// 缓存命中与写入写入 other 的同名字段，前端 Tokens 列与详情页都按这些键展示喵。
	if cachedTokens > 0 {
		other["cached_tokens"] = cachedTokens
	}
	// 缓存写入总量仅在大于零时写入，避免日志出现无意义的 0 字段喵。
	if cacheCreationTokens > 0 {
		other["cache_creation_tokens"] = cacheCreationTokens
	}
	// Claude 语义的 5 分钟缓存写入分类单独展示喵。
	if cacheCreation5mTokens > 0 {
		other["cache_creation_tokens_5m"] = cacheCreation5mTokens
	}
	// Claude 语义的 1 小时缓存写入分类单独展示喵。
	if cacheCreation1hTokens > 0 {
		other["cache_creation_tokens_1h"] = cacheCreation1hTokens
	}
	// 请求级首字耗时写入日志 Timing 展示，纯直填 custom 候选此前未记录首字喵。
	if requestFirstByteMs > 0 {
		other["frt"] = requestFirstByteMs
	}
	model.RecordVirtualModelLog(c, c.GetInt("id"), model.RecordVirtualModelLogParams{
		ModelName:        executionState.virtualModelName,
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		UseTimeSeconds:   useTimeSeconds,
		IsStream:         isUpstreamModelRequestStreaming(c),
		Group:            group,
		Other:            other,
	})
}

// RecordVirtualModelOverallFailure 在虚拟模型请求以失败终局时记录一条 type=9 整体失败日志喵。
// 覆盖 virtual_model_unavailable 中止与内部候选 relay 失败等此前无日志的收尾路径；
// 请求内容写入 Content（日志页「Content」区块自动展示），上游响应体随候选尝试序列 candidates[].error_body 附带喵。
// 防重：以 ContextKeyVirtualModelFailureLogged 标记，abort 与 relay 收尾双路径并发调用只落库一次喵。
func RecordVirtualModelOverallFailure(c *gin.Context, errorClass string, httpStatus int) {
	// 喵~防御：空上下文直接返回，避免空指针喵。
	if c == nil {
		return
	}
	// 喵~防御：已记录过失败日志则跳过，防止 abort 与 relay 收尾双路径重复落库喵。
	if common.GetContextKeyBool(c, constant.ContextKeyVirtualModelFailureLogged) {
		return
	}
	virtualModelName := common.GetContextKeyString(c, constant.ContextKeyVirtualModelName)
	// 喵~防御：非虚拟模型请求或模型名缺失时跳过，普通请求不产生虚拟模型日志喵。
	if virtualModelName == "" {
		return
	}
	// 标记已记录（置于真实写入之前），防止并发收尾路径重复落库喵。
	common.SetContextKey(c, constant.ContextKeyVirtualModelFailureLogged, true)
	// 请求分组：优先取执行状态的候选分组，缺失时回退空串喵。
	group := ""
	useTimeSeconds := 0
	if executionState, foundState := getVirtualModelExecutionState(c); foundState && executionState != nil {
		if executionState.modelRequest != nil {
			group = executionState.modelRequest.Group
		}
		// 总耗时取请求进入虚拟层到当前，供日志 Timing 展示失败请求滞留时长喵。
		useTimeSeconds = int(time.Since(executionState.startTime).Seconds())
	}
	other := map[string]interface{}{
		"virtual_model": virtualModelName,
		"final_success": false,
		"error_class":   errorClass,
		"http_status":   httpStatus,
	}
	// 附加请求路径，供日志详情定位请求入口喵。
	if c.Request != nil && c.Request.URL != nil && c.Request.URL.Path != "" {
		other["request_path"] = c.Request.URL.Path
	}
	// 附加候选尝试序列（含各候选上游错误返回体），供详情「Candidate Attempts」展示喵。
	model.InjectVirtualModelAttempts(c, other)
	model.RecordVirtualModelLog(c, c.GetInt("id"), model.RecordVirtualModelLogParams{
		ModelName:      virtualModelName,
		UseTimeSeconds: useTimeSeconds,
		IsStream:       isUpstreamModelRequestStreaming(c),
		Group:          group,
		Other:          other,
	})
}

// RecordActiveVirtualModelCandidateProbe 记录当前激活候选的被动统计样本喵。
// 供内部候选原生 relay 成功/失败后由外部调用，候选延迟取请求级基准（请求入口到本次探测）喵。
func RecordActiveVirtualModelCandidateProbe(c *gin.Context, success bool, errorClass string) {
	executionState, foundState := getVirtualModelExecutionState(c)
	// 喵~防御：无执行状态或候选越界时跳过，普通请求不产生任何记录喵。
	if !foundState || executionState == nil || executionState.currentCandidateIndex < 0 || executionState.currentCandidateIndex >= len(executionState.executionSnapshot.Candidates) {
		return
	}
	candidate := executionState.executionSnapshot.Candidates[executionState.currentCandidateIndex]
	recordVirtualModelCandidateProbe(c, executionState, candidate.CandidateID, success, errorClass, time.Since(executionState.startTime).Milliseconds())
}

// recordVirtualModelCandidateProbe 记录单个候选节点的被动统计样本与最近一次状态喵。
func recordVirtualModelCandidateProbe(c *gin.Context, executionState *virtualModelExecutionState, candidateID int, success bool, errorClass string, latencyMs int64) {
	// 喵~防御：执行状态或模型名缺失时跳过，避免空指针喵。
	if c == nil || executionState == nil || executionState.virtualModelName == "" {
		return
	}
	// 候选节点的聚合键为 virtual/<模型id>/candidate/<候选id>，全部归入自用固定分组；
	// 用模型编号而不是模型名，避免不同用户的同名虚拟模型共用同一份统计喵。
	probeModelName := model.VirtualModelCandidateProbeKey(executionState.virtualModelID, candidateID)
	// 喵~防御：键构造失败时跳过统计写入，避免把样本写到空键或错误键上喵。
	if probeModelName == "" {
		return
	}
	// 成功样本携带最近一次成功调用的 token/TTFT，失败样本留空喵。
	extras := perfmetrics.EntityProbeExtras{}
	if success {
		extras = executionState.successExtras
	}
	// 喵~防御：样本与状态都先累积到请求级聚合器，收尾一次性落库，避免每尝试各写一次喵。
	executionState.probeAggregate.recordSample(perfmetrics.Sample{Model: probeModelName, Group: perfmetrics.EntityProbeGroupSelf, LatencyMs: latencyMs, Success: success, TtftMs: extras.TtftMs, HasTtft: extras.HasTtft, OutputTokens: extras.OutputTokens, GenerationMs: extras.GenerationMs, CacheHit: extras.CacheHit, CacheSample: extras.CacheSample, CachedTokens: extras.CachedTokens, InputTokens: extras.InputTokens, CacheCreation5mTokens: extras.CacheCreation5mTokens, CacheCreation1hTokens: extras.CacheCreation1hTokens})
	executionState.probeAggregate.record(model.EntityProbeScopeVirtualCandidate, int64(candidateID), int64(executionState.virtualModelID), executionState.ownerUserID, time.Now().Unix(), success, latencyMs, errorClass)
}

// recordVirtualModelProbeSuccess 记录一次虚拟模型成功调用的候选与整体探测样本，并携带 usage/TTFT 喵。
// 上游 usage 可空（未提供计费信息），TTFT 为响应头到达毫秒数，零表示未测到喵。
func recordVirtualModelProbeSuccess(c *gin.Context, executionState *virtualModelExecutionState, candidateID int, usage *dto.Usage, ttftMs int64) {
	// 喵~防御：缺少执行状态或模型名时跳过，避免空指针喵。
	if c == nil || executionState == nil || executionState.virtualModelName == "" {
		return
	}
	extras := perfmetrics.EntityProbeExtras{TtftMs: ttftMs, HasTtft: ttftMs > 0}
	if usage != nil {
		extras.InputTokens = int64(usage.PromptTokens)
		extras.OutputTokens = int64(usage.CompletionTokens)
		extras.CachedTokens = int64(usage.PromptTokensDetails.CachedTokens)
		// 诊断日志：成功调用却输出 token 为零时输出上游 usage 明细，定位虚拟模型输出 token 丢失问题喵。
		if usage.CompletionTokens == 0 && usage.OutputTokens == 0 {
			common.SysError(fmt.Sprintf("virtual model probe success with zero output tokens: model=%s candidate=%d prompt=%d completion=%d input=%d output=%d", executionState.virtualModelName, candidateID, usage.PromptTokens, usage.CompletionTokens, usage.InputTokens, usage.OutputTokens))
		}
	}
	// 候选延迟取请求级基准（请求入口到本次探测），与整体延迟口径一致喵。
	latencyMs := time.Since(executionState.startTime).Milliseconds()
	// 输出 token 吞吐需要生成时长（首字节后耗时）：有 TTFT 时近似为 latency - ttft，否则取总延迟，与内部模型语义对齐喵。
	extras.GenerationMs = virtualModelGenerationMs(latencyMs, ttftMs)
	executionState.successExtras = extras
	recordVirtualModelCandidateProbe(c, executionState, candidateID, true, "", latencyMs)
	RecordVirtualModelOverallProbe(c, true, "")
}

// virtualModelGenerationMs 计算虚拟模型探测样本的生成时长（毫秒），供输出 token 吞吐统计使用喵。
// 有 TTFT 时近似为 latency - ttft，否则取总延迟，与内部模型语义对齐喵。
func virtualModelGenerationMs(latencyMs int64, ttftMs int64) int64 {
	generationMs := latencyMs
	if ttftMs > 0 && latencyMs > ttftMs {
		generationMs = latencyMs - ttftMs
	}
	return generationMs
}

// ApplyVirtualModelSuccessProbe 从 context 读取内部候选成功结算的 usage，并携带 TTFT 填充整体探测样本喵。
// 供 controller/relay.go 在内部候选原生成功结算后调用，普通请求无副作用喵。
func ApplyVirtualModelSuccessProbe(c *gin.Context, ttftMs int64) {
	executionState, foundState := getVirtualModelExecutionState(c)
	// 喵~防御：无执行状态时跳过，普通请求不产生任何写入喵。
	if !foundState || executionState == nil {
		return
	}
	extras := executionState.successExtras
	if usageValue, foundUsage := common.GetContextKey(c, constant.ContextKeyVirtualModelSuccessUsage); foundUsage {
		// 喵~防御：context 里类型不符时跳过，避免类型断言 panic 喵。
		if usage, valid := usageValue.(*dto.Usage); valid && usage != nil {
			extras.InputTokens = int64(usage.PromptTokens)
			extras.OutputTokens = int64(usage.CompletionTokens)
			extras.CachedTokens = int64(usage.PromptTokensDetails.CachedTokens)
		}
	}
	if ttftMs > 0 {
		extras.TtftMs = ttftMs
		extras.HasTtft = true
	}
	// 输出 token 吞吐需要生成时长（首字节后耗时）：有 TTFT 时近似为 latency - ttft，否则取总延迟，与内部模型语义对齐喵。
	extras.GenerationMs = virtualModelGenerationMs(time.Since(executionState.startTime).Milliseconds(), ttftMs)
	executionState.successExtras = extras
}

// virtualModelFirstByteMs 计算虚拟模型请求级首字耗时（new-api 接收请求 → 首次向客户端写响应），单位：毫秒喵。
// 执行函数未打点（非虚拟上下文或响应未写）时返回零，由调用方回退其他口径喵。
func virtualModelFirstByteMs(c *gin.Context) int64 {
	// 喵~防御：空上下文直接返回零喵。
	if c == nil {
		return 0
	}
	firstWriteAt := common.GetContextKeyTime(c, constant.ContextKeyVirtualModelFirstWriteAt)
	// 未打点或尚未写响应时不提供首字喵。
	if firstWriteAt.IsZero() {
		return 0
	}
	executionState, foundState := getVirtualModelExecutionState(c)
	// 喵~防御：缺少执行状态时无法获得请求入口时刻，返回零喵。
	if !foundState || executionState == nil {
		return 0
	}
	firstByteMs := firstWriteAt.Sub(executionState.startTime).Milliseconds()
	// 喵~防御：时钟异常导致的负值按零处理喵。
	if firstByteMs < 0 {
		return 0
	}
	return firstByteMs
}

// RecordVirtualModelOverallProbe 记录虚拟模型整体的被动统计样本喵。
// 任一候选 2xx 成功即整体成功；候选链耗尽或透传失败即整体失败；整体延迟取整次请求耗时喵。
func RecordVirtualModelOverallProbe(c *gin.Context, success bool, errorClass string) {
	executionState, foundState := getVirtualModelExecutionState(c)
	// 喵~防御：无执行状态或已记录过整体结果时跳过，避免重复样本喵。
	if !foundState || executionState == nil || executionState.overallProbeRecorded {
		return
	}
	// 喵~防御：空模型名不产生无意义记录喵。
	if executionState.virtualModelName == "" {
		return
	}
	// 整体统计键按模型编号构造（virtual/<模型id>），避免不同用户的同名模型共用一份统计喵。
	overallProbeKey := model.VirtualModelProbeKey(executionState.virtualModelID)
	// 喵~防御：键构造失败时跳过统计写入，避免把样本写到空键上喵。
	if overallProbeKey == "" {
		return
	}
	executionState.overallProbeRecorded = true
	latencyMs := time.Since(executionState.startTime).Milliseconds()
	// 成功样本携带最近一次成功调用的 token/TTFT，失败样本留空喵。
	extras := perfmetrics.EntityProbeExtras{}
	if success {
		extras = executionState.successExtras
	}
	executionState.probeAggregate.recordSample(perfmetrics.Sample{Model: overallProbeKey, Group: perfmetrics.EntityProbeGroupSelf, LatencyMs: latencyMs, Success: success, TtftMs: extras.TtftMs, HasTtft: extras.HasTtft, OutputTokens: extras.OutputTokens, GenerationMs: extras.GenerationMs, CacheHit: extras.CacheHit, CacheSample: extras.CacheSample, CachedTokens: extras.CachedTokens, InputTokens: extras.InputTokens, CacheCreation5mTokens: extras.CacheCreation5mTokens, CacheCreation1hTokens: extras.CacheCreation1hTokens})
	executionState.probeAggregate.record(model.EntityProbeScopeVirtual, int64(executionState.virtualModelID), 0, executionState.ownerUserID, time.Now().Unix(), success, latencyMs, errorClass)
}

// recordCustomCandidateFailureProbe 记录自定义候选失败及其引用上游模型的失败样本喵。
// hasResponse 表示候选已写出最终响应（请求终结），此时一并记录虚拟模型整体失败喵。
func recordCustomCandidateFailureProbe(c *gin.Context, candidate *model.VirtualModelInternalCandidateSnapshot, hasUpstreamReference bool, referencedUpstreamModel *model.UserUpstreamModel, errorClass string, startTime time.Time, hasResponse bool) {
	executionState, _ := getVirtualModelExecutionState(c)
	// 候选失败延迟取请求级基准（请求入口到本次失败探测），与整体延迟口径一致喵。
	// 喵~防御：缺少执行状态时回退候选级 startTime，保证任何情况下都能记录喵。
	latencyMs := time.Since(startTime).Milliseconds()
	if executionState != nil {
		latencyMs = time.Since(executionState.startTime).Milliseconds()
	}
	recordVirtualModelCandidateProbe(c, executionState, candidate.CandidateID, false, errorClass, latencyMs)
	if hasUpstreamReference && referencedUpstreamModel != nil {
		recordUpstreamModelProbeState(referencedUpstreamModel, false, true, false, errorClass, startTime, upstreamProbeExtras{})
	}
	if hasResponse {
		RecordVirtualModelOverallProbe(c, false, errorClass)
	}
}

// buildVirtualModelCustomFailureAttempt 构造自定义候选一次失败尝试的可审计摘要喵。
// failure 为已规范化的失败信息，retryIndex 为该候选在本候选内已执行的重试序号（0 起）喵。
func buildVirtualModelCustomFailureAttempt(c *gin.Context, candidate *model.VirtualModelInternalCandidateSnapshot, candidateRealModelName string, failure virtualmodelservice.CandidateFailure, retryIndex int, startTime time.Time) model.VirtualModelCandidateAttemptRecord {
	// 喵~防御：上下文或候选缺失时返回零值记录，避免空指针喵。
	if c == nil || candidate == nil {
		return model.VirtualModelCandidateAttemptRecord{}
	}
	return model.VirtualModelCandidateAttemptRecord{
		Seq:          currentVirtualModelCandidateSeq(c),
		CandidateID:  candidate.CandidateID,
		Source:       "custom",
		Label:        buildVirtualModelAttemptLabel(candidate, candidateRealModelName),
		Success:      false,
		StatusCode:   failure.HTTPStatus,
		ErrorClass:   failure.ErrorClass,
		ErrorMessage: failure.ErrorClass,
		// 模型级错误返回体取受限摘要（最多 64 KiB），供详情点击复制喵。
		ErrorBody:  failure.BodyPreview,
		ElapsedMs:  time.Since(startTime).Milliseconds(),
		RetryCount: retryIndex,
	}
}

// recordVirtualModelCustomCommittedFailure 收尾「自定义候选响应已部分提交后才失败」的场景喵。
// 典型触发：流式响应已向客户端写出字节后中途断流、超时或本地写失败，响应无法撤销也无法再切换候选喵。
// 此前该场景既不 append 尝试记录也不落整体失败日志，请求全程无留痕；本函数补齐两件事喵：
// 1. 把本次失败追加进候选尝试序列，供日志详情 Candidate Attempts 展示喵；
// 2. 补写 type=9 整体失败日志（防重标记保证与 abort 钩子、relay 收尾不重复落库）喵。
// 同时按既有语义记录候选失败与整体失败的实体状态样本喵。
func recordVirtualModelCustomCommittedFailure(c *gin.Context, candidate *model.VirtualModelInternalCandidateSnapshot, candidateRealModelName string, failure virtualmodelservice.CandidateFailure, hasUpstreamReference bool, referencedUpstreamModel *model.UserUpstreamModel, retryIndex int, startTime time.Time) {
	// 喵~防御：上下文或候选缺失时直接返回，避免空指针喵。
	if c == nil || candidate == nil {
		return
	}
	// 把本次失败追加进候选尝试序列，确保整体失败日志里能看到该候选喵。
	appendVirtualModelCandidateAttempt(c, buildVirtualModelCustomFailureAttempt(c, candidate, candidateRealModelName, failure, retryIndex, startTime))
	// 实体状态检测：响应已部分提交但仍失败，记录候选失败与虚拟模型整体失败喵。
	recordCustomCandidateFailureProbe(c, candidate, hasUpstreamReference, referencedUpstreamModel, failure.ErrorClass, startTime, true)
	// 补写 type=9 整体失败日志：错误分类用规范化稳定分类，状态码统一 502 表示上游侧失败喵。
	RecordVirtualModelOverallFailure(c, failure.ErrorClass, http.StatusBadGateway)
}

// resolveCustomCandidateExecutionTimeoutSeconds 解析一次自定义候选执行的墙钟超时（秒）喵。
// 输入：候选级失败规则、模型级全局失败规则、候选是否引用自定义上游、被引用条目的超时配置、候选级超时喵。
// 输出：最终执行超时（秒），无论候选来源如何都不会超过 600 秒硬顶喵。
// 规则：失败规则显式配置的超时阈值优先（让「超过 N 秒判定超时」真正生效）；
// 未配置时，引用自定义上游的候选以被引用条目为准（未配置、负数或超出硬顶一律回退 600s 硬顶），
// 直填 url+key 的候选回退候选级超时，与自用上游共用同一 600s 硬超时口径喵。
func resolveCustomCandidateExecutionTimeoutSeconds(candidateRules []model.VirtualModelFailureRule, globalRules []model.VirtualModelFailureRule, hasUpstreamReference bool, upstreamModelTimeoutSeconds int, candidateTimeoutSeconds int) int {
	// 兜底值默认取候选级超时，覆盖直填 url+key 节点与未引用上游的历史语义喵。
	fallbackTimeoutSeconds := candidateTimeoutSeconds
	// 引用自定义上游的 url+key 节点：超时以被引用条目为准，并复用自用上游的 600s 硬顶规整喵。
	if hasUpstreamReference {
		fallbackTimeoutSeconds = resolveUserUpstreamModelTimeoutSeconds(upstreamModelTimeoutSeconds)
	}
	return virtualmodelservice.ResolveFailureTimeoutSeconds(candidateRules, globalRules, fallbackTimeoutSeconds)
}

// executeCustomVirtualModelCandidate 在当前 middleware 生命周期内安全完成单次自定义候选透传喵。
// executionSnapshot 提供候选级与模型级全局兜底失败规则，候选未配置规则时自动回退全局规则喵。
func executeCustomVirtualModelCandidate(c *gin.Context, candidate *model.VirtualModelInternalCandidateSnapshot, executionSnapshot *model.VirtualModelExecutionSnapshot) bool {
	// 喵~防御：自定义候选必须存在，缺失时绝不尝试外发请求喵。
	if c == nil || candidate == nil {
		abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
		return false
	}
	// 记录请求起始时间供结算耗时使用喵。
	startTime := time.Now()
	// 从候选级与模型级全局失败规则解析流式探测参数，供候选透传的放流前探测使用喵。
	probeParameters := virtualmodelservice.ResolveProbeParameters(executionSnapshot.FailureRulesByCandidateID[candidate.CandidateID], executionSnapshot.GlobalFailureRules)
	// 解析候选执行来源：引用用户上游模型条目或直填凭据喵。
	hasUpstreamReference := candidate.UpstreamModelID != nil && *candidate.UpstreamModelID > 0
	var referencedUpstreamModel *model.UserUpstreamModel
	// referencedUpstreamTimeoutSeconds 记录被引用自定义上游条目配置的调用超时（秒），供候选执行超时兜底使用喵。
	var referencedUpstreamTimeoutSeconds int
	var baseURL string
	var apiKey string
	candidateRealModelName := candidate.RealModelName
	candidateAuthStyle := candidate.AuthStyle
	// 喵~防御：引用用户上游模型时以条目为准实时加载，缺失或越权按候选不可用处理喵。
	if hasUpstreamReference {
		loadedModel, loadError := model.GetUserUpstreamModelByOwnerID(*candidate.UpstreamModelID, c.GetInt("id"))
		if loadError != nil {
			abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
			return false
		}
		referencedUpstreamModel = loadedModel
		// 请求前硬检查：有价引用上游模型受余额与可用额度约束；免费模型(单价规范化为0)费用恒 0，豁免三账户>0喵。
		if !model.IsUserUpstreamModelFree(referencedUpstreamModel) {
			if referencedUpstreamModel.BalanceCents <= 0 {
				abortUpstreamModelQuotaExhausted(c)
				return false
			}
			if referencedUpstreamModel.AvailableCents <= 0 {
				abortUpstreamModelQuotaExhausted(c)
				return false
			}
		}
		decryptedBaseURL, decryptBaseURLError := virtualmodelservice.DecryptCredential(referencedUpstreamModel.EncryptedBaseURL, referencedUpstreamModel.CredentialVersion)
		decryptedAPIKey, decryptAPIKeyError := virtualmodelservice.DecryptCredential(referencedUpstreamModel.EncryptedAPIKey, referencedUpstreamModel.CredentialVersion)
		// 喵~防御：条目凭据不可用时返回受控不可用错误喵。
		if decryptBaseURLError != nil || decryptAPIKeyError != nil {
			abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
			return false
		}
		baseURL = decryptedBaseURL
		apiKey = decryptedAPIKey
		candidateRealModelName = referencedUpstreamModel.RealModelName
		candidateAuthStyle = model.VirtualModelAuthStyle(referencedUpstreamModel.AuthStyle)
		// 记录条目配置的调用超时：未配置为零，由执行超时解析统一回退 600s 硬顶喵。
		referencedUpstreamTimeoutSeconds = referencedUpstreamModel.TimeoutSeconds
		// 活跃请求标签补全：引用上游候选的快照 RealModelName 可能为空，解析出真实模型名后更新运行状态，
		// 让「正在选择候选」在候选开始被调用时转为「正在调用 <真实模型名>」喵。
		displayLabel := candidateRealModelName
		if strings.TrimSpace(displayLabel) == "" {
			displayLabel = referencedUpstreamModel.UserUpstreamModelName()
		}
		if executionState, foundState := getVirtualModelExecutionState(c); foundState && executionState != nil && executionState.inflightRequestID != "" {
			if candidateSeq := common.GetContextKeyInt(c, constant.ContextKeyVirtualCandidateSeq); candidateSeq > 0 {
				UpdateVirtualModelInflightCandidate(int64(executionState.virtualModelID), executionState.inflightRequestID, candidateSeq, displayLabel)
			}
		}
	} else {
		// 喵~防御：直填候选必须带有完整加密凭据和模型配置，缺失时绝不尝试外发请求喵。
		if strings.TrimSpace(candidate.EncryptedBaseURL) == "" || strings.TrimSpace(candidate.EncryptedAPIKey) == "" || strings.TrimSpace(candidate.RealModelName) == "" {
			abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
			return false
		}
		decryptedBaseURL, decryptBaseURLError := virtualmodelservice.DecryptCredential(candidate.EncryptedBaseURL, candidate.CredentialVersion)
		decryptedAPIKey, decryptAPIKeyError := virtualmodelservice.DecryptCredential(candidate.EncryptedAPIKey, candidate.CredentialVersion)
		// 喵~防御：凭据密文篡改、主密钥缺失或解密失败均只返回受控不可用错误，不泄露秘密或密文状态喵。
		if decryptBaseURLError != nil || decryptAPIKeyError != nil {
			abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
			return false
		}
		baseURL = decryptedBaseURL
		apiKey = decryptedAPIKey
	}
	// 候选执行墙钟超时：失败规则显式配置的超时阈值优先，未配置时按候选来源取兜底值喵。
	// 引用自定义上游的 url+key 节点以被引用条目的超时为准（未配置或超出硬顶一律回退 600s 硬顶，最大值 600 秒），
	// 直填 url+key 的节点回退候选级超时，保证「超过 N 秒判定超时」与节点自身配置都真正生效喵。
	ruleTimeoutSeconds := resolveCustomCandidateExecutionTimeoutSeconds(executionSnapshot.FailureRulesByCandidateID[candidate.CandidateID], executionSnapshot.GlobalFailureRules, hasUpstreamReference, referencedUpstreamTimeoutSeconds, candidate.TimeoutSeconds)
	// 候选级与模型级全局兜底规则均随请求快照传入，禁止在候选执行期间二次读取已可能被控制面替换的规则喵。
	maximumRetries := candidate.MaxRetries
	// 喵~防御：自定义候选重试次数与控制面上限一致，并由总请求 deadline 进一步约束喵。
	if maximumRetries < 0 {
		maximumRetries = 0
	}
	if maximumRetries > 20 {
		maximumRetries = 20
	}
	// 请求前预扣：引用上游模型时按请求体估算费用并原子预扣三账户，避免单次调用超出用户设置限额喵。
	preConsumedCents := int64(0)
	var preConsumeError error
	settled := false
	// pendingFailureUsage 累积本候选「上游已被调用但没有被采用」时整理出的 usage，退出时按原生口径结算喵。
	var pendingFailureUsage *dto.Usage
	if hasUpstreamReference && referencedUpstreamModel != nil {
		preConsumedCents, preConsumeError = preConsumeUserUpstreamModelCharge(c, referencedUpstreamModel, false)
		// 喵~防御：预扣失败（余额/可用任一不足）直接 403 拒绝，与自用上游模型预扣语义一致喵。
		if preConsumeError != nil {
			abortUpstreamModelQuotaExhausted(c)
			return false
		}
		// 请求未完成差额结算前持有的预扣，由成功结算、失败候选结算或全额退款三选一释放喵。
		defer func() {
			// 喵~防御：无预扣或已结算（成功或已按失败 usage 结算过）时无需再动账户喵。
			if preConsumedCents <= 0 || settled {
				return
			}
			// 口径统一：候选虽未被采用，但上游已被调用且拿得到 usage 时按原生口径结算，
			// 与 internal 候选「被跳过也计费」保持一致；差额调整会自动退还多扣的部分喵。
			if pendingFailureUsage != nil {
				costCents, settlementException := applyUserUpstreamModelCharge(referencedUpstreamModel.OwnerUserID, referencedUpstreamModel, pendingFailureUsage, false, preConsumedCents)
				// 记系统日志便于审计结算异常，但不影响已完成的候选链决策喵。
				if settlementException {
					common.SysError(fmt.Sprintf("virtual model custom candidate settlement exception: candidate=%d cost_cents=%d", candidate.CandidateID, costCents))
				}
				// 把实际 RMB 计费挂到该候选的尝试记录上，供日志详情展示候选级费用喵。
				attachVirtualModelCandidateCustomBilling(c, candidate.CandidateID, costCents, pendingFailureUsage)
				settled = true
				return
			}
			// 完全拿不到计费素材时退化为原有语义：全额退还预扣，避免额度被永久锁定喵。
			if refundError := model.AdjustUserUpstreamModelCharge(referencedUpstreamModel.ID, referencedUpstreamModel.OwnerUserID, -preConsumedCents, false); refundError != nil {
				common.SysError("virtual model custom pre-consume refund failed: " + refundError.Error())
			}
			settled = true
		}()
	}
	for retryIndex := 0; retryIndex <= maximumRetries; retryIndex++ {
		// 喵~防御：候选重试前检查全局 deadline 与取消状态，防止单个 custom 候选耗尽请求预算后继续外发喵。
		if executionState, foundState := getVirtualModelExecutionState(c); foundState && ((!executionState.requestDeadline.IsZero() && !time.Now().Before(executionState.requestDeadline)) || c.Request == nil || c.Request.Context().Err() != nil) {
			return false
		}
		var executionError error
		var executionUsage *dto.Usage
		// 引用上游模型分支的透传结果提升到外层作用域，供成功路径提取 TTFT/usage 喵。
		var executionResult *virtualmodelservice.UserUpstreamModelExecutionResult
		if hasUpstreamReference {
			// 流转伪流开关随执行状态读取，引用上游候选与直填候选一致生效喵。
			fakeStreamEnabled := false
			if executionState, foundState := getVirtualModelExecutionState(c); foundState {
				fakeStreamEnabled = executionState.fakeStreamEnabled
			}
			// 引用用户上游模型：走带 usage 解析的独立透传，返回解析结果供结算喵。
			executionResult = virtualmodelservice.ExecuteUserUpstreamModel(c, virtualmodelservice.CustomCandidateExecutionInput{
				BaseURL:        baseURL,
				APIKey:         apiKey,
				RealModelName:  candidateRealModelName,
				AuthStyle:      candidateAuthStyle,
				TimeoutSeconds: ruleTimeoutSeconds,
				// 流式探测参数随候选执行传入，供放流前健康探测使用喵。
				StallTimeoutSeconds:      probeParameters.StallTimeoutSeconds,
				MinContentChars:          probeParameters.MinContentChars,
				ProbeTotalTimeoutSeconds: probeParameters.ProbeTotalTimeoutSeconds,
				// 引用上游模型的请求定制：自定义请求头与字段替换随条目配置传入喵。
				CustomHeaders:     referencedUpstreamModel.CustomHeaders,
				FieldReplacements: referencedUpstreamModel.FieldReplacements,
				FakeStreamEnabled: fakeStreamEnabled,
			})
			executionError = executionResult.Err
			executionUsage = executionResult.Usage
		} else {
			// 流转伪流开关随执行状态读取，引用上游候选与直填候选一致生效喵。
			fakeStreamEnabled := false
			if executionState, foundState := getVirtualModelExecutionState(c); foundState {
				fakeStreamEnabled = executionState.fakeStreamEnabled
			}
			// 纯直填 custom 候选：透传并解析 usage/TTFT 返回，供结算与状态探测使用喵。
			customExecutionResult := virtualmodelservice.ExecuteCustomCandidate(c, virtualmodelservice.CustomCandidateExecutionInput{
				BaseURL:        baseURL,
				APIKey:         apiKey,
				RealModelName:  candidateRealModelName,
				AuthStyle:      candidateAuthStyle,
				TimeoutSeconds: ruleTimeoutSeconds,
				// 流式探测参数随候选执行传入，供放流前健康探测使用喵。
				StallTimeoutSeconds:      probeParameters.StallTimeoutSeconds,
				MinContentChars:          probeParameters.MinContentChars,
				ProbeTotalTimeoutSeconds: probeParameters.ProbeTotalTimeoutSeconds,
				FakeStreamEnabled:        fakeStreamEnabled,
			})
			executionError = customExecutionResult.Err
			executionUsage = customExecutionResult.Usage
			executionResult = &virtualmodelservice.UserUpstreamModelExecutionResult{Usage: customExecutionResult.Usage, TtftMs: customExecutionResult.TtftMs}
		}
		// 候选失败但上游已产生消耗（卡流/断流被跳过、放流后中途失败等）：累积 usage 供退出时按原生口径结算喵。
		if executionError != nil && executionUsage != nil {
			pendingFailureUsage = mergeCustomFailureUsage(pendingFailureUsage, executionUsage)
		}
		// 成功响应已由透传器直接写出，此时仅清除请求开始前已观察到的历史冻结并中止后续 controller relay 喵。
		if executionError == nil {
			// 请求级耗时基准：总耗时取请求入口到当前，首字取首次写响应时刻减请求入口喵。
			// 喵~防御：缺少执行状态或未打点时回退候选级计时，保证任何情况下都能写日志喵。
			requestExecutionState, foundRequestState := getVirtualModelExecutionState(c)
			requestElapsedMs := time.Since(startTime).Milliseconds()
			if foundRequestState && requestExecutionState != nil && !requestExecutionState.startTime.IsZero() {
				requestElapsedMs = time.Since(requestExecutionState.startTime).Milliseconds()
			}
			// 首字口径：取代理首次向客户端写字节的时刻（与客户端感知一致），
			// 未打点时回退上游响应头到达时刻，再回退总耗时近似喵。
			// 主人注意：探测已把推理增量计入内容，长思考模型会在思考阶段就放流，
			// 首次写客户端的时刻与上游首字接近，因此这里以写客户端时刻为准喵。
			requestFirstByteMs := virtualModelFirstByteMs(c)
			if requestFirstByteMs <= 0 {
				requestFirstByteMs = executionResult.TtftMs
			}
			// 喵~防御：仍未测到时回退总耗时近似首字喵。
			if requestFirstByteMs <= 0 {
				requestFirstByteMs = requestElapsedMs
			}
			// 缓存读写与日志主行同口径提取，供候选尝试明细展示缓存用量喵。
			attemptCachedTokens, attemptCacheCreationTokens := extractUsageCacheTokens(executionUsage)
			// 先记录该 custom 候选成功尝试摘要，确保后续日志写入时候选序列已包含本次成功（否则首个候选直接成功时详情会为空）喵。
			appendVirtualModelCandidateAttempt(c, model.VirtualModelCandidateAttemptRecord{
				Seq:         currentVirtualModelCandidateSeq(c),
				CandidateID: candidate.CandidateID,
				Source:      "custom",
				Label:       buildVirtualModelAttemptLabel(candidate, candidateRealModelName),
				Success:     true,
				StatusCode:  http.StatusOK,
				// 候选尝试序列展示该候选自己的耗时（模型级口径）：首字取上游响应头到达，总耗时取候选启动到当前喵。
				TtftMs:              executionResult.TtftMs,
				ElapsedMs:           time.Since(startTime).Milliseconds(),
				RetryCount:          retryIndex,
				CachedTokens:        attemptCachedTokens,
				CacheCreationTokens: attemptCacheCreationTokens,
			})
			// 引用上游模型成功时结算独立 RMB 计费并写虚拟模型日志（上下文已把类型覆盖为 9）喵。
			if hasUpstreamReference && referencedUpstreamModel != nil {
				requestGroup := ""
				if executionState, foundState := getVirtualModelExecutionState(c); foundState && executionState.modelRequest != nil {
					requestGroup = executionState.modelRequest.Group
				}
				// 结算总耗时取请求入口到当前，首字取请求级首次写响应，与虚拟模型日志口径一致喵。
				successCostCents := settleUserUpstreamModelCharge(c, referencedUpstreamModel.OwnerUserID, referencedUpstreamModel, executionUsage, requestGroup, isUpstreamModelRequestStreaming(c), int(requestElapsedMs/1000), false, requestFirstByteMs, preConsumedCents)
				// 已按差额结算完毕，defer 不再退还预扣喵。
				settled = true
				// 把实收 RMB 计费回填到本次成功候选的尝试记录，供日志详情逐候选对账喵。
				attachVirtualModelCandidateCustomBilling(c, candidate.CandidateID, successCostCents, executionUsage)
				// 实体状态检测：引用上游模型成功，同时记录上游模型自用维度成功喵。
				recordUpstreamModelProbeState(referencedUpstreamModel, false, true, true, "", startTime, buildUpstreamProbeExtras(executionResult))
			} else {
				// 统计级别为按候选时，自定义候选的统计聚合改用候选模型名喵。
				if executionState, foundState := getVirtualModelExecutionState(c); foundState && executionState != nil && executionState.statsScope != "" && executionState.statsLevel == model.VirtualModelStatsCandidate {
					common.SetContextKey(c, constant.ContextKeyVirtualModelStatsModelName, candidateRealModelName)
				}
				// 纯直填 custom 候选成功：写虚拟模型日志（携带解析出的 usage 与请求级首字，token 计真实值）喵。
				recordVirtualModelCustomSuccess(c, int(requestElapsedMs/1000), executionUsage, requestFirstByteMs)
			}
			// 实体状态检测：自定义候选成功，记录候选成功与虚拟模型整体成功（携带 usage/请求级首字）喵。
			executionState, _ := getVirtualModelExecutionState(c)
			recordVirtualModelProbeSuccess(c, executionState, candidate.CandidateID, executionUsage, requestFirstByteMs)
			identityDigest := virtualmodelservice.CustomCandidateIdentityDigest(*candidate)
			// 喵~防御：只清除请求开始时观察到的历史冻结，避免并发失败请求写入的新冻结被成功响应误删喵。
			expectedUpdatedTime := int64(0)
			if executionState, foundState := getVirtualModelExecutionState(c); foundState {
				if freezeState, foundFreezeState := executionState.automaticFreezeStatesByIdentity[identityDigest]; foundFreezeState {
					expectedUpdatedTime = freezeState.UpdatedTime
				}
			}
			if expectedUpdatedTime > 0 {
				// 喵~防御：冻结清理失败不影响已提交成功响应，仅保留后续请求可能继续跳过该候选的保守状态喵。
				// 清理按模型属主归属：全局虚拟模型归系统级属主 0，所有调用者共用同一份冻结状态喵。
				_ = model.ClearVirtualModelCustomFreezeState(virtualModelStateOwnerUserID(c), identityDigest, expectedUpdatedTime, common.GetTimestamp())
			}
			// 成功即打断规则级连续失败序列：清除该自定义候选在所有失败规则下的计数喵。
			if clearError := virtualmodelservice.ClearCandidateRuleConsecutiveFailures(virtualModelStateOwnerUserID(c), *candidate); clearError != nil {
				common.SysError("failed to clear virtual model rule failure counters: " + clearError.Error())
			}
			c.Abort()
			return false
		}
		customFailure := &virtualmodelservice.CustomCandidateExecutionFailure{}
		// 喵~防御：非结构化异常不能参与规则匹配或重试；若响应已提交则只中止，避免重复错误响应喵。
		if !errors.As(executionError, &customFailure) {
			if c.Writer != nil && c.Writer.Written() {
				// 响应已部分提交但仍失败：追加失败尝试并补写整体失败日志，保证请求留痕喵。
				recordVirtualModelCustomCommittedFailure(c, candidate, candidateRealModelName, virtualmodelservice.NormalizeCandidateFailure(0, nil, nil, executionError), hasUpstreamReference, referencedUpstreamModel, retryIndex, startTime)
				c.Abort()
				return false
			}
			// 实体状态检测：非结构化异常记录候选失败与虚拟模型整体失败喵。
			recordCustomCandidateFailureProbe(c, candidate, hasUpstreamReference, referencedUpstreamModel, "upstream_unavailable", startTime, true)
			abortWithOpenAiMessage(c, http.StatusBadGateway, "virtual model custom upstream is unavailable", types.ErrorCode("virtual_model_unavailable"))
			return false
		}
		// 喵~防御：响应已提交（如伪流回放写入失败）后的结构化失败不得再二次分发，
		// 否则 retry 会重放、next 会激活下一候选、passthrough 会再次 WriteHeader，全部产生二次响应喵。
		if c.Writer != nil && c.Writer.Written() {
			// 响应已部分提交但仍失败：追加失败尝试并补写整体失败日志，保证请求留痕喵。
			recordVirtualModelCustomCommittedFailure(c, candidate, candidateRealModelName, customFailure.Failure, hasUpstreamReference, referencedUpstreamModel, retryIndex, startTime)
			c.Abort()
			return false
		}
		// 候选失败后按规则决策动作；断流与普通失败统一走失败规则（候选规则优先，无则全局兜底），目标模式断流措施已由全局兜底规则代替喵。
		failureDecision := virtualmodelservice.DecideVirtualModelFailure(executionSnapshot, candidate.CandidateID, customFailure.Failure)
		action, freezeSeconds, ruleRetryCount := failureDecision.Action, failureDecision.FreezeSeconds, failureDecision.RetryCount
		// 记录该 custom 候选的失败尝试摘要，供最终日志展示候选链故障转移过程喵。
		appendVirtualModelCandidateAttempt(c, buildVirtualModelCustomFailureAttempt(c, candidate, candidateRealModelName, customFailure.Failure, retryIndex, startTime))
		// 计数按模型属主归属：全局虚拟模型归系统级属主 0，所有调用者共用同一份失败计数喵。
		ownerUserID := virtualModelStateOwnerUserID(c)
		// 规则级连续失败阈值：只统计"匹配当前选中规则"的失败，其它错误类型既不计数也不清零喵。
		ruleFroze, ruleFreezeError := virtualmodelservice.RecordCandidateRuleConsecutiveFailure(ownerUserID, *candidate, failureDecision, common.GetTimestamp())
		// 喵~防御：规则级计数写入失败时保守中止候选链，避免上游故障扩大为循环请求喵。
		if ruleFreezeError != nil {
			// 实体状态检测：计数写入失败终结候选链，记录候选失败与整体失败喵。
			recordCustomCandidateFailureProbe(c, candidate, hasUpstreamReference, referencedUpstreamModel, customFailure.Failure.ErrorClass, startTime, true)
			abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
			return false
		}
		// 规则级阈值命中：按该规则的冻结秒数冻结候选并同步内存快照喵。
		if ruleFroze {
			identityDigest := virtualmodelservice.CustomCandidateIdentityDigest(*candidate)
			ruleFrozenUntil := common.GetTimestamp() + int64(failureDecision.FreezeSeconds)
			freezeError := model.UpsertVirtualModelCustomFreezeState(ownerUserID, identityDigest, ruleFrozenUntil, customFailure.Failure.ErrorClass, common.GetTimestamp())
			// 喵~防御：冻结状态写入失败时保守中止候选链，与 action=freeze 的失败处理保持一致喵。
			if freezeError != nil {
				recordCustomCandidateFailureProbe(c, candidate, hasUpstreamReference, referencedUpstreamModel, customFailure.Failure.ErrorClass, startTime, true)
				abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
				return false
			}
			// 同步内存快照，让本次请求后续候选激活立即跳过刚冻结的自定义候选喵。
			if currentState, foundState := getVirtualModelExecutionState(c); foundState {
				currentState.automaticFreezeStatesByIdentity[identityDigest] = model.VirtualModelCustomFreezeState{IdentityDigest: identityDigest, FrozenUntil: ruleFrozenUntil}
			}
		}
		// 自动避险独立于失效规则：候选配置了连续失败阈值时，无论失效规则决策为何都累计连续失败，达阈值即冻结退避喵。
		hedgeFroze, hedgeError := virtualmodelservice.RecordCandidateAutoHedge(ownerUserID, *candidate, customFailure.Failure, common.GetTimestamp())
		// 喵~防御：连续失败计数写入失败时保守中止候选链，避免上游故障扩大为循环请求喵。
		if hedgeError != nil {
			// 实体状态检测：计数写入失败终结候选链，记录候选失败与整体失败喵。
			recordCustomCandidateFailureProbe(c, candidate, hasUpstreamReference, referencedUpstreamModel, customFailure.Failure.ErrorClass, startTime, true)
			abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
			return false
		}
		// 同步内存快照：自动避险达阈值冻结后，本次请求后续候选激活立即跳过刚冻结的自定义候选喵。
		if hedgeFroze {
			identityDigest := virtualmodelservice.CustomCandidateIdentityDigest(*candidate)
			executionState, foundState := getVirtualModelExecutionState(c)
			if foundState {
				executionState.automaticFreezeStatesByIdentity[identityDigest] = model.VirtualModelCustomFreezeState{IdentityDigest: identityDigest, FrozenUntil: common.GetTimestamp() + int64(candidate.HedgeFreezeSeconds)}
			}
		}
		// 任一阈值（规则级或自动避险）本次触发冻结时都不再重试当前候选，直接进入候选切换喵。
		candidateFroze := hedgeFroze || ruleFroze
		// 断流 retry 用规则级最大重试次数优先，未配置时回退候选 MaxRetries 喵。
		maxCustomRetries := maximumRetries
		if ruleRetryCount > 0 {
			maxCustomRetries = ruleRetryCount
		}
		if action == model.VirtualModelActionRetry && retryIndex < maxCustomRetries && !candidateFroze {
			// 退避基数取管理员配置的最低重试间隔（默认 1 秒），按已重试次数指数增长并 30 秒封顶喵。
			retryDelay := time.Duration(virtualmodelservice.RetryBackoffSeconds(retryIndex)) * time.Second
			// 喵~防御：退避等待必须响应客户端取消和总 deadline，避免断开请求仍占用 goroutine 和连接喵。
			if executionState, foundState := getVirtualModelExecutionState(c); foundState && !executionState.requestDeadline.IsZero() {
				remainingDuration := time.Until(executionState.requestDeadline)
				if remainingDuration <= 0 {
					// 实体状态检测：总 deadline 耗尽导致候选无法继续，记录候选失败喵。
					recordCustomCandidateFailureProbe(c, candidate, hasUpstreamReference, referencedUpstreamModel, customFailure.Failure.ErrorClass, startTime, false)
					return false
				}
				retryDelay = min(retryDelay, remainingDuration)
			}
			// 实体状态检测：每次重试尝试都独立计数，进入退避前先记录本次候选失败，
			// 避免后续重试成功把中间失败 try 从候选节点与引用上游模型的可用性里洗掉喵。
			recordCustomCandidateFailureProbe(c, candidate, hasUpstreamReference, referencedUpstreamModel, customFailure.Failure.ErrorClass, startTime, false)
			select {
			case <-time.After(retryDelay):
				continue
			case <-c.Request.Context().Done():
				// 本次失败的 try 已在上方记录，这里只需结束候选执行，避免重复计数喵。
				return false
			}
		}
		if action == model.VirtualModelActionFreeze && freezeSeconds > 0 {
			identityDigest := virtualmodelservice.CustomCandidateIdentityDigest(*candidate)
			frozenUntil := common.GetTimestamp() + int64(freezeSeconds)
			freezeError := model.UpsertVirtualModelCustomFreezeState(ownerUserID, identityDigest, frozenUntil, customFailure.Failure.ErrorClass, common.GetTimestamp())
			// 喵~防御：冻结状态写入失败不会降级为继续重试，避免上游故障扩大为循环请求喵。
			if freezeError != nil {
				// 实体状态检测：冻结写入失败终结候选链，记录候选失败与整体失败喵。
				recordCustomCandidateFailureProbe(c, candidate, hasUpstreamReference, referencedUpstreamModel, customFailure.Failure.ErrorClass, startTime, true)
				abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
				return false
			}
		}
		if action == model.VirtualModelActionPassthrough {
			// 实体状态检测：透传失败终结请求，记录候选失败与整体失败喵。
			recordCustomCandidateFailureProbe(c, candidate, hasUpstreamReference, referencedUpstreamModel, customFailure.Failure.ErrorClass, startTime, true)
			// 喵~防御：仅回传已受限缓冲的上游错误正文和过滤后的响应头，禁止写入 hop-by-hop 字段喵。
			virtualmodelservice.CopyCustomPassthroughResponse(c.Writer, customFailure.ResponseHeaders, customFailure.Failure.HTTPStatus, customFailure.ResponseBody)
			c.Abort()
			return false
		}
		// 实体状态检测：next、freeze 与不可继续 retry 后候选终态失败，记录候选失败（整体结果由候选链终局决定）喵。
		recordCustomCandidateFailureProbe(c, candidate, hasUpstreamReference, referencedUpstreamModel, customFailure.Failure.ErrorClass, startTime, false)
		// next、freeze 和不可继续 retry 交由候选链尝试后续候选喵。
		return false
	}
	return false
}

// applyInternalVirtualModelCandidate 将内部候选的真实模型和分组写入原生分发语义喵。
func applyInternalVirtualModelCandidate(c *gin.Context, modelRequest *ModelRequest, virtualModelName string, candidate *model.VirtualModelInternalCandidateSnapshot) bool {
	// 喵~防御：候选字段必须完整、分组不能使用 auto，避免虚拟模型绕过分组边界或递归路由喵。
	if modelRequest == nil || candidate == nil || strings.TrimSpace(candidate.GroupName) == "" || candidate.GroupName == "auto" || strings.TrimSpace(candidate.RealModelName) == "" {
		abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "virtual model execution is not available", types.ErrorCode("virtual_model_unavailable"))
		return false
	}
	// 喵~防御：指定 Channel 与候选分组语义互斥，防止固定 Channel 绕过候选的安全选择边界喵。
	// 上游已将 token 指定渠道收敛进 pin 机制（PinSourceToken），故此处改用 ResolvedPin 等价判断喵。
	if tokenPin, tokenPinned, _ := service.GetChannelConstraints(c).ResolvedPin(); tokenPinned && tokenPin.Source == taskdto.PinSourceToken {
		abortWithOpenAiMessage(c, http.StatusBadRequest, "virtual models do not support a specific channel", types.ErrorCode("virtual_model_invalid_request"))
		return false
	}
	// 喵~防御：候选模型仍需通过当前 Token 模型白名单，显式 API Key binding 不得绕过该既有限制喵。
	if common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled) {
		allowedModels, foundLimit := common.GetContextKey(c, constant.ContextKeyTokenModelLimit)
		modelLimit, validLimit := allowedModels.(map[string]bool)
		// 全局虚拟模型的候选由管理员配置，调用者只需要在白名单里放行 virtual/<名字>；
		// 个人虚拟模型保持校验候选真实模型名的既有行为喵。
		limitModelName := candidate.RealModelName
		limitMatchingModelName := ratio_setting.FormatMatchingModelName(candidate.RealModelName)
		if isGlobalVirtualModelRequest(c) {
			limitModelName = virtualModelName
			limitMatchingModelName = ratio_setting.FormatMatchingModelName(virtualModelName)
		}
		if !foundLimit || !validLimit || (!modelLimit[limitModelName] && !modelLimit[limitMatchingModelName]) {
			abortWithOpenAiMessage(c, http.StatusForbidden, "token does not have access to the virtual model candidate", types.ErrorCode("virtual_model_not_found"))
			return false
		}
	}
	// 喵~防御：候选分组必须属于当前 API Key 的可访问范围，避免私有模型升级调用方权限喵。
	// 候选级跨权限开关开启时跳过这道检查：管理员明确允许无权用户调用该候选并按候选价格计价喵。
	if !candidate.AllowCrossGroupCall && !service.GetRequestUserGroupAccess(c).Allows(candidate.GroupName) {
		abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorGroupAccessDenied), types.ErrorCode("group_access_denied"))
		return false
	}
	// 候选激活即代表本候选必须从自己的分组重新选择渠道：清空上一个候选（或渠道固定）留下的
	// 渠道上下文，使 relay 层 getChannel 在 ChannelMeta 为空时不再复用上一候选渠道，
	// 而是按新候选的分组+模型重新选择，避免 A 分组渠道 429 的错误被 B 候选重复命中喵。
	common.SetContextKey(c, constant.ContextKeyChannelId, 0)
	common.SetContextKey(c, constant.ContextKeyChannelName, "")
	common.SetContextKey(c, constant.ContextKeyChannelType, 0)
	common.SetContextKey(c, constant.ContextKeyChannelKey, "")
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, "")
	// 保存公开虚拟名称供后续审计使用，同时将计费和原生 relay 基准改为真实模型喵。
	common.SetContextKey(c, constant.ContextKeyVirtualModelName, virtualModelName)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, candidate.RealModelName)
	common.SetContextKey(c, constant.ContextKeyTokenGroup, candidate.GroupName)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, candidate.GroupName)
	common.SetContextKey(c, constant.ContextKeyInternalCandidateApplied, true)
	// 从候选级与模型级全局失败规则解析流式探测参数并写入 context，供 relay 层放流前探测读取喵。
	if executionState, foundState := getVirtualModelExecutionState(c); foundState && executionState.executionSnapshot != nil {
		probeParameters := virtualmodelservice.ResolveProbeParameters(executionState.executionSnapshot.FailureRulesByCandidateID[candidate.CandidateID], executionState.executionSnapshot.GlobalFailureRules)
		common.SetContextKey(c, constant.ContextKeyVirtualModelProbeParameters, probeParameters)
		// 流转伪流开关随候选激活写入 context，供 relay 层决定是否全量缓存到 [DONE] 再一次性回放喵。
		if executionState.fakeStreamEnabled {
			common.SetContextKey(c, constant.ContextKeyVirtualModelFakeStream, true)
		}
		// 统计级别为按候选时，统计聚合改用当前命中的候选真实模型名喵。
		if executionState.statsScope != "" && executionState.statsLevel == model.VirtualModelStatsCandidate {
			common.SetContextKey(c, constant.ContextKeyVirtualModelStatsModelName, candidate.RealModelName)
		}
	}
	if !replaceTopLevelRequestModel(c, candidate.RealModelName) {
		abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid virtual model request", types.ErrorCode("virtual_model_invalid_request"))
		return false
	}
	modelRequest.Model = candidate.RealModelName
	modelRequest.Group = candidate.GroupName
	return true
}

// replaceTopLevelRequestModel 将 JSON 请求体的顶层 model 替换为内部候选真实模型喵。
func replaceTopLevelRequestModel(c *gin.Context, realModelName string) bool {
	// 喵~防御：仅接受 JSON 请求和非空真实模型，避免破坏 multipart、表单或空请求体喵。
	if c == nil || c.Request == nil || !strings.HasPrefix(strings.ToLower(c.Request.Header.Get("Content-Type")), "application/json") || strings.TrimSpace(realModelName) == "" {
		return false
	}
	bodyStorage, bodyError := common.GetBodyStorage(c)
	if bodyError != nil {
		return false
	}
	requestBody, bodyError := bodyStorage.Bytes()
	if bodyError != nil || !gjson.ValidBytes(requestBody) {
		return false
	}
	rewrittenBody, rewriteError := sjson.SetBytes(requestBody, "model", realModelName)
	if rewriteError != nil {
		return false
	}
	return common.ReplaceRequestBody(c, rewrittenBody) == nil
}

// noAvailableChannelMessage explains a 503 for a task-plugin-claimed model.
// A model claimed by a plugin is served only by that plugin's channels, so the
// generic "no channel" text hides the real cause: the claiming plugin has no
// enabled channel, and the operator must disable or override that plugin for
// any other plugin or channel to take the model. Non-plugin requests keep the
// generic message.
func noAvailableChannelMessage(c *gin.Context, group, modelName string) string {
	value, exists := c.Get(jsplugin.ContextKeyPinnedPlugin)
	pinned, ok := value.(jsplugin.PinnedPlugin)
	if exists && ok && pinned.Plugin != nil {
		return i18n.T(c, i18n.MsgDistributorNoAvailableChannelTaskPlugin, map[string]any{"Group": group, "Model": modelName, "Plugin": pinned.Plugin.Meta.Key})
	}
	return i18n.T(c, i18n.MsgDistributorNoAvailableChannel, map[string]any{"Group": group, "Model": modelName})
}

// channelMatchesExpectedTaskPlugin 判断渠道是否与请求期望的任务插件标识匹配（上游引入，用于 task plugin 身份过滤）喵。
func channelMatchesExpectedTaskPlugin(c *gin.Context, channel *model.Channel, expected string) bool {
	if channel == nil {
		return false
	}
	if c != nil {
		if _, matched := pinnedEndpointCandidateForChannel(c, channel, expected); matched {
			return true
		}
	}
	if channel.Type == constant.ChannelTypeTaskPlugin {
		return expected != "" && channel.GetSetting().TaskPluginKey == expected
	}
	if expected == "" {
		return true
	}

	if c == nil {
		return false
	}
	value, exists := c.Get(jsplugin.ContextKeyPinnedPlugin)
	pinned, ok := value.(jsplugin.PinnedPlugin)
	if !exists || !ok || pinned.Generation == nil || pinned.Plugin == nil || pinned.Plugin.Meta.Key != expected {
		return false
	}
	plugin, ok := pinned.Generation.GetByChannelType(channel.Type)
	return ok && plugin == pinned.Plugin
}

// channelSupportsRequestPath reports whether a channel can serve the request path.
// Only Advanced Custom (type 58) channels are path-checked; all other channel types
// always pass. A type-58 channel is usable only when one of its routes matches.
func channelSupportsRequestPath(channel *model.Channel, requestPath, requestModel string) bool {
	if channel == nil {
		return false
	}
	if channel.Type != constant.ChannelTypeAdvancedCustom {
		return true
	}
	config := channel.GetOtherSettings().AdvancedCustom
	return config != nil && config.SupportsPathForModel(requestPath, requestModel)
}

func pinnedEndpointCandidateForChannel(c *gin.Context, channel *model.Channel, expected string) (jsplugin.ProtocolBinding, bool) {
	if c == nil || channel == nil || expected == "" {
		return jsplugin.ProtocolBinding{}, false
	}
	value, exists := c.Get(jsplugin.ContextKeyPinnedEndpoint)
	pinned, ok := value.(jsplugin.PinnedEndpoint)
	if !exists || !ok || pinned.Generation == nil || pinned.Plugin == nil {
		return jsplugin.ProtocolBinding{}, false
	}
	candidates := pinned.Candidates
	if len(candidates) == 0 {
		candidates = []jsplugin.ProtocolBinding{{Plugin: pinned.Plugin, Protocol: pinned.Protocol, Operation: pinned.Operation, Model: pinned.Model}}
	}
	expectedOwned := false
	selected := jsplugin.ProtocolBinding{}
	for _, candidate := range candidates {
		if candidate.Plugin == nil {
			continue
		}
		if candidate.Plugin.Meta.Key == expected {
			expectedOwned = true
		}
		if channel.Type == constant.ChannelTypeTaskPlugin {
			if channel.GetSetting().TaskPluginKey == candidate.Plugin.Meta.Key {
				selected = candidate
			}
			continue
		}
		plugin, indexed := pinned.Generation.GetByChannelType(channel.Type)
		if indexed && plugin == candidate.Plugin {
			selected = candidate
		}
	}
	return selected, expectedOwned && selected.Plugin != nil
}

func canonicalRelayPath(path string) string {
	if strings.HasPrefix(path, "/pg/") {
		return "/v1/" + strings.TrimPrefix(path, "/pg/")
	}
	return path
}

// getModelFromRequest 从请求中读取模型信息
// 根据 Content-Type 自动处理：
// - application/json
// - application/x-www-form-urlencoded
// - multipart/form-data
func getModelFromRequest(c *gin.Context) (*ModelRequest, error) {
	if cached, exists := c.Get(contextKeyTaskPluginEndpointModel); exists {
		if modelRequest, ok := cached.(ModelRequest); ok {
			cachedRequest := modelRequest
			return &cachedRequest, nil
		}
	}
	if strings.HasPrefix(c.Request.Header.Get("Content-Type"), "application/json") {
		modelRequest, err := getModelFromJSONBody(c)
		if err != nil {
			return nil, errors.New(i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
		}
		return modelRequest, nil
	}

	var modelRequest ModelRequest
	err := common.UnmarshalBodyReusable(c, &modelRequest)
	if err != nil {
		return nil, errors.New(i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
	}
	return &modelRequest, nil
}

func getModelFromJSONBody(c *gin.Context) (*ModelRequest, error) {
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	requestBody, err := storage.Bytes()
	if err != nil {
		return nil, err
	}
	if !gjson.ValidBytes(requestBody) {
		return nil, errors.New("invalid JSON request body")
	}
	if countTopLevelJSONKey(requestBody, "model") > 1 {
		return nil, errors.New("model must be provided once")
	}

	values := gjson.GetManyBytes(requestBody, "model", "group")
	model, err := getJSONStringValue(values[0], "model")
	if err != nil {
		return nil, err
	}
	group, err := getJSONStringValue(values[1], "group")
	if err != nil {
		return nil, err
	}

	if _, seekErr := storage.Seek(0, io.SeekStart); seekErr != nil {
		return nil, seekErr
	}
	c.Request.Body = io.NopCloser(storage)

	return &ModelRequest{
		Model: model,
		Group: group,
	}, nil
}

func countTopLevelJSONKey(data []byte, target string) int {
	depth := 0
	inString := false
	escaped := false
	stringStart := 0
	expectingKey := false
	count := 0
	for index, current := range data {
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if current == '\\' {
				escaped = true
				continue
			}
			if current != '"' {
				continue
			}
			inString = false
			if depth == 1 && expectingKey {
				key := string(data[stringStart:index])
				var decodedKey string
				if common.Unmarshal(data[stringStart-1:index+1], &decodedKey) == nil {
					key = decodedKey
				}
				cursor := index + 1
				for cursor < len(data) && (data[cursor] == ' ' || data[cursor] == '\t' || data[cursor] == '\r' || data[cursor] == '\n') {
					cursor++
				}
				if cursor < len(data) && data[cursor] == ':' && key == target {
					count++
				}
				expectingKey = false
			}
			continue
		}
		switch current {
		case '"':
			inString = true
			stringStart = index + 1
		case '{':
			depth++
			if depth == 1 {
				expectingKey = true
			}
		case '}':
			depth--
		case ',':
			if depth == 1 {
				expectingKey = true
			}
		}
	}
	return count
}

func getJSONStringValue(result gjson.Result, field string) (string, error) {
	if !result.Exists() || result.Type == gjson.Null {
		return "", nil
	}
	if result.Type != gjson.String {
		return "", fmt.Errorf("field %s must be a string", field)
	}
	return result.String(), nil
}

func getModelRequest(c *gin.Context) (*ModelRequest, bool, error) {
	var modelRequest ModelRequest
	shouldSelectChannel := true
	var err error
	relayPath := canonicalRelayPath(c.Request.URL.Path)
	if modelName := c.GetString("resolved_task_model"); modelName != "" {
		modelRequest.Model = modelName
	} else if relayPath == "/v1/audio/speech/websocket" {
		modelRequest.Model = strings.TrimSpace(c.Query("model"))
		c.Set("relay_mode", relayconstant.RelayModeAudioSpeechWebSocket)
	} else if relayPath == "/v1/audio/speech/tasks" || strings.HasPrefix(relayPath, "/v1/audio/speech/tasks/") {
		if c.Request.Method == http.MethodPost {
			req, requestErr := getModelFromRequest(c)
			if requestErr != nil {
				return nil, false, requestErr
			}
			modelRequest = *req
			c.Set("relay_mode", relayconstant.RelayModeAudioSpeechTaskSubmit)
		} else {
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
			c.Set("relay_mode", relayconstant.RelayModeAudioSpeechTaskFetchByID)
		}
	} else if strings.Contains(c.Request.URL.Path, "/mj/") {
		relayMode := relayconstant.Path2RelayModeMidjourney(c.Request.URL.Path)
		if relayMode == relayconstant.RelayModeMidjourneyTaskFetch ||
			relayMode == relayconstant.RelayModeMidjourneyTaskFetchByCondition ||
			relayMode == relayconstant.RelayModeMidjourneyNotify ||
			relayMode == relayconstant.RelayModeMidjourneyTaskImageSeed {
			shouldSelectChannel = false
		} else {
			midjourneyRequest := taskdto.MidjourneyRequest{}
			err = common.UnmarshalBodyReusable(c, &midjourneyRequest)
			if err != nil {
				return nil, false, errors.New(i18n.T(c, i18n.MsgDistributorInvalidMidjourney, map[string]any{"Error": err.Error()}))
			}
			midjourneyModel, mjErr, success := service.GetMjRequestModel(relayMode, &midjourneyRequest)
			if mjErr != nil {
				return nil, false, fmt.Errorf("%s", mjErr.Description)
			}
			if midjourneyModel == "" {
				if !success {
					return nil, false, fmt.Errorf("%s", i18n.T(c, i18n.MsgDistributorInvalidParseModel))
				} else {
					// task fetch, task fetch by condition, notify
					shouldSelectChannel = false
				}
			}
			modelRequest.Model = midjourneyModel
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos/") && strings.HasSuffix(c.Request.URL.Path, "/remix") {
		relayMode := relayconstant.RelayModeVideoSubmit
		c.Set("relay_mode", relayMode)
		shouldSelectChannel = false
	} else if relayPath == "/v1/3d" || strings.HasPrefix(relayPath, "/v1/3d/") {
		relayMode := relayconstant.RelayModeThreeDSubmit
		if c.Request.Method == http.MethodPost {
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			modelRequest = *req
		} else {
			relayMode = relayconstant.RelayModeThreeDFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos") {
		//curl https://api.openai.com/v1/videos \
		//  -H "Authorization: Bearer $OPENAI_API_KEY" \
		//  -F "model=sora-2" \
		//  -F "prompt=A calico cat playing a piano on stage"
		//	-F input_reference="@image.jpg"
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			relayMode = relayconstant.RelayModeVideoSubmit
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			if req != nil {
				modelRequest.Model = req.Model
			}
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/video/generations") {
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			modelRequest.Model = req.Model
			relayMode = relayconstant.RelayModeVideoSubmit
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		if _, ok := c.Get("relay_mode"); !ok {
			c.Set("relay_mode", relayMode)
		}
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1beta/models/") || strings.HasPrefix(c.Request.URL.Path, "/v1/models/") {
		// Gemini API 路径处理: /v1beta/models/gemini-2.0-flash:generateContent
		relayMode := relayconstant.RelayModeGemini
		modelName := extractModelNameFromGeminiPath(c.Request.URL.Path)
		if modelName != "" {
			modelRequest.Model = modelName
		}
		c.Set("relay_mode", relayMode)
	} else if !strings.HasPrefix(relayPath, "/v1/audio/transcriptions") && !strings.Contains(c.Request.Header.Get("Content-Type"), "multipart/form-data") {
		req, err := getModelFromRequest(c)
		if err != nil {
			return nil, false, err
		}
		modelRequest = *req
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/realtime") {
		//wss://api.openai.com/v1/realtime?model=gpt-4o-realtime-preview-2024-10-01
		modelRequest.Model = c.Query("model")
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/moderations") {
		if modelRequest.Model == "" {
			modelRequest.Model = "text-moderation-stable"
		}
	}
	if strings.HasSuffix(c.Request.URL.Path, "embeddings") {
		if modelRequest.Model == "" {
			modelRequest.Model = c.Param("model")
		}
	}
	if strings.HasPrefix(relayPath, "/v1/images/generations") {
		modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "dall-e")
	} else if strings.HasPrefix(relayPath, "/v1/images/edits") {
		//modelRequest.Model = common.GetStringIfEmpty(c.PostForm("model"), "gpt-image-1")
		contentType := c.ContentType()
		if slices.Contains([]string{gin.MIMEPOSTForm, gin.MIMEMultipartPOSTForm}, contentType) {
			req, err := getModelFromRequest(c)
			if err == nil && req.Model != "" {
				modelRequest = *req
			}
		}
	}
	if strings.HasPrefix(relayPath, "/v1/audio") &&
		relayPath != "/v1/audio/speech/websocket" &&
		relayPath != "/v1/audio/speech/tasks" &&
		!strings.HasPrefix(relayPath, "/v1/audio/speech/tasks/") {
		relayMode := relayconstant.RelayModeAudioSpeech
		if strings.HasPrefix(relayPath, "/v1/audio/speech") {

			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "tts-1")
		} else if strings.HasPrefix(relayPath, "/v1/audio/translations") {
			// 先尝试从请求读取
			if req, err := getModelFromRequest(c); err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranslation
		} else if strings.HasPrefix(relayPath, "/v1/audio/transcriptions") {
			// 先尝试从请求读取
			if req, err := getModelFromRequest(c); err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranscription
		}
		c.Set("relay_mode", relayMode)
	}
	if strings.HasPrefix(c.Request.URL.Path, "/pg/") {
		common.SetContextKey(c, constant.ContextKeyTokenGroup, modelRequest.Group)
	}

	return &modelRequest, shouldSelectChannel, nil
}

// tokenModelLimitAllows reports whether a token model-limit map authorizes
// model. Exact name, wildcard-normalized name, and routing-normalized name
// (modifiers and legacy aliases stripped) are all accepted.
func tokenModelLimitAllows(limit map[string]bool, model string) bool {
	if limit[model] {
		return true
	}
	if formatted := ratio_setting.FormatMatchingModelName(model); limit[formatted] {
		return true
	}
	return limit[ratio_setting.RoutingMatchModelName(model)]
}

// 修复 #4834: GET /v1/video/generations/:task_id && /v1/video/:task_id 此前不解析 model，
// 当 token 启用「可用模型限制」时，下游 modelLimitEnable 校验会因
// modelRequest.Model 为空而误报 "This token has no access to model"。
// 从已存储的任务记录中回填 OriginModelName 即可让校验走在正确的模型上。
func getTaskOriginModelName(c *gin.Context) string {
	if !common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled) {
		return ""
	}

	taskId := c.Param("task_id")
	if taskId == "" {
		return ""
	}

	userId := c.GetInt("id")
	if task, exist, err := model.GetByTaskId(userId, taskId); err == nil && exist && task != nil {
		return task.Properties.OriginModelName
	}
	return ""
}

func SetupContextForSelectedChannel(c *gin.Context, channel *model.Channel, modelName string) *types.NewAPIError {
	if _, exists := c.Get(string(constant.ContextKeyOriginalModel)); !exists {
		c.Set(string(constant.ContextKeyOriginalModel), modelName) // for retry and billing
	}
	common.SetContextKey(c, constant.ContextKeySelectedModel, modelName)
	c.Set("original_model", modelName) // for retry
	expectedPlugin := c.GetString("expected_task_plugin_key")
	if channel == nil {
		logTaskPluginChannelDecision(c, nil, modelName, "channel_rejected", "nil_channel")
		return types.NewError(errors.New("channel is nil"), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	if expectedPlugin != "" && !channelMatchesExpectedTaskPlugin(c, channel, expectedPlugin) {
		logTaskPluginChannelDecision(c, channel, modelName, "channel_rejected", "identity_mismatch")
		return types.NewError(
			errors.New("selected channel does not match the pinned task plugin"),
			types.ErrorCodeGetChannelFailed,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if candidate, matched := pinnedEndpointCandidateForChannel(c, channel, expectedPlugin); matched {
		if value, exists := c.Get(jsplugin.ContextKeyPinnedEndpoint); exists {
			if pinned, ok := value.(jsplugin.PinnedEndpoint); ok && candidate.Plugin != nil && candidate.Plugin != pinned.Plugin {
				previousPlugin := pinned.Plugin.Meta.Key
				pinned.Plugin = candidate.Plugin
				pinned.Protocol = candidate.Protocol
				pinned.Operation = candidate.Operation
				c.Set(jsplugin.ContextKeyPinnedEndpoint, pinned)
				c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{Generation: pinned.Generation, Plugin: candidate.Plugin})
				c.Set("expected_task_plugin_key", candidate.Plugin.Meta.Key)
				c.Set("task_plugin_key", candidate.Plugin.Meta.Key)
				c.Set("platform", candidate.Plugin.Meta.Key)
				logger.LogDebug(
					c,
					"task_plugin subsystem=endpoint event=provider_selected generation=%d previous_plugin=%q plugin=%q model=%q channel_id=%d channel_type=%d",
					pinned.Generation.Number,
					previousPlugin,
					candidate.Plugin.Meta.Key,
					modelName,
					channel.Id,
					channel.Type,
				)
			}
		}
	}
	common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
	common.SetContextKey(c, constant.ContextKeyChannelName, channel.Name)
	common.SetContextKey(c, constant.ContextKeyChannelType, channel.Type)
	common.SetContextKey(c, constant.ContextKeyChannelCreateTime, channel.CreatedTime)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, channel.GetSetting())
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, channel.GetOtherSettings())
	if channel.Type == constant.ChannelTypeTaskPlugin {
		c.Set("task_plugin_key", channel.GetSetting().TaskPluginKey)
	}
	logTaskPluginChannelDecision(c, channel, modelName, "channel_selected", "")
	paramOverride := channel.GetParamOverride()
	headerOverride := channel.GetHeaderOverride()
	if mergedParam, applied := service.ApplyChannelAffinityOverrideTemplate(c, paramOverride); applied {
		paramOverride = mergedParam
	}
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, paramOverride)
	common.SetContextKey(c, constant.ContextKeyChannelHeaderOverride, headerOverride)
	if nil != channel.OpenAIOrganization && *channel.OpenAIOrganization != "" {
		common.SetContextKey(c, constant.ContextKeyChannelOrganization, *channel.OpenAIOrganization)
	}
	common.SetContextKey(c, constant.ContextKeyChannelAutoBan, channel.GetAutoBan())
	common.SetContextKey(c, constant.ContextKeyChannelModelMapping, channel.GetModelMapping())
	common.SetContextKey(c, constant.ContextKeyChannelStatusCodeMapping, channel.GetStatusCodeMapping())

	key, index, newAPIError := channel.GetNextEnabledKey()
	if newAPIError != nil {
		return newAPIError
	}
	if channel.ChannelInfo.IsMultiKey {
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, true)
		common.SetContextKey(c, constant.ContextKeyChannelMultiKeyIndex, index)
	} else {
		// 必须设置为 false，否则在重试到单个 key 的时候会导致日志显示错误
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, false)
	}
	// c.Request.Header.Set("Authorization", fmt.Sprintf("Bearer %s", key))
	common.SetContextKey(c, constant.ContextKeyChannelKey, key)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, channel.GetBaseURL())

	common.SetContextKey(c, constant.ContextKeySystemPromptOverride, false)

	// TODO: api_version统一
	switch channel.Type {
	case constant.ChannelTypeAzure:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeVertexAi:
		c.Set("region", channel.Other)
	case constant.ChannelTypeXunfei:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeGemini:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeAli:
		c.Set("plugin", channel.Other)
	case constant.ChannelCloudflare:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeMokaAI:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeCoze:
		c.Set("bot_id", channel.Other)
	}
	return nil
}

// extractModelNameFromGeminiPath 从 Gemini API URL 路径中提取模型名
// 输入格式: /v1beta/models/gemini-2.0-flash:generateContent
// 输出: gemini-2.0-flash
func extractModelNameFromGeminiPath(path string) string {
	// 查找 "/models/" 的位置
	modelsPrefix := "/models/"
	modelsIndex := strings.Index(path, modelsPrefix)
	if modelsIndex == -1 {
		return ""
	}

	// 从 "/models/" 之后开始提取
	startIndex := modelsIndex + len(modelsPrefix)
	if startIndex >= len(path) {
		return ""
	}

	// 查找 ":" 的位置，模型名在 ":" 之前
	colonIndex := strings.Index(path[startIndex:], ":")
	if colonIndex == -1 {
		// 如果没有找到 ":"，返回从 "/models/" 到路径结尾的部分
		return path[startIndex:]
	}

	// 返回模型名部分
	return path[startIndex : startIndex+colonIndex]
}
