package controller

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/service"
	virtualmodelservice "github.com/QuantumNous/new-api/service/virtualmodel"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

// globalVirtualModelSquareOwnerBy 是全局虚拟模型条目在模型广场里的来源标记喵。
const globalVirtualModelSquareOwnerBy = "virtual"

// globalVirtualModelSquareCandidate 描述模型广场详情里单个候选的展示内容喵。
type globalVirtualModelSquareCandidate struct {
	// Order 是候选在链上的序号，从 1 起喵。
	Order int `json:"order"`
	// CandidateID 是候选编号，仅用于展示与排查，不提供任何写操作入口喵。
	CandidateID int `json:"candidate_id"`
	// SourceType 是候选来源：internal 内部模型，custom 自定义上游喵。
	SourceType string `json:"source_type"`
	// Label 是候选显示名；被脱敏时为「候选 N」占位喵。
	Label string `json:"label"`
	// GroupName 是内部候选的分组；被脱敏时为空喵。
	GroupName string `json:"group_name"`
	// Enabled 标记候选是否启用喵。
	Enabled bool `json:"enabled"`
	// Hittable 标记调用者当前是否可能命中该候选喵。
	Hittable bool `json:"hittable"`
	// UnhittableReason 在无法命中时给出原因：disabled / manual_freeze / auto_freeze / no_permission喵。
	UnhittableReason string `json:"unhittable_reason,omitempty"`
	// Importable 标记该候选是否允许被导入喵。
	Importable bool `json:"importable"`
	// ReasoningEffort 是候选配置的推理强度等级，空串表示该候选不覆盖请求喵。
	ReasoningEffort string `json:"reasoning_effort"`
	// ReasoningEffortMasked 标记推理强度是否因脱敏而对当前查看者隐藏，供前端区分「不覆盖」与「已隐藏」喵。
	ReasoningEffortMasked bool `json:"reasoning_effort_masked"`
	// Masked 标记该候选是否有元素被脱敏喵。
	Masked bool `json:"masked"`
	// Price 是候选价格；自定义候选不计费时为 nil，被脱敏时也为 nil喵。
	Price *globalVirtualModelSquareCandidatePrice `json:"price,omitempty"`
	// Status 是候选实况；被脱敏时为 nil喵。
	Status *globalVirtualModelSquareCandidateStatus `json:"status,omitempty"`
	// Freeze 是候选冻结情况；被脱敏时为 nil喵。
	Freeze *globalVirtualModelSquareCandidateFreeze `json:"freeze,omitempty"`
	// FailureCount 是候选失败计数；被脱敏时为 nil喵。
	FailureCount *globalVirtualModelSquareCandidateFailureCount `json:"failure_count,omitempty"`
	// FailureRules 是候选级失败规则；被脱敏时为 nil喵。
	FailureRules []globalVirtualModelSquareFailureRule `json:"failure_rules,omitempty"`
}

// globalVirtualModelSquareCandidatePrice 描述单个候选的实扣口径价格喵。
type globalVirtualModelSquareCandidatePrice struct {
	// Billable 标记该候选是否向调用者计费；自定义候选一律不计费喵。
	Billable bool `json:"billable"`
	// UsePrice 标记是否按次计费喵。
	UsePrice bool `json:"use_price"`
	// PerTokenInputPrice 是按量计费的输入价，单位：美元/百万 token（已乘分组倍率）喵。
	PerTokenInputPrice float64 `json:"per_token_input_price"`
	// PerCallPrice 是按次计费的单价，单位：美元/次（已乘分组倍率）喵。
	PerCallPrice float64 `json:"per_call_price"`
}

// globalVirtualModelSquareCandidateStatus 描述候选实况喵。
type globalVirtualModelSquareCandidateStatus struct {
	// Availability 是窗口内成功率，取值 0~1喵。
	Availability float64 `json:"availability"`
	// AvgLatencyMs 是平均延迟，单位：毫秒喵。
	AvgLatencyMs int64 `json:"avg_latency_ms"`
	// AvgTtftMs 是平均首字耗时，单位：毫秒喵。
	AvgTtftMs int64 `json:"avg_ttft_ms"`
	// RequestCount 是窗口内请求数，单位：次喵。
	RequestCount int64 `json:"request_count"`
	// LastSuccess 标记最近一次调用是否成功喵。
	LastSuccess bool `json:"last_success"`
	// LastError 是最近一次失败分类喵。
	LastError string `json:"last_error"`
}

// globalVirtualModelSquareCandidateFreeze 描述候选冻结情况喵。
type globalVirtualModelSquareCandidateFreeze struct {
	// ManualFrozenUntil 是手动冻结到期时间（Unix 秒），零表示未手动冻结喵。
	ManualFrozenUntil int64 `json:"manual_frozen_until"`
	// AutoFrozenUntil 是自动冻结到期时间（Unix 秒），零表示未自动冻结喵。
	AutoFrozenUntil int64 `json:"auto_frozen_until"`
	// LastFailureClass 是最近一次失败分类喵。
	LastFailureClass string `json:"last_failure_class"`
}

// globalVirtualModelSquareCandidateFailureCount 描述候选失败次数计数喵。
type globalVirtualModelSquareCandidateFailureCount struct {
	// ConsecutiveFails 是候选级自动避险的连续失败次数，单位：次喵。
	ConsecutiveFails int `json:"consecutive_fails"`
	// RuleFailureCounts 是规则序号到连续失败次数的映射，单位：次喵。
	RuleFailureCounts map[int]int `json:"rule_failure_counts"`
}

// globalVirtualModelSquareFailureRule 描述一条候选级失败规则喵。
type globalVirtualModelSquareFailureRule struct {
	// RuleOrder 是规则序号，决定匹配优先级喵。
	RuleOrder int `json:"rule_order"`
	// HTTPStatus 与 HTTPStatusMax 是状态码匹配区间，Max 为零表示单值喵。
	HTTPStatus    int `json:"http_status"`
	HTTPStatusMax int `json:"http_status_max"`
	// ErrorClass 是错误分类匹配喵。
	ErrorClass string `json:"error_class"`
	// Action 是失败后的动作：retry / next / freeze / passthrough喵。
	Action string `json:"action"`
	// FreezeSeconds 是冻结秒数，单位：秒喵。
	FreezeSeconds int `json:"freeze_seconds"`
	// ConsecutiveFailureThreshold 是规则级连续失败阈值，单位：次喵。
	ConsecutiveFailureThreshold int `json:"consecutive_failure_threshold"`
}

// globalVirtualModelSquareDetail 描述全局虚拟模型在模型广场的详情响应喵。
type globalVirtualModelSquareDetail struct {
	// VirtualModelID 是全局虚拟模型编号喵。
	VirtualModelID int `json:"virtual_model_id"`
	// ModelName 是对外调用名，形如 virtual/<名字>喵。
	ModelName string `json:"model_name"`
	// DisplayName 是展示名称；设置别名时这里返回别名喵。
	DisplayName string `json:"display_name"`
	// Description 是模型简介喵。
	Description string `json:"description"`
	// Icon 是图标键名喵。
	Icon string `json:"icon"`
	// PricingMode 是计费方式：candidate / fixed喵。
	PricingMode string `json:"pricing_mode"`
	// FixedPrices 是独立定价的原始金额，未乘分组倍率喵。
	FixedPrices *model.VirtualModelFixedPrices `json:"fixed_prices,omitempty"`
	// FixedPricesBilled 是独立定价的实扣价，金额已乘调用者的分组倍率；调用者分组倍率不可用时为空喵。
	FixedPricesBilled *model.VirtualModelFixedPrices `json:"fixed_prices_billed,omitempty"`
	// Importable 标记该模型是否允许被导入喵。
	Importable bool `json:"importable"`
	// StatsLevel 是统计级别喵。
	StatsLevel string `json:"stats_level"`
	// UserRPMLimit 是该虚拟模型的用户级每分钟请求数上限，零表示不限喵。
	UserRPMLimit int `json:"user_rpm_limit"`
	// ModelRPMLimit 是该虚拟模型的模型级（全局共享）每分钟请求数上限，零表示不限喵。
	ModelRPMLimit int `json:"model_rpm_limit"`
	// SquareGroups 是注册地分组喵。
	SquareGroups []string `json:"square_groups"`
	// Candidates 是候选详情列表，按链上顺序排列喵。
	Candidates []globalVirtualModelSquareCandidate `json:"candidates"`
}

// loadGlobalVirtualModelForSquare 读取对调用者可见的全局虚拟模型喵。
// 可见条件：模型属于系统级、已启用、开启广场显示，且调用者能访问至少一个注册地分组喵。
func loadGlobalVirtualModelForSquare(c *gin.Context, virtualModelID int) (*model.VirtualModel, bool) {
	virtualModel, queryError := model.GetGlobalVirtualModelByID(virtualModelID)
	// 喵~防御：不存在、属于个人或查询失败统一视为不可见，避免枚举喵。
	if queryError != nil || virtualModel == nil {
		return nil, false
	}
	// 停用或未开启广场显示的模型对普通用户不可见喵。
	if !virtualModel.Enabled || !virtualModel.SquareVisible {
		return nil, false
	}
	squareGroups, parseError := model.ParseVirtualModelSquareGroups(virtualModel.SquareGroups)
	// 喵~防御：注册地配置损坏或为空时不可见，避免把无法调用的模型展示出去喵。
	if parseError != nil || len(squareGroups) == 0 {
		return nil, false
	}
	groupAccess := service.GetRequestUserGroupAccess(c)
	for _, groupName := range squareGroups {
		// 调用者能访问任意一个注册地分组即可见，与调用准入口径一致喵。
		if groupAccess.Allows(groupName) {
			return virtualModel, true
		}
	}
	return nil, false
}

// buildBilledVirtualModelFixedPrices 计算独立定价的实扣价（金额已乘调用者分组倍率）喵。
// 输入：模型实体与调用者用户分组；输出：实扣价快照，调用者分组倍率不可用时返回 nil喵。
// 口径与执行链独立定价取价一致：倍率取调用者自己的用户分组倍率，而不是候选分组倍率喵。
func buildBilledVirtualModelFixedPrices(virtualModel *model.VirtualModel, callerUserGroup string) *model.VirtualModelFixedPrices {
	// 喵~防御：模型为空或未开启独立定价时不返回实扣价，前端回退展示原始金额喵。
	if virtualModel == nil || virtualModel.PricingMode != model.VirtualModelPricingFixed {
		return nil
	}
	callerGroupRatio := ratio_setting.GetGroupRatio(callerUserGroup)
	// 喵~防御：分组倍率为非正数（未配置或异常）时不返回实扣价，避免前端展示错误价格喵。
	if callerGroupRatio <= 0 {
		return nil
	}
	return &model.VirtualModelFixedPrices{
		InputPrice:      virtualModel.InputPrice * callerGroupRatio,
		OutputPrice:     virtualModel.OutputPrice * callerGroupRatio,
		CacheReadPrice:  virtualModel.CacheReadPrice * callerGroupRatio,
		CacheWritePrice: virtualModel.CacheWritePrice * callerGroupRatio,
		PerCallPrice:    virtualModel.PerCallPrice * callerGroupRatio,
	}
}

// resolveGlobalVirtualModelCandidatePricing 计算单个内部候选的实扣口径价格喵。
// 输入：候选分组、真实模型名与调用者用户分组；输出：按量输入价、按次单价与是否按次计费喵。
// 口径：候选分组定价（不乘倍率）× 分组倍率（调用者用户分组对候选分组的特殊倍率优先，否则候选分组倍率）喵。
func resolveGlobalVirtualModelCandidatePricing(candidateGroup string, realModelName string, callerUserGroup string) (perTokenInputPrice float64, perCallPrice float64, usePrice bool) {
	pricing := ratio_setting.ResolveModelPricing(candidateGroup, realModelName)
	groupRatio := ratio_setting.GetGroupRatio(candidateGroup)
	// 特殊倍率按「调用者用户分组 → 候选分组」查，与 relay 层取价口径一致喵。
	if specialRatio, hasSpecialRatio := ratio_setting.GetGroupGroupRatio(callerUserGroup, candidateGroup); hasSpecialRatio {
		groupRatio = specialRatio
	}
	if pricing.UsePrice {
		// 按次计费：单价已乘分组倍率喵。
		return 0, pricing.ModelPrice * groupRatio, true
	}
	// 按量计费：输入倍率 × 2 = 美元/百万 token，再乘分组倍率喵。
	return pricing.ModelRatio * 2 * groupRatio, 0, false
}

// buildGlobalVirtualModelSquarePricing 构造单个全局虚拟模型的模型广场条目喵。
// 输入：模型实体、启用候选快照与调用者用户分组；输出：模型广场条目喵。
func buildGlobalVirtualModelSquarePricing(virtualModel *model.VirtualModel, snapshot *model.VirtualModelExecutionSnapshot, callerUserGroup string) model.Pricing {
	squareGroups, _ := model.ParseVirtualModelSquareGroups(virtualModel.SquareGroups)
	pricing := model.Pricing{
		ModelName:             virtualModel.VirtualModelName(),
		Description:           virtualModel.Description,
		Icon:                  virtualModel.Icon,
		OwnerBy:               globalVirtualModelSquareOwnerBy,
		EnableGroup:           squareGroups,
		VirtualModelID:        virtualModel.ID,
		VirtualPricingMode:    string(virtualModel.PricingMode),
		VirtualImportable:     virtualModel.Importable,
		VirtualStatsLevel:     string(virtualModel.StatsLevel),
		VirtualCandidateCount: len(snapshot.Candidates),
	}
	// 端点类型取全部内部候选真实模型的并集，供前端生成调用示例喵。
	supportedEndpointTypes := make([]constant.EndpointType, 0)
	for _, candidate := range snapshot.Candidates {
		if candidate.SourceType != model.VirtualModelSourceInternal {
			continue
		}
		for _, endpointType := range model.GetModelSupportEndpointTypes(candidate.RealModelName) {
			if !containsEndpointType(supportedEndpointTypes, endpointType) {
				supportedEndpointTypes = append(supportedEndpointTypes, endpointType)
			}
		}
	}
	pricing.SupportedEndpointTypes = supportedEndpointTypes

	// 独立定价：下发管理员填写的原始金额，并换算成前端既有口径（未乘分组倍率，由前端另乘）喵。
	if virtualModel.PricingMode == model.VirtualModelPricingFixed {
		pricing.VirtualFixedPrices = &model.VirtualModelFixedPrices{
			InputPrice:      virtualModel.InputPrice,
			OutputPrice:     virtualModel.OutputPrice,
			CacheReadPrice:  virtualModel.CacheReadPrice,
			CacheWritePrice: virtualModel.CacheWritePrice,
			PerCallPrice:    virtualModel.PerCallPrice,
		}
		// 实扣价单独下发，金额已乘调用者分组倍率，与候选价格范围同为实扣口径喵。
		pricing.VirtualFixedPricesBilled = buildBilledVirtualModelFixedPrices(virtualModel, callerUserGroup)
		if virtualModel.PerCallPrice > 0 {
			// 按次计费：单价直接下发喵。
			pricing.QuotaType = 1
			pricing.ModelPrice = virtualModel.PerCallPrice
			return pricing
		}
		// 按量计费：模型广场按「model_ratio × 2 = 美元/百万 token」展示，因此输入价除以 2 换算成倍率喵。
		pricing.QuotaType = 0
		pricing.ModelRatio = virtualModel.InputPrice / 2
		// 喵~防御：输入价为零时不能做除法换算，其余倍率保持零避免除零喵。
		if virtualModel.InputPrice > 0 {
			pricing.CompletionRatio = virtualModel.OutputPrice / virtualModel.InputPrice
			if virtualModel.CacheReadPrice > 0 {
				cacheRatio := virtualModel.CacheReadPrice / virtualModel.InputPrice
				pricing.CacheRatio = &cacheRatio
			}
			if virtualModel.CacheWritePrice > 0 {
				createCacheRatio := virtualModel.CacheWritePrice / virtualModel.InputPrice
				pricing.CreateCacheRatio = &createCacheRatio
			}
		}
		return pricing
	}

	// 按候选价格：逐个内部候选取实扣口径价格求范围，自定义候选不计费只计数喵。
	priceRange := &model.VirtualModelPriceRange{}
	for _, candidate := range snapshot.Candidates {
		if candidate.SourceType != model.VirtualModelSourceInternal {
			priceRange.FreeCandidateCount++
			continue
		}
		perTokenInputPrice, perCallPrice, usePrice := resolveGlobalVirtualModelCandidatePricing(candidate.GroupName, candidate.RealModelName, callerUserGroup)
		if usePrice {
			if !priceRange.HasPerCall || perCallPrice < priceRange.PerCallMin {
				priceRange.PerCallMin = perCallPrice
			}
			if !priceRange.HasPerCall || perCallPrice > priceRange.PerCallMax {
				priceRange.PerCallMax = perCallPrice
			}
			priceRange.HasPerCall = true
			continue
		}
		if !priceRange.HasPerToken || perTokenInputPrice < priceRange.PerTokenMin {
			priceRange.PerTokenMin = perTokenInputPrice
		}
		if !priceRange.HasPerToken || perTokenInputPrice > priceRange.PerTokenMax {
			priceRange.PerTokenMax = perTokenInputPrice
		}
		priceRange.HasPerToken = true
	}
	pricing.VirtualPriceRange = priceRange
	// 顶层价格字段填范围最小值，供前端排序与兜底展示；真实范围以 virtual_price_range 为准喵。
	if priceRange.HasPerToken {
		pricing.QuotaType = 0
		pricing.ModelRatio = priceRange.PerTokenMin / 2
	} else if priceRange.HasPerCall {
		pricing.QuotaType = 1
		pricing.ModelPrice = priceRange.PerCallMin
	}
	return pricing
}

// containsEndpointType 判断端点类型列表里是否已有指定类型喵。
func containsEndpointType(endpointTypes []constant.EndpointType, endpointType constant.EndpointType) bool {
	for _, existingType := range endpointTypes {
		if existingType == endpointType {
			return true
		}
	}
	return false
}

// appendGlobalVirtualModelPricing 把对调用者可见的全局虚拟模型追加为模型广场条目喵。
// 输入：已有条目、调用者上下文与调用者用户分组；输出：追加后的条目喵。
func appendGlobalVirtualModelPricing(pricing []model.Pricing, c *gin.Context, callerUserGroup string) []model.Pricing {
	// 虚拟模型总开关关闭时不追加任何条目喵。
	if !model.VirtualModelFunctionEnabled() {
		return pricing
	}
	virtualModels, queryError := model.GetGlobalVirtualModels()
	// 喵~防御：查询失败不影响普通定价返回喵。
	if queryError != nil {
		return pricing
	}
	for index := range virtualModels {
		virtualModel := &virtualModels[index]
		// 只下发启用且开启广场显示的模型喵。
		if !virtualModel.Enabled || !virtualModel.SquareVisible {
			continue
		}
		squareGroups, parseError := model.ParseVirtualModelSquareGroups(virtualModel.SquareGroups)
		if parseError != nil || len(squareGroups) == 0 {
			continue
		}
		groupAccess := service.GetRequestUserGroupAccess(c)
		// 调用者必须能访问至少一个注册地分组才可见喵。
		visible := false
		for _, groupName := range squareGroups {
			if groupAccess.Allows(groupName) {
				visible = true
				break
			}
		}
		if !visible {
			continue
		}
		snapshot, snapshotError := model.GetVirtualModelExecutionSnapshot(virtualModel.ID)
		// 喵~防御：快照读取失败或没有启用候选时跳过该模型，避免展示无法调用的条目喵。
		if snapshotError != nil || snapshot == nil || len(snapshot.Candidates) == 0 {
			continue
		}
		pricing = append(pricing, buildGlobalVirtualModelSquarePricing(virtualModel, snapshot, callerUserGroup))
	}
	return pricing
}

// GetGlobalVirtualModelSquareDetail 返回全局虚拟模型在模型广场的候选详情喵。
// 普通用户按候选脱敏设置隐藏元素，管理员始终看到完整信息喵。
func GetGlobalVirtualModelSquareDetail(c *gin.Context) {
	virtualModelID, validModelID := parseVirtualModelID(c)
	if !validModelID {
		return
	}
	virtualModel, visible := loadGlobalVirtualModelForSquare(c, virtualModelID)
	if !visible {
		virtualModelNotFound(c)
		return
	}
	// 管理员看完整信息，普通用户按候选脱敏设置隐藏元素喵。
	isAdminViewer := model.IsAdmin(c.GetInt("id"))
	detail := globalVirtualModelSquareDetail{
		VirtualModelID: virtualModel.ID,
		ModelName:      virtualModel.VirtualModelName(),
		DisplayName:    virtualModel.VirtualModelStatsModelName(),
		Description:    virtualModel.Description,
		Icon:           virtualModel.Icon,
		PricingMode:    string(virtualModel.PricingMode),
		Importable:     virtualModel.Importable,
		StatsLevel:     string(virtualModel.StatsLevel),
		// 每分钟请求数上限如实下发，前端据此提示调用者限流额度喵。
		UserRPMLimit:  virtualModel.UserRPMLimit,
		ModelRPMLimit: virtualModel.ModelRPMLimit,
		SquareGroups:  []string{},
		Candidates:    []globalVirtualModelSquareCandidate{},
	}
	if squareGroups, squareGroupsError := model.ParseVirtualModelSquareGroups(virtualModel.SquareGroups); squareGroupsError == nil {
		detail.SquareGroups = squareGroups
	}
	// 独立定价时下发原始金额与实扣价，前端优先展示实扣价喵。
	if virtualModel.PricingMode == model.VirtualModelPricingFixed {
		detail.FixedPrices = &model.VirtualModelFixedPrices{
			InputPrice:      virtualModel.InputPrice,
			OutputPrice:     virtualModel.OutputPrice,
			CacheReadPrice:  virtualModel.CacheReadPrice,
			CacheWritePrice: virtualModel.CacheWritePrice,
			PerCallPrice:    virtualModel.PerCallPrice,
		}
		detail.FixedPricesBilled = buildBilledVirtualModelFixedPrices(virtualModel, common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	}
	candidates, buildError := buildGlobalVirtualModelSquareCandidates(c, virtualModel, isAdminViewer)
	if buildError != nil {
		common.ApiError(c, buildError)
		return
	}
	detail.Candidates = candidates
	common.ApiSuccess(c, detail)
}

// buildGlobalVirtualModelSquareCandidates 组装候选详情列表，含价格、实况、冻结、失败计数与失败规则喵。
// 输入：上下文、模型实体与查看者是否管理员；输出：按链上顺序排列的候选详情喵。
func buildGlobalVirtualModelSquareCandidates(c *gin.Context, virtualModel *model.VirtualModel, isAdminViewer bool) ([]globalVirtualModelSquareCandidate, error) {
	// 读取全部候选（含停用），详情需要如实展示停用与冻结状态喵。
	storedCandidates := make([]model.VirtualModelCandidate, 0)
	if queryError := model.DB.Where("virtual_model_id = ?", virtualModel.ID).Order("stable_order asc, id asc").Find(&storedCandidates).Error; queryError != nil {
		return nil, queryError
	}
	candidateIDs := make([]int, 0, len(storedCandidates))
	for _, storedCandidate := range storedCandidates {
		candidateIDs = append(candidateIDs, storedCandidate.ID)
	}
	// 手动冻结按候选编号查询，本身不带属主维度喵。
	currentTimestamp := common.GetTimestamp()
	manualFrozenUntilByCandidate, manualFreezeError := model.GetActiveVirtualModelManualFreezes(candidateIDs, currentTimestamp)
	if manualFreezeError != nil {
		return nil, manualFreezeError
	}
	// 自动冻结与失败计数按模型属主归属，全局模型固定为系统级属主 0喵。
	internalFreezeStates, internalFreezeError := model.GetVirtualModelInternalFreezeStatesAll(virtualModel.OwnerUserID, candidateIDs)
	if internalFreezeError != nil {
		return nil, internalFreezeError
	}
	// 候选稳定标识与规则计数表的键口径一致：内部候选用编号，自定义候选用身份摘要喵。
	candidateKeys := make([]string, 0, len(storedCandidates))
	customIdentityDigests := make([]string, 0, len(storedCandidates))
	internalCandidatesByID := make(map[int]model.VirtualModelInternalCandidate, len(storedCandidates))
	customCandidatesByID := make(map[int]model.VirtualModelCustomCandidate, len(storedCandidates))
	for _, storedCandidate := range storedCandidates {
		if storedCandidate.SourceType == model.VirtualModelSourceInternal {
			var internalCandidate model.VirtualModelInternalCandidate
			// 喵~防御：来源配置缺失时按空配置处理，详情如实展示为无分组无模型喵。
			if queryError := model.DB.Where("candidate_id = ?", storedCandidate.ID).First(&internalCandidate).Error; queryError == nil {
				internalCandidatesByID[storedCandidate.ID] = internalCandidate
			}
			candidateKeys = append(candidateKeys, virtualmodelservice.RuleFailureCandidateKey(model.VirtualModelCandidateSnapshot{CandidateID: storedCandidate.ID, SourceType: model.VirtualModelSourceInternal}))
			continue
		}
		var customCandidate model.VirtualModelCustomCandidate
		if queryError := model.DB.Where("candidate_id = ?", storedCandidate.ID).First(&customCandidate).Error; queryError == nil {
			customCandidatesByID[storedCandidate.ID] = customCandidate
		}
		customSnapshot := model.VirtualModelCandidateSnapshot{
			CandidateID:        storedCandidate.ID,
			SourceType:         model.VirtualModelSourceCustom,
			RealModelName:      customCandidate.RealModelName,
			BaseURLSummary:     customCandidate.BaseURLSummary,
			BaseURLFingerprint: customCandidate.BaseURLFingerprint,
			APIKeyFingerprint:  customCandidate.APIKeyFingerprint,
			AuthStyle:          model.VirtualModelAuthStyleFromStorage(customCandidate.AuthStyle),
		}
		identityDigest := virtualmodelservice.CustomCandidateIdentityDigest(customSnapshot)
		customIdentityDigests = append(customIdentityDigests, identityDigest)
		candidateKeys = append(candidateKeys, "custom:"+identityDigest)
	}
	customFreezeStates, customFreezeError := model.GetVirtualModelCustomFreezeStatesAll(virtualModel.OwnerUserID, customIdentityDigests)
	if customFreezeError != nil {
		return nil, customFreezeError
	}
	ruleFailureCounters, ruleCountersError := model.GetVirtualModelRuleFailureCounters(virtualModel.OwnerUserID, candidateKeys)
	if ruleCountersError != nil {
		return nil, ruleCountersError
	}
	groupAccess := service.GetRequestUserGroupAccess(c)
	callerUserGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)

	squareCandidates := make([]globalVirtualModelSquareCandidate, 0, len(storedCandidates))
	for candidateIndex, storedCandidate := range storedCandidates {
		squareCandidate := globalVirtualModelSquareCandidate{
			Order:        candidateIndex + 1,
			CandidateID:  storedCandidate.ID,
			SourceType:   string(storedCandidate.SourceType),
			Enabled:      storedCandidate.Enabled,
			Importable:   storedCandidate.Importable,
			Hittable:     true,
			Masked:       false,
			FailureRules: []globalVirtualModelSquareFailureRule{},
			// 候选推理强度如实展示，是否对普通用户隐藏由下面的脱敏逻辑决定喵。
			ReasoningEffort: storedCandidate.ReasoningEffort,
		}
		var candidateKey string
		var autoFrozenUntil int64
		var consecutiveFails int
		var lastFailureClass string
		var realModelName string
		var candidateGroupName string
		if storedCandidate.SourceType == model.VirtualModelSourceInternal {
			internalCandidate := internalCandidatesByID[storedCandidate.ID]
			candidateGroupName = internalCandidate.GroupName
			realModelName = internalCandidate.RealModelName
			squareCandidate.GroupName = candidateGroupName
			candidateKey = virtualmodelservice.RuleFailureCandidateKey(model.VirtualModelCandidateSnapshot{CandidateID: storedCandidate.ID, SourceType: model.VirtualModelSourceInternal})
			if freezeState, foundFreezeState := internalFreezeStates[storedCandidate.ID]; foundFreezeState {
				autoFrozenUntil = freezeState.FrozenUntil
				consecutiveFails = freezeState.ConsecutiveFails
				lastFailureClass = freezeState.LastFailureClass
			}
		} else {
			customCandidate := customCandidatesByID[storedCandidate.ID]
			// 自定义候选只展示模型名，不展示上游地址与凭据摘要喵。
			realModelName = customCandidate.RealModelName
			customSnapshot := model.VirtualModelCandidateSnapshot{
				CandidateID:        storedCandidate.ID,
				SourceType:         model.VirtualModelSourceCustom,
				RealModelName:      customCandidate.RealModelName,
				BaseURLSummary:     customCandidate.BaseURLSummary,
				BaseURLFingerprint: customCandidate.BaseURLFingerprint,
				APIKeyFingerprint:  customCandidate.APIKeyFingerprint,
				AuthStyle:          model.VirtualModelAuthStyleFromStorage(customCandidate.AuthStyle),
			}
			candidateKey = "custom:" + virtualmodelservice.CustomCandidateIdentityDigest(customSnapshot)
			if freezeState, foundFreezeState := customFreezeStates[strings.TrimPrefix(candidateKey, "custom:")]; foundFreezeState {
				autoFrozenUntil = freezeState.FrozenUntil
				consecutiveFails = freezeState.ConsecutiveFails
				lastFailureClass = freezeState.LastFailureClass
			}
		}
		squareCandidate.Label = realModelName
		if strings.TrimSpace(squareCandidate.Label) == "" {
			// 候选没有可展示的模型名时用占位名，避免详情出现空白行喵。
			squareCandidate.Label = "候选 " + strconv.Itoa(squareCandidate.Order)
		}
		manualFrozenUntil := manualFrozenUntilByCandidate[storedCandidate.ID]
		// 可命中判定按执行链同一口径：停用、手动冻结、自动冻结、无权限都会导致无法命中喵。
		if !storedCandidate.Enabled {
			squareCandidate.Hittable = false
			squareCandidate.UnhittableReason = "disabled"
		} else if manualFrozenUntil > currentTimestamp {
			squareCandidate.Hittable = false
			squareCandidate.UnhittableReason = "manual_freeze"
		} else if autoFrozenUntil > currentTimestamp {
			squareCandidate.Hittable = false
			squareCandidate.UnhittableReason = "auto_freeze"
		} else if storedCandidate.SourceType == model.VirtualModelSourceInternal && !storedCandidate.AllowCrossGroupCall &&
			candidateGroupName != "" && candidateGroupName != "auto" && !groupAccess.Allows(candidateGroupName) {
			squareCandidate.Hittable = false
			squareCandidate.UnhittableReason = "no_permission"
		}
		// 价格：内部候选按实扣口径计算，自定义候选一律不计费喵。
		if storedCandidate.SourceType == model.VirtualModelSourceInternal {
			perTokenInputPrice, perCallPrice, usePrice := resolveGlobalVirtualModelCandidatePricing(candidateGroupName, realModelName, callerUserGroup)
			squareCandidate.Price = &globalVirtualModelSquareCandidatePrice{
				Billable:           true,
				UsePrice:           usePrice,
				PerTokenInputPrice: perTokenInputPrice,
				PerCallPrice:       perCallPrice,
			}
		} else {
			squareCandidate.Price = &globalVirtualModelSquareCandidatePrice{Billable: false}
		}
		// 实况：复用候选探测键，与执行链写入口径一致喵。
		probeModelName := model.VirtualModelCandidateProbeKey(virtualModel.ID, storedCandidate.ID)
		probeStatus, probeError := perfmetrics.QueryEntityProbeStatus(probeModelName, perfmetrics.EntityProbeGroupSelf, entityProbeWindowHours)
		if probeError == nil {
			squareCandidate.Status = &globalVirtualModelSquareCandidateStatus{
				Availability: probeStatus.Availability,
				AvgLatencyMs: probeStatus.AvgLatencyMs,
				RequestCount: probeStatus.RequestCount,
			}
			if probeState, probeStateError := model.GetEntityProbeState(model.EntityProbeScopeVirtualCandidate, int64(storedCandidate.ID)); probeStateError == nil && probeState != nil {
				squareCandidate.Status.LastSuccess = probeState.LastSuccess
				squareCandidate.Status.LastError = probeState.LastError
			}
		}
		squareCandidate.Freeze = &globalVirtualModelSquareCandidateFreeze{
			ManualFrozenUntil: manualFrozenUntil,
			AutoFrozenUntil:   autoFrozenUntil,
			LastFailureClass:  lastFailureClass,
		}
		ruleFailureCounts := ruleFailureCounters[candidateKey]
		if ruleFailureCounts == nil {
			ruleFailureCounts = map[int]int{}
		}
		squareCandidate.FailureCount = &globalVirtualModelSquareCandidateFailureCount{
			ConsecutiveFails:  consecutiveFails,
			RuleFailureCounts: ruleFailureCounts,
		}
		// 候选级失败规则按顺序展示，供用户了解失败后的编排动作喵。
		storedRules := make([]model.VirtualModelFailureRule, 0)
		if rulesQueryError := model.DB.Where("candidate_id = ?", storedCandidate.ID).Order("rule_order asc, id asc").Find(&storedRules).Error; rulesQueryError == nil {
			for _, storedRule := range storedRules {
				squareCandidate.FailureRules = append(squareCandidate.FailureRules, globalVirtualModelSquareFailureRule{
					RuleOrder:                   storedRule.RuleOrder,
					HTTPStatus:                  storedRule.HTTPStatus,
					HTTPStatusMax:               storedRule.HTTPStatusMax,
					ErrorClass:                  storedRule.ErrorClass,
					Action:                      string(storedRule.Action),
					FreezeSeconds:               storedRule.FreezeSeconds,
					ConsecutiveFailureThreshold: storedRule.ConsecutiveFailureThreshold,
				})
			}
		}
		// 普通用户按候选脱敏设置隐藏元素，管理员始终看完整信息喵。
		if !isAdminViewer {
			applyGlobalVirtualModelCandidateMask(&squareCandidate, storedCandidate.MaskFields)
		}
		squareCandidates = append(squareCandidates, squareCandidate)
	}
	return squareCandidates, nil
}

// globalVirtualModelCandidateDistributionItem 描述悬停提示里单个候选的命中分布喵。
type globalVirtualModelCandidateDistributionItem struct {
	// Order 是候选在链上的序号，从 1 起喵。
	Order int `json:"order"`
	// Label 是候选显示名；被脱敏时为「候选 N」占位喵。
	Label string `json:"label"`
	// RequestCount 是窗口内请求数，单位：次喵。
	RequestCount int64 `json:"request_count"`
	// SuccessRate 是窗口内成功率，取值 0~1喵。
	SuccessRate float64 `json:"success_rate"`
	// AvgLatencyMs 是平均延迟，单位：毫秒喵。
	AvgLatencyMs int64 `json:"avg_latency_ms"`
	// Masked 标记该候选的模型名是否被脱敏喵。
	Masked bool `json:"masked"`
}

// globalVirtualModelCandidateDistribution 描述按虚拟模型聚合时悬停提示的候选命中分布喵。
type globalVirtualModelCandidateDistribution struct {
	// ModelName 是统计聚合使用的模型名（别名或 virtual/<名字>）喵。
	ModelName string `json:"model_name"`
	// VirtualModelID 是全局虚拟模型编号喵。
	VirtualModelID int `json:"virtual_model_id"`
	// StatsLevel 是统计级别喵。
	StatsLevel string `json:"stats_level"`
	// Hours 是统计窗口小时数喵。
	Hours int `json:"hours"`
	// Candidates 是各候选的命中分布，按链上顺序排列喵。
	Candidates []globalVirtualModelCandidateDistributionItem `json:"candidates"`
}

// GetGlobalVirtualModelCandidateDistribution 返回全局虚拟模型的候选命中分布，供排行榜与统计图悬停提示使用喵。
// 输入：查询参数 model（统计模型名）与 hours（窗口小时数，默认 24）；输出：候选命中分布喵。
// 边界条件：只有启用且在广场显示、且调用者能访问注册地分组的模型才返回；普通用户按候选脱敏设置隐藏模型名喵。
func GetGlobalVirtualModelCandidateDistribution(c *gin.Context) {
	requestedModelName := strings.TrimSpace(c.Query("model"))
	// 喵~防御：缺少模型名时直接拒绝，避免无界查询喵。
	if requestedModelName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "virtual_model_invalid_request", "message": "缺少模型名"})
		return
	}
	// 窗口小时数默认 24，限制在 1 到 720 之间，避免查询过大的时间范围喵。
	windowHours := entityProbeWindowHours
	if rawHours := strings.TrimSpace(c.Query("hours")); rawHours != "" {
		parsedHours, parseError := strconv.Atoi(rawHours)
		if parseError != nil || parsedHours < 1 || parsedHours > 720 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "virtual_model_invalid_request", "message": "统计窗口无效"})
			return
		}
		windowHours = parsedHours
	}
	virtualModels, queryError := model.GetGlobalVirtualModels()
	if queryError != nil {
		common.ApiError(c, queryError)
		return
	}
	groupAccess := service.GetRequestUserGroupAccess(c)
	var matchedModel *model.VirtualModel
	for index := range virtualModels {
		virtualModel := &virtualModels[index]
		// 只匹配启用且在广场显示的模型喵。
		if !virtualModel.Enabled || !virtualModel.SquareVisible {
			continue
		}
		// 统计模型名既可能是别名也可能是 virtual/<名字>，两种都接受喵。
		if virtualModel.VirtualModelStatsModelName() != requestedModelName && virtualModel.VirtualModelName() != requestedModelName {
			continue
		}
		squareGroups, parseError := model.ParseVirtualModelSquareGroups(virtualModel.SquareGroups)
		if parseError != nil || len(squareGroups) == 0 {
			continue
		}
		// 调用者必须能访问至少一个注册地分组才可见喵。
		visible := false
		for _, groupName := range squareGroups {
			if groupAccess.Allows(groupName) {
				visible = true
				break
			}
		}
		if visible {
			matchedModel = virtualModel
			break
		}
	}
	// 喵~防御：找不到或不可见时统一返回资源不存在，避免枚举喵。
	if matchedModel == nil {
		virtualModelNotFound(c)
		return
	}
	isAdminViewer := model.IsAdmin(c.GetInt("id"))
	distribution := globalVirtualModelCandidateDistribution{
		ModelName:      matchedModel.VirtualModelStatsModelName(),
		VirtualModelID: matchedModel.ID,
		StatsLevel:     string(matchedModel.StatsLevel),
		Hours:          windowHours,
		Candidates:     []globalVirtualModelCandidateDistributionItem{},
	}
	storedCandidates := make([]model.VirtualModelCandidate, 0)
	if candidatesQueryError := model.DB.Where("virtual_model_id = ?", matchedModel.ID).Order("stable_order asc, id asc").Find(&storedCandidates).Error; candidatesQueryError != nil {
		common.ApiError(c, candidatesQueryError)
		return
	}
	for candidateIndex, storedCandidate := range storedCandidates {
		candidateOrder := candidateIndex + 1
		distributionItem := globalVirtualModelCandidateDistributionItem{Order: candidateOrder, Label: "候选 " + strconv.Itoa(candidateOrder)}
		// 候选显示名优先取真实模型名；被脱敏或没有模型名时保留占位名喵。
		maskModelName := !isAdminViewer && model.HasVirtualModelMaskField(storedCandidate.MaskFields, model.VirtualModelMaskModelName)
		if !maskModelName {
			if internalCandidate := loadGlobalVirtualModelInternalCandidate(storedCandidate.ID); internalCandidate != nil && strings.TrimSpace(internalCandidate.RealModelName) != "" {
				distributionItem.Label = internalCandidate.RealModelName
			} else if customCandidate := loadGlobalVirtualModelCustomCandidate(storedCandidate.ID); customCandidate != nil && strings.TrimSpace(customCandidate.RealModelName) != "" {
				distributionItem.Label = customCandidate.RealModelName
			}
		}
		distributionItem.Masked = maskModelName
		// 命中分布来自候选探测键，与执行链写入口径一致喵。
		probeModelName := model.VirtualModelCandidateProbeKey(matchedModel.ID, storedCandidate.ID)
		probeStatus, probeError := perfmetrics.QueryEntityProbeStatus(probeModelName, perfmetrics.EntityProbeGroupSelf, windowHours)
		if probeError == nil {
			distributionItem.RequestCount = probeStatus.RequestCount
			distributionItem.SuccessRate = probeStatus.Availability
			distributionItem.AvgLatencyMs = probeStatus.AvgLatencyMs
		}
		distribution.Candidates = append(distribution.Candidates, distributionItem)
	}
	common.ApiSuccess(c, distribution)
}

// loadGlobalVirtualModelInternalCandidate 读取候选的内部来源配置，读取失败时返回 nil喵。
func loadGlobalVirtualModelInternalCandidate(candidateID int) *model.VirtualModelInternalCandidate {
	internalCandidate := &model.VirtualModelInternalCandidate{}
	// 喵~防御：读取失败按无配置处理，调用方回退到占位名喵。
	if queryError := model.DB.Where("candidate_id = ?", candidateID).First(internalCandidate).Error; queryError != nil {
		return nil
	}
	return internalCandidate
}

// loadGlobalVirtualModelCustomCandidate 读取候选的自定义来源配置，读取失败时返回 nil喵。
func loadGlobalVirtualModelCustomCandidate(candidateID int) *model.VirtualModelCustomCandidate {
	customCandidate := &model.VirtualModelCustomCandidate{}
	// 喵~防御：读取失败按无配置处理，调用方回退到占位名喵。
	if queryError := model.DB.Where("candidate_id = ?", candidateID).First(customCandidate).Error; queryError != nil {
		return nil
	}
	return customCandidate
}

// 输入：候选详情（就地修改）与候选脱敏配置；输出：无喵。
// 边界条件：配置损坏时按不隐藏处理，宁可多展示也不要让脱敏配置失效后无法排查喵。
func applyGlobalVirtualModelCandidateMask(squareCandidate *globalVirtualModelSquareCandidate, rawMaskFields string) {
	// 喵~防御：候选详情为空时直接返回，避免空指针写入喵。
	if squareCandidate == nil {
		return
	}
	maskedFields, parseError := model.ParseVirtualModelMaskFields(rawMaskFields)
	if parseError != nil || len(maskedFields) == 0 {
		return
	}
	squareCandidate.Masked = true
	for _, maskField := range maskedFields {
		switch maskField {
		case model.VirtualModelMaskModelName:
			// 模型名被隐藏时统一显示为占位名，避免通过名称反推候选喵。
			squareCandidate.Label = "候选 " + strconv.Itoa(squareCandidate.Order)
		case model.VirtualModelMaskGroup:
			squareCandidate.GroupName = ""
		case model.VirtualModelMaskPrice:
			squareCandidate.Price = nil
		case model.VirtualModelMaskStatus:
			squareCandidate.Status = nil
		case model.VirtualModelMaskFreeze:
			squareCandidate.Freeze = nil
		case model.VirtualModelMaskFailureCount:
			squareCandidate.FailureCount = nil
		case model.VirtualModelMaskFailureRules:
			squareCandidate.FailureRules = nil
		case model.VirtualModelMaskReasoningEffort:
			// 推理强度被隐藏时置空，避免通过等级反推上游模型能力喵。
			squareCandidate.ReasoningEffort = ""
			// 单独标记推理强度被隐藏，前端据此区分「不覆盖」与「已隐藏」喵。
			squareCandidate.ReasoningEffortMasked = true
		}
	}
}
