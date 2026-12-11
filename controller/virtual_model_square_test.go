package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// setupGlobalVirtualModelSquareTestDB 初始化模型广场全局虚拟模型测试用的共享内存库喵。
func setupGlobalVirtualModelSquareTestDB(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	common.RedisEnabled = false

	// 保存并恢复所有被改动的全局状态喵。
	originalSQLitePath := common.SQLitePath
	originalMainType := common.MainDatabaseType()
	originalLogType := common.LogDatabaseType()
	originalDB := model.DB
	originalLogDB := model.LOG_DB
	originalSQLDSN, hadSQLDSN := os.LookupEnv("SQL_DSN")
	originalModelRatio := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		common.SQLitePath = originalSQLitePath
		common.SetDatabaseTypes(originalMainType, originalLogType)
		// 喵~防御：InitDB 会替换全局连接，测试结束后必须还原，避免污染同包的其它用例喵。
		model.DB = originalDB
		model.LOG_DB = originalLogDB
		model.ResetVirtualModelExecutionSnapshotCache()
		if hadSQLDSN {
			require.NoError(t, os.Setenv("SQL_DSN", originalSQLDSN))
		} else {
			require.NoError(t, os.Unsetenv("SQL_DSN"))
		}
		// 还原模型倍率，避免本文件的定价用例污染其它用例喵。
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(originalModelRatio))
	})

	common.SQLitePath = "file:global_virtual_model_square_test?mode=memory&cache=shared"
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	require.NoError(t, os.Setenv("SQL_DSN", "local"))
	require.NoError(t, model.InitDB())
	require.NoError(t, model.DB.AutoMigrate(
		&model.VirtualModel{}, &model.VirtualModelCandidate{}, &model.VirtualModelInternalCandidate{},
		&model.VirtualModelCustomCandidate{}, &model.VirtualModelFailureRule{}, &model.VirtualModelGlobalFailureRule{},
		&model.VirtualModelAuditLog{}, &model.VirtualModelManualFreeze{}, &model.VirtualModelTokenBinding{},
		&model.VirtualModelInternalFreezeState{}, &model.VirtualModelCustomFreezeState{}, &model.VirtualModelRuleFailureCounter{},
		&model.EntityProbeState{}, &model.User{}, &model.Ability{},
	))
	// 共享内存库跨用例存活，必须清空相关表避免唯一索引与自增主键残留喵。
	require.NoError(t, model.DB.Exec("DELETE FROM virtual_model_internal_candidates").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM virtual_model_custom_candidates").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM virtual_model_candidates").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM virtual_model_failure_rules").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM virtual_model_global_failure_rules").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM virtual_model_manual_freezes").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM virtual_model_token_bindings").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM virtual_model_audit_logs").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM virtual_model_internal_freeze_states").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM virtual_model_custom_freeze_states").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM virtual_model_rule_failure_counters").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM entity_probe_states").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM virtual_models").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM abilities").Error)
	require.NoError(t, model.DB.Exec("DELETE FROM users").Error)
	// 喵~防御：执行快照按模型编号缓存 5 秒，而本夹具会重置自增主键，必须清缓存避免读到上一个用例的快照喵。
	model.ResetVirtualModelExecutionSnapshotCache()
	// sqlite_sequence 仅在存在自增列时才建表，忽略其可能不存在的错误喵。
	_ = model.DB.Exec("DELETE FROM sqlite_sequence").Error
	// 虚拟模型功能开关默认关闭，测试期间显式开启喵。
	if common.OptionMap == nil {
		common.OptionMap = map[string]string{}
	}
	originalOption := common.OptionMap["VirtualModelEnabled"]
	common.OptionMap["VirtualModelEnabled"] = "true"
	t.Cleanup(func() { common.OptionMap["VirtualModelEnabled"] = originalOption })
}

// newSquareViewerContext 构造模型广场查看者上下文喵。
// 输入：查看者编号、可用分组与用户分组；输出：请求上下文与响应记录器喵。
func newSquareViewerContext(viewerUserID int, usableGroups map[string]string, userGroup string, params gin.Params) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/pricing", nil)
	ctx.Params = params
	ctx.Set("id", viewerUserID)
	common.SetContextKey(ctx, constant.ContextKeyUserGroupAccess, service.UserGroupAccess{UsableGroups: usableGroups, AutoGroups: []string{}})
	common.SetContextKey(ctx, constant.ContextKeyUserGroup, userGroup)
	return ctx, recorder
}

// TestAppendGlobalVirtualModelPricingFixedMode 验证独立定价的全局虚拟模型下发固定价条目喵。
func TestAppendGlobalVirtualModelPricingFixedMode(t *testing.T) {
	setupGlobalVirtualModelSquareTestDB(t)
	virtualModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "fixed-plan", DisplayName: "Fixed Plan", Enabled: true, SquareVisible: true, SquareGroups: `["default"]`, Importable: true, PricingMode: model.VirtualModelPricingFixed, StatsLevel: model.VirtualModelStatsVirtual, InputPrice: 2.5, OutputPrice: 10, PerCallPrice: 0.04, Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(virtualModel).Error)
	candidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1, Importable: true}
	require.NoError(t, model.DB.Create(candidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: candidate.ID, GroupName: "default", RealModelName: "gpt-fixed"}).Error)

	ctx, _ := newSquareViewerContext(7, map[string]string{"default": "默认分组"}, "default", nil)
	pricing := appendGlobalVirtualModelPricing(nil, ctx, "default")
	require.Len(t, pricing, 1)
	// 条目必须带虚拟来源标记、注册地分组与固定价喵。
	require.Equal(t, "virtual/fixed-plan", pricing[0].ModelName)
	require.Equal(t, globalVirtualModelSquareOwnerBy, pricing[0].OwnerBy)
	require.Equal(t, []string{"default"}, pricing[0].EnableGroup)
	require.Equal(t, 1, pricing[0].QuotaType)
	require.InDelta(t, 0.04, pricing[0].ModelPrice, 0.000001)
	require.NotNil(t, pricing[0].VirtualFixedPrices)
	require.InDelta(t, 2.5, pricing[0].VirtualFixedPrices.InputPrice, 0.000001)
	// 实扣价已乘调用者分组倍率（default 分组倍率为 1），与候选价格范围同为实扣口径喵。
	require.NotNil(t, pricing[0].VirtualFixedPricesBilled)
	require.InDelta(t, 2.5, pricing[0].VirtualFixedPricesBilled.InputPrice, 0.000001)
	require.InDelta(t, 0.04, pricing[0].VirtualFixedPricesBilled.PerCallPrice, 0.000001)
	require.Equal(t, virtualModel.ID, pricing[0].VirtualModelID)
	require.True(t, pricing[0].VirtualImportable)
}

// TestAppendGlobalVirtualModelPricingCandidatePriceRange 验证按候选价格时下发价格范围且自定义候选不计费喵。
func TestAppendGlobalVirtualModelPricingCandidatePriceRange(t *testing.T) {
	setupGlobalVirtualModelSquareTestDB(t)
	// 给两个模型配置不同的输入倍率，价格范围才有意义喵。
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"gpt-cheap":1,"gpt-expensive":4}`))
	virtualModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "range-plan", DisplayName: "Range Plan", Enabled: true, SquareVisible: true, SquareGroups: `["default"]`, Importable: true, PricingMode: model.VirtualModelPricingCandidate, StatsLevel: model.VirtualModelStatsVirtual, Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(virtualModel).Error)
	cheapCandidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1, Importable: true}
	require.NoError(t, model.DB.Create(cheapCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: cheapCandidate.ID, GroupName: "default", RealModelName: "gpt-cheap"}).Error)
	expensiveCandidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 1, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1, Importable: true}
	require.NoError(t, model.DB.Create(expensiveCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: expensiveCandidate.ID, GroupName: "default", RealModelName: "gpt-expensive"}).Error)
	customCandidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 2, SourceType: model.VirtualModelSourceCustom, Enabled: true, TimeoutSeconds: 60, Version: 1}
	require.NoError(t, model.DB.Create(customCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelCustomCandidate{CandidateID: customCandidate.ID, EncryptedBaseURL: "enc-url", EncryptedAPIKey: "enc-key", RealModelName: "custom-model", AuthStyle: model.VirtualModelAuthBearer}).Error)

	ctx, _ := newSquareViewerContext(7, map[string]string{"default": "默认分组"}, "default", nil)
	pricing := appendGlobalVirtualModelPricing(nil, ctx, "default")
	require.Len(t, pricing, 1)
	priceRange := pricing[0].VirtualPriceRange
	require.NotNil(t, priceRange)
	// 按量范围必须落在两个候选之间（倍率 1 与 4 乘 2 美元/百万 token），自定义候选只计数不计价喵。
	require.True(t, priceRange.HasPerToken)
	require.InDelta(t, 2, priceRange.PerTokenMin, 0.000001)
	require.InDelta(t, 8, priceRange.PerTokenMax, 0.000001)
	require.Equal(t, 1, priceRange.FreeCandidateCount)
}

// TestAppendGlobalVirtualModelPricingSkipsInvisibleModels 验证未开启显示或调用者无注册地分组时不追加条目喵。
func TestAppendGlobalVirtualModelPricingSkipsInvisibleModels(t *testing.T) {
	setupGlobalVirtualModelSquareTestDB(t)
	// 一个未开启广场显示的模型喵。
	hiddenModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "hidden-plan", DisplayName: "Hidden", Enabled: true, SquareVisible: false, SquareGroups: `["default"]`, Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(hiddenModel).Error)
	hiddenCandidate := &model.VirtualModelCandidate{VirtualModelID: hiddenModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1}
	require.NoError(t, model.DB.Create(hiddenCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: hiddenCandidate.ID, GroupName: "default", RealModelName: "gpt-hidden"}).Error)
	// 一个已开启显示但注册地分组是 vip 的模型喵。
	visibleModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "vip-plan", DisplayName: "Vip", Enabled: true, SquareVisible: true, SquareGroups: `["vip"]`, Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(visibleModel).Error)
	visibleCandidate := &model.VirtualModelCandidate{VirtualModelID: visibleModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1}
	require.NoError(t, model.DB.Create(visibleCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: visibleCandidate.ID, GroupName: "vip", RealModelName: "gpt-vip"}).Error)

	// 只有 default 分组的调用者看不到任何条目喵。
	ctx, _ := newSquareViewerContext(7, map[string]string{"default": "默认分组"}, "default", nil)
	require.Empty(t, appendGlobalVirtualModelPricing(nil, ctx, "default"))
}

// TestGlobalVirtualModelSquareDetailMasksForNonAdmin 验证普通用户看到脱敏后的候选详情喵。
func TestGlobalVirtualModelSquareDetailMasksForNonAdmin(t *testing.T) {
	setupGlobalVirtualModelSquareTestDB(t)
	virtualModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "mask-plan", DisplayName: "Mask Plan", Enabled: true, SquareVisible: true, SquareGroups: `["default"]`, Importable: true, PricingMode: model.VirtualModelPricingCandidate, Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(virtualModel).Error)
	candidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1, Importable: true, ReasoningEffort: "high", MaskFields: `["model_name","price","reasoning_effort"]`}
	require.NoError(t, model.DB.Create(candidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: candidate.ID, GroupName: "default", RealModelName: "gpt-secret"}).Error)

	ctx, recorder := newSquareViewerContext(7, map[string]string{"default": "默认分组"}, "default", gin.Params{{Key: "id", Value: fmt.Sprintf("%d", virtualModel.ID)}})
	GetGlobalVirtualModelSquareDetail(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	var detailResponse struct {
		Success bool                           `json:"success"`
		Data    globalVirtualModelSquareDetail `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &detailResponse))
	require.True(t, detailResponse.Success)
	require.Len(t, detailResponse.Data.Candidates, 1)
	maskedCandidate := detailResponse.Data.Candidates[0]
	// 模型名与价格被隐藏，占位名不得泄露真实模型名喵。
	require.True(t, maskedCandidate.Masked)
	require.Equal(t, "候选 1", maskedCandidate.Label)
	require.Nil(t, maskedCandidate.Price)
	require.NotContains(t, recorder.Body.String(), "gpt-secret")
	// 推理强度被隐藏时置空并单独打标，前端据此区分「不覆盖」与「已隐藏」喵。
	require.Empty(t, maskedCandidate.ReasoningEffort)
	require.True(t, maskedCandidate.ReasoningEffortMasked)
	// 未被隐藏的元素照常返回喵。
	require.Equal(t, "default", maskedCandidate.GroupName)
	require.NotNil(t, maskedCandidate.Freeze)
}

// TestGlobalVirtualModelSquareDetailShowsUnmaskedReasoningEffort 验证未被脱敏的候选推理强度会如实返回且不带隐藏标记喵。
func TestGlobalVirtualModelSquareDetailShowsUnmaskedReasoningEffort(t *testing.T) {
	setupGlobalVirtualModelSquareTestDB(t)
	virtualModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "effort-plan", DisplayName: "Effort Plan", Enabled: true, SquareVisible: true, SquareGroups: `["default"]`, Importable: true, PricingMode: model.VirtualModelPricingCandidate, Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(virtualModel).Error)
	// 候选配置了推理强度，但脱敏元素里没有 reasoning_effort，普通用户也应看到等级喵。
	candidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1, Importable: true, ReasoningEffort: "high", MaskFields: `["price"]`}
	require.NoError(t, model.DB.Create(candidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: candidate.ID, GroupName: "default", RealModelName: "gpt-effort"}).Error)

	ctx, recorder := newSquareViewerContext(7, map[string]string{"default": "默认分组"}, "default", gin.Params{{Key: "id", Value: fmt.Sprintf("%d", virtualModel.ID)}})
	GetGlobalVirtualModelSquareDetail(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	var detailResponse struct {
		Success bool                           `json:"success"`
		Data    globalVirtualModelSquareDetail `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &detailResponse))
	require.True(t, detailResponse.Success)
	require.Len(t, detailResponse.Data.Candidates, 1)
	// 推理强度如实返回且没有隐藏标记，前端据此显示等级而不是「已隐藏」喵。
	require.Equal(t, "high", detailResponse.Data.Candidates[0].ReasoningEffort)
	require.False(t, detailResponse.Data.Candidates[0].ReasoningEffortMasked)
}

// TestGlobalVirtualModelSquareDetailReturnsRPMLimits 验证模型广场详情下发用户级与模型级 RPM 上限喵。
// 输入：一个配置了两个上限的全局虚拟模型；输出：详情响应里两个字段与数据库一致喵。
func TestGlobalVirtualModelSquareDetailReturnsRPMLimits(t *testing.T) {
	setupGlobalVirtualModelSquareTestDB(t)
	virtualModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "rpm-square-plan", DisplayName: "RPM Square Plan", Enabled: true, SquareVisible: true, SquareGroups: `["default"]`, Importable: true, PricingMode: model.VirtualModelPricingCandidate, Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1, UserRPMLimit: 45, ModelRPMLimit: 900}
	require.NoError(t, model.DB.Create(virtualModel).Error)
	candidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1, Importable: true}
	require.NoError(t, model.DB.Create(candidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: candidate.ID, GroupName: "default", RealModelName: "gpt-rpm-square"}).Error)

	ctx, recorder := newSquareViewerContext(7, map[string]string{"default": "默认分组"}, "default", gin.Params{{Key: "id", Value: fmt.Sprintf("%d", virtualModel.ID)}})
	GetGlobalVirtualModelSquareDetail(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	var detailResponse struct {
		Success bool                           `json:"success"`
		Data    globalVirtualModelSquareDetail `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &detailResponse))
	require.True(t, detailResponse.Success)
	// 两个上限必须如实下发，前端据此提示调用者的限流额度喵。
	require.Equal(t, 45, detailResponse.Data.UserRPMLimit)
	require.Equal(t, 900, detailResponse.Data.ModelRPMLimit)
}

// TestGlobalVirtualModelSquareDetailMarksUnhittableCandidates 验证详情会标出无法命中的候选及原因喵。
func TestGlobalVirtualModelSquareDetailMarksUnhittableCandidates(t *testing.T) {
	setupGlobalVirtualModelSquareTestDB(t)
	virtualModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "hit-plan", DisplayName: "Hit Plan", Enabled: true, SquareVisible: true, SquareGroups: `["default"]`, Importable: true, PricingMode: model.VirtualModelPricingCandidate, Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(virtualModel).Error)
	// 候选 1：停用喵。
	disabledCandidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: false, TimeoutSeconds: 60, Version: 1, Importable: true}
	require.NoError(t, model.DB.Create(disabledCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: disabledCandidate.ID, GroupName: "default", RealModelName: "gpt-disabled"}).Error)
	// 候选 2：手动冻结中喵。
	frozenCandidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 1, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1, Importable: true}
	require.NoError(t, model.DB.Create(frozenCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: frozenCandidate.ID, GroupName: "default", RealModelName: "gpt-frozen"}).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelManualFreeze{CandidateID: frozenCandidate.ID, OperatorID: 1, StartedAt: common.GetTimestamp() - 10, ExpiresAt: common.GetTimestamp() + 600}).Error)
	// 候选 3：调用者无权的 vip 分组喵。
	blockedCandidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 2, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1, Importable: true}
	require.NoError(t, model.DB.Create(blockedCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: blockedCandidate.ID, GroupName: "vip", RealModelName: "gpt-blocked"}).Error)
	// 候选 4：调用者有权且未冻结喵。
	readyCandidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 3, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1, Importable: true}
	require.NoError(t, model.DB.Create(readyCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: readyCandidate.ID, GroupName: "default", RealModelName: "gpt-ready"}).Error)

	ctx, recorder := newSquareViewerContext(7, map[string]string{"default": "默认分组"}, "default", gin.Params{{Key: "id", Value: fmt.Sprintf("%d", virtualModel.ID)}})
	GetGlobalVirtualModelSquareDetail(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	var detailResponse struct {
		Success bool                           `json:"success"`
		Data    globalVirtualModelSquareDetail `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &detailResponse))
	require.Len(t, detailResponse.Data.Candidates, 4)
	require.False(t, detailResponse.Data.Candidates[0].Hittable)
	require.Equal(t, "disabled", detailResponse.Data.Candidates[0].UnhittableReason)
	require.False(t, detailResponse.Data.Candidates[1].Hittable)
	require.Equal(t, "manual_freeze", detailResponse.Data.Candidates[1].UnhittableReason)
	require.Greater(t, detailResponse.Data.Candidates[1].Freeze.ManualFrozenUntil, int64(0))
	require.False(t, detailResponse.Data.Candidates[2].Hittable)
	require.Equal(t, "no_permission", detailResponse.Data.Candidates[2].UnhittableReason)
	require.True(t, detailResponse.Data.Candidates[3].Hittable)
}

// TestImportGlobalVirtualModelFromSquareCopiesInternalCandidates 验证导入只复制内部候选与规则且新模型默认停用喵。
func TestImportGlobalVirtualModelFromSquareCopiesInternalCandidates(t *testing.T) {
	setupGlobalVirtualModelSquareTestDB(t)
	// 让 default 分组下有可用的 gpt-import 模型，否则候选会被判为不可导入喵。
	// abilities 表的优先级是指针字段，这里显式给一个正数喵。
	abilityPriority := int64(1)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "gpt-import", ChannelId: 1, Enabled: true, Priority: &abilityPriority, Weight: 1}).Error)
	virtualModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "import-plan", DisplayName: "Import Plan", Enabled: true, SquareVisible: true, SquareGroups: `["default"]`, Importable: true, PricingMode: model.VirtualModelPricingCandidate, Version: 1, TotalTimeoutSeconds: 180, MaxLoopRounds: 2}
	require.NoError(t, model.DB.Create(virtualModel).Error)
	internalCandidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, MaxRetries: 2, HedgeThreshold: 3, HedgeFreezeSeconds: 120, Version: 1, Importable: true}
	require.NoError(t, model.DB.Create(internalCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: internalCandidate.ID, GroupName: "default", RealModelName: "gpt-import"}).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelFailureRule{CandidateID: internalCandidate.ID, RuleOrder: 0, HTTPStatus: 500, Action: model.VirtualModelActionNext, FreezeSeconds: 30}).Error)
	// 自定义候选必须被丢弃喵。
	customCandidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 1, SourceType: model.VirtualModelSourceCustom, Enabled: true, TimeoutSeconds: 60, Version: 1}
	require.NoError(t, model.DB.Create(customCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelCustomCandidate{CandidateID: customCandidate.ID, EncryptedBaseURL: "enc-url", EncryptedAPIKey: "enc-key", RealModelName: "custom-model", AuthStyle: model.VirtualModelAuthBearer}).Error)
	// 候选级导入开关关闭的候选必须被跳过喵。
	blockedCandidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 2, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1, Importable: false}
	require.NoError(t, model.DB.Create(blockedCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: blockedCandidate.ID, GroupName: "default", RealModelName: "gpt-import"}).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelGlobalFailureRule{VirtualModelID: virtualModel.ID, RuleOrder: 0, HTTPStatus: 429, Action: model.VirtualModelActionRetry}).Error)

	ctx, recorder := newSquareViewerContext(7, map[string]string{"default": "默认分组"}, "default", gin.Params{{Key: "id", Value: fmt.Sprintf("%d", virtualModel.ID)}})
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/pricing/virtual-models/1/import", strings.NewReader(`{"normalized_name":"my-copy","display_name":"My Copy"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ImportGlobalVirtualModelFromSquare(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)

	// 导入结果必须落在调用者名下、默认停用，并沿用源模型的运行参数喵。
	importedModel, queryError := model.GetVirtualModelByOwnerName(7, "my-copy")
	require.NoError(t, queryError)
	require.False(t, importedModel.Enabled)
	require.Equal(t, 180, importedModel.TotalTimeoutSeconds)
	require.Equal(t, 2, importedModel.MaxLoopRounds)
	// 只保留一个可导入的内部候选，自定义候选与关闭导入的候选都被跳过喵。
	var importedCandidates []model.VirtualModelCandidate
	require.NoError(t, model.DB.Where("virtual_model_id = ?", importedModel.ID).Find(&importedCandidates).Error)
	require.Len(t, importedCandidates, 1)
	require.Equal(t, model.VirtualModelSourceInternal, importedCandidates[0].SourceType)
	require.Equal(t, 2, importedCandidates[0].MaxRetries)
	require.Equal(t, 3, importedCandidates[0].HedgeThreshold)
	var importedInternal model.VirtualModelInternalCandidate
	require.NoError(t, model.DB.Where("candidate_id = ?", importedCandidates[0].ID).First(&importedInternal).Error)
	require.Equal(t, "gpt-import", importedInternal.RealModelName)
	// 候选级与全局失败规则都要复制喵。
	var importedRules []model.VirtualModelFailureRule
	require.NoError(t, model.DB.Where("candidate_id = ?", importedCandidates[0].ID).Find(&importedRules).Error)
	require.Len(t, importedRules, 1)
	var importedGlobalRules []model.VirtualModelGlobalFailureRule
	require.NoError(t, model.DB.Where("virtual_model_id = ?", importedModel.ID).Find(&importedGlobalRules).Error)
	require.Len(t, importedGlobalRules, 1)
	// 响应里必须列出被跳过的候选及原因喵。
	require.Contains(t, recorder.Body.String(), globalVirtualModelImportSkipCustom)
	require.Contains(t, recorder.Body.String(), globalVirtualModelImportSkipNotImportable)
}

// TestImportGlobalVirtualModelFromSquareRejectsDisabledImport 验证模型级导入开关关闭时拒绝导入喵。
func TestImportGlobalVirtualModelFromSquareRejectsDisabledImport(t *testing.T) {
	setupGlobalVirtualModelSquareTestDB(t)
	virtualModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "no-import-plan", DisplayName: "No Import", Enabled: true, SquareVisible: true, SquareGroups: `["default"]`, Importable: false, Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(virtualModel).Error)
	candidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1, Importable: true}
	require.NoError(t, model.DB.Create(candidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: candidate.ID, GroupName: "default", RealModelName: "gpt-import"}).Error)

	ctx, recorder := newSquareViewerContext(7, map[string]string{"default": "默认分组"}, "default", gin.Params{{Key: "id", Value: fmt.Sprintf("%d", virtualModel.ID)}})
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/pricing/virtual-models/1/import", strings.NewReader(`{"normalized_name":"my-copy"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ImportGlobalVirtualModelFromSquare(ctx)
	require.Equal(t, http.StatusForbidden, recorder.Code)
	// 不得写入任何个人模型喵。
	var personalModelCount int64
	require.NoError(t, model.DB.Model(&model.VirtualModel{}).Where("owner_user_id = ?", 7).Count(&personalModelCount).Error)
	require.Zero(t, personalModelCount)
}

// TestImportGlobalVirtualModelFromSquareSkipsInaccessibleCandidates 验证导入时无权候选被跳过喵。
func TestImportGlobalVirtualModelFromSquareSkipsInaccessibleCandidates(t *testing.T) {
	setupGlobalVirtualModelSquareTestDB(t)
	// abilities 表的优先级是指针字段，这里显式给一个正数喵。
	abilityPriority := int64(1)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "vip", Model: "gpt-vip", ChannelId: 1, Enabled: true, Priority: &abilityPriority, Weight: 1}).Error)
	virtualModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "vip-import-plan", DisplayName: "Vip Import", Enabled: true, SquareVisible: true, SquareGroups: `["default"]`, Importable: true, Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(virtualModel).Error)
	// 候选属于调用者无权的 vip 分组喵。
	candidate := &model.VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1, Importable: true}
	require.NoError(t, model.DB.Create(candidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: candidate.ID, GroupName: "vip", RealModelName: "gpt-vip"}).Error)

	ctx, recorder := newSquareViewerContext(7, map[string]string{"default": "默认分组"}, "default", gin.Params{{Key: "id", Value: fmt.Sprintf("%d", virtualModel.ID)}})
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/pricing/virtual-models/1/import", strings.NewReader(`{"normalized_name":"my-copy"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ImportGlobalVirtualModelFromSquare(ctx)
	// 没有任何可导入候选时必须拒绝导入喵。
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	require.Contains(t, recorder.Body.String(), globalVirtualModelImportSkipGroupNotAccessible)
}

// TestApplyGlobalVirtualModelCandidateInputRejectsUpstreamReference 验证全局虚拟模型的候选不允许引用用户上游模型喵。
func TestApplyGlobalVirtualModelCandidateInputRejectsUpstreamReference(t *testing.T) {
	upstreamModelID := int64(5)
	candidate := &model.VirtualModelCandidate{}
	// 引用任何用户上游模型都必须被拒绝，避免越权调用他人上游喵。
	applyError := applyVirtualModelCandidateGlobalInput(candidate, virtualModelCandidateInput{SourceType: model.VirtualModelSourceCustom, UpstreamModelID: &upstreamModelID})
	require.Error(t, applyError)
}

// TestApplyGlobalVirtualModelCandidateInputValidatesGroup 验证全局候选的分组必须是站点真实分组喵。
func TestApplyGlobalVirtualModelCandidateInputValidatesGroup(t *testing.T) {
	candidate := &model.VirtualModelCandidate{}
	// 不存在的分组必须被拒绝喵。
	require.Error(t, applyVirtualModelCandidateGlobalInput(candidate, virtualModelCandidateInput{SourceType: model.VirtualModelSourceInternal, GroupName: "not-a-real-group"}))
	// 自动分组必须被拒绝喵。
	require.Error(t, applyVirtualModelCandidateGlobalInput(candidate, virtualModelCandidateInput{SourceType: model.VirtualModelSourceInternal, GroupName: "auto"}))
	// 空分组必须被拒绝喵。
	require.Error(t, applyVirtualModelCandidateGlobalInput(candidate, virtualModelCandidateInput{SourceType: model.VirtualModelSourceInternal, GroupName: "  "}))
	// 真实分组放行喵。
	require.NoError(t, applyVirtualModelCandidateGlobalInput(candidate, virtualModelCandidateInput{SourceType: model.VirtualModelSourceInternal, GroupName: "default"}))
}
