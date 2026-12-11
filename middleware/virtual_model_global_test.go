package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupGlobalVirtualModelMiddlewareTest 准备全局虚拟模型中间件测试用的内存库与功能开关喵。
func setupGlobalVirtualModelMiddlewareTest(t *testing.T) *gorm.DB {
	t.Helper()
	gin.SetMode(gin.TestMode)
	testDB := newSessionVirtualModelTestDB(t)
	// 整体失败日志需要日志表与日志库连接，这里为测试补齐喵。
	require.NoError(t, testDB.AutoMigrate(&model.Log{}))
	oldLogDB := model.LOG_DB
	model.LOG_DB = testDB
	// 替换全局数据库连接并在用例结束后还原喵。
	oldDB := model.DB
	model.DB = testDB
	// 执行快照缓存是进程级的，换库测试必须重置，否则会命中上一个测试留下的快照喵。
	model.ResetVirtualModelExecutionSnapshotCache()
	t.Cleanup(func() {
		model.DB = oldDB
		model.LOG_DB = oldLogDB
		model.ResetVirtualModelExecutionSnapshotCache()
	})
	enableVirtualModelTestOption(t)
	return testDB
}

// newGlobalVirtualModelRequestContext 构造带指定调用者与可用分组的会话态请求上下文喵。
// 输入：虚拟模型名、调用者编号与可用分组；输出：请求上下文与响应记录器喵。
func newGlobalVirtualModelRequestContext(modelName string, callerUserID int, usableGroups map[string]string) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	body := `{"model":"` + modelName + `","messages":[{"role":"user","content":"hi"}]}`
	ctx.Request = httptest.NewRequest(http.MethodPost, "/pg/chat/completions", strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set("id", callerUserID)
	// 注入调用者可用分组，模拟分组权限判定所需的访问范围喵。
	common.SetContextKey(ctx, constant.ContextKeyUserGroupAccess, service.UserGroupAccess{UsableGroups: usableGroups, AutoGroups: []string{}})
	return ctx, recorder
}

// createGlobalTestVirtualModel 创建一个带注册地分组与单个内部候选的全局虚拟模型喵。
// 输入：数据库、模型名、注册地分组 JSON、候选分组与候选真实模型名；输出：模型与候选实体喵。
func createGlobalTestVirtualModel(t *testing.T, testDB *gorm.DB, normalizedName string, squareGroups string, candidateGroup string, realModelName string, allowCrossGroupCall bool) (*model.VirtualModel, *model.VirtualModelCandidate) {
	t.Helper()
	virtualModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: normalizedName, DisplayName: normalizedName, Enabled: true, SquareGroups: squareGroups}
	require.NoError(t, testDB.Create(virtualModel).Error)
	candidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, AllowCrossGroupCall: allowCrossGroupCall}
	require.NoError(t, testDB.Create(candidate).Error)
	require.NoError(t, testDB.Create(&model.VirtualModelInternalCandidate{CandidateID: candidate.ID, GroupName: candidateGroup, RealModelName: realModelName}).Error)
	return virtualModel, candidate
}

// TestHandleVirtualModelRequestResolvesGlobalModelForRegisteredGroup 验证注册地分组内的调用者可以调用全局虚拟模型喵。
func TestHandleVirtualModelRequestResolvesGlobalModelForRegisteredGroup(t *testing.T) {
	testDB := setupGlobalVirtualModelMiddlewareTest(t)
	createGlobalTestVirtualModel(t, testDB, "global-plan", `["default"]`, "default", "gpt-global", false)

	ctx, _ := newGlobalVirtualModelRequestContext("virtual/global-plan", 7, map[string]string{"default": "默认分组"})
	activated := handleVirtualModelRequest(ctx, &ModelRequest{Model: "virtual/global-plan"})
	require.True(t, activated)
	// 候选激活后必须把请求体顶层 model 改写为候选的真实模型喵。
	require.Equal(t, "gpt-global", ctx.GetString("original_model"))
	// 计数与冻结必须按模型属主归属，全局模型的属主是系统级 0 而不是调用者喵。
	executionState, foundState := getVirtualModelExecutionState(ctx)
	require.True(t, foundState)
	require.Equal(t, model.GlobalVirtualModelOwnerID, executionState.ownerUserID)
}

// TestHandleVirtualModelRequestRejectsCallerWithoutSquareGroup 验证访问不了任何注册地分组的调用者看不到全局虚拟模型喵。
func TestHandleVirtualModelRequestRejectsCallerWithoutSquareGroup(t *testing.T) {
	testDB := setupGlobalVirtualModelMiddlewareTest(t)
	createGlobalTestVirtualModel(t, testDB, "global-plan", `["default"]`, "default", "gpt-global", false)

	// 调用者只有 vip 分组，注册地分组是 default，必须视为资源不存在喵。
	ctx, recorder := newGlobalVirtualModelRequestContext("virtual/global-plan", 7, map[string]string{"vip": "会员分组"})
	activated := handleVirtualModelRequest(ctx, &ModelRequest{Model: "virtual/global-plan"})
	require.False(t, activated)
	require.Equal(t, http.StatusNotFound, recorder.Code)
}

// TestHandleVirtualModelRequestRejectsGlobalModelWithoutSquareGroups 验证没有注册地分组的全局模型不允许任何调用喵。
func TestHandleVirtualModelRequestRejectsGlobalModelWithoutSquareGroups(t *testing.T) {
	testDB := setupGlobalVirtualModelMiddlewareTest(t)
	createGlobalTestVirtualModel(t, testDB, "global-plan", "", "default", "gpt-global", false)

	ctx, recorder := newGlobalVirtualModelRequestContext("virtual/global-plan", 7, map[string]string{"default": "默认分组"})
	activated := handleVirtualModelRequest(ctx, &ModelRequest{Model: "virtual/global-plan"})
	require.False(t, activated)
	require.Equal(t, http.StatusNotFound, recorder.Code)
}

// TestGlobalVirtualModelFreezeSharedAcrossCallers 验证全局虚拟模型的冻结状态由所有调用者共用喵。
func TestGlobalVirtualModelFreezeSharedAcrossCallers(t *testing.T) {
	testDB := setupGlobalVirtualModelMiddlewareTest(t)
	_, candidate := createGlobalTestVirtualModel(t, testDB, "global-frozen", `["default"]`, "default", "gpt-frozen", false)
	// 冻结状态按系统级属主 0 写入，模拟某个调用者此前触发了自动冻结喵。
	require.NoError(t, testDB.Create(&model.VirtualModelInternalFreezeState{OwnerUserID: model.GlobalVirtualModelOwnerID, CandidateID: candidate.ID, FrozenUntil: common.GetTimestamp() + 300, ConsecutiveFails: 1, UpdatedTime: common.GetTimestamp()}).Error)

	// 另一个从未调用过的用户也必须看到同一个冻结状态，候选被跳过导致链耗尽喵。
	ctx, _ := newGlobalVirtualModelRequestContext("virtual/global-frozen", 8, map[string]string{"default": "默认分组"})
	activated := handleVirtualModelRequest(ctx, &ModelRequest{Model: "virtual/global-frozen"})
	require.False(t, activated)
}

// TestActivateNextVirtualModelCandidateWritesReasoningEffort 验证候选激活时把候选推理强度写入上下文，并在无配置时清空喵。
// 覆盖个人与全局虚拟模型、内部与自定义候选四种组合，确保设置不会跨候选泄漏喵。
func TestActivateNextVirtualModelCandidateWritesReasoningEffort(t *testing.T) {
	testDB := setupGlobalVirtualModelMiddlewareTest(t)

	// 个人虚拟模型：内部候选配置 high，用来验证等级写入上下文喵。
	personalModel := &model.VirtualModel{OwnerUserID: 7, NormalizedName: "personal-effort", DisplayName: "personal-effort", Enabled: true}
	require.NoError(t, testDB.Create(personalModel).Error)
	personalConfiguredCandidate := &model.VirtualModelCandidate{VirtualModelID: personalModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, ReasoningEffort: "high"}
	require.NoError(t, testDB.Create(personalConfiguredCandidate).Error)
	require.NoError(t, testDB.Create(&model.VirtualModelInternalCandidate{CandidateID: personalConfiguredCandidate.ID, GroupName: "default", RealModelName: "gpt-personal-effort"}).Error)

	personalCtx, _ := newGlobalVirtualModelRequestContext("virtual/personal-effort", 7, map[string]string{"default": "默认分组"})
	personalExecutionState := newVirtualModelExecutionStateForTest(t, personalModel.ID, personalModel.OwnerUserID)
	// 候选激活前会把请求体恢复成原始 JSON，因此这里提供一份合法的原始请求体喵。
	personalExecutionState.originalRequestBody = []byte(`{"model":"virtual/personal-effort","messages":[{"role":"user","content":"hi"}]}`)
	// 激活前把执行状态挂进上下文，让候选激活路径按个人模型语义判定喵。
	common.SetContextKey(personalCtx, constant.ContextKeyVirtualModelExecutionState, personalExecutionState)
	require.True(t, activateNextVirtualModelCandidate(personalCtx, personalExecutionState))
	// 个人模型的内部候选必须把配置的等级写入上下文喵。
	require.Equal(t, "high", common.GetContextKeyString(personalCtx, constant.ContextKeyVirtualModelReasoningEffort))

	// 喵~防御：自定义候选会尝试解密凭据并发起上游调用，测试里先把系统总开关关掉，
	// 让激活路径把它当作不可用候选跳过，避免真实外发请求喵。
	originalUserUpstreamOption, hadUserUpstreamOption := common.OptionMap[model.UserUpstreamEnabledKey]
	common.OptionMap[model.UserUpstreamEnabledKey] = "false"
	t.Cleanup(func() {
		if hadUserUpstreamOption {
			common.OptionMap[model.UserUpstreamEnabledKey] = originalUserUpstreamOption
			return
		}
		delete(common.OptionMap, model.UserUpstreamEnabledKey)
	})
	// 个人虚拟模型加一个自定义候选：开关关闭时它会被跳过，因此永远拿不到自己的等级写入机会喵。
	personalCustomModel := &model.VirtualModel{OwnerUserID: 7, NormalizedName: "personal-custom-effort", DisplayName: "personal-custom-effort", Enabled: true}
	require.NoError(t, testDB.Create(personalCustomModel).Error)
	personalCustomCandidate := &model.VirtualModelCandidate{VirtualModelID: personalCustomModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceCustom, Enabled: true, ReasoningEffort: "low"}
	require.NoError(t, testDB.Create(personalCustomCandidate).Error)
	require.NoError(t, testDB.Create(&model.VirtualModelCustomCandidate{CandidateID: personalCustomCandidate.ID, EncryptedBaseURL: "enc-base", EncryptedAPIKey: "enc-key", RealModelName: "custom-effort", AuthStyle: model.VirtualModelAuthBearer}).Error)

	personalCustomCtx, _ := newGlobalVirtualModelRequestContext("virtual/personal-custom-effort", 7, map[string]string{"default": "默认分组"})
	// 预置上一请求遗留的等级，验证被跳过的候选不会把旧值改成自己的等级喵。
	common.SetContextKey(personalCustomCtx, constant.ContextKeyVirtualModelReasoningEffort, "high")
	personalCustomState := newVirtualModelExecutionStateForTest(t, personalCustomModel.ID, personalCustomModel.OwnerUserID)
	personalCustomState.originalRequestBody = []byte(`{"model":"virtual/personal-custom-effort","messages":[{"role":"user","content":"hi"}]}`)
	common.SetContextKey(personalCustomCtx, constant.ContextKeyVirtualModelExecutionState, personalCustomState)
	require.False(t, activateNextVirtualModelCandidate(personalCustomCtx, personalCustomState))
	require.Equal(t, "high", common.GetContextKeyString(personalCustomCtx, constant.ContextKeyVirtualModelReasoningEffort))

	// 全局虚拟模型：第一个内部候选不配置等级，用来验证上一条设置被清空喵。
	globalModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "global-effort", DisplayName: "global-effort", Enabled: true, SquareGroups: `["default"]`}
	require.NoError(t, testDB.Create(globalModel).Error)
	globalPlainCandidate := &model.VirtualModelCandidate{VirtualModelID: globalModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true}
	require.NoError(t, testDB.Create(globalPlainCandidate).Error)
	require.NoError(t, testDB.Create(&model.VirtualModelInternalCandidate{CandidateID: globalPlainCandidate.ID, GroupName: "default", RealModelName: "gpt-global-plain"}).Error)
	globalConfiguredCandidate := &model.VirtualModelCandidate{VirtualModelID: globalModel.ID, StableOrder: 1, SourceType: model.VirtualModelSourceInternal, Enabled: true, ReasoningEffort: "max"}
	require.NoError(t, testDB.Create(globalConfiguredCandidate).Error)
	require.NoError(t, testDB.Create(&model.VirtualModelInternalCandidate{CandidateID: globalConfiguredCandidate.ID, GroupName: "default", RealModelName: "gpt-global-effort"}).Error)

	globalCtx, _ := newGlobalVirtualModelRequestContext("virtual/global-effort", 8, map[string]string{"default": "默认分组"})
	// 预置上一请求遗留的等级，模拟同一上下文复用时的泄漏场景喵。
	common.SetContextKey(globalCtx, constant.ContextKeyVirtualModelReasoningEffort, "high")
	globalExecutionState := newVirtualModelExecutionStateForTest(t, globalModel.ID, globalModel.OwnerUserID)
	// 全局候选激活同样需要原始请求体，否则激活会因无法恢复请求而中断喵。
	globalExecutionState.originalRequestBody = []byte(`{"model":"virtual/global-effort","messages":[{"role":"user","content":"hi"}]}`)
	// 全局模型同样需要执行状态挂进上下文，候选激活才会按全局语义放宽权限喵。
	common.SetContextKey(globalCtx, constant.ContextKeyVirtualModelExecutionState, globalExecutionState)
	require.True(t, activateNextVirtualModelCandidate(globalCtx, globalExecutionState))
	// 全局模型的候选没有配置等级时必须清空，不能沿用上一个候选的设置喵。
	require.Empty(t, common.GetContextKeyString(globalCtx, constant.ContextKeyVirtualModelReasoningEffort))

	// 继续推进到下一个全局候选，配置的等级必须写入上下文喵。
	require.True(t, activateNextVirtualModelCandidate(globalCtx, globalExecutionState))
	require.Equal(t, "max", common.GetContextKeyString(globalCtx, constant.ContextKeyVirtualModelReasoningEffort))
}

// newVirtualModelExecutionStateForTest 按模型编号构造可被 activateNextVirtualModelCandidate 使用的执行状态喵。
// 输入：测试对象、虚拟模型编号与模型属主编号；输出：已装载候选快照与必要映射的执行状态喵。
func newVirtualModelExecutionStateForTest(t *testing.T, virtualModelID int, ownerUserID int) *virtualModelExecutionState {
	t.Helper()
	executionSnapshot, snapshotError := model.GetVirtualModelExecutionSnapshot(virtualModelID)
	require.NoError(t, snapshotError)
	require.NotNil(t, executionSnapshot)
	return &virtualModelExecutionState{
		virtualModelID: virtualModelID,
		ownerUserID:    ownerUserID,
		// 候选激活会把真实模型与分组写回该请求对象，夹具必须提供它，否则激活会按无效请求中止喵。
		modelRequest:                    &ModelRequest{Model: "virtual/effort-fixture"},
		executionSnapshot:               executionSnapshot,
		currentCandidateIndex:           -1,
		skippedCandidateIDs:             map[int]bool{},
		manualFrozenCandidateIDs:        map[int]bool{},
		groupAccessSkippedCandidateIDs:  map[int]bool{},
		internalFreezeStatesByCandidate: map[int]model.VirtualModelInternalFreezeState{},
		automaticFreezeStatesByIdentity: map[string]model.VirtualModelCustomFreezeState{},
	}
}

// TestActivateNextVirtualModelCandidateHonorsCandidateCrossGroupSwitch 验证候选级跨权限开关的开启与关闭行为喵。
func TestActivateNextVirtualModelCandidateHonorsCandidateCrossGroupSwitch(t *testing.T) {
	testDB := setupGlobalVirtualModelMiddlewareTest(t)
	// 关闭场景：调用者无权的 vip 候选在前（跨权限关闭），有权的 default 候选在后喵。
	offModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "global-cross-off", DisplayName: "off", Enabled: true, SquareGroups: `["default"]`}
	require.NoError(t, testDB.Create(offModel).Error)
	offBlockedCandidate := &model.VirtualModelCandidate{VirtualModelID: offModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true}
	require.NoError(t, testDB.Create(offBlockedCandidate).Error)
	require.NoError(t, testDB.Create(&model.VirtualModelInternalCandidate{CandidateID: offBlockedCandidate.ID, GroupName: "vip", RealModelName: "gpt-blocked"}).Error)
	offAllowedCandidate := &model.VirtualModelCandidate{VirtualModelID: offModel.ID, StableOrder: 1, SourceType: model.VirtualModelSourceInternal, Enabled: true}
	require.NoError(t, testDB.Create(offAllowedCandidate).Error)
	require.NoError(t, testDB.Create(&model.VirtualModelInternalCandidate{CandidateID: offAllowedCandidate.ID, GroupName: "default", RealModelName: "gpt-allowed"}).Error)

	offCtx, _ := newGlobalVirtualModelRequestContext("virtual/global-cross-off", 7, map[string]string{"default": "默认分组"})
	require.True(t, handleVirtualModelRequest(offCtx, &ModelRequest{Model: "virtual/global-cross-off"}))
	// 无权候选必须被跳过并由有权候选接管，同时记入无权跳过集合喵。
	require.Equal(t, "gpt-allowed", offCtx.GetString("original_model"))
	offState, offFound := getVirtualModelExecutionState(offCtx)
	require.True(t, offFound)
	require.NotEmpty(t, offState.groupAccessSkippedCandidateIDs)

	// 开启场景：链上只有无权的 vip 候选，但候选级跨权限开关已打开，必须被激活并计价喵。
	onModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "global-cross-on", DisplayName: "on", Enabled: true, SquareGroups: `["default"]`}
	require.NoError(t, testDB.Create(onModel).Error)
	onCandidate := &model.VirtualModelCandidate{VirtualModelID: onModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, AllowCrossGroupCall: true}
	require.NoError(t, testDB.Create(onCandidate).Error)
	require.NoError(t, testDB.Create(&model.VirtualModelInternalCandidate{CandidateID: onCandidate.ID, GroupName: "vip", RealModelName: "gpt-cross"}).Error)

	onCtx, _ := newGlobalVirtualModelRequestContext("virtual/global-cross-on", 7, map[string]string{"default": "默认分组"})
	require.True(t, handleVirtualModelRequest(onCtx, &ModelRequest{Model: "virtual/global-cross-on"}))
	require.Equal(t, "gpt-cross", onCtx.GetString("original_model"))
}

// TestUserVirtualModelSwitchDisablesPersonalModels 验证用户虚拟模型开关关闭时个人模型不可调用而全局模型仍可用喵。
func TestUserVirtualModelSwitchDisablesPersonalModels(t *testing.T) {
	testDB := setupGlobalVirtualModelMiddlewareTest(t)
	// 个人虚拟模型：开关关闭后必须按资源不存在处理喵。
	personalModel := &model.VirtualModel{OwnerUserID: 7, NormalizedName: "personal-plan", DisplayName: "personal-plan", Enabled: true}
	require.NoError(t, testDB.Create(personalModel).Error)
	personalCandidate := &model.VirtualModelCandidate{VirtualModelID: personalModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true}
	require.NoError(t, testDB.Create(personalCandidate).Error)
	require.NoError(t, testDB.Create(&model.VirtualModelInternalCandidate{CandidateID: personalCandidate.ID, GroupName: "default", RealModelName: "gpt-personal"}).Error)
	// 全局虚拟模型：不受该开关影响喵。
	createGlobalTestVirtualModel(t, testDB, "global-plan", `["default"]`, "default", "gpt-global", false)

	// 关闭用户虚拟模型开关并在用例结束后还原喵。
	// 喵~防御：原本没有该选项时必须删除而不是写回空串，否则后续用例会因空值被判为关闭喵。
	originalOption, hadOriginalOption := common.OptionMap[model.UserVirtualModelEnabledOptionKey]
	common.OptionMap[model.UserVirtualModelEnabledOptionKey] = "false"
	t.Cleanup(func() {
		if hadOriginalOption {
			common.OptionMap[model.UserVirtualModelEnabledOptionKey] = originalOption
			return
		}
		delete(common.OptionMap, model.UserVirtualModelEnabledOptionKey)
	})

	personalCtx, personalRecorder := newGlobalVirtualModelRequestContext("virtual/personal-plan", 7, map[string]string{"default": "默认分组"})
	require.False(t, handleVirtualModelRequest(personalCtx, &ModelRequest{Model: "virtual/personal-plan"}))
	require.Equal(t, http.StatusNotFound, personalRecorder.Code)

	globalCtx, _ := newGlobalVirtualModelRequestContext("virtual/global-plan", 7, map[string]string{"default": "默认分组"})
	require.True(t, handleVirtualModelRequest(globalCtx, &ModelRequest{Model: "virtual/global-plan"}))
	require.Equal(t, "gpt-global", globalCtx.GetString("original_model"))
}

// TestHandleVirtualModelRequestSetsFixedPricingContext 验证独立定价快照只对开启独立定价的全局模型写入喵。
func TestHandleVirtualModelRequestSetsFixedPricingContext(t *testing.T) {
	testDB := setupGlobalVirtualModelMiddlewareTest(t)
	// 全局模型开启独立定价并填写金额喵。
	fixedModel, _ := createGlobalTestVirtualModel(t, testDB, "global-fixed", `["default"]`, "default", "gpt-fixed", false)
	fixedModel.PricingMode = model.VirtualModelPricingFixed
	fixedModel.InputPrice = 2.5
	fixedModel.OutputPrice = 10
	fixedModel.CacheReadPrice = 0.3
	fixedModel.CacheWritePrice = 3.75
	fixedModel.PerCallPrice = 0
	require.NoError(t, testDB.Save(fixedModel).Error)

	fixedCtx, _ := newGlobalVirtualModelRequestContext("virtual/global-fixed", 7, map[string]string{"default": "默认分组"})
	require.True(t, handleVirtualModelRequest(fixedCtx, &ModelRequest{Model: "virtual/global-fixed"}))
	fixedPricing, foundFixedPricing := common.GetContextKeyType[*relaycommon.VirtualModelFixedPricing](fixedCtx, constant.ContextKeyVirtualModelFixedPricing)
	require.True(t, foundFixedPricing)
	require.NotNil(t, fixedPricing)
	require.Equal(t, 2.5, fixedPricing.InputPrice)
	require.Equal(t, 10.0, fixedPricing.OutputPrice)
	require.Equal(t, 0.3, fixedPricing.CacheReadPrice)
	require.Equal(t, 3.75, fixedPricing.CacheWritePrice)

	// 个人虚拟模型即使数据库里带了定价字段也不得写入独立定价上下文，计费行为保持不变喵。
	personalModel := &model.VirtualModel{OwnerUserID: 7, NormalizedName: "personal-plan", DisplayName: "personal-plan", Enabled: true, PricingMode: model.VirtualModelPricingFixed, InputPrice: 9}
	require.NoError(t, testDB.Create(personalModel).Error)
	personalCandidate := &model.VirtualModelCandidate{VirtualModelID: personalModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true}
	require.NoError(t, testDB.Create(personalCandidate).Error)
	require.NoError(t, testDB.Create(&model.VirtualModelInternalCandidate{CandidateID: personalCandidate.ID, GroupName: "default", RealModelName: "gpt-personal"}).Error)

	personalCtx, _ := newGlobalVirtualModelRequestContext("virtual/personal-plan", 7, map[string]string{"default": "默认分组"})
	require.True(t, handleVirtualModelRequest(personalCtx, &ModelRequest{Model: "virtual/personal-plan"}))
	_, foundPersonalPricing := common.GetContextKeyType[*relaycommon.VirtualModelFixedPricing](personalCtx, constant.ContextKeyVirtualModelFixedPricing)
	require.False(t, foundPersonalPricing)
}
