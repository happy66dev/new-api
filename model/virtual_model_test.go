package model

import (
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestNormalizeVirtualModelName 验证虚拟模型名称的规范化和非法输入防御喵。
func TestNormalizeVirtualModelName(t *testing.T) {
	// 定义正常输入、带前缀输入和非法输入，覆盖调用入口的主要边界喵。
	testCases := []struct {
		name        string
		input       string
		expected    string
		expectError bool
	}{
		{name: "plain name", input: "Research_Model-1", expected: "research_model-1"},
		{name: "virtual prefix", input: "virtual/Research_Model-1", expected: "research_model-1"},
		{name: "empty name", input: "", expectError: true},
		{name: "nested path", input: "team/model", expectError: true},
		{name: "unsupported unicode", input: "模型", expectError: true},
		{name: "space", input: "model name", expectError: true},
	}
	// 逐项执行名称校验并检查规范化结果，避免非法资源进入数据库喵。
	for _, testCase := range testCases {
		// 运行单个子测试，失败时明确指出输入边界喵。
		t.Run(testCase.name, func(t *testing.T) {
			// 调用被测名称规范化函数，获取结果和错误状态喵。
			normalizedName, err := NormalizeVirtualModelName(testCase.input)
			// 校验错误预期，避免错误输入被静默接受喵。
			if (err != nil) != testCase.expectError {
				t.Fatalf("NormalizeVirtualModelName(%q) error = %v, wantError = %v", testCase.input, err, testCase.expectError)
			}
			// 正常输入必须得到稳定的小写名称，便于 owner + name 唯一查询喵。
			if !testCase.expectError && normalizedName != testCase.expected {
				t.Fatalf("NormalizeVirtualModelName(%q) = %q, want %q", testCase.input, normalizedName, testCase.expected)
			}
		})
	}
}

// TestValidateVirtualModelConfiguration 验证模型所有权和安全参数边界喵。
func TestValidateVirtualModelConfiguration(t *testing.T) {
	// 构造一份合法模型作为基准，后续逐项验证防御条件喵。
	validModel := &VirtualModel{OwnerUserID: 7, NormalizedName: "private-model", DisplayName: "Private Model", TotalTimeoutSeconds: 120, MaxLoopRounds: 2}
	// 合法配置必须通过服务端校验，保证默认控制面可以保存喵。
	if err := ValidateVirtualModelConfiguration(validModel); err != nil {
		t.Fatalf("valid model rejected: %v", err)
	}
	// 负数所有者必须被拒绝，防止客户端伪造或遗漏 owner 条件喵。
	invalidOwner := *validModel
	invalidOwner.OwnerUserID = -1
	if err := ValidateVirtualModelConfiguration(&invalidOwner); err == nil {
		t.Fatal("model with negative owner should be rejected")
	}
	// 属主 0 表示系统级全局虚拟模型，必须通过校验喵。
	globalModel := *validModel
	globalModel.OwnerUserID = GlobalVirtualModelOwnerID
	if err := ValidateVirtualModelConfiguration(&globalModel); err != nil {
		t.Fatalf("global model rejected: %v", err)
	}
	// 开启独立定价但没有给出任何价格时必须拒绝，避免请求算出零价喵。
	fixedWithoutPrice := globalModel
	fixedWithoutPrice.PricingMode = VirtualModelPricingFixed
	if err := ValidateVirtualModelConfiguration(&fixedWithoutPrice); err == nil {
		t.Fatal("fixed pricing without any price should be rejected")
	}
	// 独立定价给出按次单价后必须通过校验喵。
	fixedWithPrice := fixedWithoutPrice
	fixedWithPrice.PerCallPrice = 0.5
	if err := ValidateVirtualModelConfiguration(&fixedWithPrice); err != nil {
		t.Fatalf("fixed pricing with per-call price rejected: %v", err)
	}
	// 负价格必须被拒绝，避免计费出现负额度喵。
	negativePrice := fixedWithPrice
	negativePrice.InputPrice = -1
	if err := ValidateVirtualModelConfiguration(&negativePrice); err == nil {
		t.Fatal("negative price should be rejected")
	}
	// 未知统计级别枚举必须被拒绝，避免统计口径落到未实现的分支喵。
	invalidStatsLevel := *validModel
	invalidStatsLevel.StatsLevel = "unknown"
	if err := ValidateVirtualModelConfiguration(&invalidStatsLevel); err == nil {
		t.Fatal("unknown stats level should be rejected")
	}
	// 未知计费方式枚举必须被拒绝，避免计费口径落到未实现的分支喵。
	invalidPricingMode := *validModel
	invalidPricingMode.PricingMode = "unknown"
	if err := ValidateVirtualModelConfiguration(&invalidPricingMode); err == nil {
		t.Fatal("unknown pricing mode should be rejected")
	}
	// 注册地分组不是合法 JSON 数组时必须被拒绝，避免执行期解析失败喵。
	invalidSquareGroups := *validModel
	invalidSquareGroups.SquareGroups = "not-json"
	if err := ValidateVirtualModelConfiguration(&invalidSquareGroups); err == nil {
		t.Fatal("invalid square groups should be rejected")
	}
	// 超长别名必须被拒绝，避免统计表写入失败喵。
	overlongAlias := *validModel
	overlongAlias.Alias = strings.Repeat("a", VirtualModelMaxAliasLength+1)
	if err := ValidateVirtualModelConfiguration(&overlongAlias); err == nil {
		t.Fatal("overlong alias should be rejected")
	}
	// 超长循环超时必须被拒绝，防止请求占用资源无界增长喵。
	invalidTimeout := *validModel
	invalidTimeout.TotalTimeoutSeconds = 3601
	if err := ValidateVirtualModelConfiguration(&invalidTimeout); err == nil {
		t.Fatal("model with excessive timeout should be rejected")
	}
}

// TestValidateVirtualModelRPMLimit 验证用户级与模型级每分钟请求数上限的边界校验喵。
// 覆盖 0（不限）、硬上限、超上限与负数四种取值，确保两种上限使用同一套边界口径喵。
func TestValidateVirtualModelRPMLimit(t *testing.T) {
	// 基准模型：属主为系统级全局虚拟模型，其余参数取最小合法值喵。
	baseModel := VirtualModel{OwnerUserID: GlobalVirtualModelOwnerID, NormalizedName: "rpm-model", DisplayName: "RPM Model", TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	testCases := []struct {
		name           string // 用例名，说明该取值代表什么业务场景喵
		userRPMLimit   int    // 用户级上限，单位：次/分钟喵
		modelRPMLimit  int    // 模型级上限，单位：次/分钟喵
		expectedReject bool   // 是否期望校验失败喵
	}{
		// 两个上限都为 0 表示不限，必须通过校验喵。
		{name: "both zero means unlimited", userRPMLimit: 0, modelRPMLimit: 0, expectedReject: false},
		// 恰好等于硬上限时属于合法配置，必须通过校验喵。
		{name: "exactly at upper bound", userRPMLimit: MaxVirtualModelRPMLimit, modelRPMLimit: MaxVirtualModelRPMLimit, expectedReject: false},
		// 用户级超过硬上限必须被拒绝，避免异常配置失去防护意义喵。
		{name: "user limit above upper bound", userRPMLimit: MaxVirtualModelRPMLimit + 1, modelRPMLimit: 0, expectedReject: true},
		// 模型级超过硬上限同样必须被拒绝喵。
		{name: "model limit above upper bound", userRPMLimit: 0, modelRPMLimit: MaxVirtualModelRPMLimit + 1, expectedReject: true},
		// 负数上限必须被拒绝，否则限流窗口键会收到非法阈值喵。
		{name: "negative user limit", userRPMLimit: -1, modelRPMLimit: 0, expectedReject: true},
		// 模型级负数同样必须被拒绝喵。
		{name: "negative model limit", userRPMLimit: 0, modelRPMLimit: -1, expectedReject: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// 每个子用例复制一份基准模型，避免用例之间互相污染喵。
			candidateModel := baseModel
			candidateModel.UserRPMLimit = testCase.userRPMLimit
			candidateModel.ModelRPMLimit = testCase.modelRPMLimit
			validationError := ValidateVirtualModelConfiguration(&candidateModel)
			// 期望拒绝时错误必须非空，期望通过时错误必须为空喵。
			if testCase.expectedReject {
				assert.Error(t, validationError)
				return
			}
			assert.NoError(t, validationError)
		})
	}
}

// TestGetVirtualModelsByOwnerToken 验证用户和 API Key 双重隔离以及启用状态过滤喵。
func TestGetVirtualModelsByOwnerToken(t *testing.T) {
	// 使用独立内存数据库，避免测试污染真实数据库连接喵。
	database, err := gorm.Open(sqlite.Open("file:virtual-model-query-test?mode=memory&cache=shared"), &gorm.Config{})
	// 喵~防御：数据库初始化失败时立即终止测试，避免后续空指针或假阳性喵。
	require.NoError(t, err)
	// 保存全局数据库指针，测试结束后恢复调用方环境喵。
	originalDatabase := DB
	DB = database
	// 恢复全局数据库指针并关闭临时连接，避免资源泄漏喵。
	t.Cleanup(func() {
		DB = originalDatabase
		sqlDatabase, closeError := database.DB()
		if closeError == nil {
			_ = sqlDatabase.Close()
		}
	})
	// 创建授权查询需要的两张表喵。
	require.NoError(t, database.AutoMigrate(&VirtualModel{}, &VirtualModelTokenBinding{}))
	// 插入当前用户授权且启用的模型作为正向样本喵。
	enabledModel := VirtualModel{OwnerUserID: 7, NormalizedName: "enabled-model", DisplayName: "Enabled", Enabled: true}
	require.NoError(t, database.Create(&enabledModel).Error)
	require.NoError(t, database.Create(&VirtualModelTokenBinding{VirtualModelID: enabledModel.ID, TokenID: 11, OwnerUserID: 7}).Error)
	// 插入停用模型，验证停用资源不会进入目录喵。
	disabledModel := VirtualModel{OwnerUserID: 7, NormalizedName: "disabled-model", DisplayName: "Disabled", Enabled: false}
	require.NoError(t, database.Create(&disabledModel).Error)
	require.NoError(t, database.Create(&VirtualModelTokenBinding{VirtualModelID: disabledModel.ID, TokenID: 11, OwnerUserID: 7}).Error)
	// 插入其他用户的同名授权，验证同名资源仍然保持用户隔离喵。
	otherOwnerModel := VirtualModel{OwnerUserID: 8, NormalizedName: "other-model", DisplayName: "Other", Enabled: true}
	require.NoError(t, database.Create(&otherOwnerModel).Error)
	require.NoError(t, database.Create(&VirtualModelTokenBinding{VirtualModelID: otherOwnerModel.ID, TokenID: 11, OwnerUserID: 8}).Error)
	// 查询当前用户和当前 API Key 的可调用模型喵。
	virtualModels, queryError := GetVirtualModelsByOwnerToken(7, 11)
	// 查询必须成功且只返回唯一的启用模型喵。
	require.NoError(t, queryError)
	require.Len(t, virtualModels, 1)
	require.Equal(t, "enabled-model", virtualModels[0].NormalizedName)
	// 使用其他 API Key 查询时不得返回当前绑定关系喵。
	otherTokenModels, otherTokenError := GetVirtualModelsByOwnerToken(7, 12)
	// 喵~防御：未绑定 API Key 应返回空集合而不是数据库错误喵。
	require.NoError(t, otherTokenError)
	require.Empty(t, otherTokenModels)
}

// TestVirtualModelAuthStyleNormalization 验证稳定控制面认证值与旧持久化值的兼容转换喵。
func TestVirtualModelAuthStyleNormalization(t *testing.T) {
	// 定义稳定 wire 值、旧数据库值和未知值，确保未知值绝不被错误降级喵。
	testCases := []struct {
		name        string
		authStyle   VirtualModelAuthStyle
		expected    VirtualModelAuthStyle
		expectError bool
	}{
		{name: "bearer", authStyle: VirtualModelAuthBearer, expected: VirtualModelAuthBearer},
		{name: "api key", authStyle: VirtualModelAuthAPIKey, expected: VirtualModelAuthAPIKey},
		{name: "anthropic", authStyle: VirtualModelAuthAnthropic, expected: VirtualModelAuthAnthropic},
		{name: "legacy api key", authStyle: virtualModelAuthLegacyAPIKey, expected: VirtualModelAuthAPIKey},
		{name: "legacy anthropic", authStyle: virtualModelAuthLegacyAnthropic, expected: VirtualModelAuthAnthropic},
		{name: "unknown", authStyle: "invalid", expectError: true},
	}
	// 逐项校验控制面输入的归一化行为喵。
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			normalizedAuthStyle, normalizeError := NormalizeVirtualModelAuthStyle(testCase.authStyle)
			require.Equal(t, testCase.expectError, normalizeError != nil)
			if !testCase.expectError {
				require.Equal(t, testCase.expected, normalizedAuthStyle)
			}
		})
	}
	// 喵~防御：未知历史值必须原样留给执行层拒绝，不能凭猜测发送错误认证头喵。
	require.Equal(t, VirtualModelAuthStyle("invalid"), VirtualModelAuthStyleFromStorage("invalid"))
}

// TestDeleteVirtualModelByOwnerWithVersion 验证硬删除释放同名资源并清理所有敏感关联配置喵。
func TestDeleteVirtualModelByOwnerWithVersion(t *testing.T) {
	// 使用独立内存数据库隔离硬删除与重建测试喵。
	database, openError := gorm.Open(sqlite.Open("file:virtual-model-delete-test?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, openError)
	originalDatabase := DB
	DB = database
	t.Cleanup(func() {
		DB = originalDatabase
		sqlDatabase, databaseError := database.DB()
		if databaseError == nil {
			_ = sqlDatabase.Close()
		}
	})
	// 创建删除路径依赖的全部关联表喵。
	require.NoError(t, database.AutoMigrate(&VirtualModel{}, &VirtualModelCandidate{}, &VirtualModelInternalCandidate{}, &VirtualModelCustomCandidate{}, &VirtualModelFailureRule{}, &VirtualModelGlobalFailureRule{}, &VirtualModelTokenBinding{}, &VirtualModelManualFreeze{}, &VirtualModelInternalFreezeState{}, &VirtualModelAuditLog{}, &EntityProbeState{}))
	virtualModel := VirtualModel{OwnerUserID: 7, NormalizedName: "reusable-name", DisplayName: "Reusable", Enabled: true, Version: 3, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, database.Create(&virtualModel).Error)
	customCandidate := VirtualModelCandidate{VirtualModelID: virtualModel.ID, StableOrder: 0, SourceType: VirtualModelSourceCustom, Enabled: true, TimeoutSeconds: 60, Version: 1}
	require.NoError(t, database.Create(&customCandidate).Error)
	require.NoError(t, database.Create(&VirtualModelCustomCandidate{CandidateID: customCandidate.ID, EncryptedBaseURL: "encrypted-url", EncryptedAPIKey: "encrypted-key", CredentialVersion: 1, RealModelName: "custom", AuthStyle: VirtualModelAuthBearer}).Error)
	require.NoError(t, database.Create(&VirtualModelFailureRule{CandidateID: customCandidate.ID, RuleOrder: 0, Action: VirtualModelActionNext}).Error)
	require.NoError(t, database.Create(&VirtualModelManualFreeze{CandidateID: customCandidate.ID, OperatorID: 7, StartedAt: 1, ExpiresAt: 2}).Error)
	require.NoError(t, database.Create(&VirtualModelTokenBinding{VirtualModelID: virtualModel.ID, TokenID: 11, OwnerUserID: 7}).Error)
	// 构造内部候选自动冻结状态，验证模型删除时一并硬删除避免残留孤儿喵。
	require.NoError(t, database.Create(&VirtualModelInternalFreezeState{OwnerUserID: 7, CandidateID: customCandidate.ID, FrozenUntil: 999, ConsecutiveFails: 1, UpdatedTime: 3}).Error)
	// 喵~防御：陈旧版本不得删除模型或它的任何关联数据喵。
	require.EqualError(t, DeleteVirtualModelByOwnerWithVersion(virtualModel.ID, 7, 7, 2), "virtual_model_version_conflict")
	var preservedCandidateCount int64
	require.NoError(t, database.Model(&VirtualModelCandidate{}).Where("id = ?", customCandidate.ID).Count(&preservedCandidateCount).Error)
	require.Equal(t, int64(1), preservedCandidateCount)
	// 使用精确版本删除后，所有关联数据和密文必须消失，而仅保留不可还原审计记录喵。
	require.NoError(t, DeleteVirtualModelByOwnerWithVersion(virtualModel.ID, 7, 7, 3))
	for _, table := range []any{&VirtualModel{}, &VirtualModelCandidate{}, &VirtualModelCustomCandidate{}, &VirtualModelFailureRule{}, &VirtualModelManualFreeze{}, &VirtualModelInternalFreezeState{}, &VirtualModelTokenBinding{}} {
		var count int64
		require.NoError(t, database.Model(table).Count(&count).Error)
		require.Zero(t, count)
	}
	var auditCount int64
	require.NoError(t, database.Model(&VirtualModelAuditLog{}).Where("virtual_model_id = ?", virtualModel.ID).Count(&auditCount).Error)
	require.Equal(t, int64(1), auditCount)
	// 喵~防御：硬删除后同一 owner 必须能够重建同名模型，验证唯一索引未被软删除行占用喵。
	recreatedModel := VirtualModel{OwnerUserID: 7, NormalizedName: "reusable-name", DisplayName: "Recreated", Enabled: true, Version: 1, TotalTimeoutSeconds: 120, MaxLoopRounds: 1}
	require.NoError(t, database.Create(&recreatedModel).Error)
}

// TestGetActiveVirtualModelManualFreezes 验证手动冻结到期时间戳映射：只返回仍在冻结期内的候选喵。
func TestGetActiveVirtualModelManualFreezes(t *testing.T) {
	// 使用独立内存数据库隔离手动冻结查询测试喵。
	database, err := gorm.Open(sqlite.Open("file:virtual-model-manual-freeze-test?mode=memory&cache=shared"), &gorm.Config{})
	// 喵~防御：数据库初始化失败时终止测试，避免无效断言掩盖错误喵。
	require.NoError(t, err)
	// 保存并替换全局数据库连接，以覆盖实际查询函数喵。
	originalDatabase := DB
	DB = database
	// 恢复数据库指针并释放临时连接，避免测试间资源泄漏喵。
	t.Cleanup(func() {
		DB = originalDatabase
		sqlDatabase, closeError := database.DB()
		if closeError == nil {
			_ = sqlDatabase.Close()
		}
	})
	require.NoError(t, database.AutoMigrate(&VirtualModelManualFreeze{}))

	// 候选 1 冻结中（到期 1000 秒）、候选 2 已过期（到期 500 秒）、候选 3 未开始（开始 2000 秒）喵。
	require.NoError(t, database.Create(&VirtualModelManualFreeze{CandidateID: 1, OperatorID: 7, StartedAt: 100, ExpiresAt: 1000}).Error)
	require.NoError(t, database.Create(&VirtualModelManualFreeze{CandidateID: 2, OperatorID: 7, StartedAt: 100, ExpiresAt: 500}).Error)
	require.NoError(t, database.Create(&VirtualModelManualFreeze{CandidateID: 3, OperatorID: 7, StartedAt: 2000, ExpiresAt: 3000}).Error)

	// 当前时间 900 秒：只应返回冻结中的候选 1 及其到期时间戳喵。
	frozenUntil, queryError := GetActiveVirtualModelManualFreezes([]int{1, 2, 3}, 900)
	require.NoError(t, queryError)
	require.Equal(t, map[int]int64{1: 1000}, frozenUntil)

	// 空候选集合与非法时间戳返回空映射，不执行查询喵。
	empty, queryError := GetActiveVirtualModelManualFreezes(nil, 900)
	require.NoError(t, queryError)
	require.Empty(t, empty)
	invalid, queryError := GetActiveVirtualModelManualFreezes([]int{1}, 0)
	require.NoError(t, queryError)
	require.Empty(t, invalid)
}

// TestParseVirtualModelSquareGroups 验证注册地分组的解析、去重与非法输入防御喵。
func TestParseVirtualModelSquareGroups(t *testing.T) {
	// 空文本表示没有注册任何分组，必须返回空列表而不是报错喵。
	parsedGroups, parseError := ParseVirtualModelSquareGroups("  ")
	require.NoError(t, parseError)
	require.Empty(t, parsedGroups)
	// 正常数组必须去重并丢掉空分组名喵。
	parsedGroups, parseError = ParseVirtualModelSquareGroups(`["default","default"," ","vip"]`)
	require.NoError(t, parseError)
	require.Equal(t, []string{"default", "vip"}, parsedGroups)
	// 非数组 JSON 必须报错，避免把损坏配置静默当成空分组喵。
	_, parseError = ParseVirtualModelSquareGroups(`{"default":true}`)
	require.Error(t, parseError)
	// 非法 JSON 必须报错喵。
	_, parseError = ParseVirtualModelSquareGroups("not-json")
	require.Error(t, parseError)
	// 编码后再解析必须还原同一份分组列表喵。
	encodedGroups, encodeError := EncodeVirtualModelSquareGroups([]string{"default", "vip"})
	require.NoError(t, encodeError)
	roundTripGroups, roundTripError := ParseVirtualModelSquareGroups(encodedGroups)
	require.NoError(t, roundTripError)
	require.Equal(t, []string{"default", "vip"}, roundTripGroups)
	// 空列表必须编码为空文本喵。
	emptyEncoded, emptyEncodeError := EncodeVirtualModelSquareGroups(nil)
	require.NoError(t, emptyEncodeError)
	require.Equal(t, "", emptyEncoded)
}

// TestParseVirtualModelMaskFields 验证候选脱敏元素的白名单与去重喵。
func TestParseVirtualModelMaskFields(t *testing.T) {
	// 空文本表示不脱敏喵。
	parsedFields, parseError := ParseVirtualModelMaskFields("")
	require.NoError(t, parseError)
	require.Empty(t, parsedFields)
	// 白名单元素必须去重保留喵。
	parsedFields, parseError = ParseVirtualModelMaskFields(`["model_name","model_name","price"]`)
	require.NoError(t, parseError)
	require.Equal(t, []VirtualModelMaskField{VirtualModelMaskModelName, VirtualModelMaskPrice}, parsedFields)
	// 白名单之外的元素必须被拒绝喵。
	_, parseError = ParseVirtualModelMaskFields(`["unknown_field"]`)
	require.Error(t, parseError)
	// 非数组 JSON 必须被拒绝喵。
	_, parseError = ParseVirtualModelMaskFields(`"model_name"`)
	require.Error(t, parseError)
	// 判断函数在配置损坏时按不隐藏处理，避免脱敏配置失效后无法排查喵。
	require.False(t, HasVirtualModelMaskField("not-json", VirtualModelMaskModelName))
	require.True(t, HasVirtualModelMaskField(`["model_name"]`, VirtualModelMaskModelName))
	require.False(t, HasVirtualModelMaskField(`["price"]`, VirtualModelMaskModelName))
}

// TestVirtualModelStatsModelName 验证日志与统计使用的模型名按别名回退喵。
func TestVirtualModelStatsModelName(t *testing.T) {
	// 空对象必须返回空串，避免把空名字写进日志喵。
	var nilModel *VirtualModel
	require.Equal(t, "", nilModel.VirtualModelStatsModelName())
	// 个人模型即使带别名也必须忽略别名喵。
	personalModel := &VirtualModel{OwnerUserID: 7, NormalizedName: "mine", Alias: "should-ignore"}
	require.Equal(t, "virtual/mine", personalModel.VirtualModelStatsModelName())
	// 全局模型未设别名时回退为 virtual/<名字>喵。
	globalModel := &VirtualModel{OwnerUserID: GlobalVirtualModelOwnerID, NormalizedName: "shared"}
	require.Equal(t, "virtual/shared", globalModel.VirtualModelStatsModelName())
	// 全局模型设置别名后使用去掉首尾空白的别名喵。
	globalModel.Alias = "  聚合模型  "
	require.Equal(t, "聚合模型", globalModel.VirtualModelStatsModelName())
	// 只有属主 0 才是全局模型喵。
	require.True(t, globalModel.IsGlobalVirtualModel())
	require.False(t, personalModel.IsGlobalVirtualModel())
	require.False(t, nilModel.IsGlobalVirtualModel())
}

// TestValidateVirtualModelCandidateReasoningEffort 验证候选推理强度等级只接受空值与六个有效等级喵。
func TestValidateVirtualModelCandidateReasoningEffort(t *testing.T) {
	// 构造一份合法候选作为基准，逐项替换推理强度观察校验结果喵。
	newCandidate := func(reasoningEffort string) *VirtualModelCandidate {
		return &VirtualModelCandidate{VirtualModelID: 1, StableOrder: 0, SourceType: VirtualModelSourceInternal, TimeoutSeconds: 60, ReasoningEffort: reasoningEffort}
	}
	// 空值表示候选不覆盖请求，必须放行喵。
	require.NoError(t, ValidateVirtualModelCandidate(newCandidate("")))
	// 纯空白与空值同义，同样表示不覆盖喵。
	require.NoError(t, ValidateVirtualModelCandidate(newCandidate("  ")))
	// 六个有效等级全部放行喵。
	for _, validEffort := range []string{"minimal", "low", "medium", "high", "xhigh", "max"} {
		require.NoError(t, ValidateVirtualModelCandidate(newCandidate(validEffort)), "effort %q should be accepted", validEffort)
	}
	// 大小写与首尾空白会被规范化后接受喵。
	require.NoError(t, ValidateVirtualModelCandidate(newCandidate(" HIGH ")))
	// none 表示关闭思考，不能作为覆盖目标，必须拒绝喵。
	require.Error(t, ValidateVirtualModelCandidate(newCandidate("none")))
	// 未知等级必须拒绝，避免写入无法识别的配置喵。
	require.Error(t, ValidateVirtualModelCandidate(newCandidate("turbo")))
	// 超长字符串同样属于非法值喵。
	require.Error(t, ValidateVirtualModelCandidate(newCandidate(strings.Repeat("a", 32))))
}

// TestVirtualModelCandidateSnapshotCarriesReasoningEffort 验证候选快照会带出推理强度等级喵。
func TestVirtualModelCandidateSnapshotCarriesReasoningEffort(t *testing.T) {
	// 使用独立内存数据库，避免污染真实连接喵。
	database, openError := gorm.Open(sqlite.Open("file:virtual-model-reasoning-snapshot?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, openError)
	// 保存并替换全局数据库连接，测试结束后恢复并释放喵。
	originalDatabase := DB
	DB = database
	t.Cleanup(func() {
		DB = originalDatabase
		sqlDatabase, closeError := database.DB()
		if closeError == nil {
			_ = sqlDatabase.Close()
		}
	})
	require.NoError(t, database.AutoMigrate(&VirtualModelCandidate{}, &VirtualModelInternalCandidate{}, &VirtualModelCustomCandidate{}))

	// 内部候选配置 xhigh，自定义候选配置 low，另建一个不覆盖请求的候选作为对照喵。
	internalCandidate := &VirtualModelCandidate{VirtualModelID: 11, StableOrder: 0, SourceType: VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, ReasoningEffort: "xhigh", Version: 1}
	require.NoError(t, database.Create(internalCandidate).Error)
	require.NoError(t, database.Create(&VirtualModelInternalCandidate{CandidateID: internalCandidate.ID, GroupName: "default", RealModelName: "gpt-5"}).Error)
	customCandidate := &VirtualModelCandidate{VirtualModelID: 11, StableOrder: 1, SourceType: VirtualModelSourceCustom, Enabled: true, TimeoutSeconds: 60, ReasoningEffort: "low", Version: 1}
	require.NoError(t, database.Create(customCandidate).Error)
	require.NoError(t, database.Create(&VirtualModelCustomCandidate{CandidateID: customCandidate.ID, EncryptedBaseURL: "enc-base", EncryptedAPIKey: "enc-key", RealModelName: "custom-model", AuthStyle: VirtualModelAuthBearer}).Error)
	plainCandidate := &VirtualModelCandidate{VirtualModelID: 11, StableOrder: 2, SourceType: VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 60, Version: 1}
	require.NoError(t, database.Create(plainCandidate).Error)
	require.NoError(t, database.Create(&VirtualModelInternalCandidate{CandidateID: plainCandidate.ID, GroupName: "default", RealModelName: "gpt-4o"}).Error)

	snapshots, queryError := GetEnabledVirtualModelCandidateSnapshotsWithDB(database, 11)
	require.NoError(t, queryError)
	require.Len(t, snapshots, 3)
	// 内部候选与自定义候选都要能拿到各自的推理强度喵。
	require.Equal(t, "xhigh", snapshots[0].ReasoningEffort)
	require.Equal(t, "low", snapshots[1].ReasoningEffort)
	// 未配置的候选必须为空串，表示不覆盖请求喵。
	require.Empty(t, snapshots[2].ReasoningEffort)
}

// TestVirtualModelNameOccupancy 验证全局与个人模型的名称占用校验喵。
func TestVirtualModelNameOccupancy(t *testing.T) {
	// 使用独立内存数据库，避免污染真实连接喵。
	database, openError := gorm.Open(sqlite.Open("file:virtual-model-name-occupancy?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, openError)
	// 保存并替换全局数据库连接，测试结束后恢复并释放喵。
	originalDatabase := DB
	DB = database
	t.Cleanup(func() {
		DB = originalDatabase
		sqlDatabase, closeError := database.DB()
		if closeError == nil {
			_ = sqlDatabase.Close()
		}
	})
	require.NoError(t, database.AutoMigrate(&VirtualModel{}))
	// 个人模型与全局模型各建一个喵。
	require.NoError(t, database.Create(&VirtualModel{OwnerUserID: 7, NormalizedName: "personal-name", DisplayName: "personal"}).Error)
	require.NoError(t, database.Create(&VirtualModel{OwnerUserID: GlobalVirtualModelOwnerID, NormalizedName: "global-name", DisplayName: "global"}).Error)

	// 全站占用校验：个人与全局的名字都算占用喵。
	taken, takenError := IsVirtualModelNameTaken("personal-name", 0)
	require.NoError(t, takenError)
	require.True(t, taken)
	taken, takenError = IsVirtualModelNameTaken("global-name", 0)
	require.NoError(t, takenError)
	require.True(t, taken)
	// 未占用与空名字必须判为未占用喵。
	taken, takenError = IsVirtualModelNameTaken("free-name", 0)
	require.NoError(t, takenError)
	require.False(t, taken)
	taken, takenError = IsVirtualModelNameTaken("", 0)
	require.NoError(t, takenError)
	require.False(t, taken)
	// 改名时排除自身后必须判为未占用喵。
	var personalModel VirtualModel
	require.NoError(t, database.Where("normalized_name = ?", "personal-name").First(&personalModel).Error)
	taken, takenError = IsVirtualModelNameTaken("personal-name", personalModel.ID)
	require.NoError(t, takenError)
	require.False(t, taken)

	// 全局占用校验只认系统级模型喵。
	globalTaken, globalTakenError := IsGlobalVirtualModelNameTaken("global-name", 0)
	require.NoError(t, globalTakenError)
	require.True(t, globalTaken)
	globalTaken, globalTakenError = IsGlobalVirtualModelNameTaken("personal-name", 0)
	require.NoError(t, globalTakenError)
	require.False(t, globalTaken)
	// 排除自身后全局模型改名不被自己挡住喵。
	var globalModel VirtualModel
	require.NoError(t, database.Where("normalized_name = ?", "global-name").First(&globalModel).Error)
	globalTaken, globalTakenError = IsGlobalVirtualModelNameTaken("global-name", globalModel.ID)
	require.NoError(t, globalTakenError)
	require.False(t, globalTaken)
}
