package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// globalVirtualModelSquareImportInput 描述从模型广场导入全局虚拟模型时提交的字段喵。
type globalVirtualModelSquareImportInput struct {
	// NormalizedName 是导入后在自己名下的资源名称，不得与全局模型重名喵。
	NormalizedName string `json:"normalized_name"`
	// DisplayName 是导入后的展示名称，留空时沿用全局模型的展示名称喵。
	DisplayName string `json:"display_name"`
}

// globalVirtualModelSquareImportSkip 描述导入时被跳过的候选及原因喵。
type globalVirtualModelSquareImportSkip struct {
	// Order 是候选在源模型链上的序号，从 1 起喵。
	Order int `json:"order"`
	// Source 是候选来源：internal / custom喵。
	Source string `json:"source"`
	// Reason 是稳定的跳过原因码，供前端按语言展示喵。
	Reason string `json:"reason"`
	// Message 是中性的中文说明喵。
	Message string `json:"message"`
}

// 全局虚拟模型导入的跳过原因码喵。
const (
	// globalVirtualModelImportSkipCustom 导入时丢弃自定义上游候选喵。
	globalVirtualModelImportSkipCustom = "custom_candidate_dropped"
	// globalVirtualModelImportSkipNotImportable 候选级导入开关关闭喵。
	globalVirtualModelImportSkipNotImportable = "candidate_not_importable"
	// globalVirtualModelImportSkipGroupNotConfigured 候选没有配置分组喵。
	globalVirtualModelImportSkipGroupNotConfigured = "group_not_configured"
	// globalVirtualModelImportSkipAutoGroup 候选使用了虚拟模型不支持的自动分组喵。
	globalVirtualModelImportSkipAutoGroup = "auto_group_not_supported"
	// globalVirtualModelImportSkipGroupNotAccessible 调用者没有该分组的访问权限喵。
	globalVirtualModelImportSkipGroupNotAccessible = "group_not_accessible"
	// globalVirtualModelImportSkipModelNotInGroup 该分组下当前没有这个模型的可用渠道喵。
	globalVirtualModelImportSkipModelNotInGroup = "model_not_available_in_group"
)

// ImportGlobalVirtualModelFromSquare 把全局虚拟模型复制一份到调用者名下喵。
// 导入只保留内部候选与全部失败规则：自定义候选一律丢弃，冻结、失败计数与绑定都不复制，新模型默认停用喵。
func ImportGlobalVirtualModelFromSquare(c *gin.Context) {
	virtualModelID, validModelID := parseVirtualModelID(c)
	if !validModelID {
		return
	}
	var input globalVirtualModelSquareImportInput
	if bindError := c.ShouldBindJSON(&input); bindError != nil {
		common.ApiError(c, bindError)
		return
	}
	virtualModel, visible := loadGlobalVirtualModelForSquare(c, virtualModelID)
	if !visible {
		virtualModelNotFound(c)
		return
	}
	// 喵~防御：模型级导入开关关闭时拒绝，避免把管理员明确禁止导入的模型复制出去喵。
	if !virtualModel.Importable {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "code": "virtual_model_import_disabled", "message": "该虚拟模型不允许导入"})
		return
	}
	normalizedName, nameError := model.NormalizeVirtualModelName(input.NormalizedName)
	if nameError != nil {
		common.ApiError(c, nameError)
		return
	}
	displayName := strings.TrimSpace(input.DisplayName)
	if displayName == "" {
		displayName = virtualModel.DisplayName
	}
	// 喵~防御：展示名称为空或超长时拒绝，避免导入出无法在控制台展示的模型喵。
	if displayName == "" || len([]rune(displayName)) > 128 {
		common.ApiError(c, errors.New("虚拟模型显示名称无效"))
		return
	}
	callerUserID := c.GetInt("id")
	// 喵~防御：导入后的名字不得与全局虚拟模型重名，保证 virtual/<名字> 始终指向唯一模型喵。
	globalNameTaken, globalNameError := model.IsGlobalVirtualModelNameTaken(normalizedName, 0)
	if globalNameError != nil {
		common.ApiError(c, globalNameError)
		return
	}
	if globalNameTaken {
		writeVirtualModelNameConflict(c)
		return
	}
	// 喵~防御：导入后的名字在自己名下也不得重复，否则唯一索引会直接报错喵。
	existingModel, existingError := model.GetVirtualModelByOwnerName(callerUserID, normalizedName)
	if existingError == nil && existingModel != nil {
		writeVirtualModelNameConflict(c)
		return
	}

	// 读取源模型的全部候选与来源配置，导入时逐个判定能否导入喵。
	sourceCandidates := make([]model.VirtualModelCandidate, 0)
	if queryError := model.DB.Where("virtual_model_id = ?", virtualModel.ID).Order("stable_order asc, id asc").Find(&sourceCandidates).Error; queryError != nil {
		common.ApiError(c, queryError)
		return
	}
	groupAccess := service.GetRequestUserGroupAccess(c)
	// 主人注意：这里按不同分组各查一次可用模型，分组数上限就是候选数量上限 32，
	// 复杂度是 O(不同分组数) 次查询而不是 O(候选数)喵。
	enabledModelsByGroup := make(map[string]map[string]bool)
	skippedCandidates := make([]globalVirtualModelSquareImportSkip, 0)
	importableCandidates := make([]model.VirtualModelCandidate, 0)
	internalCandidatesByID := make(map[int]model.VirtualModelInternalCandidate, len(sourceCandidates))
	for candidateIndex, sourceCandidate := range sourceCandidates {
		candidateOrder := candidateIndex + 1
		// 自定义候选一律丢弃：导入方没有管理员的上游凭据，复制过去也无法执行喵。
		if sourceCandidate.SourceType != model.VirtualModelSourceInternal {
			skippedCandidates = append(skippedCandidates, globalVirtualModelSquareImportSkip{Order: candidateOrder, Source: string(sourceCandidate.SourceType), Reason: globalVirtualModelImportSkipCustom, Message: "自定义上游候选不随导入复制"})
			continue
		}
		// 候选级导入开关关闭时跳过喵。
		if !sourceCandidate.Importable {
			skippedCandidates = append(skippedCandidates, globalVirtualModelSquareImportSkip{Order: candidateOrder, Source: string(sourceCandidate.SourceType), Reason: globalVirtualModelImportSkipNotImportable, Message: "该候选不允许导入"})
			continue
		}
		var internalCandidate model.VirtualModelInternalCandidate
		// 喵~防御：来源配置缺失时按配置错误跳过，避免导入出没有分组与模型的空壳候选喵。
		if queryError := model.DB.Where("candidate_id = ?", sourceCandidate.ID).First(&internalCandidate).Error; queryError != nil {
			skippedCandidates = append(skippedCandidates, globalVirtualModelSquareImportSkip{Order: candidateOrder, Source: string(sourceCandidate.SourceType), Reason: globalVirtualModelImportSkipGroupNotConfigured, Message: "该候选没有配置分组"})
			continue
		}
		groupName := strings.TrimSpace(internalCandidate.GroupName)
		if groupName == "" {
			skippedCandidates = append(skippedCandidates, globalVirtualModelSquareImportSkip{Order: candidateOrder, Source: string(sourceCandidate.SourceType), Reason: globalVirtualModelImportSkipGroupNotConfigured, Message: "该候选没有配置分组"})
			continue
		}
		if groupName == "auto" {
			skippedCandidates = append(skippedCandidates, globalVirtualModelSquareImportSkip{Order: candidateOrder, Source: string(sourceCandidate.SourceType), Reason: globalVirtualModelImportSkipAutoGroup, Message: "该候选使用了自动分组，虚拟模型不支持自动分组"})
			continue
		}
		// 与运行时同一套判定：导入方可用分组里没有这个分组就跳过该候选喵。
		if !groupAccess.Allows(groupName) {
			skippedCandidates = append(skippedCandidates, globalVirtualModelSquareImportSkip{Order: candidateOrder, Source: string(sourceCandidate.SourceType), Reason: globalVirtualModelImportSkipGroupNotAccessible, Message: "你的账号没有分组「" + groupName + "」的访问权限"})
			continue
		}
		enabledModelSet, alreadyLoaded := enabledModelsByGroup[groupName]
		if !alreadyLoaded {
			enabledModelSet = make(map[string]bool)
			for _, enabledModelName := range service.GetGroupsEnabledModels([]string{groupName}, callerUserID) {
				enabledModelSet[enabledModelName] = true
			}
			enabledModelsByGroup[groupName] = enabledModelSet
		}
		// 该分组下没有这个模型的可用渠道时导入后必然调用失败，一并跳过喵。
		if !enabledModelSet[strings.TrimSpace(internalCandidate.RealModelName)] {
			skippedCandidates = append(skippedCandidates, globalVirtualModelSquareImportSkip{Order: candidateOrder, Source: string(sourceCandidate.SourceType), Reason: globalVirtualModelImportSkipModelNotInGroup, Message: "分组「" + groupName + "」下当前没有模型「" + strings.TrimSpace(internalCandidate.RealModelName) + "」的可用渠道"})
			continue
		}
		internalCandidatesByID[sourceCandidate.ID] = internalCandidate
		importableCandidates = append(importableCandidates, sourceCandidate)
	}
	// 喵~防御：没有任何可导入候选时拒绝导入，避免导入出一个空模型；跳过原因随响应返回便于用户排查喵。
	if len(importableCandidates) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "virtual_model_import_nothing_importable", "message": "该虚拟模型没有可导入的候选", "skipped_candidates": skippedCandidates})
		return
	}

	var importedModelID int
	transactionError := model.DB.Transaction(func(tx *gorm.DB) error {
		importedModel := &model.VirtualModel{
			OwnerUserID:         callerUserID,
			NormalizedName:      normalizedName,
			DisplayName:         displayName,
			Enabled:             false,
			LoopEnabled:         virtualModel.LoopEnabled,
			TotalTimeoutSeconds: virtualModel.TotalTimeoutSeconds,
			MaxLoopRounds:       virtualModel.MaxLoopRounds,
			FakeStreamEnabled:   virtualModel.FakeStreamEnabled,
			StreamCutAction:     virtualModel.StreamCutAction,
			StreamCutRetries:    virtualModel.StreamCutRetries,
			Version:             1,
			CreatedTime:         common.GetTimestamp(),
			UpdatedTime:         common.GetTimestamp(),
		}
		if createError := tx.Create(importedModel).Error; createError != nil {
			return createError
		}
		importedModelID = importedModel.ID
		for importedOrder, sourceCandidate := range importableCandidates {
			// 候选级全局设置（跨权限、脱敏、导入开关）属于全局模型语义，个人副本一律使用默认值喵。
			importedCandidate := &model.VirtualModelCandidate{
				VirtualModelID:     importedModel.ID,
				StableOrder:        importedOrder,
				SourceType:         model.VirtualModelSourceInternal,
				Enabled:            sourceCandidate.Enabled,
				MaxRetries:         sourceCandidate.MaxRetries,
				TimeoutSeconds:     sourceCandidate.TimeoutSeconds,
				HedgeThreshold:     sourceCandidate.HedgeThreshold,
				HedgeFreezeSeconds: sourceCandidate.HedgeFreezeSeconds,
				// 候选推理强度属于执行语义，导入时原样复制，保证导入副本的推理表现与广场一致喵。
				ReasoningEffort: sourceCandidate.ReasoningEffort,
				Importable:      true,
				Version:         1,
				CreatedTime:     common.GetTimestamp(),
				UpdatedTime:     common.GetTimestamp(),
			}
			if createError := tx.Create(importedCandidate).Error; createError != nil {
				return createError
			}
			sourceInternal := internalCandidatesByID[sourceCandidate.ID]
			if createError := tx.Create(&model.VirtualModelInternalCandidate{CandidateID: importedCandidate.ID, GroupName: strings.TrimSpace(sourceInternal.GroupName), RealModelName: strings.TrimSpace(sourceInternal.RealModelName)}).Error; createError != nil {
				return createError
			}
			// 候选级失败规则按原顺序复制，规则序号决定匹配优先级喵。
			sourceRules := make([]model.VirtualModelFailureRule, 0)
			if rulesQueryError := tx.Where("candidate_id = ?", sourceCandidate.ID).Order("rule_order asc, id asc").Find(&sourceRules).Error; rulesQueryError != nil {
				return rulesQueryError
			}
			for _, sourceRule := range sourceRules {
				importedRule := sourceRule
				importedRule.ID = 0
				importedRule.CandidateID = importedCandidate.ID
				if createError := tx.Create(&importedRule).Error; createError != nil {
					return createError
				}
			}
		}
		// 模型级全局兜底规则按原顺序复制喵。
		sourceGlobalRules := make([]model.VirtualModelGlobalFailureRule, 0)
		if globalRulesQueryError := tx.Where("virtual_model_id = ?", virtualModel.ID).Order("rule_order asc, id asc").Find(&sourceGlobalRules).Error; globalRulesQueryError != nil {
			return globalRulesQueryError
		}
		for _, sourceGlobalRule := range sourceGlobalRules {
			importedGlobalRule := sourceGlobalRule
			importedGlobalRule.ID = 0
			importedGlobalRule.VirtualModelID = importedModel.ID
			if createError := tx.Create(&importedGlobalRule).Error; createError != nil {
				return createError
			}
		}
		// 审计只记录资源编号，不写入任何配置正文喵。
		return tx.Create(&model.VirtualModelAuditLog{VirtualModelID: importedModel.ID, OwnerUserID: callerUserID, OperatorID: callerUserID, Action: "import_global", SummaryDigest: fmt.Sprintf("source:%d;candidates:%d", virtualModel.ID, len(importableCandidates)), CreatedTime: common.GetTimestamp()}).Error
	})
	if transactionError != nil {
		// 喵~防御：并发导入撞上唯一索引时换成可读的重名提示喵。
		if isVirtualModelNameConflictError(transactionError) {
			writeVirtualModelNameConflict(c)
			return
		}
		common.ApiError(c, transactionError)
		return
	}
	// 喵~防御：编号可能被数据库复用，导入后清一次快照缓存喵。
	model.InvalidateVirtualModelExecutionSnapshot(importedModelID)
	importedModel, importedQueryError := model.GetVirtualModelByOwnerName(callerUserID, normalizedName)
	if importedQueryError != nil {
		common.ApiError(c, importedQueryError)
		return
	}
	response, responseError := buildVirtualModelResponse(importedModel)
	if responseError != nil {
		common.ApiError(c, responseError)
		return
	}
	common.ApiSuccess(c, gin.H{
		"virtual_model":            response,
		"imported_candidate_count": len(importableCandidates),
		"skipped_candidates":       skippedCandidates,
	})
}
