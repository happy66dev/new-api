package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupGlobalVirtualModelAdminTestDB 初始化全局虚拟模型管理接口测试用的共享内存库喵。
func setupGlobalVirtualModelAdminTestDB(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	// 关闭 Redis，避免测试依赖外部缓存服务喵。
	common.RedisEnabled = false

	// 保存并恢复所有被改动的全局状态喵。
	originalSQLitePath := common.SQLitePath
	originalMainType := common.MainDatabaseType()
	originalLogType := common.LogDatabaseType()
	originalSQLDSN, hadSQLDSN := os.LookupEnv("SQL_DSN")
	t.Cleanup(func() {
		common.SQLitePath = originalSQLitePath
		common.SetDatabaseTypes(originalMainType, originalLogType)
		if hadSQLDSN {
			require.NoError(t, os.Setenv("SQL_DSN", originalSQLDSN))
		} else {
			require.NoError(t, os.Unsetenv("SQL_DSN"))
		}
	})

	// 使用独立的共享内存库，避免与其它测试文件互相污染喵。
	common.SQLitePath = "file:global_virtual_model_admin_test?mode=memory&cache=shared"
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	require.NoError(t, os.Setenv("SQL_DSN", "local"))
	require.NoError(t, model.InitDB())
	require.NoError(t, model.DB.AutoMigrate(
		&model.VirtualModel{}, &model.VirtualModelCandidate{}, &model.VirtualModelInternalCandidate{},
		&model.VirtualModelCustomCandidate{}, &model.VirtualModelFailureRule{}, &model.VirtualModelGlobalFailureRule{},
		&model.VirtualModelAuditLog{}, &model.VirtualModelManualFreeze{}, &model.VirtualModelTokenBinding{},
		&model.VirtualModelInternalFreezeState{}, &model.VirtualModelCustomFreezeState{}, &model.VirtualModelRuleFailureCounter{},
		&model.EntityProbeState{},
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
	require.NoError(t, model.DB.Exec("DELETE FROM virtual_models").Error)
	// 喵~防御：执行快照按模型编号缓存 5 秒，而本夹具会重置自增主键，必须清缓存避免读到上一个用例的快照喵。
	model.ResetVirtualModelExecutionSnapshotCache()
	// sqlite_sequence 仅在存在自增列时才建表，忽略其可能不存在的错误喵。
	_ = model.DB.Exec("DELETE FROM sqlite_sequence").Error
}

// newGlobalVirtualModelAdminContext 构造一次管理员全局作用域的虚拟模型管理请求上下文喵。
// 输入：HTTP 方法、路径、请求体、路径参数与管理员编号；输出：请求上下文与响应记录器喵。
func newGlobalVirtualModelAdminContext(t *testing.T, method string, path string, body any, params gin.Params, adminUserID int) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	encodedBody := ""
	if body != nil {
		encoded, marshalError := common.Marshal(body)
		require.NoError(t, marshalError)
		encodedBody = string(encoded)
	}
	ctx.Request = httptest.NewRequest(method, path, strings.NewReader(encodedBody))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = params
	ctx.Set("id", adminUserID)
	// 管理员全局路由的中间件会写入该标记，这里在测试里手动补上喵。
	ctx.Set(VirtualModelGlobalScopeContextKey, true)
	return ctx, recorder
}

// newPersonalVirtualModelContext 构造一次普通用户作用域的虚拟模型管理请求上下文喵。
func newPersonalVirtualModelContext(t *testing.T, method string, path string, body any, params gin.Params, userID int) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	encodedBody := ""
	if body != nil {
		encoded, marshalError := common.Marshal(body)
		require.NoError(t, marshalError)
		encodedBody = string(encoded)
	}
	ctx.Request = httptest.NewRequest(method, path, strings.NewReader(encodedBody))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = params
	ctx.Set("id", userID)
	return ctx, recorder
}

// TestCreateGlobalVirtualModelAppliesDefaults 验证创建全局虚拟模型时属主固定为系统级且默认值正确喵。
func TestCreateGlobalVirtualModelAppliesDefaults(t *testing.T) {
	setupGlobalVirtualModelAdminTestDB(t)

	ctx, recorder := newGlobalVirtualModelAdminContext(t, http.MethodPost, "/api/virtual-models/admin", globalVirtualModelInput{
		NormalizedName:      "shared-plan",
		DisplayName:         "Shared Plan",
		Enabled:             true,
		TotalTimeoutSeconds: 120,
		MaxLoopRounds:       1,
		SquareVisible:       true,
		SquareGroups:        []string{"default"},
	}, nil, 1)
	CreateGlobalVirtualModel(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)

	// 落库结果必须属于系统级属主，并带上控制面归一化的默认值喵。
	globalModels, listError := model.GetGlobalVirtualModels()
	require.NoError(t, listError)
	require.Len(t, globalModels, 1)
	storedModel := &globalModels[0]
	require.Equal(t, "shared-plan", storedModel.NormalizedName)
	require.Equal(t, model.GlobalVirtualModelOwnerID, storedModel.OwnerUserID)
	require.True(t, storedModel.Importable)
	require.Equal(t, model.VirtualModelPricingCandidate, storedModel.PricingMode)
	require.Equal(t, model.VirtualModelStatsVirtual, storedModel.StatsLevel)
	require.True(t, storedModel.SquareVisible)
	squareGroups, squareGroupsError := model.ParseVirtualModelSquareGroups(storedModel.SquareGroups)
	require.NoError(t, squareGroupsError)
	require.Equal(t, []string{"default"}, squareGroups)
}

// TestCreateGlobalVirtualModelRejectsPersonalNameConflict 验证全局模型不得与已有个人模型重名喵。
func TestCreateGlobalVirtualModelRejectsPersonalNameConflict(t *testing.T) {
	setupGlobalVirtualModelAdminTestDB(t)
	// 先建一个个人模型占用名字喵。
	require.NoError(t, model.DB.Create(&model.VirtualModel{OwnerUserID: 7, NormalizedName: "taken-name", DisplayName: "Taken", Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}).Error)

	ctx, recorder := newGlobalVirtualModelAdminContext(t, http.MethodPost, "/api/virtual-models/admin", globalVirtualModelInput{
		NormalizedName:      "taken-name",
		DisplayName:         "Taken Global",
		TotalTimeoutSeconds: 120,
		MaxLoopRounds:       1,
	}, nil, 1)
	CreateGlobalVirtualModel(ctx)
	// 重名必须返回受控的 409，而不是创建成功或驱动原始报错喵。
	require.Equal(t, http.StatusConflict, recorder.Code)
	// 确认没有任何全局模型被写入喵。
	globalModels, listError := model.GetGlobalVirtualModels()
	require.NoError(t, listError)
	require.Empty(t, globalModels)
}

// TestCreatePersonalVirtualModelRejectsGlobalNameConflict 验证个人模型不得与已有全局模型重名喵。
func TestCreatePersonalVirtualModelRejectsGlobalNameConflict(t *testing.T) {
	setupGlobalVirtualModelAdminTestDB(t)
	// 先建一个全局模型占用名字喵。
	require.NoError(t, model.DB.Create(&model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "global-only", DisplayName: "Global Only", Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}).Error)

	ctx, recorder := newPersonalVirtualModelContext(t, http.MethodPost, "/api/virtual-models", virtualModelInput{
		NormalizedName:      "global-only",
		DisplayName:         "Personal Copy",
		TotalTimeoutSeconds: 120,
		MaxLoopRounds:       1,
	}, nil, 7)
	CreateVirtualModel(ctx)
	// 个人创建必须返回受控的 409，保证 virtual/<名字> 指向唯一模型喵。
	require.Equal(t, http.StatusConflict, recorder.Code)
	// 确认没有个人模型被写入喵。
	var personalModelCount int64
	require.NoError(t, model.DB.Model(&model.VirtualModel{}).Where("owner_user_id = ?", 7).Count(&personalModelCount).Error)
	require.Zero(t, personalModelCount)
}

// TestCreateGlobalVirtualModelRejectsUnknownSquareGroup 验证注册地分组必须是站点现存的真实分组喵。
func TestCreateGlobalVirtualModelRejectsUnknownSquareGroup(t *testing.T) {
	setupGlobalVirtualModelAdminTestDB(t)

	ctx, recorder := newGlobalVirtualModelAdminContext(t, http.MethodPost, "/api/virtual-models/admin", globalVirtualModelInput{
		NormalizedName:      "bad-group-plan",
		DisplayName:         "Bad Group Plan",
		TotalTimeoutSeconds: 120,
		MaxLoopRounds:       1,
		SquareGroups:        []string{"not-a-real-group"},
	}, nil, 1)
	CreateGlobalVirtualModel(ctx)
	// 非真实分组必须被拒绝，避免保存后没有任何用户能调用喵。
	// 接口的错误响应走 200 + success=false 约定，因此断言业务失败标记而不是状态码喵。
	var rejectedResponse struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &rejectedResponse))
	require.False(t, rejectedResponse.Success)
	globalModels, listError := model.GetGlobalVirtualModels()
	require.NoError(t, listError)
	require.Empty(t, globalModels)
}

// TestCloneGlobalVirtualModelCopiesCandidatesAndRules 验证克隆会复制候选、凭据与规则且默认不上架喵。
func TestCloneGlobalVirtualModelCopiesCandidatesAndRules(t *testing.T) {
	setupGlobalVirtualModelAdminTestDB(t)
	// 源模型：开启广场显示、带一个内部候选与一个自定义候选喵。
	sourceModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "source-plan", DisplayName: "Source Plan", Enabled: true, Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1, SquareVisible: true, Importable: true, PricingMode: model.VirtualModelPricingCandidate, StatsLevel: model.VirtualModelStatsVirtual}
	require.NoError(t, model.DB.Create(sourceModel).Error)
	internalCandidate := &model.VirtualModelCandidate{VirtualModelID: sourceModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1, AllowCrossGroupCall: true, MaskFields: `["model_name"]`, Importable: false}
	require.NoError(t, model.DB.Create(internalCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: internalCandidate.ID, GroupName: "default", RealModelName: "gpt-source"}).Error)
	customCandidate := &model.VirtualModelCandidate{VirtualModelID: sourceModel.ID, StableOrder: 1, SourceType: model.VirtualModelSourceCustom, Enabled: true, TimeoutSeconds: 60, Version: 1}
	require.NoError(t, model.DB.Create(customCandidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelCustomCandidate{CandidateID: customCandidate.ID, EncryptedBaseURL: "enc-url", EncryptedAPIKey: "enc-key", CredentialVersion: 1, BaseURLSummary: "https://example.invalid", RealModelName: "custom-source", AuthStyle: model.VirtualModelAuthBearer}).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelFailureRule{CandidateID: internalCandidate.ID, RuleOrder: 0, HTTPStatus: 500, Action: model.VirtualModelActionNext, FreezeSeconds: 30}).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelGlobalFailureRule{VirtualModelID: sourceModel.ID, RuleOrder: 0, HTTPStatus: 429, Action: model.VirtualModelActionRetry}).Error)

	ctx, recorder := newGlobalVirtualModelAdminContext(t, http.MethodPost, fmt.Sprintf("/api/virtual-models/admin/%d/clone", sourceModel.ID), globalVirtualModelCloneInput{
		NormalizedName: "cloned-plan",
		DisplayName:    "Cloned Plan",
	}, gin.Params{{Key: "id", Value: fmt.Sprintf("%d", sourceModel.ID)}}, 1)
	CloneGlobalVirtualModel(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)

	// 克隆体必须存在、默认不上架，并保留源模型的注册与定价配置喵。
	var clonedModel *model.VirtualModel
	clonedModels, listError := model.GetGlobalVirtualModels()
	require.NoError(t, listError)
	for index := range clonedModels {
		if clonedModels[index].NormalizedName == "cloned-plan" {
			clonedModel = &clonedModels[index]
		}
	}
	require.NotNil(t, clonedModel)
	require.False(t, clonedModel.SquareVisible)
	require.Equal(t, "Cloned Plan", clonedModel.DisplayName)
	require.Equal(t, sourceModel.SquareGroups, clonedModel.SquareGroups)

	// 候选顺序、来源配置、候选级设置与失败规则都必须复制喵。
	var clonedCandidates []model.VirtualModelCandidate
	require.NoError(t, model.DB.Where("virtual_model_id = ?", clonedModel.ID).Order("stable_order asc").Find(&clonedCandidates).Error)
	require.Len(t, clonedCandidates, 2)
	require.Equal(t, model.VirtualModelSourceInternal, clonedCandidates[0].SourceType)
	require.True(t, clonedCandidates[0].AllowCrossGroupCall)
	require.Equal(t, `["model_name"]`, clonedCandidates[0].MaskFields)
	require.False(t, clonedCandidates[0].Importable)
	var clonedInternal model.VirtualModelInternalCandidate
	require.NoError(t, model.DB.Where("candidate_id = ?", clonedCandidates[0].ID).First(&clonedInternal).Error)
	require.Equal(t, "gpt-source", clonedInternal.RealModelName)
	var clonedCustom model.VirtualModelCustomCandidate
	require.NoError(t, model.DB.Where("candidate_id = ?", clonedCandidates[1].ID).First(&clonedCustom).Error)
	// 自定义候选的加密凭据必须原样复制，管理员批量创建时不需要重新填写喵。
	require.Equal(t, "enc-url", clonedCustom.EncryptedBaseURL)
	require.Equal(t, "enc-key", clonedCustom.EncryptedAPIKey)
	var clonedCandidateRules []model.VirtualModelFailureRule
	require.NoError(t, model.DB.Where("candidate_id = ?", clonedCandidates[0].ID).Find(&clonedCandidateRules).Error)
	require.Len(t, clonedCandidateRules, 1)
	var clonedGlobalRules []model.VirtualModelGlobalFailureRule
	require.NoError(t, model.DB.Where("virtual_model_id = ?", clonedModel.ID).Find(&clonedGlobalRules).Error)
	require.Len(t, clonedGlobalRules, 1)

	// 克隆到已占用的名字必须返回受控的 409 喵。
	conflictCtx, conflictRecorder := newGlobalVirtualModelAdminContext(t, http.MethodPost, fmt.Sprintf("/api/virtual-models/admin/%d/clone", sourceModel.ID), globalVirtualModelCloneInput{
		NormalizedName: "cloned-plan",
	}, gin.Params{{Key: "id", Value: fmt.Sprintf("%d", sourceModel.ID)}}, 1)
	CloneGlobalVirtualModel(conflictCtx)
	require.Equal(t, http.StatusConflict, conflictRecorder.Code)
}

// TestGlobalCandidateSettingsAppliedOnlyForGlobalScope 验证候选级跨权限、脱敏与导入开关只在全局作用域写入喵。
func TestGlobalCandidateSettingsAppliedOnlyForGlobalScope(t *testing.T) {
	setupGlobalVirtualModelAdminTestDB(t)
	// 全局模型与个人模型各建一个，候选初始设置保持默认喵。
	globalModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "global-candidate-plan", DisplayName: "Global", Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(globalModel).Error)
	personalModel := &model.VirtualModel{OwnerUserID: 7, NormalizedName: "personal-candidate-plan", DisplayName: "Personal", Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(personalModel).Error)

	candidateInput := virtualModelCandidateInput{
		StableOrder:         0,
		SourceType:          model.VirtualModelSourceInternal,
		Enabled:             true,
		TimeoutSeconds:      60,
		GroupName:           "default",
		RealModelName:       "gpt-shared",
		AllowCrossGroupCall: true,
		MaskFields:          []model.VirtualModelMaskField{model.VirtualModelMaskModelName},
	}
	importable := false
	candidateInput.Importable = &importable

	// 全局作用域保存必须写入候选级设置喵。
	globalCtx, globalRecorder := newGlobalVirtualModelAdminContext(t, http.MethodPut, fmt.Sprintf("/api/virtual-models/admin/%d/candidates", globalModel.ID), virtualModelCandidatesReplaceInput{
		Version:    globalModel.Version,
		Candidates: []virtualModelCandidateInput{candidateInput},
	}, gin.Params{{Key: "id", Value: fmt.Sprintf("%d", globalModel.ID)}}, 1)
	ReplaceVirtualModelCandidates(globalCtx)
	require.Equal(t, http.StatusOK, globalRecorder.Code)
	var globalCandidate model.VirtualModelCandidate
	require.NoError(t, model.DB.Where("virtual_model_id = ?", globalModel.ID).First(&globalCandidate).Error)
	require.True(t, globalCandidate.AllowCrossGroupCall)
	require.Equal(t, `["model_name"]`, globalCandidate.MaskFields)
	require.False(t, globalCandidate.Importable)

	// 个人作用域保存同样的请求体也必须忽略候选级设置，保持既有行为喵。
	personalCtx, personalRecorder := newPersonalVirtualModelContext(t, http.MethodPut, fmt.Sprintf("/api/virtual-models/%d/candidates", personalModel.ID), virtualModelCandidatesReplaceInput{
		Version:    personalModel.Version,
		Candidates: []virtualModelCandidateInput{candidateInput},
	}, gin.Params{{Key: "id", Value: fmt.Sprintf("%d", personalModel.ID)}}, 7)
	ReplaceVirtualModelCandidates(personalCtx)
	require.Equal(t, http.StatusOK, personalRecorder.Code)
	var personalCandidate model.VirtualModelCandidate
	require.NoError(t, model.DB.Where("virtual_model_id = ?", personalModel.ID).First(&personalCandidate).Error)
	require.False(t, personalCandidate.AllowCrossGroupCall)
	require.Equal(t, "", personalCandidate.MaskFields)
}

// TestGlobalVirtualModelScopeIsolation 验证管理员全局作用域读不到个人模型、个人作用域也读不到全局模型喵。
func TestGlobalVirtualModelScopeIsolation(t *testing.T) {
	setupGlobalVirtualModelAdminTestDB(t)
	globalModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "scope-global", DisplayName: "Global", Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(globalModel).Error)
	personalModel := &model.VirtualModel{OwnerUserID: 7, NormalizedName: "scope-personal", DisplayName: "Personal", Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(personalModel).Error)

	// 管理员全局作用域读取个人模型必须返回资源不存在喵。
	globalScopeCtx, globalScopeRecorder := newGlobalVirtualModelAdminContext(t, http.MethodGet, fmt.Sprintf("/api/virtual-models/admin/%d", personalModel.ID), nil, gin.Params{{Key: "id", Value: fmt.Sprintf("%d", personalModel.ID)}}, 1)
	GetGlobalVirtualModel(globalScopeCtx)
	require.Equal(t, http.StatusNotFound, globalScopeRecorder.Code)

	// 个人作用域读取全局模型必须返回资源不存在喵。
	personalScopeCtx, personalScopeRecorder := newPersonalVirtualModelContext(t, http.MethodGet, fmt.Sprintf("/api/virtual-models/%d", globalModel.ID), nil, gin.Params{{Key: "id", Value: fmt.Sprintf("%d", globalModel.ID)}}, 7)
	GetVirtualModel(personalScopeCtx)
	require.Equal(t, http.StatusNotFound, personalScopeRecorder.Code)

	// 管理员全局作用域读取全局模型必须成功喵。
	ownScopeCtx, ownScopeRecorder := newGlobalVirtualModelAdminContext(t, http.MethodGet, fmt.Sprintf("/api/virtual-models/admin/%d", globalModel.ID), nil, gin.Params{{Key: "id", Value: fmt.Sprintf("%d", globalModel.ID)}}, 1)
	GetGlobalVirtualModel(ownScopeCtx)
	require.Equal(t, http.StatusOK, ownScopeRecorder.Code)
}

// TestUpdateGlobalVirtualModelRejectsStaleVersion 验证全局模型更新必须携带当前版本喵。
func TestUpdateGlobalVirtualModelRejectsStaleVersion(t *testing.T) {
	setupGlobalVirtualModelAdminTestDB(t)
	globalModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "version-plan", DisplayName: "Version Plan", Version: 3, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(globalModel).Error)

	// 提交过期版本必须返回 409，不能覆盖较新的配置喵。
	staleCtx, staleRecorder := newGlobalVirtualModelAdminContext(t, http.MethodPut, fmt.Sprintf("/api/virtual-models/admin/%d", globalModel.ID), globalVirtualModelInput{
		NormalizedName:      "version-plan",
		DisplayName:         "Stale",
		TotalTimeoutSeconds: 120,
		MaxLoopRounds:       1,
		Version:             2,
	}, gin.Params{{Key: "id", Value: fmt.Sprintf("%d", globalModel.ID)}}, 1)
	UpdateGlobalVirtualModel(staleCtx)
	require.Equal(t, http.StatusConflict, staleRecorder.Code)

	// 提交当前版本必须成功并推进版本号喵。
	freshCtx, freshRecorder := newGlobalVirtualModelAdminContext(t, http.MethodPut, fmt.Sprintf("/api/virtual-models/admin/%d", globalModel.ID), globalVirtualModelInput{
		NormalizedName:      "version-plan",
		DisplayName:         "Fresh",
		TotalTimeoutSeconds: 120,
		MaxLoopRounds:       1,
		Version:             3,
	}, gin.Params{{Key: "id", Value: fmt.Sprintf("%d", globalModel.ID)}}, 1)
	UpdateGlobalVirtualModel(freshCtx)
	require.Equal(t, http.StatusOK, freshRecorder.Code)
	updatedModel, queryError := model.GetGlobalVirtualModelByID(globalModel.ID)
	require.NoError(t, queryError)
	require.Equal(t, "Fresh", updatedModel.DisplayName)
	require.Equal(t, int64(4), updatedModel.Version)
}

// TestUpdateGlobalVirtualModelPersistsRPMLimits 验证管理员接口保存后能读回用户级与模型级 RPM 上限喵。
// 输入：新建一个全局虚拟模型并分别提交两个上限；输出：数据库与响应里都能读到这两个值喵。
// 边界条件：请求体省略这两个字段时必须保持既有值，不能被静默清零喵。
func TestUpdateGlobalVirtualModelPersistsRPMLimits(t *testing.T) {
	setupGlobalVirtualModelAdminTestDB(t)

	// 新建时直接提交两个上限，验证创建接口同样写入这两列喵。
	userRPMLimit := 30
	modelRPMLimit := 120
	createCtx, createRecorder := newGlobalVirtualModelAdminContext(t, http.MethodPost, "/api/virtual-models/admin", globalVirtualModelInput{
		NormalizedName:      "rpm-plan",
		DisplayName:         "RPM Plan",
		Enabled:             true,
		TotalTimeoutSeconds: 120,
		MaxLoopRounds:       1,
		SquareVisible:       true,
		SquareGroups:        []string{"default"},
		UserRPMLimit:        &userRPMLimit,
		ModelRPMLimit:       &modelRPMLimit,
	}, nil, 1)
	CreateGlobalVirtualModel(createCtx)
	require.Equal(t, http.StatusOK, createRecorder.Code)

	globalModels, listError := model.GetGlobalVirtualModels()
	require.NoError(t, listError)
	require.Len(t, globalModels, 1)
	createdModel := globalModels[0]
	require.Equal(t, 30, createdModel.UserRPMLimit)
	require.Equal(t, 120, createdModel.ModelRPMLimit)

	// 更新时只提交新的用户级上限，模型级上限必须保持原值喵。
	updatedUserRPMLimit := 60
	updateCtx, updateRecorder := newGlobalVirtualModelAdminContext(t, http.MethodPut, fmt.Sprintf("/api/virtual-models/admin/%d", createdModel.ID), globalVirtualModelInput{
		NormalizedName:      "rpm-plan",
		DisplayName:         "RPM Plan",
		Enabled:             true,
		TotalTimeoutSeconds: 120,
		MaxLoopRounds:       1,
		SquareVisible:       true,
		SquareGroups:        []string{"default"},
		UserRPMLimit:        &updatedUserRPMLimit,
		Version:             createdModel.Version,
	}, gin.Params{{Key: "id", Value: fmt.Sprintf("%d", createdModel.ID)}}, 1)
	UpdateGlobalVirtualModel(updateCtx)
	require.Equal(t, http.StatusOK, updateRecorder.Code)

	// 喵~防御：UpdateGlobalVirtualModel 的 Select 列清单必须包含这两列，否则保存静默失效喵。
	storedModel, queryError := model.GetGlobalVirtualModelByID(createdModel.ID)
	require.NoError(t, queryError)
	require.Equal(t, 60, storedModel.UserRPMLimit)
	require.Equal(t, 120, storedModel.ModelRPMLimit)

	// 管理接口响应同样必须回显这两个字段，供控制台表单回填喵。
	var updateResponse struct {
		Success bool                   `json:"success"`
		Data    map[string]interface{} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(updateRecorder.Body.Bytes(), &updateResponse))
	require.True(t, updateResponse.Success)
	require.Equal(t, float64(60), updateResponse.Data["user_rpm_limit"])
	require.Equal(t, float64(120), updateResponse.Data["model_rpm_limit"])
}

// TestApplyGlobalVirtualModelInputNormalizesRPMLimits 验证两个 RPM 上限的归一化边界喵。
// 输入：负数与超过硬上限的提交值；输出：负数归一化为 0（不限），超上限截断到硬上限喵。
func TestApplyGlobalVirtualModelInputNormalizesRPMLimits(t *testing.T) {
	negativeLimit := -5
	overLimit := model.MaxVirtualModelRPMLimit + 1
	existingModel := &model.VirtualModel{}
	applyError := applyGlobalVirtualModelInput(globalVirtualModelInput{
		NormalizedName:      "rpm-normalize",
		DisplayName:         "RPM Normalize",
		Enabled:             true,
		TotalTimeoutSeconds: 120,
		MaxLoopRounds:       1,
		UserRPMLimit:        &negativeLimit,
		ModelRPMLimit:       &overLimit,
	}, existingModel)
	require.NoError(t, applyError)
	// 负数按不限处理，超上限按硬上限截断，保证落库值始终落在合法区间喵。
	require.Equal(t, 0, existingModel.UserRPMLimit)
	require.Equal(t, model.MaxVirtualModelRPMLimit, existingModel.ModelRPMLimit)
}

// TestDeleteGlobalVirtualModelRemovesAssociations 验证删除全局模型会连同候选与规则一起清理喵。
func TestDeleteGlobalVirtualModelRemovesAssociations(t *testing.T) {
	setupGlobalVirtualModelAdminTestDB(t)
	globalModel := &model.VirtualModel{OwnerUserID: model.GlobalVirtualModelOwnerID, NormalizedName: "delete-plan", DisplayName: "Delete Plan", Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, model.DB.Create(globalModel).Error)
	candidate := &model.VirtualModelCandidate{VirtualModelID: globalModel.ID, StableOrder: 0, SourceType: model.VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1}
	require.NoError(t, model.DB.Create(candidate).Error)
	require.NoError(t, model.DB.Create(&model.VirtualModelInternalCandidate{CandidateID: candidate.ID, GroupName: "default", RealModelName: "gpt-delete"}).Error)

	ctx, recorder := newGlobalVirtualModelAdminContext(t, http.MethodDelete, fmt.Sprintf("/api/virtual-models/admin/%d", globalModel.ID), virtualModelDeleteInput{Version: 1}, gin.Params{{Key: "id", Value: fmt.Sprintf("%d", globalModel.ID)}}, 1)
	DeleteGlobalVirtualModel(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)

	// 模型、候选与来源配置都必须被清理喵。
	_, queryError := model.GetGlobalVirtualModelByID(globalModel.ID)
	require.ErrorIs(t, queryError, gorm.ErrRecordNotFound)
	var remainingCandidates int64
	require.NoError(t, model.DB.Model(&model.VirtualModelCandidate{}).Where("virtual_model_id = ?", globalModel.ID).Count(&remainingCandidates).Error)
	require.Zero(t, remainingCandidates)
	var remainingInternals int64
	require.NoError(t, model.DB.Model(&model.VirtualModelInternalCandidate{}).Where("candidate_id = ?", candidate.ID).Count(&remainingInternals).Error)
	require.Zero(t, remainingInternals)
}
