package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newProbeTestDB 构造带状态表的内存库并替换全局 DB 喵。
func newProbeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, testDB.AutoMigrate(&model.EntityProbeState{}))
	oldDB := model.DB
	model.DB = testDB
	t.Cleanup(func() {
		model.DB = oldDB
	})
	return testDB
}

// newProbeTestState 构造带状态字段的虚拟模型执行状态喵。
func newProbeTestState() *virtualModelExecutionState {
	return &virtualModelExecutionState{
		virtualModelName:          "vm-probe",
		virtualModelID:            9,
		ownerUserID:               7,
		executionSnapshot:         &model.VirtualModelExecutionSnapshot{},
		currentCandidateIndex:     -1,
		skippedCandidateIDs:       make(map[int]bool),
		ruleRetryCounts:           make(map[int]int),
		startTime:                 time.Now(),
		currentCandidateStartedAt: time.Now(),
	}
}

// flushProbeAggregate 在读取持久化状态前把请求级聚合写入一次喵。
// 探测改为请求收尾批量落库后，断言前必须显式刷写一次喵。
func flushProbeAggregate(t *testing.T, ctx *gin.Context) {
	t.Helper()
	flushVirtualModelProbeAggregate(ctx)
}

// TestRecordVirtualModelOverallProbe 验证整体状态记录与去重喵。
func TestRecordVirtualModelOverallProbe(t *testing.T) {
	newProbeTestDB(t)
	executionState := newProbeTestState()
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelExecutionState, executionState)

	// 记录一次整体成功喵。
	RecordVirtualModelOverallProbe(ctx, true, "")
	flushProbeAggregate(t, ctx)
	state, stateErr := model.GetEntityProbeState(model.EntityProbeScopeVirtual, 9)
	require.NoError(t, stateErr)
	require.Equal(t, int64(1), state.RequestCount)
	require.Equal(t, int64(1), state.SuccessCount)
	require.True(t, state.LastSuccess)

	// 再次记录失败应被去重，不新增样本喵。
	RecordVirtualModelOverallProbe(ctx, false, "upstream_unavailable")
	flushProbeAggregate(t, ctx)
	state, stateErr = model.GetEntityProbeState(model.EntityProbeScopeVirtual, 9)
	require.NoError(t, stateErr)
	require.Equal(t, int64(1), state.RequestCount)
	require.True(t, state.LastSuccess)
}

// TestRecordVirtualModelProbeSuccessCarriesUsage 验证成功探测携带 usage/TTFT 喵。
func TestRecordVirtualModelProbeSuccessCarriesUsage(t *testing.T) {
	newProbeTestDB(t)
	executionState := newProbeTestState()
	executionState.startTime = time.Now().Add(-200 * time.Millisecond)
	executionState.executionSnapshot.Candidates = []model.VirtualModelCandidateSnapshot{
		{CandidateID: 71, VirtualModelID: 9, RealModelName: "gpt-probe"},
	}
	executionState.currentCandidateIndex = 0
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelExecutionState, executionState)

	// 传入带 token 与缓存命中的 usage，以及首字耗时喵。
	usage := &dto.Usage{PromptTokens: 100, CompletionTokens: 20, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 30}}
	recordVirtualModelProbeSuccess(ctx, executionState, 71, usage, 88)

	// 成功样本应携带输入/输出/缓存 token、TTFT 与生成时长（输出 token 吞吐的前提）喵。
	require.Equal(t, int64(100), executionState.successExtras.InputTokens)
	require.Equal(t, int64(20), executionState.successExtras.OutputTokens)
	require.Equal(t, int64(30), executionState.successExtras.CachedTokens)
	require.Equal(t, int64(88), executionState.successExtras.TtftMs)
	require.True(t, executionState.successExtras.HasTtft)
	// 生成时长 = 总延迟（约 200ms）- TTFT(88)，大于零才会进入输出 token 桶喵。
	require.Greater(t, executionState.successExtras.GenerationMs, int64(0))

	// 候选与整体状态行应记录成功喵；探测改为收尾批量落库，断言前显式刷写喵。
	flushProbeAggregate(t, ctx)
	candidateState, candidateErr := model.GetEntityProbeState(model.EntityProbeScopeVirtualCandidate, 71)
	require.NoError(t, candidateErr)
	require.True(t, candidateState.LastSuccess)
	overallState, overallErr := model.GetEntityProbeState(model.EntityProbeScopeVirtual, 9)
	require.NoError(t, overallErr)
	require.True(t, overallState.LastSuccess)
}

// TestApplyVirtualModelSuccessProbe 验证从 context 读取 usage 与 TTFT 填充成功样本喵。
func TestApplyVirtualModelSuccessProbe(t *testing.T) {
	newProbeTestDB(t)
	executionState := newProbeTestState()
	executionState.startTime = time.Now().Add(-200 * time.Millisecond)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelExecutionState, executionState)

	// 无 usage 时 TTFT 仍可填充喵。
	ApplyVirtualModelSuccessProbe(ctx, 77)
	require.Equal(t, int64(77), executionState.successExtras.TtftMs)
	require.True(t, executionState.successExtras.HasTtft)
	// 生成时长 = 总延迟（约 200ms）- TTFT(77)，大于零才会进入输出 token 桶喵。
	require.Greater(t, executionState.successExtras.GenerationMs, int64(0))

	// 带 usage 的 context 覆盖 token 喵。
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelSuccessUsage, &dto.Usage{PromptTokens: 50, CompletionTokens: 5, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 2}})
	ApplyVirtualModelSuccessProbe(ctx, 0)
	require.Equal(t, int64(50), executionState.successExtras.InputTokens)
	require.Equal(t, int64(5), executionState.successExtras.OutputTokens)
	require.Equal(t, int64(2), executionState.successExtras.CachedTokens)
	// 无 TTFT 时生成时长回退为总延迟，仍大于零喵。
	require.Greater(t, executionState.successExtras.GenerationMs, int64(0))
}

// TestRecordVirtualModelCandidateProbe 验证候选节点状态记录喵。
func TestRecordVirtualModelCandidateProbe(t *testing.T) {
	newProbeTestDB(t)
	executionState := newProbeTestState()
	// 模拟已激活候选 71 喵。
	executionState.executionSnapshot.Candidates = []model.VirtualModelCandidateSnapshot{
		{CandidateID: 71, VirtualModelID: 9, RealModelName: "gpt-probe"},
	}
	executionState.currentCandidateIndex = 0
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelExecutionState, executionState)

	RecordActiveVirtualModelCandidateProbe(ctx, false, "rate_limited")
	flushProbeAggregate(t, ctx)

	state, stateErr := model.GetEntityProbeState(model.EntityProbeScopeVirtualCandidate, 71)
	require.NoError(t, stateErr)
	require.Equal(t, int64(9), state.VirtualID)
	require.Equal(t, int64(1), state.RequestCount)
	require.Equal(t, int64(0), state.SuccessCount)
	require.False(t, state.LastSuccess)
	require.Equal(t, "rate_limited", state.LastError)
}

// TestAdvanceVirtualModelAfterNativeFailureRecordsProbe 验证内部候选失败终局记录候选与整体失败喵。
func TestAdvanceVirtualModelAfterNativeFailureRecordsProbe(t *testing.T) {
	newProbeTestDB(t)
	// 复用原生失败测试的状态构造：单内部候选 + retry 规则喵。
	retryRules := map[int][]model.VirtualModelFailureRule{
		71: {{HTTPStatus: http.StatusServiceUnavailable, Action: model.VirtualModelActionRetry}},
	}
	executionState := newNativeFailureTestState(retryRules)
	executionState.virtualModelID = 9
	executionState.startTime = time.Now()
	executionState.currentCandidateStartedAt = time.Now()
	ctx := newNativeFailureTestContext(executionState)

	// 前两次失败触发 retry 喵。
	require.True(t, AdvanceVirtualModelAfterNativeFailure(ctx, newNativeFailureTestError()).RetryCurrentCandidate)
	require.True(t, AdvanceVirtualModelAfterNativeFailure(ctx, newNativeFailureTestError()).RetryCurrentCandidate)

	// 第三次失败超出 MaxRetries 且无后备候选：候选与整体都应记录失败喵。
	thirdDecision := AdvanceVirtualModelAfterNativeFailure(ctx, newNativeFailureTestError())
	require.False(t, thirdDecision.RetryCurrentCandidate)
	require.False(t, thirdDecision.NextCandidateActivated)

	flushProbeAggregate(t, ctx)
	candidateState, candidateErr := model.GetEntityProbeState(model.EntityProbeScopeVirtualCandidate, 71)
	require.NoError(t, candidateErr)
	// 可用性按 try 计数：前两次规则 retry 各记一次失败，第三次放弃再记一次，共 3 次喵。
	require.Equal(t, int64(3), candidateState.RequestCount)
	require.Equal(t, int64(0), candidateState.SuccessCount)
	require.False(t, candidateState.LastSuccess)

	overallState, overallErr := model.GetEntityProbeState(model.EntityProbeScopeVirtual, 9)
	require.NoError(t, overallErr)
	require.Equal(t, int64(1), overallState.RequestCount)
	require.False(t, overallState.LastSuccess)
}

// TestVirtualModelGenerationMs 验证生成时长口径：有 TTFT 时 latency - ttft，否则取总延迟喵。
func TestVirtualModelGenerationMs(t *testing.T) {
	require.Equal(t, int64(70), virtualModelGenerationMs(100, 30))
	require.Equal(t, int64(100), virtualModelGenerationMs(100, 0))
	// TTFT 异常大于总延迟时回退总延迟，避免生成时长为负喵。
	require.Equal(t, int64(30), virtualModelGenerationMs(30, 100))
}

// TestRecordVirtualModelProbeSuccessAccumulatesOutputTokens 验证成功探测的输出 token 真的进入桶喵。
// 回归：此前缺 GenerationMs，atomicBucket.add 的 outputTokens 累计被跳过，导致运行状态 Output 恒 0 喵。
func TestRecordVirtualModelProbeSuccessAccumulatesOutputTokens(t *testing.T) {
	newProbeTestDB(t)
	// 初始化 group 列名（commonGroupCol），富系列聚合的 WHERE 条件依赖它喵。
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	require.NoError(t, model.InitLogDB())
	// 富系列聚合会查询 perf_metrics 表，测试库补建该表喵。
	require.NoError(t, model.DB.AutoMigrate(&model.PerfMetric{}))

	executionState := newProbeTestState()
	executionState.startTime = time.Now().Add(-200 * time.Millisecond)
	executionState.executionSnapshot.Candidates = []model.VirtualModelCandidateSnapshot{
		{CandidateID: 72, VirtualModelID: 9, RealModelName: "gpt-probe"},
	}
	executionState.currentCandidateIndex = 0
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelExecutionState, executionState)

	// 带输入/输出/缓存 token 的成功调用喵。
	usage := &dto.Usage{PromptTokens: 100, CompletionTokens: 20, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 30}}
	recordVirtualModelProbeSuccess(ctx, executionState, 72, usage, 88)
	// 探测样本先进入请求级聚合，读内存桶前必须刷写一次喵。
	flushProbeAggregate(t, ctx)

	// 候选层富系列聚合应累计输出 token，输入按新口径扣除缓存读取（100 含缓存 → 70 新输入）喵。
	detailed, err := perfmetrics.QueryEntityProbeStatusDetailed(model.VirtualModelCandidateProbeKey(9, 72), perfmetrics.EntityProbeGroupSelf, 1)
	require.NoError(t, err)
	require.Len(t, detailed.Series, 1)
	require.Equal(t, int64(20), detailed.Series[0].OutputTokens)
	require.Equal(t, int64(70), detailed.Series[0].InputTokens)
	require.Equal(t, int64(30), detailed.Series[0].CachedTokens)
	// 总 token = 新输入 70 + 缓存读取 30 + 输出 20 = 120 喵。
	require.Equal(t, int64(120), detailed.TotalTokens)
}

// TestVirtualModelProbeFlushStatementEconomy 验证 5 次候选尝试 + 1 次整体样本只产生 2 条 INSERT喵。
// 回归目标：此前每次尝试各写一条 upsert，同一候选行在高并发下被串行化喵。
func TestVirtualModelProbeFlushStatementEconomy(t *testing.T) {
	newProbeTestDB(t)
	executionState := newProbeTestState()
	executionState.executionSnapshot.Candidates = []model.VirtualModelCandidateSnapshot{
		{CandidateID: 81, VirtualModelID: 9, RealModelName: "gpt-economy"},
	}
	executionState.currentCandidateIndex = 0
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelExecutionState, executionState)

	recorder := &probeStatementRecorder{}
	previousDB := model.DB
	model.DB = previousDB.Session(&gorm.Session{Logger: recorder})
	t.Cleanup(func() { model.DB = previousDB })

	for range 5 {
		recordVirtualModelCandidateProbe(ctx, executionState, 81, false, "upstream_server_error", 120)
	}
	RecordVirtualModelOverallProbe(ctx, false, "upstream_server_error")
	flushVirtualModelProbeAggregate(ctx)

	// 每个实体一条 upsert：候选 1 条 + 整体 1 条，且不开事务喵。
	require.Equal(t, 2, recorder.countPrefix("INSERT"))
	require.Zero(t, recorder.countPrefix("BEGIN"))
	require.Zero(t, recorder.countPrefix("COMMIT"))

	candidateState, candidateError := model.GetEntityProbeState(model.EntityProbeScopeVirtualCandidate, 81)
	require.NoError(t, candidateError)
	// 可用性分母仍按每次尝试计：5 次尝试必须原样折合进来喵。
	require.Equal(t, int64(5), candidateState.RequestCount)
	require.Equal(t, int64(0), candidateState.SuccessCount)
	overallState, overallError := model.GetEntityProbeState(model.EntityProbeScopeVirtual, 9)
	require.NoError(t, overallError)
	require.Equal(t, int64(1), overallState.RequestCount)
}

// TestVirtualModelProbeFlushIsIdempotent 验证重复刷写不会再产生写语句喵。
func TestVirtualModelProbeFlushIsIdempotent(t *testing.T) {
	newProbeTestDB(t)
	executionState := newProbeTestState()
	executionState.executionSnapshot.Candidates = []model.VirtualModelCandidateSnapshot{
		{CandidateID: 82, VirtualModelID: 9, RealModelName: "gpt-idem"},
	}
	executionState.currentCandidateIndex = 0
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelExecutionState, executionState)

	recordVirtualModelCandidateProbe(ctx, executionState, 82, true, "", 50)
	flushVirtualModelProbeAggregate(ctx)

	recorder := &probeStatementRecorder{}
	previousDB := model.DB
	model.DB = previousDB.Session(&gorm.Session{Logger: recorder})
	t.Cleanup(func() { model.DB = previousDB })

	// 第二次刷写必须完全幂等喵。
	flushVirtualModelProbeAggregate(ctx)
	require.Zero(t, recorder.countPrefix("INSERT"))
	require.Zero(t, recorder.countPrefix("UPDATE"))

	state, stateError := model.GetEntityProbeState(model.EntityProbeScopeVirtualCandidate, 82)
	require.NoError(t, stateError)
	require.Equal(t, int64(1), state.RequestCount)
	require.Equal(t, int64(1), state.SuccessCount)
}

// probeStatementRecorder 记录 GORM 实际下发的语句，用于断言写次数喵。
type probeStatementRecorder struct {
	mu         sync.Mutex
	statements []string
}

func (recorder *probeStatementRecorder) LogMode(logger.LogLevel) logger.Interface { return recorder }
func (recorder *probeStatementRecorder) Info(context.Context, string, ...any)     {}
func (recorder *probeStatementRecorder) Warn(context.Context, string, ...any)     {}
func (recorder *probeStatementRecorder) Error(context.Context, string, ...any)    {}

func (recorder *probeStatementRecorder) Trace(_ context.Context, _ time.Time, sql func() (string, int64), _ error) {
	statement, _ := sql()
	recorder.mu.Lock()
	recorder.statements = append(recorder.statements, statement)
	recorder.mu.Unlock()
}

func (recorder *probeStatementRecorder) countPrefix(prefix string) int {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	total := 0
	for _, statement := range recorder.statements {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(statement)), prefix) {
			total++
		}
	}
	return total
}
