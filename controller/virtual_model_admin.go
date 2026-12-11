package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// globalVirtualModelInput 描述管理员创建或更新全局虚拟模型时可以提交的字段喵。
type globalVirtualModelInput struct {
	// NormalizedName 是 virtual/ 后面的资源名称，全站唯一喵。
	NormalizedName string `json:"normalized_name"`
	// DisplayName 是控制台与广场展示的名称喵。
	DisplayName string `json:"display_name"`
	// Enabled 控制模型是否可被调用喵。
	Enabled bool `json:"enabled"`
	// LoopEnabled 控制候选链耗尽后是否回链重试喵。
	LoopEnabled bool `json:"loop_enabled"`
	// TotalTimeoutSeconds 是请求级总超时，单位：秒喵。
	TotalTimeoutSeconds int `json:"total_timeout_seconds"`
	// MaxLoopRounds 是最大循环轮数，单位：轮喵。
	MaxLoopRounds int `json:"max_loop_rounds"`
	// FakeStreamEnabled 是流转伪流开关喵。
	FakeStreamEnabled bool `json:"fake_stream_enabled"`
	// StreamCutAction 是断流处理措施，空表示跟随失败规则喵。
	StreamCutAction string `json:"stream_cut_action"`
	// StreamCutRetries 是断流时对当前候选的重试次数，单位：次喵。
	StreamCutRetries int `json:"stream_cut_retries"`
	// Description 是模型广场卡片与详情展示的简介喵。
	Description string `json:"description"`
	// Icon 是模型广场卡片的图标键名喵。
	Icon string `json:"icon"`
	// Alias 是展示与统计别名，未设置时回退为 virtual/<名字>喵。
	Alias string `json:"alias"`
	// SquareVisible 控制该模型是否出现在模型广场喵。
	SquareVisible bool `json:"square_visible"`
	// SquareGroups 是注册地分组列表，只接受真实分组喵。
	SquareGroups []string `json:"square_groups"`
	// PricingMode 是计费方式：candidate 按候选价格，fixed 独立定价喵。
	PricingMode string `json:"pricing_mode"`
	// InputPrice 是独立定价的输入价，单位：美元/百万 token喵。
	InputPrice float64 `json:"input_price"`
	// OutputPrice 是独立定价的输出价，单位：美元/百万 token喵。
	OutputPrice float64 `json:"output_price"`
	// CacheReadPrice 是独立定价的缓存读取价，单位：美元/百万 token喵。
	CacheReadPrice float64 `json:"cache_read_price"`
	// CacheWritePrice 是独立定价的缓存写入价，单位：美元/百万 token喵。
	CacheWritePrice float64 `json:"cache_write_price"`
	// PerCallPrice 是独立定价的按次单价，单位：美元/次喵。
	PerCallPrice float64 `json:"per_call_price"`
	// Importable 标记是否允许普通用户导入，省略时新建默认允许、更新保持原值喵。
	Importable *bool `json:"importable"`
	// StatsLevel 是统计级别：virtual 按虚拟模型本身，candidate 按命中候选喵。
	StatsLevel string `json:"stats_level"`
	// UserRPMLimit 是用户级每分钟请求数上限，按「虚拟模型 + 调用者」计数，单位：次/分钟喵。
	// 喵~防御：用指针区分「未提交」与「显式提交 0」，未提交时保持数据库既有值，避免旧客户端把限流清零喵。
	UserRPMLimit *int `json:"user_rpm_limit"`
	// ModelRPMLimit 是模型级每分钟请求数上限，按虚拟模型全局共享计数，单位：次/分钟喵。
	// 喵~防御：同样用指针，未提交时不改动既有配置喵。
	ModelRPMLimit *int `json:"model_rpm_limit"`
	// Version 是乐观锁版本，更新时必须提交读取到的版本喵。
	Version int64 `json:"version"`
}

// globalVirtualModelCloneInput 描述管理员克隆全局虚拟模型时提交的字段喵。
type globalVirtualModelCloneInput struct {
	// NormalizedName 是克隆体的资源名称，全站唯一喵。
	NormalizedName string `json:"normalized_name"`
	// DisplayName 是克隆体的展示名称，留空时沿用源模型喵。
	DisplayName string `json:"display_name"`
}

// normalizeGlobalVirtualModelRPMLimit 把管理员提交的每分钟请求数上限归一化到合法区间喵。
// 输入：原始上限值，单位：次/分钟；输出：落在 0~硬上限之间的安全值喵。
// 边界条件：负数按 0（不限）处理，超过硬上限按硬上限截断，避免异常输入让限流窗口键失去意义喵。
func normalizeGlobalVirtualModelRPMLimit(rawLimit int) int {
	// 喵~防御：负数一律归一化为 0，表示不限，而不是让限流器收到非法阈值喵。
	if rawLimit < 0 {
		return 0
	}
	// 喵~防御：超过硬上限时截断到上限，与 model 层校验口径保持一致喵。
	return min(rawLimit, model.MaxVirtualModelRPMLimit)
}

// validateGlobalVirtualModelSquareGroups 校验注册地分组必须都是站点现存的真实分组喵。
// 伪分组（virtual / user-shared / user-upstream / auto）不是真实渠道分组，一律拒绝喵。
func validateGlobalVirtualModelSquareGroups(squareGroups []string) error {
	// 喵~防御：空列表表示不注册到任何分组，直接放行，由调用方决定是否允许保存喵。
	if len(squareGroups) == 0 {
		return nil
	}
	configuredGroupRatios := ratio_setting.GetGroupRatioCopy()
	for _, groupName := range squareGroups {
		// 喵~防御：空分组名与未配置倍率的分组都不是真实可用分组，注册后调用者永远无法命中喵。
		if _, exists := configuredGroupRatios[groupName]; !exists {
			return errors.New("注册地分组必须是站点现存的真实分组")
		}
	}
	return nil
}

// applyGlobalVirtualModelInput 把管理员输入写入全局虚拟模型实体并完成校验喵。
// 输入：请求体与待写入的模型实体（新建时编号为零）；输出：校验错误喵。
// 边界条件：新建与更新共用本函数，版本推进与默认值只在对应分支生效喵。
func applyGlobalVirtualModelInput(input globalVirtualModelInput, existing *model.VirtualModel) error {
	// 喵~防御：实体为空时直接拒绝，避免空指针写入喵。
	if existing == nil {
		return errors.New("虚拟模型无效")
	}
	normalizedName, nameError := model.NormalizeVirtualModelName(input.NormalizedName)
	// 喵~防御：名称非法时拒绝保存，避免写出无法被调用的模型喵。
	if nameError != nil {
		return nameError
	}
	// 属主固定为系统级：管理员提交的属主字段永远被忽略喵。
	existing.OwnerUserID = model.GlobalVirtualModelOwnerID
	existing.NormalizedName = normalizedName
	existing.DisplayName = strings.TrimSpace(input.DisplayName)
	existing.Enabled = input.Enabled
	existing.LoopEnabled = input.LoopEnabled
	existing.TotalTimeoutSeconds = input.TotalTimeoutSeconds
	existing.MaxLoopRounds = input.MaxLoopRounds
	existing.FakeStreamEnabled = input.FakeStreamEnabled
	existing.StreamCutAction = model.VirtualModelFailureAction(input.StreamCutAction)
	existing.StreamCutRetries = input.StreamCutRetries
	existing.Description = strings.TrimSpace(input.Description)
	existing.Icon = strings.TrimSpace(input.Icon)
	existing.Alias = strings.TrimSpace(input.Alias)
	existing.SquareVisible = input.SquareVisible
	// 喵~防御：注册地分组必须都是真实分组，否则保存后没有任何用户能调用喵。
	if squareGroupsError := validateGlobalVirtualModelSquareGroups(input.SquareGroups); squareGroupsError != nil {
		return squareGroupsError
	}
	encodedSquareGroups, encodeError := model.EncodeVirtualModelSquareGroups(input.SquareGroups)
	// 喵~防御：编码失败必须拒绝保存，避免写入半截注册地配置喵。
	if encodeError != nil {
		return encodeError
	}
	existing.SquareGroups = encodedSquareGroups
	// 计费方式留空时按候选价格处理，与历史数据兼容喵。
	pricingMode := model.VirtualModelPricingMode(strings.TrimSpace(input.PricingMode))
	if pricingMode == "" {
		pricingMode = model.VirtualModelPricingCandidate
	}
	existing.PricingMode = pricingMode
	existing.InputPrice = input.InputPrice
	existing.OutputPrice = input.OutputPrice
	existing.CacheReadPrice = input.CacheReadPrice
	existing.CacheWritePrice = input.CacheWritePrice
	existing.PerCallPrice = input.PerCallPrice
	// 导入开关省略时保持既有值；新建模型默认允许导入喵。
	if input.Importable != nil {
		existing.Importable = *input.Importable
	} else if existing.ID == 0 {
		existing.Importable = true
	}
	// 统计级别留空时按虚拟模型本身处理，与历史数据兼容喵。
	statsLevel := model.VirtualModelStatsLevel(strings.TrimSpace(input.StatsLevel))
	if statsLevel == "" {
		statsLevel = model.VirtualModelStatsVirtual
	}
	existing.StatsLevel = statsLevel
	// 用户级 RPM 上限：省略时保持既有值；显式提交时按 0~上限归一化，负数与超上限一律按 0 与上限截断喵。
	if input.UserRPMLimit != nil {
		existing.UserRPMLimit = normalizeGlobalVirtualModelRPMLimit(*input.UserRPMLimit)
	}
	// 模型级 RPM 上限：与用户级同样处理，保证未提交字段不会把已有配置清零喵。
	if input.ModelRPMLimit != nil {
		existing.ModelRPMLimit = normalizeGlobalVirtualModelRPMLimit(*input.ModelRPMLimit)
	}
	// 喵~防御：总超时与循环轮数为零时回落到安全默认值，避免请求零超时立即失败喵。
	if existing.TotalTimeoutSeconds == 0 {
		existing.TotalTimeoutSeconds = 120
	}
	if existing.MaxLoopRounds == 0 {
		existing.MaxLoopRounds = 1
	}
	if existing.Version == 0 {
		existing.Version = 1
	}
	if existing.CreatedTime == 0 {
		existing.CreatedTime = common.GetTimestamp()
	}
	existing.UpdatedTime = common.GetTimestamp()
	// 喵~防御：更新必须推进版本号，使后续过期写入命中乐观锁冲突喵。
	if existing.ID > 0 {
		existing.Version++
	}
	return model.ValidateVirtualModelConfiguration(existing)
}

// GetGlobalVirtualModels 返回全部系统级全局虚拟模型喵。
func GetGlobalVirtualModels(c *gin.Context) {
	virtualModels, queryError := model.GetGlobalVirtualModels()
	// 喵~防御：查询失败返回错误，避免把空列表伪装成"没有全局模型"喵。
	if queryError != nil {
		common.ApiError(c, queryError)
		return
	}
	responses := make([]*virtualModelResponse, 0, len(virtualModels))
	for index := range virtualModels {
		response, responseError := buildVirtualModelResponse(&virtualModels[index])
		// 喵~防御：单个模型组装失败时整体返回错误，避免返回半截列表喵。
		if responseError != nil {
			common.ApiError(c, responseError)
			return
		}
		responses = append(responses, response)
	}
	common.ApiSuccess(c, responses)
}

// GetGlobalVirtualModel 返回单个系统级全局虚拟模型喵。
func GetGlobalVirtualModel(c *gin.Context) {
	modelID, ok := parseVirtualModelID(c)
	if !ok {
		return
	}
	virtualModel, queryError := model.GetGlobalVirtualModelByID(modelID)
	// 喵~防御：不存在、属于个人或查询失败统一返回资源不存在，避免管理员枚举他人模型喵。
	if queryError != nil || virtualModel == nil {
		virtualModelNotFound(c)
		return
	}
	response, responseError := buildVirtualModelResponse(virtualModel)
	if responseError != nil {
		common.ApiError(c, responseError)
		return
	}
	common.ApiSuccess(c, response)
}

// CreateGlobalVirtualModel 创建系统级全局虚拟模型，名称必须全站唯一喵。
func CreateGlobalVirtualModel(c *gin.Context) {
	var input globalVirtualModelInput
	if bindError := c.ShouldBindJSON(&input); bindError != nil {
		common.ApiError(c, bindError)
		return
	}
	virtualModel := &model.VirtualModel{}
	if applyError := applyGlobalVirtualModelInput(input, virtualModel); applyError != nil {
		common.ApiError(c, applyError)
		return
	}
	// 喵~防御：全局模型名称必须全站唯一，撞上任何个人模型都要拒绝，保证调用名指向唯一模型喵。
	nameTaken, nameTakenError := model.IsVirtualModelNameTaken(virtualModel.NormalizedName, 0)
	// 喵~防御：占用查询失败必须拒绝创建，避免数据库故障时写出重名模型喵。
	if nameTakenError != nil {
		common.ApiError(c, nameTakenError)
		return
	}
	if nameTaken {
		writeVirtualModelNameConflict(c)
		return
	}
	if createError := model.DB.Create(virtualModel).Error; createError != nil {
		// 喵~防御：并发创建可能刚好绕过预检，这里按唯一索引报错兜底成同一个受控提示喵。
		if isVirtualModelNameConflictError(createError) {
			writeVirtualModelNameConflict(c)
			return
		}
		common.ApiError(c, createError)
		return
	}
	// 喵~防御：编号可能被数据库复用，创建后清一次快照缓存，避免把旧模型的快照发给新模型喵。
	model.InvalidateVirtualModelExecutionSnapshot(virtualModel.ID)
	response, responseError := buildVirtualModelResponse(virtualModel)
	if responseError != nil {
		common.ApiError(c, responseError)
		return
	}
	common.ApiSuccess(c, response)
}

// UpdateGlobalVirtualModel 更新系统级全局虚拟模型的主配置喵。
func UpdateGlobalVirtualModel(c *gin.Context) {
	modelID, ok := parseVirtualModelID(c)
	if !ok {
		return
	}
	virtualModel, queryError := model.GetGlobalVirtualModelByID(modelID)
	// 喵~防御：不存在、属于个人或查询失败统一返回资源不存在喵。
	if queryError != nil || virtualModel == nil {
		virtualModelNotFound(c)
		return
	}
	var input globalVirtualModelInput
	if bindError := c.ShouldBindJSON(&input); bindError != nil {
		common.ApiError(c, bindError)
		return
	}
	// 喵~防御：在覆盖输入字段前保存数据库版本，避免乐观锁条件被请求体篡改喵。
	existingVersion := virtualModel.Version
	// 喵~防御：所有更新都必须携带读取版本，避免缺失版本的旧客户端无意覆盖新配置喵。
	if input.Version <= 0 {
		common.ApiError(c, errors.New("虚拟模型版本无效"))
		return
	}
	if input.Version != existingVersion {
		c.JSON(http.StatusConflict, gin.H{"success": false, "code": "virtual_model_version_conflict", "message": "虚拟模型已被其他请求修改"})
		return
	}
	if applyError := applyGlobalVirtualModelInput(input, virtualModel); applyError != nil {
		common.ApiError(c, applyError)
		return
	}
	// 喵~防御：改名后必须重新校验全站唯一，排除自身后仍被占用则拒绝喵。
	nameTaken, nameTakenError := model.IsVirtualModelNameTaken(virtualModel.NormalizedName, virtualModel.ID)
	if nameTakenError != nil {
		common.ApiError(c, nameTakenError)
		return
	}
	if nameTaken {
		writeVirtualModelNameConflict(c)
		return
	}
	// 更新列覆盖全部全局配置；候选、规则与冻结不在本接口修改喵。
	updateResult := model.DB.Model(virtualModel).Where("id = ? AND owner_user_id = ? AND version = ?", modelID, model.GlobalVirtualModelOwnerID, existingVersion).
		Select("normalized_name", "display_name", "enabled", "loop_enabled", "total_timeout_seconds", "max_loop_rounds", "fake_stream_enabled", "stream_cut_action", "stream_cut_retries", "description", "icon", "alias", "square_visible", "square_groups", "pricing_mode", "input_price", "output_price", "cache_read_price", "cache_write_price", "per_call_price", "importable", "stats_level", "user_rpm_limit", "model_rpm_limit", "version", "updated_time").
		Updates(virtualModel)
	if updateResult.Error != nil {
		// 喵~防御：并发改名撞上唯一索引时同样换成可读的重名提示喵。
		if isVirtualModelNameConflictError(updateResult.Error) {
			writeVirtualModelNameConflict(c)
			return
		}
		common.ApiError(c, updateResult.Error)
		return
	}
	// 喵~防御：零行更新意味着并发请求已改变版本，不能把过期写入伪装成成功喵。
	if updateResult.RowsAffected != 1 {
		c.JSON(http.StatusConflict, gin.H{"success": false, "code": "virtual_model_version_conflict", "message": "虚拟模型已被其他请求修改"})
		return
	}
	response, responseError := buildVirtualModelResponse(virtualModel)
	if responseError != nil {
		common.ApiError(c, responseError)
		return
	}
	common.ApiSuccess(c, response)
}

// DeleteGlobalVirtualModel 删除系统级全局虚拟模型及其全部关联数据喵。
func DeleteGlobalVirtualModel(c *gin.Context) {
	modelID, ok := parseVirtualModelID(c)
	if !ok {
		return
	}
	virtualModel, queryError := model.GetGlobalVirtualModelByID(modelID)
	// 喵~防御：不存在、属于个人或查询失败统一返回资源不存在喵。
	if queryError != nil || virtualModel == nil {
		virtualModelNotFound(c)
		return
	}
	var input virtualModelDeleteInput
	if bindError := c.ShouldBindJSON(&input); bindError != nil {
		common.ApiError(c, bindError)
		return
	}
	// 喵~防御：删除也必须比对版本，避免一个过期页面撤销其他配置修改喵。
	if input.Version <= 0 {
		common.ApiError(c, errors.New("虚拟模型版本无效"))
		return
	}
	if input.Version != virtualModel.Version {
		c.JSON(http.StatusConflict, gin.H{"success": false, "code": "virtual_model_version_conflict", "message": "虚拟模型已被其他请求修改"})
		return
	}
	// 属主传系统级 0，操作人传管理员编号，审计因此能区分"删的是全局模型"与"谁删的"喵。
	if deleteError := model.DeleteVirtualModelByOwnerWithVersion(modelID, model.GlobalVirtualModelOwnerID, c.GetInt("id"), input.Version); deleteError != nil {
		if errors.Is(deleteError, gorm.ErrRecordNotFound) {
			virtualModelNotFound(c)
			return
		}
		if deleteError.Error() == "virtual_model_version_conflict" {
			c.JSON(http.StatusConflict, gin.H{"success": false, "code": "virtual_model_version_conflict", "message": "虚拟模型已被其他请求修改"})
			return
		}
		common.ApiError(c, deleteError)
		return
	}
	// 删除后必须清缓存，避免已删除的模型在 TTL 内继续被服务喵。
	model.InvalidateVirtualModelExecutionSnapshot(modelID)
	common.ApiSuccess(c, gin.H{"id": modelID})
}

// cloneGlobalVirtualModelCandidates 在事务内复制源模型的候选链、来源配置与候选级失败规则喵。
// 输入：事务连接、源模型编号与克隆体模型编号；输出：复制过程中的错误喵。
// 边界条件：自定义候选连同加密凭据一起复制，但引用用户上游条目的标记会被清空（全局模型不允许引用）喵。
func cloneGlobalVirtualModelCandidates(tx *gorm.DB, sourceModelID int, clonedModelID int) error {
	sourceCandidates := make([]model.VirtualModelCandidate, 0)
	// 按稳定顺序读取源候选，保证克隆体的候选顺序与源模型完全一致喵。
	if queryError := tx.Where("virtual_model_id = ?", sourceModelID).Order("stable_order asc, id asc").Find(&sourceCandidates).Error; queryError != nil {
		return queryError
	}
	for _, sourceCandidate := range sourceCandidates {
		clonedCandidate := model.VirtualModelCandidate{
			VirtualModelID:      clonedModelID,
			StableOrder:         sourceCandidate.StableOrder,
			SourceType:          sourceCandidate.SourceType,
			Enabled:             sourceCandidate.Enabled,
			MaxRetries:          sourceCandidate.MaxRetries,
			TimeoutSeconds:      sourceCandidate.TimeoutSeconds,
			HedgeThreshold:      sourceCandidate.HedgeThreshold,
			HedgeFreezeSeconds:  sourceCandidate.HedgeFreezeSeconds,
			AllowCrossGroupCall: sourceCandidate.AllowCrossGroupCall,
			MaskFields:          sourceCandidate.MaskFields,
			// 候选推理强度随克隆一起复制，保证克隆体的执行语义与源模型一致喵。
			ReasoningEffort: sourceCandidate.ReasoningEffort,
			Importable:      sourceCandidate.Importable,
			Version:         1,
			CreatedTime:     common.GetTimestamp(),
			UpdatedTime:     common.GetTimestamp(),
		}
		if createError := tx.Create(&clonedCandidate).Error; createError != nil {
			return createError
		}
		if sourceCandidate.SourceType == model.VirtualModelSourceInternal {
			sourceInternal := &model.VirtualModelInternalCandidate{}
			// 喵~防御：源候选缺少来源配置时视为数据损坏，整体回滚而不是复制出半截候选喵。
			if queryError := tx.Where("candidate_id = ?", sourceCandidate.ID).First(sourceInternal).Error; queryError != nil {
				return queryError
			}
			clonedInternal := &model.VirtualModelInternalCandidate{CandidateID: clonedCandidate.ID, GroupName: sourceInternal.GroupName, RealModelName: sourceInternal.RealModelName}
			if createError := tx.Create(clonedInternal).Error; createError != nil {
				return createError
			}
		} else if sourceCandidate.SourceType == model.VirtualModelSourceCustom {
			sourceCustom := &model.VirtualModelCustomCandidate{}
			// 喵~防御：源候选缺少来源配置时视为数据损坏，整体回滚而不是复制出没有凭据的候选喵。
			if queryError := tx.Where("candidate_id = ?", sourceCandidate.ID).First(sourceCustom).Error; queryError != nil {
				return queryError
			}
			// 加密凭据原样复制，管理员批量创建时不需要重新填写；上游引用标记清空，全局模型不允许引用用户上游喵。
			clonedCustom := &model.VirtualModelCustomCandidate{
				CandidateID:        clonedCandidate.ID,
				EncryptedBaseURL:   sourceCustom.EncryptedBaseURL,
				EncryptedAPIKey:    sourceCustom.EncryptedAPIKey,
				CredentialVersion:  sourceCustom.CredentialVersion,
				BaseURLSummary:     sourceCustom.BaseURLSummary,
				BaseURLFingerprint: sourceCustom.BaseURLFingerprint,
				APIKeyFingerprint:  sourceCustom.APIKeyFingerprint,
				RealModelName:      sourceCustom.RealModelName,
				AuthStyle:          sourceCustom.AuthStyle,
			}
			if createError := tx.Create(clonedCustom).Error; createError != nil {
				return createError
			}
		}
		sourceRules := make([]model.VirtualModelFailureRule, 0)
		// 候选级失败规则按原顺序复制，规则序号决定匹配优先级喵。
		if queryError := tx.Where("candidate_id = ?", sourceCandidate.ID).Order("rule_order asc, id asc").Find(&sourceRules).Error; queryError != nil {
			return queryError
		}
		for _, sourceRule := range sourceRules {
			clonedRule := sourceRule
			clonedRule.ID = 0
			clonedRule.CandidateID = clonedCandidate.ID
			if createError := tx.Create(&clonedRule).Error; createError != nil {
				return createError
			}
		}
	}
	return nil
}

// CloneGlobalVirtualModel 克隆一个全局虚拟模型，方便管理员批量创建喵。
// 克隆体默认不在广场显示；冻结、失败计数、手动冻结与审计日志都不复制喵。
func CloneGlobalVirtualModel(c *gin.Context) {
	modelID, ok := parseVirtualModelID(c)
	if !ok {
		return
	}
	var input globalVirtualModelCloneInput
	if bindError := c.ShouldBindJSON(&input); bindError != nil {
		common.ApiError(c, bindError)
		return
	}
	sourceModel, queryError := model.GetGlobalVirtualModelByID(modelID)
	// 喵~防御：源模型不存在、属于个人或查询失败统一返回资源不存在喵。
	if queryError != nil || sourceModel == nil {
		virtualModelNotFound(c)
		return
	}
	normalizedName, nameError := model.NormalizeVirtualModelName(input.NormalizedName)
	if nameError != nil {
		common.ApiError(c, nameError)
		return
	}
	// 展示名称留空时沿用源模型，管理员批量创建时可以只改资源名喵。
	displayName := strings.TrimSpace(input.DisplayName)
	if displayName == "" {
		displayName = sourceModel.DisplayName
	}
	// 喵~防御：克隆体名称同样必须全站唯一，避免与现有模型撞名喵。
	nameTaken, nameTakenError := model.IsVirtualModelNameTaken(normalizedName, 0)
	if nameTakenError != nil {
		common.ApiError(c, nameTakenError)
		return
	}
	if nameTaken {
		writeVirtualModelNameConflict(c)
		return
	}
	var clonedModelID int
	transactionError := model.DB.Transaction(func(tx *gorm.DB) error {
		clonedModel := *sourceModel
		clonedModel.ID = 0
		clonedModel.NormalizedName = normalizedName
		clonedModel.DisplayName = displayName
		// 克隆体默认不上架，管理员逐个确认后再开启显示开关喵。
		clonedModel.SquareVisible = false
		// 克隆体复制源模型的用户级与模型级 RPM 上限，保证批量创建的模型限流策略与源模型一致喵。
		clonedModel.UserRPMLimit = sourceModel.UserRPMLimit
		// 模型级 RPM 上限同样随克隆复制，管理员后续可按需单独调整喵。
		clonedModel.ModelRPMLimit = sourceModel.ModelRPMLimit
		clonedModel.Version = 1
		clonedModel.CreatedTime = common.GetTimestamp()
		clonedModel.UpdatedTime = common.GetTimestamp()
		clonedModel.DeletedAt = gorm.DeletedAt{}
		if createError := tx.Create(&clonedModel).Error; createError != nil {
			return createError
		}
		clonedModelID = clonedModel.ID
		if cloneError := cloneGlobalVirtualModelCandidates(tx, sourceModel.ID, clonedModel.ID); cloneError != nil {
			return cloneError
		}
		sourceGlobalRules := make([]model.VirtualModelGlobalFailureRule, 0)
		// 模型级全局兜底规则按原顺序复制，保证克隆体的失败决策与源模型一致喵。
		if rulesQueryError := tx.Where("virtual_model_id = ?", sourceModel.ID).Order("rule_order asc, id asc").Find(&sourceGlobalRules).Error; rulesQueryError != nil {
			return rulesQueryError
		}
		for _, sourceGlobalRule := range sourceGlobalRules {
			clonedGlobalRule := sourceGlobalRule
			clonedGlobalRule.ID = 0
			clonedGlobalRule.VirtualModelID = clonedModel.ID
			if createError := tx.Create(&clonedGlobalRule).Error; createError != nil {
				return createError
			}
		}
		// 审计只记录资源编号，不写入任何配置正文或凭据喵。
		return tx.Create(&model.VirtualModelAuditLog{VirtualModelID: clonedModel.ID, OwnerUserID: model.GlobalVirtualModelOwnerID, OperatorID: c.GetInt("id"), Action: "clone", SummaryDigest: fmt.Sprintf("source:%d", sourceModel.ID), CreatedTime: common.GetTimestamp()}).Error
	})
	if transactionError != nil {
		// 喵~防御：并发克隆撞上唯一索引时同样换成可读的重名提示喵。
		if isVirtualModelNameConflictError(transactionError) {
			writeVirtualModelNameConflict(c)
			return
		}
		common.ApiError(c, transactionError)
		return
	}
	// 喵~防御：编号可能被数据库复用，克隆后清一次快照缓存喵。
	model.InvalidateVirtualModelExecutionSnapshot(clonedModelID)
	clonedModel, clonedQueryError := model.GetGlobalVirtualModelByID(clonedModelID)
	if clonedQueryError != nil {
		common.ApiError(c, clonedQueryError)
		return
	}
	response, responseError := buildVirtualModelResponse(clonedModel)
	if responseError != nil {
		common.ApiError(c, responseError)
		return
	}
	common.ApiSuccess(c, response)
}
