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
