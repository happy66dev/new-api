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
