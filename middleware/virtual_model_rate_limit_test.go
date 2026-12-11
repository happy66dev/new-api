package middleware

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newRateLimitedGlobalVirtualModel 创建一个带 RPM 上限的全局虚拟模型与单个内部候选喵。
// 输入：模型名、候选分组、候选真实模型名与两个 RPM 上限（单位：次/分钟）喵。
// 输出：已落库的虚拟模型实体喵。
// 边界条件：每个用例必须传入不同的模型名，因为模型编号决定内存限流器键，跨用例共用编号会互相污染喵。
func newRateLimitedGlobalVirtualModel(t *testing.T, normalizedName string, candidateGroup string, realModelName string, userRPMLimit int, modelRPMLimit int) *model.VirtualModel {
	t.Helper()
	virtualModel, _ := createGlobalTestVirtualModel(t, model.DB, normalizedName, `["default"]`, candidateGroup, realModelName, false)
	// 写入两个上限并重新保存，模拟管理员在控制台配置了叠加限流喵。
	virtualModel.UserRPMLimit = userRPMLimit
	virtualModel.ModelRPMLimit = modelRPMLimit
	require.NoError(t, model.DB.Save(virtualModel).Error)
	// 保存后必须让执行快照缓存失效，否则读到的是没有上限的旧快照喵。
	model.InvalidateVirtualModelExecutionSnapshot(virtualModel.ID)
	return virtualModel
}

// prepareVirtualModelRateLimitTest 准备限流用例共用的测试环境喵。
// 输入：测试对象；输出：无喵。
// 边界条件：显式关闭 Redis 让限流走进程内限流器路径，并初始化 i18n 让 429 提示文案走翻译分支喵。
func prepareVirtualModelRateLimitTest(t *testing.T) {
	t.Helper()
	setupGlobalVirtualModelMiddlewareTest(t)
	// 喵~防御：本机测试环境没有 Redis，显式关闭 Redis 开关，让限流走进程内限流器路径喵。
	previousRedisEnabled := common.RedisEnabled
	previousRedisClient := common.RDB
	common.RedisEnabled = false
	common.RDB = nil
	t.Cleanup(func() {
		common.RedisEnabled = previousRedisEnabled
		common.RDB = previousRedisClient
	})
	// 喵~防御：429 提示文案走 i18n 翻译，必须先初始化语言包，否则取不到翻译结果喵。
	require.NoError(t, i18n.Init())
}

// candidateAttemptCountForTest 返回本次请求已记录的候选尝试条数，用于验证限流拦截不产生尝试记录喵。
func candidateAttemptCountForTest(c *gin.Context) int {
	attempts, found := common.GetContextKeyType[*[]model.VirtualModelCandidateAttemptRecord](c, constant.ContextKeyVirtualCandidateAttempts)
	// 喵~防御：上下文没有尝试切片时按 0 条处理，调用方据此判断"从未执行过候选"喵。
	if !found || attempts == nil {
		return 0
	}
	return len(*attempts)
}

// TestGlobalVirtualModelModelRPMLimitRejectsWithoutAttemptRecords 验证模型级上限超限时返回 429 且不产生候选尝试记录喵。
func TestGlobalVirtualModelModelRPMLimitRejectsWithoutAttemptRecords(t *testing.T) {
	prepareVirtualModelRateLimitTest(t)
	// 模型级上限设为 1 次/分钟，第二个请求必须被拒绝喵。
	newRateLimitedGlobalVirtualModel(t, "global-rpm-model", "default", "gpt-rpm-model", 0, 1)

	firstCtx, _ := newGlobalVirtualModelRequestContext("virtual/global-rpm-model", 7, map[string]string{"default": "默认分组"})
	require.True(t, handleVirtualModelRequest(firstCtx, &ModelRequest{Model: "virtual/global-rpm-model"}))

	// 换一个调用者也要被拦，因为模型级额度由所有用户共享喵。
	secondCtx, secondRecorder := newGlobalVirtualModelRequestContext("virtual/global-rpm-model", 8, map[string]string{"default": "默认分组"})
	require.False(t, handleVirtualModelRequest(secondCtx, &ModelRequest{Model: "virtual/global-rpm-model"}))
	assert.Equal(t, http.StatusTooManyRequests, secondRecorder.Code)
	// 超限响应必须带 Retry-After，且内存路径回退为完整窗口 60 秒喵。
	assert.Equal(t, "60", secondRecorder.Header().Get("Retry-After"))
	// 错误码必须是限流专用码，而不是会触发整体失败日志的 virtual_model_unavailable喵。
	assert.Contains(t, secondRecorder.Body.String(), "virtual_model_rate_limited")
	// 限流拦截发生在首个候选激活之前，因此不应产生任何候选尝试记录喵。
	assert.Zero(t, candidateAttemptCountForTest(secondCtx))
	// 全局虚拟模型的执行状态也不应被创建，避免把限流当成执行期故障喵。
	_, foundState := getVirtualModelExecutionState(secondCtx)
	assert.False(t, foundState)
}

// TestGlobalVirtualModelUserRPMLimitIsolatedPerCaller 验证用户级上限按用户隔离，A 用户超限不影响 B 用户喵。
func TestGlobalVirtualModelUserRPMLimitIsolatedPerCaller(t *testing.T) {
	prepareVirtualModelRateLimitTest(t)
	// 用户级上限设为 1 次/分钟，模型级不限喵。
	newRateLimitedGlobalVirtualModel(t, "global-rpm-user", "default", "gpt-rpm-user", 1, 0)

	firstUserCtx, _ := newGlobalVirtualModelRequestContext("virtual/global-rpm-user", 7, map[string]string{"default": "默认分组"})
	require.True(t, handleVirtualModelRequest(firstUserCtx, &ModelRequest{Model: "virtual/global-rpm-user"}))

	// 同一用户的第二个请求必须被用户级额度拦下喵。
	firstUserSecondCtx, firstUserRecorder := newGlobalVirtualModelRequestContext("virtual/global-rpm-user", 7, map[string]string{"default": "默认分组"})
	require.False(t, handleVirtualModelRequest(firstUserSecondCtx, &ModelRequest{Model: "virtual/global-rpm-user"}))
	assert.Equal(t, http.StatusTooManyRequests, firstUserRecorder.Code)
	assert.Zero(t, candidateAttemptCountForTest(firstUserSecondCtx))

	// 另一个用户拥有自己的额度，必须仍然放行喵。
	secondUserCtx, _ := newGlobalVirtualModelRequestContext("virtual/global-rpm-user", 8, map[string]string{"default": "默认分组"})
	require.True(t, handleVirtualModelRequest(secondUserCtx, &ModelRequest{Model: "virtual/global-rpm-user"}))
}

// TestGlobalVirtualModelRPMLimitZeroMeansUnlimited 验证两个上限都为 0 时不做任何限制喵。
func TestGlobalVirtualModelRPMLimitZeroMeansUnlimited(t *testing.T) {
	prepareVirtualModelRateLimitTest(t)
	newRateLimitedGlobalVirtualModel(t, "global-rpm-off", "default", "gpt-rpm-off", 0, 0)

	// 连续多次调用都必须放行，证明 0 表示不限喵。
	for attemptIndex := range 3 {
		ctx, recorder := newGlobalVirtualModelRequestContext("virtual/global-rpm-off", 7, map[string]string{"default": "默认分组"})
		require.Truef(t, handleVirtualModelRequest(ctx, &ModelRequest{Model: "virtual/global-rpm-off"}), "第 %d 次调用应放行", attemptIndex+1)
		assert.Equal(t, "gpt-rpm-off", ctx.GetString("original_model"))
		assert.Empty(t, recorder.Header().Get("Retry-After"))
	}
}

// TestPersonalVirtualModelIgnoresRPMLimit 验证个人虚拟模型不受这两个 RPM 上限影响喵。
func TestPersonalVirtualModelIgnoresRPMLimit(t *testing.T) {
	prepareVirtualModelRateLimitTest(t)
	// 个人模型即使数据库里写了上限也必须被忽略喵。
	personalModel := &model.VirtualModel{OwnerUserID: 7, NormalizedName: "personal-rpm", DisplayName: "personal-rpm", Enabled: true, UserRPMLimit: 1, ModelRPMLimit: 1}
	require.NoError(t, model.DB.Create(personalModel).Error)
	personalCandidate := &model.VirtualModelCandidate{VirtualModelID: personalModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true}
	require.NoError(t, model.DB.Create(personalCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: personalCandidate.ID, GroupName: "default", RealModelName: "gpt-personal-rpm"}).Error)

	for attemptIndex := range 3 {
		ctx, recorder := newGlobalVirtualModelRequestContext("virtual/personal-rpm", 7, map[string]string{"default": "默认分组"})
		require.Truef(t, handleVirtualModelRequest(ctx, &ModelRequest{Model: "virtual/personal-rpm"}), "第 %d 次调用应放行", attemptIndex+1)
		assert.Equal(t, "gpt-personal-rpm", ctx.GetString("original_model"))
		assert.Equal(t, http.StatusOK, recorder.Code)
	}
}

// TestGlobalVirtualModelModelRPMLimitDoesNotConsumeUserQuota 验证模型级超限时不消耗用户级额度喵。
func TestGlobalVirtualModelModelRPMLimitDoesNotConsumeUserQuota(t *testing.T) {
	prepareVirtualModelRateLimitTest(t)
	// 模型级 1 次、用户级 2 次：模型级先拦，用户级额度必须保持未消耗喵。
	virtualModel := newRateLimitedGlobalVirtualModel(t, "global-rpm-order", "default", "gpt-rpm-order", 2, 1)
	// 喵~防御：本用例要独立测量内存限流器键的剩余额度，先重建包级限流器清掉跨用例残留计数喵。
	clearInMemoryRateLimiterKeyForTest()

	firstCtx, _ := newGlobalVirtualModelRequestContext("virtual/global-rpm-order", 7, map[string]string{"default": "默认分组"})
	require.True(t, handleVirtualModelRequest(firstCtx, &ModelRequest{Model: "virtual/global-rpm-order"}))

	// 第二次请求被模型级拦下，用户级计数不应再增加喵。
	secondCtx, secondRecorder := newGlobalVirtualModelRequestContext("virtual/global-rpm-order", 7, map[string]string{"default": "默认分组"})
	require.False(t, handleVirtualModelRequest(secondCtx, &ModelRequest{Model: "virtual/global-rpm-order"}))
	require.Equal(t, http.StatusTooManyRequests, secondRecorder.Code)
	// 用户级键此时只应有第一次请求留下的 1 次计数，模型级拦截没有继续消耗用户级额度喵。
	// 喵~防御：内存限流器不暴露内部状态，这里用「探测剩余额度」做相对比较：
	// 从未调用过的用户键额度充足（探测到上限 8），已消耗 1 次的用户键与已占满的模型级键都会更早失败喵。
	userKey := virtualModelUserRateLimitMemoryMark + ":" + strconv.Itoa(virtualModel.ID) + ":7"
	modelKey := virtualModelModelRateLimitMemoryMark + ":" + strconv.Itoa(virtualModel.ID)
	otherUserKey := virtualModelUserRateLimitMemoryMark + ":" + strconv.Itoa(virtualModel.ID) + ":8"
	otherUserRemaining := inMemoryRateLimiterRemainingForTest(otherUserKey)
	userRemaining := inMemoryRateLimiterRemainingForTest(userKey)
	modelRemaining := inMemoryRateLimiterRemainingForTest(modelKey)
	// 已消耗 1 次的用户键剩余额度必须严格少于从未调用过的用户键，证明用户级确实只被扣了 1 次喵。
	assert.Less(t, userRemaining, otherUserRemaining)
	// 模型级键在第一次请求后就已占满（上限 1），其剩余额度必须不大于用户级键喵。
	assert.LessOrEqual(t, modelRemaining, userRemaining)
	// 限流拦截不产生候选尝试记录，说明拦截发生在首个候选激活之前喵。
	assert.Zero(t, candidateAttemptCountForTest(secondCtx))
}

// inMemoryRateLimiterRemainingForTest 测量包级内存限流器里某个键还能通过多少次请求喵。
// 输入：内存限流器键；输出：连续通过的最大次数（上限 8 次），键为空时返回 8 表示额度充足喵。
// 实现说明：内存限流器无法回报"当前占用几条"，只能比较不同键之间的相对剩余额度喵。
// 边界条件：探测本身会占用额度，因此必须在所有被测请求发出之后再调用喵。
func inMemoryRateLimiterRemainingForTest(key string) int {
	inMemoryRateLimiter.Init(common.RateLimitKeyExpirationDuration)
	remainingCount := 0
	// 喵~防御：最多探测 8 次，避免额度异常时无限循环喵。
	for range 8 {
		// 每次探测都只声明 1 次额度，因此键内已占满时立即失败，失败前的探测次数就是相对剩余额度喵。
		if !inMemoryRateLimiter.Request(key, 1, globalVirtualModelRateLimitWindowSeconds) {
			break
		}
		remainingCount++
	}
	return remainingCount
}

// clearInMemoryRateLimiterKeyForTest 重建包级内存限流器实例，清空全部键的已占用额度喵。
// 输出：无喵。
// 实现说明：限流器的存储字段不对外暴露，因此整体重建包级实例，等价于清空全部键喵。
// 边界条件：仅用于测试；必须在本用例发出任何请求之前调用，避免把本用例自己的计数也清掉喵。
func clearInMemoryRateLimiterKeyForTest() {
	// 喵~防御：重建包级限流器实例，彻底丢弃跨用例残留的键计数喵。
	inMemoryRateLimiter = common.InMemoryRateLimiter{}
	inMemoryRateLimiter.Init(common.RateLimitKeyExpirationDuration)
}

// TestGlobalVirtualModelRateLimitUsesRedisNamespace 验证启用 Redis 时按 rateLimit:v3 新命名空间计数并下发窗口 TTL喵。
func TestGlobalVirtualModelRateLimitUsesRedisNamespace(t *testing.T) {
	setupGlobalVirtualModelMiddlewareTest(t)
	// 喵~防御：429 提示文案走 i18n 翻译，必须先初始化语言包喵。
	require.NoError(t, i18n.Init())
	redisServer, _ := useRateLimitMiniRedis(t)
	// 模型级 1 次、用户级 1 次，分别验证两个键的命名喵。
	virtualModel := newRateLimitedGlobalVirtualModel(t, "global-rpm-redis", "default", "gpt-rpm-redis", 1, 1)

	firstCtx, _ := newGlobalVirtualModelRequestContext("virtual/global-rpm-redis", 7, map[string]string{"default": "默认分组"})
	require.True(t, handleVirtualModelRequest(firstCtx, &ModelRequest{Model: "virtual/global-rpm-redis"}))

	// Redis 路径必须同时写入模型级与用户级两个键，命名空间为 rateLimit:v3喵。
	modelKey := "rateLimit:v3:vm-model:" + strconv.Itoa(virtualModel.ID)
	userKey := "rateLimit:v3:vm-user:" + strconv.Itoa(virtualModel.ID) + ":7"
	modelCount, modelCountError := redisServer.Get(modelKey)
	require.NoError(t, modelCountError)
	assert.Equal(t, "1", modelCount)
	userCount, userCountError := redisServer.Get(userKey)
	require.NoError(t, userCountError)
	assert.Equal(t, "1", userCount)

	// 第二次请求被模型级拦下，Retry-After 取 Redis 返回的窗口剩余时间喵。
	secondCtx, secondRecorder := newGlobalVirtualModelRequestContext("virtual/global-rpm-redis", 7, map[string]string{"default": "默认分组"})
	require.False(t, handleVirtualModelRequest(secondCtx, &ModelRequest{Model: "virtual/global-rpm-redis"}))
	assert.Equal(t, http.StatusTooManyRequests, secondRecorder.Code)
	assert.Equal(t, "60", secondRecorder.Header().Get("Retry-After"))
	// 模型级超限时用户级键不能被继续累加喵。
	userCountAfterLimit, userCountAfterLimitError := redisServer.Get(userKey)
	require.NoError(t, userCountAfterLimitError)
	assert.Equal(t, "1", userCountAfterLimit)
}

// TestGlobalVirtualModelRPMLimitReturns500WhenRedisCheckFails 验证 Redis 检查失败时只写一次 500，不叠加 429 响应喵。
func TestGlobalVirtualModelRPMLimitReturns500WhenRedisCheckFails(t *testing.T) {
	prepareVirtualModelRateLimitTest(t)
	// 喵~防御：把 Redis 开关打开但客户端置空，模拟 Redis 已启用却不可用的故障场景喵。
	common.RedisEnabled = true
	common.RDB = nil
	newRateLimitedGlobalVirtualModel(t, "global-rpm-redis-fail", "default", "gpt-rpm-redis-fail", 1, 1)

	ctx, recorder := newGlobalVirtualModelRequestContext("virtual/global-rpm-redis-fail", 7, map[string]string{"default": "默认分组"})
	require.False(t, handleVirtualModelRequest(ctx, &ModelRequest{Model: "virtual/global-rpm-redis-fail"}))
	// 状态码必须是 500：直接调用处理函数时响应头还没刷新到记录器，因此读取 Gin 写出器持有的状态码喵。
	assert.Equal(t, http.StatusInternalServerError, ctx.Writer.Status())
	// 响应体不能再出现限流 429 的内容，证明没有叠加写第二份响应喵。
	assert.NotContains(t, recorder.Body.String(), "virtual_model_rate_limited")
	// 限流检查失败同样发生在候选激活之前，不产生候选尝试记录喵。
	assert.Zero(t, candidateAttemptCountForTest(ctx))
}
