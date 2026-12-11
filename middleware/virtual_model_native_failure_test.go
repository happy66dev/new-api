package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// newNativeFailureTestContext 构造带 JSON 请求与虚拟模型执行状态的测试上下文喵。
func newNativeFailureTestContext(executionState *virtualModelExecutionState) *gin.Context {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"vm-test","messages":[{"role":"user","content":"hi"}]}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelExecutionState, executionState)
	return ctx
}

// newNativeFailureTestState 构造单个内部候选与失败规则的执行状态喵。
func newNativeFailureTestState(rules map[int][]model.VirtualModelFailureRule) *virtualModelExecutionState {
	return &virtualModelExecutionState{
		virtualModelName: "vm-test",
		ownerUserID:      7,
		executionSnapshot: &model.VirtualModelExecutionSnapshot{
			Candidates: []model.VirtualModelCandidateSnapshot{
				{CandidateID: 71, VirtualModelID: 9, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, MaxRetries: 2, GroupName: "default", RealModelName: "gpt-test"},
			},
			FailureRulesByCandidateID: rules,
		},
		originalRequestBody:             []byte(`{"model":"vm-test","messages":[{"role":"user","content":"hi"}]}`),
		modelRequest:                    &ModelRequest{Model: "vm-test", Group: "default"},
		currentCandidateIndex:           0,
		ruleRetryCounts:                 make(map[int]int),
		internalFreezeStatesByCandidate: make(map[int]model.VirtualModelInternalFreezeState),
		skippedCandidateIDs:             make(map[int]bool),
	}
}

// newNativeFailureTestError 构造一次上游 503 失败的受限错误喵。
func newNativeFailureTestError() *types.NewAPIError {
	return types.NewErrorWithStatusCode(errors.New("upstream failure"), types.ErrorCode("upstream_server_error"), http.StatusServiceUnavailable)
}

// TestAdvanceVirtualModelAfterNativeFailureRetry 验证内部候选失败规则 retry 在 MaxRetries 内重放当前候选喵。
func TestAdvanceVirtualModelAfterNativeFailureRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// 候选 71 配置 retry 失败规则，MaxRetries 为 2 喵。
	retryRules := map[int][]model.VirtualModelFailureRule{
		71: {{HTTPStatus: http.StatusServiceUnavailable, Action: model.VirtualModelActionRetry}},
	}
	executionState := newNativeFailureTestState(retryRules)
	ctx := newNativeFailureTestContext(executionState)

	// 前两次失败必须重放当前内部候选喵。
	firstDecision := AdvanceVirtualModelAfterNativeFailure(ctx, newNativeFailureTestError())
	require.True(t, firstDecision.RetryCurrentCandidate)
	require.Equal(t, 1, executionState.ruleRetryCounts[71])
	secondDecision := AdvanceVirtualModelAfterNativeFailure(ctx, newNativeFailureTestError())
	require.True(t, secondDecision.RetryCurrentCandidate)
	require.Equal(t, 2, executionState.ruleRetryCounts[71])

	// 第三次失败超出 MaxRetries，retry 不再允许且无后续候选可切喵。
	thirdDecision := AdvanceVirtualModelAfterNativeFailure(ctx, newNativeFailureTestError())
	require.False(t, thirdDecision.RetryCurrentCandidate)
	require.False(t, thirdDecision.NextCandidateActivated)
}

// TestAdvanceVirtualModelAfterNativeFailureFreeze 验证内部候选失败规则 freeze 写入冻结状态并跳过候选喵。
func TestAdvanceVirtualModelAfterNativeFailureFreeze(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// 中间件测试库没有 TestMain，为冻结断言临时准备独立数据库喵。
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	oldDB := model.DB
	model.DB = testDB
	defer func() { model.DB = oldDB }()
	require.NoError(t, testDB.AutoMigrate(&model.VirtualModelInternalFreezeState{}))

	// 候选 71 配置 freeze 失败规则，冻结时长为 30 秒喵。
	freezeRules := map[int][]model.VirtualModelFailureRule{
		71: {{HTTPStatus: http.StatusServiceUnavailable, Action: model.VirtualModelActionFreeze, FreezeSeconds: 30}},
	}
	executionState := newNativeFailureTestState(freezeRules)
	ctx := newNativeFailureTestContext(executionState)

	decision := AdvanceVirtualModelAfterNativeFailure(ctx, newNativeFailureTestError())
	// 单个候选链无后续候选，freeze 后不再激活下一候选喵。
	require.False(t, decision.RetryCurrentCandidate)
	require.False(t, decision.NextCandidateActivated)
	// 内存快照必须记录冻结，使本次请求后续激活立即跳过该候选喵。
	freezeState, wasFrozen := executionState.internalFreezeStatesByCandidate[71]
	require.True(t, wasFrozen)
	require.Positive(t, freezeState.FrozenUntil)
	// 冻结状态必须持久化到数据库喵。
	var storedState model.VirtualModelInternalFreezeState
	require.NoError(t, testDB.Where("owner_user_id = ? AND candidate_id = ?", 7, 71).First(&storedState).Error)
	require.Positive(t, storedState.FrozenUntil)
}

// TestAdvanceVirtualModelAfterNativeFailureSafeGuards 验证内部候选失败编排的防御边界喵。
func TestAdvanceVirtualModelAfterNativeFailureSafeGuards(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 空上下文直接返回空决策喵。
	emptyDecision := AdvanceVirtualModelAfterNativeFailure(nil, newNativeFailureTestError())
	require.False(t, emptyDecision.RetryCurrentCandidate)
	require.False(t, emptyDecision.NextCandidateActivated)

	// 失败规则 passthrough 时不做任何候选切换喵。
	passthroughRules := map[int][]model.VirtualModelFailureRule{
		71: {{HTTPStatus: http.StatusServiceUnavailable, Action: model.VirtualModelActionPassthrough}},
	}
	passthroughDecision := AdvanceVirtualModelAfterNativeFailure(newNativeFailureTestContext(newNativeFailureTestState(passthroughRules)), newNativeFailureTestError())
	require.False(t, passthroughDecision.RetryCurrentCandidate)
	require.False(t, passthroughDecision.NextCandidateActivated)
}

// TestWaitVirtualModelNativeRetryBackoffGuard 验证内部候选原生重试的退避等待守卫喵。
// empty 语义：状态缺失、候选越界、deadline 已耗尽或客户端已取消时不得等待，必须立即返回 false 终止候选链喵。
func TestWaitVirtualModelNativeRetryBackoffGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 上下文为空、执行状态缺失时不允许重放喵。
	require.False(t, WaitVirtualModelNativeRetryBackoff(nil))
	// 状态存在但候选索引未激活时不允许重放，避免越界读取重试计数喵。
	inactiveState := newNativeFailureTestState(nil)
	inactiveState.currentCandidateIndex = -1
	require.False(t, WaitVirtualModelNativeRetryBackoff(newNativeFailureTestContext(inactiveState)))

	// 总 deadline 已耗尽时立即返回 false，不进入任何等待喵。
	expiredState := newNativeFailureTestState(nil)
	expiredState.requestDeadline = time.Now().Add(-time.Second)
	require.False(t, WaitVirtualModelNativeRetryBackoff(newNativeFailureTestContext(expiredState)))

	// 客户端已取消时立即返回 false，避免断开请求仍占用 goroutine 喵。
	cancelledState := newNativeFailureTestState(nil)
	cancelledState.requestDeadline = time.Now().Add(time.Minute)
	cancelledCtx := newNativeFailureTestContext(cancelledState)
	cancelRequest, cancelFunc := context.WithCancel(cancelledCtx.Request.Context())
	cancelFunc()
	cancelledCtx.Request = cancelledCtx.Request.WithContext(cancelRequest)
	require.False(t, WaitVirtualModelNativeRetryBackoff(cancelledCtx))
}

// TestWaitVirtualModelNativeRetryBackoffWaitsConfiguredMinimum 验证退避等待真实生效且不早于配置下限喵。
// 把最低间隔配置为 1 秒的下界，等待结束后仍需证明实际耗时覆盖了这段退避喵。
func TestWaitVirtualModelNativeRetryBackoffWaitsConfiguredMinimum(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// 本包没有 TestMain，选项表默认是 nil，先建一张只含本键的临时表喵。
	previousOptionMap := common.OptionMap
	common.OptionMap = map[string]string{model.VirtualModelRetryMinIntervalSecondsOptionKey: "1"}
	t.Cleanup(func() { common.OptionMap = previousOptionMap })

	retryState := newNativeFailureTestState(nil)
	retryState.requestDeadline = time.Now().Add(30 * time.Second)
	// 首次重试（计数 0）的退避就是最低间隔 1 秒喵。
	startedAt := time.Now()
	require.True(t, WaitVirtualModelNativeRetryBackoff(newNativeFailureTestContext(retryState)))
	require.GreaterOrEqual(t, time.Since(startedAt), time.Second)
}

// TestResolveActivatedCandidateDecisionKeepsNormalCandidateNative 验证普通内部候选(非 user/)维持原生 relay 切换语义喵。
func TestResolveActivatedCandidateDecisionKeepsNormalCandidateNative(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	// 激活后 modelRequest.Model 为普通内部模型名：应交原生 relay 走候选切换，不触碰透传链喵。
	executionState := &virtualModelExecutionState{modelRequest: &ModelRequest{Model: "gpt-test", Group: "default"}}
	decision := resolveActivatedCandidateDecision(ctx, executionState)
	require.True(t, decision.NextCandidateActivated)
	require.False(t, decision.CustomCandidateCommitted)
}

// TestResolveActivatedCandidateDecisionRoutesUserUpstreamToPassthrough 验证 bug3 修复：
// 任意链位置激活的 user/xxx 内部候选都会被路由进透传链执行，而非原生候选切换喵。
func TestResolveActivatedCandidateDecisionRoutesUserUpstreamToPassthrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// 关闭用户上游总开关：handleUserUpstreamModelRequest 在入口即 abort 404 并写出响应，透传链据此确定性收尾喵。
	oldMaster := common.OptionMap[model.UserUpstreamEnabledKey]
	common.OptionMap[model.UserUpstreamEnabledKey] = "false"
	t.Cleanup(func() { common.OptionMap[model.UserUpstreamEnabledKey] = oldMaster })

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"user/shared-x"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set("id", 7)
	// 候选激活后 modelRequest.Model 指向 user/xxx：现 bug 代码会误置 NextCandidateActivated 让 relay 选渠道失败；
	// 修复后应被透传链执行、并因已写出响应而置 CustomCandidateCommitted 喵。
	executionState := &virtualModelExecutionState{modelRequest: &ModelRequest{Model: "user/shared-x", Group: "user-shared"}}
	decision := resolveActivatedCandidateDecision(ctx, executionState)
	require.False(t, decision.NextCandidateActivated)
	require.True(t, decision.CustomCandidateCommitted)
	require.Equal(t, http.StatusNotFound, recorder.Code)
}

// TestVirtualModelUpstreamAttemptBudgetBoundsRetries 验证请求级尝试预算把"配置乘积"压成固定上限喵。
// 候选配置 MaxRetries=2、循环 100 轮时，若无预算最坏可跑到数百次尝试；预算生效后必须停在预算值喵。
func TestVirtualModelUpstreamAttemptBudgetBoundsRetries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	retryRules := map[int][]model.VirtualModelFailureRule{
		71: {{HTTPStatus: http.StatusServiceUnavailable, Action: model.VirtualModelActionRetry}},
	}
	executionState := newNativeFailureTestState(retryRules)
	executionState.loopEnabled = true
	executionState.maximumLoopRounds = 100
	executionState.upstreamAttemptBudgetEnabled = true
	executionState.upstreamAttemptsRemaining = 2
	ctx := newNativeFailureTestContext(executionState)

	// 预算未耗尽前仍允许重试当前候选喵。
	require.True(t, ConsumeVirtualModelUpstreamAttempt(ctx))
	require.True(t, ConsumeVirtualModelUpstreamAttempt(ctx))
	require.False(t, ConsumeVirtualModelUpstreamAttempt(ctx))
	require.Equal(t, 2, VirtualModelUpstreamAttemptsUsed(ctx))

	// 预算耗尽后既不重试当前候选，也不允许回链首，避免把循环轮数再乘一遍喵。
	decision := AdvanceVirtualModelAfterNativeFailure(ctx, newNativeFailureTestError())
	require.False(t, decision.RetryCurrentCandidate)
	require.False(t, decision.NextCandidateActivated)
}

// TestConsumeVirtualModelUpstreamAttemptPermissiveWithoutBudget 验证非虚拟请求与零值状态都不受预算约束喵。
func TestConsumeVirtualModelUpstreamAttemptPermissiveWithoutBudget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// 无执行状态：普通 relay 路径必须逐字节保持原有重试语义喵。
	plainContext, _ := gin.CreateTestContext(httptest.NewRecorder())
	require.True(t, ConsumeVirtualModelUpstreamAttempt(plainContext))
	require.Equal(t, 0, VirtualModelUpstreamAttemptsUsed(plainContext))

	// 有状态但未启用预算（例如既有单测直接构造的状态）：同样不限制喵。
	unbudgeted := newNativeFailureTestState(nil)
	unbudgetedContext := newNativeFailureTestContext(unbudgeted)
	for range 5 {
		require.True(t, ConsumeVirtualModelUpstreamAttempt(unbudgetedContext))
	}
	require.False(t, virtualModelUpstreamAttemptsExhausted(unbudgetedContext))
}

// TestAppendVirtualModelCandidateAttemptCapsErrorBody 验证候选尝试记录的错误正文受单条与请求级总预算双重约束喵。
func TestAppendVirtualModelCandidateAttemptCapsErrorBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	executionState := newNativeFailureTestState(nil)
	ctx := newNativeFailureTestContext(executionState)
	attempts := make([]model.VirtualModelCandidateAttemptRecord, 0, 8)
	common.SetContextKey(ctx, constant.ContextKeyVirtualCandidateAttempts, &attempts)

	// 单条超限：正文被截断到 4096 字节，计费对账字段不受影响喵。
	appendVirtualModelCandidateAttempt(ctx, model.VirtualModelCandidateAttemptRecord{
		Seq:       1,
		Quota:     123,
		ErrorBody: strings.Repeat("x", 64*1024),
	})
	require.Len(t, attempts, 1)
	require.Len(t, attempts[0].ErrorBody, virtualModelAttemptErrorBodyLimit)
	require.Equal(t, 123, attempts[0].Quota)

	// 请求级总预算：累计超过上限后新记录只保留状态码与错误分类喵。
	for seq := 2; seq <= 70; seq++ {
		appendVirtualModelCandidateAttempt(ctx, model.VirtualModelCandidateAttemptRecord{
			Seq:          seq,
			ErrorBody:    strings.Repeat("y", virtualModelAttemptErrorBodyLimit),
			StatusCode:   http.StatusServiceUnavailable,
			ErrorMessage: "upstream_server_error",
		})
	}
	// 尝试条数必须完整保留，只丢弃超出预算的正文喵。
	require.Len(t, attempts, 70)
	require.LessOrEqual(t, executionState.attemptErrorBodyBytes, virtualModelAttemptErrorBodyTotalLimit)
	require.Empty(t, attempts[69].ErrorBody)
	require.Equal(t, http.StatusServiceUnavailable, attempts[69].StatusCode)
	require.Equal(t, "upstream_server_error", attempts[69].ErrorMessage)
	require.NotEmpty(t, attempts[0].ErrorBody)
}

// TestAdvanceVirtualModelAfterNativeFailureRecordsCandidateGroup 验证内部候选失败尝试记录的显示分组名规则喵。
// 输入：个人虚拟模型与全局虚拟模型的两种执行状态；输出：只有个人模型的内部候选尝试记录带 group_name喵。
// 边界条件：上下文没有候选分组键时记录必须为空，历史日志与全局模型日志形态保持不变喵。
func TestAdvanceVirtualModelAfterNativeFailureRecordsCandidateGroup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// 中间件测试库没有 TestMain，为冻结与失败计数断言临时准备独立数据库喵。
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	oldDB := model.DB
	model.DB = testDB
	t.Cleanup(func() { model.DB = oldDB })
	require.NoError(t, testDB.AutoMigrate(&model.VirtualModelInternalFreezeState{}))

	// passthrough 规则让失败尝试记录追加后立即返回，便于直接断言记录内容喵。
	passthroughRules := map[int][]model.VirtualModelFailureRule{
		71: {{HTTPStatus: http.StatusServiceUnavailable, Action: model.VirtualModelActionPassthrough}},
	}

	// 个人虚拟模型：候选激活时已写入分组键，失败记录必须带上该分组喵。
	personalState := newNativeFailureTestState(passthroughRules)
	personalCtx := newNativeFailureTestContext(personalState)
	personalAttempts := make([]model.VirtualModelCandidateAttemptRecord, 0, 2)
	common.SetContextKey(personalCtx, constant.ContextKeyVirtualCandidateAttempts, &personalAttempts)
	common.SetContextKey(personalCtx, constant.ContextKeyVirtualCandidateGroup, "vip")
	AdvanceVirtualModelAfterNativeFailure(personalCtx, newNativeFailureTestError())
	require.Len(t, personalAttempts, 1)
	assert.Equal(t, "vip", personalAttempts[0].GroupName)

	// 全局虚拟模型：属主为系统级 0，即使上下文残留分组键也必须写空串，避免跨权限泄露分组名喵。
	globalState := newNativeFailureTestState(passthroughRules)
	globalState.ownerUserID = model.GlobalVirtualModelOwnerID
	globalCtx := newNativeFailureTestContext(globalState)
	globalAttempts := make([]model.VirtualModelCandidateAttemptRecord, 0, 2)
	common.SetContextKey(globalCtx, constant.ContextKeyVirtualCandidateAttempts, &globalAttempts)
	common.SetContextKey(globalCtx, constant.ContextKeyVirtualCandidateGroup, "vip")
	AdvanceVirtualModelAfterNativeFailure(globalCtx, newNativeFailureTestError())
	require.Len(t, globalAttempts, 1)
	assert.Empty(t, globalAttempts[0].GroupName)

	// 个人虚拟模型但没有候选分组键（例如自定义候选）：记录同样必须为空喵。
	plainState := newNativeFailureTestState(passthroughRules)
	plainCtx := newNativeFailureTestContext(plainState)
	plainAttempts := make([]model.VirtualModelCandidateAttemptRecord, 0, 2)
	common.SetContextKey(plainCtx, constant.ContextKeyVirtualCandidateAttempts, &plainAttempts)
	AdvanceVirtualModelAfterNativeFailure(plainCtx, newNativeFailureTestError())
	require.Len(t, plainAttempts, 1)
	assert.Empty(t, plainAttempts[0].GroupName)
}
