package model

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newVirtualLogTestContext 构造带用户名与虚拟模型上下文的测试 Gin 上下文喵。
func newVirtualLogTestContext(t *testing.T) *gin.Context {
	t.Helper()
	// 创建测试上下文并注入用户名，保证日志写入用户名可识别喵。
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"virtual/demo","messages":[]}`))
	ctx.Set("username", "tester")
	// 标记虚拟模型日志类型与候选序号，模拟 internal 候选请求上下文喵。
	common.SetContextKey(ctx, constant.ContextKeyVirtualLogType, LogTypeVirtualModel)
	common.SetContextKey(ctx, constant.ContextKeyVirtualCandidateSeq, 2)
	return ctx
}

// TestRecordConsumeLogVirtualModelType 验证虚拟模型 internal 候选走消费日志时覆盖为 type=9 且渠道字段保留真实服务渠道 id 喵。
func TestRecordConsumeLogVirtualModelType(t *testing.T) {
	// 清空日志表保证断言独立喵。
	require.NoError(t, LOG_DB.Exec("DELETE FROM logs").Error)

	ctx := newVirtualLogTestContext(t)
	// 注入候选尝试序列，验证 internal 成功尝试被追加且最终日志携带 candidates 喵。
	attempts := []VirtualModelCandidateAttemptRecord{
		{Seq: 1, CandidateID: 11, Source: "custom", Label: "up-a", Success: false, StatusCode: 429, ErrorClass: "rate_limited", ErrorMessage: "rate_limited"},
	}
	common.SetContextKey(ctx, constant.ContextKeyVirtualCandidateAttempts, &attempts)

	// 记录一条消费日志，期望被虚拟模型上下文覆盖为 type=9、渠道字段保留真实服务渠道 id 99（不再被候选序号 2 覆盖）喵。
	RecordConsumeLog(ctx, 7, RecordConsumeLogParams{
		ChannelId:        99,
		PromptTokens:     10,
		CompletionTokens: 20,
		ModelName:        "gpt-4o",
		Quota:            300,
		Group:            "default",
		Other:            logOtherForTest(map[string]interface{}{"prompt_tokens": 10}),
		// 请求级毫秒耗时与首字耗时随 internal 成功尝试写入候选序列喵。
		UseTimeMs:   1234,
		FirstByteMs: 300,
		// 缓存读写随 internal 成功尝试写入候选序列，供详情逐候选展示喵。
		CacheTokens:         40,
		CacheCreationTokens: 10,
	})

	var log Log
	require.NoError(t, LOG_DB.Last(&log).Error)
	// 日志类型必须为虚拟模型，渠道字段保留真实服务渠道 id（候选链序号改由 candidates 序列承载）喵。
	assert.Equal(t, LogTypeVirtualModel, log.Type)
	assert.Equal(t, 99, log.ChannelId)
	// 候选尝试序列应注入 Other，且 internal 成功尝试被追加到末尾喵。
	var parsedOther map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(log.Other, &parsedOther))
	candidates, hasCandidates := parsedOther["candidates"].([]interface{})
	require.True(t, hasCandidates, "candidates should be injected into other")
	require.Len(t, candidates, 2)
	// internal 成功尝试携带请求级总耗时与首字耗时，供详情展示模型级耗时喵。
	internalSuccess := candidates[1].(map[string]interface{})
	require.Equal(t, true, internalSuccess["success"])
	require.Equal(t, float64(1234), internalSuccess["elapsed_ms"])
	require.Equal(t, float64(300), internalSuccess["ttft_ms"])
	// 缓存读写必须随候选尝试落库，否则详情页看不到缓存用量喵。
	require.Equal(t, float64(40), internalSuccess["cached_tokens"])
	require.Equal(t, float64(10), internalSuccess["cache_creation_tokens"])
	// 夹具没有写入候选分组键，成功尝试记录不得凭空出现分组名喵。
	_, hasGroupName := internalSuccess["group_name"]
	assert.False(t, hasGroupName)
}

// TestAppendVirtualModelSuccessAttemptGroupName 验证个人虚拟模型内部候选的成功尝试记录携带显示分组名喵。
// 输入：带候选分组键的请求上下文；输出：落库日志里 candidates 末尾记录的 group_name 等于该分组喵。
// 边界条件：未写分组键时该字段必须被省略，历史日志与全局虚拟模型的日志形态保持不变喵。
func TestAppendVirtualModelSuccessAttemptGroupName(t *testing.T) {
	// 清空日志表保证断言独立喵。
	require.NoError(t, LOG_DB.Exec("DELETE FROM logs").Error)

	ctx := newVirtualLogTestContext(t)
	attempts := make([]VirtualModelCandidateAttemptRecord, 0, 1)
	common.SetContextKey(ctx, constant.ContextKeyVirtualCandidateAttempts, &attempts)
	// 模拟个人虚拟模型的内部候选激活时写入的目标分组喵。
	common.SetContextKey(ctx, constant.ContextKeyVirtualCandidateGroup, "vip")

	RecordConsumeLog(ctx, 7, RecordConsumeLogParams{
		ChannelId:    99,
		ModelName:    "gpt-4o",
		Quota:        300,
		Group:        "default",
		Other:        logOtherForTest(map[string]interface{}{}),
		UseTimeMs:    800,
		FirstByteMs:  120,
		PromptTokens: 10,
	})

	var log Log
	require.NoError(t, LOG_DB.Last(&log).Error)
	var parsedOther map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(log.Other, &parsedOther))
	candidates, hasCandidates := parsedOther["candidates"].([]interface{})
	require.True(t, hasCandidates, "candidates should be injected into other")
	require.NotEmpty(t, candidates)
	// 成功尝试必须带上候选目标分组名，前端据此把 internal 换成显示分组喵。
	successAttempt := candidates[len(candidates)-1].(map[string]interface{})
	assert.Equal(t, "vip", successAttempt["group_name"])
}

// TestRecordVirtualModelLogType 验证 RecordVirtualModelLog 固定写 type=9 喵。
func TestRecordVirtualModelLogType(t *testing.T) {
	// 清空日志表保证断言独立喵。
	require.NoError(t, LOG_DB.Exec("DELETE FROM logs").Error)

	ctx := newVirtualLogTestContext(t)
	RecordVirtualModelLog(ctx, 7, RecordVirtualModelLogParams{
		ModelName:      "virtual/demo",
		UseTimeSeconds: 3,
		IsStream:       true,
		Group:          "default",
		Other:          map[string]interface{}{"virtual_model": "virtual/demo", "final_success": true},
	})

	var log Log
	require.NoError(t, LOG_DB.Last(&log).Error)
	assert.Equal(t, LogTypeVirtualModel, log.Type)
	assert.Equal(t, "virtual/demo", log.ModelName)
}

// TestInjectVirtualModelAttempts 验证候选尝试序列注入与普通请求无副作用喵。
func TestInjectVirtualModelAttempts(t *testing.T) {
	// 普通上下文无尝试切片时注入不产生 candidates 字段喵。
	recorder := httptest.NewRecorder()
	plainCtx, _ := gin.CreateTestContext(recorder)
	plainCtx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{}`))
	other := map[string]interface{}{"virtual_model": "virtual/demo"}
	InjectVirtualModelAttempts(plainCtx, other)
	_, hasCandidates := other["candidates"]
	assert.False(t, hasCandidates)

	// 虚拟模型上下文有尝试切片时注入 candidates 喵。
	ctx := newVirtualLogTestContext(t)
	attempts := []VirtualModelCandidateAttemptRecord{
		{Seq: 1, CandidateID: 5, Source: "internal", Label: "gpt-4o", Success: true, StatusCode: 200},
	}
	common.SetContextKey(ctx, constant.ContextKeyVirtualCandidateAttempts, &attempts)
	other = map[string]interface{}{"virtual_model": "virtual/demo"}
	InjectVirtualModelAttempts(ctx, other)
	// 喵~防御：空上下文与空 other 必须安全返回喵。
	InjectVirtualModelAttempts(nil, other)
	InjectVirtualModelAttempts(ctx, nil)
	injected, hasCandidates := other["candidates"]
	assert.True(t, hasCandidates)
	assert.Len(t, injected, 1)
}

// TestGetUserLogsSharedScopeTypeFilter 验证「全部」范围指定 type 时，自己的日志按 type 过滤而共享被调日志恒为 type=8 喵。
func TestGetUserLogsSharedScopeTypeFilter(t *testing.T) {
	// 清空日志表保证断言独立喵。
	require.NoError(t, LOG_DB.Exec("DELETE FROM logs").Error)
	now := time.Now().Unix()

	// 自己的消费日志（type=2）：应被 type=2 筛选命中喵。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 7, Username: "me", Type: LogTypeConsume, ModelName: "gpt-4o", Quota: 100, CreatedAt: now}).Error)
	// 自己的虚拟模型日志（type=9）：指定 type=2 时不应出现在结果中喵。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 7, Username: "me", Type: LogTypeVirtualModel, ModelName: "virtual/demo", Quota: 50, CreatedAt: now}).Error)
	// 别人调用我的共享模型（type=8、user-shared 分组）：恒被返回喵。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 8, Username: "other", Type: LogTypeCustomUpstream, ModelName: "user/shared-a", Group: constant.GroupUserShared, Quota: 200, CreatedAt: now}).Error)
	// 共享名集合外的 type=8 日志：即使分组正确也不应返回喵。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 8, Username: "other", Type: LogTypeCustomUpstream, ModelName: "user/not-shared", Group: constant.GroupUserShared, Quota: 999, CreatedAt: now}).Error)

	// 按 type=2 查询「全部」范围：只应返回自己的 type=2 与共享的 type=8 喵。
	logs, total, err := GetUserLogs(7, []string{"user/shared-a"}, LogTypeConsume, 0, 0, "", "", 0, 100, "", "", "")
	require.NoError(t, err)
	require.Equal(t, int64(2), total)
	require.Len(t, logs, 2)
	ownConsumeFound := false
	sharedCustomFound := false
	for _, log := range logs {
		if log.Type == LogTypeConsume && log.ModelName == "gpt-4o" {
			ownConsumeFound = true
		}
		if log.Type == LogTypeCustomUpstream && log.ModelName == "user/shared-a" {
			sharedCustomFound = true
		}
	}
	require.True(t, ownConsumeFound, "自己的 type=2 日志应被返回")
	require.True(t, sharedCustomFound, "共享 type=8 日志应被返回")
}

// TestSumUsedQuotaMatchesGetUserLogsSharedScope 验证「全部」范围下统计与列表口径一致喵。
func TestSumUsedQuotaMatchesGetUserLogsSharedScope(t *testing.T) {
	// 清空日志表保证断言独立喵。
	require.NoError(t, LOG_DB.Exec("DELETE FROM logs").Error)
	now := time.Now().Unix()

	// 自己的消费日志（type=2）：列表与统计都按 type=2 计入喵。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 7, Username: "me", Type: LogTypeConsume, ModelName: "gpt-4o", PromptTokens: 10, CompletionTokens: 20, Quota: 100, CreatedAt: now}).Error)
	// 自己的虚拟模型日志（type=9）：指定 type=2 时列表与统计都不应计入喵。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 7, Username: "me", Type: LogTypeVirtualModel, ModelName: "virtual/demo", PromptTokens: 5, CompletionTokens: 5, Quota: 60, CreatedAt: now}).Error)
	// 别人调用我的共享模型（type=8、user-shared 分组）：列表与统计都计入喵。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 8, Username: "other", Type: LogTypeCustomUpstream, ModelName: "user/shared-a", Group: constant.GroupUserShared, PromptTokens: 30, CompletionTokens: 40, Quota: 200, CreatedAt: now}).Error)

	// 列表口径：自己的 type=2 + 共享 type=8，共两条喵。
	logs, total, err := GetUserLogs(7, []string{"user/shared-a"}, LogTypeConsume, 0, 0, "", "", 0, 100, "", "", "")
	require.NoError(t, err)
	require.Equal(t, int64(2), total)

	// 统计口径：quota 必须等于列表两条日志 quota 之和（100 + 200 = 300）喵。
	stat, statErr := SumUsedQuota(LogTypeConsume, 0, 0, "", "me", "", 0, "", "user/shared-a")
	require.NoError(t, statErr)
	listQuota := int64(0)
	for _, log := range logs {
		listQuota += int64(log.Quota)
	}
	require.Equal(t, listQuota, int64(stat.Quota))
	require.Equal(t, 300, stat.Quota)
}

// logOtherForTest 把测试用的扁平字段包装成强类型 *LogOther（统一写入 public 可见区）喵。
// 上游把 RecordConsumeLogParams.Other 从 map 改成 *LogOther 后，测试需要走该辅助函数喵。
func logOtherForTest(values map[string]interface{}) *LogOther {
	other := NewLogOther()
	other.MergePublic(values)
	return other
}

// TestRecordConsumeLogGlobalVirtualModelStatsScope 验证全局虚拟模型的日志行写统计模型名并打上统计口径标记喵。
func TestRecordConsumeLogGlobalVirtualModelStatsScope(t *testing.T) {
	// 清空日志表保证断言独立喵。
	require.NoError(t, LOG_DB.Exec("DELETE FROM logs").Error)

	ctx := newVirtualLogTestContext(t)
	// 注入候选尝试序列容器，成功尝试会被追加到末尾喵。
	attempts := []VirtualModelCandidateAttemptRecord{}
	common.SetContextKey(ctx, constant.ContextKeyVirtualCandidateAttempts, &attempts)
	// 注入全局虚拟模型的统计口径：日志行写别名，统计聚合也用别名喵。
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelStatsScope, GlobalVirtualModelStatsScope)
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelLogModelName, "聚合别名")
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelStatsModelName, "聚合别名")
	RecordConsumeLog(ctx, 7, RecordConsumeLogParams{
		ChannelId:        99,
		PromptTokens:     10,
		CompletionTokens: 20,
		ModelName:        "gpt-4o",
		Quota:            300,
		Group:            "default",
		Other:            logOtherForTest(map[string]interface{}{"prompt_tokens": 10}),
	})

	var log Log
	require.NoError(t, LOG_DB.Last(&log).Error)
	// 日志行模型名必须是统计模型名（别名），统计口径标记必须是全局虚拟模型喵。
	assert.Equal(t, "聚合别名", log.ModelName)
	assert.Equal(t, GlobalVirtualModelStatsScope, log.StatsScope)
	// 候选明细仍保留候选真实模型名，供日志详情展示实际命中了谁喵。
	var parsedOther map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(log.Other, &parsedOther))
	candidates, hasCandidates := parsedOther["candidates"].([]interface{})
	require.True(t, hasCandidates)
	require.Len(t, candidates, 1)
	assert.Equal(t, "gpt-4o", candidates[0].(map[string]interface{})["label"])
}

// TestRecordConsumeLogWithoutStatsScopeKeepsCandidateModelName 验证个人虚拟模型的日志模型名与统计口径保持不变喵。
func TestRecordConsumeLogWithoutStatsScopeKeepsCandidateModelName(t *testing.T) {
	// 清空日志表保证断言独立喵。
	require.NoError(t, LOG_DB.Exec("DELETE FROM logs").Error)

	ctx := newVirtualLogTestContext(t)
	RecordConsumeLog(ctx, 7, RecordConsumeLogParams{
		ChannelId:        99,
		PromptTokens:     10,
		CompletionTokens: 20,
		ModelName:        "gpt-4o",
		Quota:            300,
		Group:            "default",
		Other:            logOtherForTest(map[string]interface{}{"prompt_tokens": 10}),
	})

	var log Log
	require.NoError(t, LOG_DB.Last(&log).Error)
	// 没有统计口径标记时日志模型名保持候选真实模型名，统计口径为空喵。
	assert.Equal(t, "gpt-4o", log.ModelName)
	assert.Equal(t, "", log.StatsScope)
}

// TestLogQuotaDataWithScopePrefixRules 验证统计表写入的前缀过滤规则喵。
func TestLogQuotaDataWithScopePrefixRules(t *testing.T) {
	// 保存并清空统计缓存，测试结束后还原喵。
	CacheQuotaDataLock.Lock()
	originalCache := CacheQuotaData
	CacheQuotaData = make(map[string]*QuotaData)
	CacheQuotaDataLock.Unlock()
	t.Cleanup(func() {
		CacheQuotaDataLock.Lock()
		CacheQuotaData = originalCache
		CacheQuotaDataLock.Unlock()
	})

	// 个人虚拟模型（virtual/ 前缀且未放行）不写入喵。
	LogQuotaDataWithScope(QuotaDataLogParams{UserID: 7, ModelName: "virtual/personal", CreatedAt: 100}, false)
	// 用户上游（user/ 前缀）即使放行也不写入喵。
	LogQuotaDataWithScope(QuotaDataLogParams{UserID: 7, ModelName: "user/shared", CreatedAt: 100}, true)
	// 全局虚拟模型放行后写入喵。
	LogQuotaDataWithScope(QuotaDataLogParams{UserID: 7, ModelName: "virtual/global", CreatedAt: 100}, true)
	// 普通模型照常写入喵。
	LogQuotaData(QuotaDataLogParams{UserID: 7, ModelName: "gpt-4o", CreatedAt: 100})

	CacheQuotaDataLock.Lock()
	defer CacheQuotaDataLock.Unlock()
	require.Len(t, CacheQuotaData, 2)
}

// TestSumUsedQuotaRpmTpmCountsGlobalVirtualModelOnly 验证实时吞吐只计入全局虚拟模型喵。
func TestSumUsedQuotaRpmTpmCountsGlobalVirtualModelOnly(t *testing.T) {
	// 清空日志表保证断言独立喵。
	require.NoError(t, LOG_DB.Exec("DELETE FROM logs").Error)
	now := time.Now().Unix()
	// 全局虚拟模型行：必须计入实时吞吐喵。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 7, CreatedAt: now, Type: LogTypeVirtualModel, ModelName: "virtual/global-plan", StatsScope: GlobalVirtualModelStatsScope, PromptTokens: 100, CompletionTokens: 50}).Error)
	// 个人虚拟模型行：仍然排除喵。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 7, CreatedAt: now, Type: LogTypeVirtualModel, ModelName: "virtual/personal-plan", PromptTokens: 10, CompletionTokens: 5}).Error)
	// 用户上游行：始终排除喵。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 7, CreatedAt: now, Type: LogTypeCustomUpstream, ModelName: "user/shared", PromptTokens: 1, CompletionTokens: 1}).Error)

	stat, statError := SumUsedQuota(LogTypeUnknown, 0, 0, "", "", "", 0, "")
	require.NoError(t, statError)
	// 只有全局虚拟模型那一行计入：请求数 1、token 100+50=150喵。
	require.Equal(t, 1, stat.Rpm)
	require.Equal(t, 150, stat.Tpm)
}
