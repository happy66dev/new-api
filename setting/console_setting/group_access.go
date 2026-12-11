package console_setting

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

const (
	maxGroupAccessDays  = 36500 // 100 years; also keeps duration arithmetic bounded.
	maxGroupAccessQuota = math.MaxInt32
)

// GroupAccessCondition is one leaf in a group access expression.
// OAuth providers are matched by their stable slug (github, linuxdo, custom
// provider slug, and so on). Balance is expressed in quota units.
type GroupAccessCondition struct {
	Type      string   `json:"type"`
	Providers []string `json:"providers,omitempty"`
	Days      int      `json:"days,omitempty"`
	MinQuota  int      `json:"min_quota,omitempty"`
	MinSpend  int      `json:"min_spend,omitempty"`
}

// GroupAccessRule supports nested boolean expressions. A rule may contain
// conditions, child rules, or both; Logic controls how those children combine.
type GroupAccessRule struct {
	Group      string                 `json:"group,omitempty"`
	Logic      string                 `json:"logic,omitempty"`
	Conditions []GroupAccessCondition `json:"conditions,omitempty"`
	Rules      []GroupAccessRule      `json:"rules,omitempty"`
}

func normalizeLogic(logic string) (string, error) {
	logic = strings.ToLower(strings.TrimSpace(logic))
	if logic == "" {
		return "and", nil
	}
	if logic != "and" && logic != "or" {
		return "", fmt.Errorf("group access logic must be and or or")
	}
	return logic, nil
}

func normalizeCondition(condition GroupAccessCondition) (GroupAccessCondition, error) {
	condition.Type = strings.ToLower(strings.TrimSpace(condition.Type))
	switch condition.Type {
	case "oauth":
		seen := make(map[string]struct{}, len(condition.Providers))
		providers := make([]string, 0, len(condition.Providers))
		for _, provider := range condition.Providers {
			provider = strings.ToLower(strings.TrimSpace(provider))
			if provider == "" {
				continue
			}
			if _, exists := seen[provider]; exists {
				continue
			}
			seen[provider] = struct{}{}
			providers = append(providers, provider)
		}
		if len(providers) == 0 {
			return GroupAccessCondition{}, errors.New("oauth condition needs at least one provider")
		}
		condition.Providers = providers
	case "github_days", "github_registration_days":
		condition.Type = "github_registration_days"
		if condition.Days < 0 || condition.Days > maxGroupAccessDays {
			return GroupAccessCondition{}, fmt.Errorf("github registration days must be between 0 and %d", maxGroupAccessDays)
		}
	case "balance", "min_quota":
		condition.Type = "balance"
		if condition.MinQuota < 0 || condition.MinQuota > maxGroupAccessQuota {
			return GroupAccessCondition{}, fmt.Errorf("minimum balance must be between 0 and %d", maxGroupAccessQuota)
		}
	case "spend", "min_spend", "user_spend":
		condition.Type = "spend"
		if condition.MinSpend < 0 || condition.MinSpend > maxGroupAccessQuota {
			return GroupAccessCondition{}, fmt.Errorf("minimum spend must be between 0 and %d", maxGroupAccessQuota)
		}
	default:
		return GroupAccessCondition{}, fmt.Errorf("unsupported group access condition %q", condition.Type)
	}
	return condition, nil
}

func normalizeRule(rule GroupAccessRule, validGroups map[string]float64, isRoot bool) (GroupAccessRule, bool, error) {
	logic, err := normalizeLogic(rule.Logic)
	if err != nil {
		return GroupAccessRule{}, false, err
	}
	rule.Logic = logic
	rule.Group = strings.TrimSpace(rule.Group)
	if isRoot {
		if rule.Group == "" {
			return GroupAccessRule{}, false, errors.New("group access rule needs a group")
		}
		if _, exists := validGroups[rule.Group]; !exists {
			return GroupAccessRule{}, false, nil
		}
	}

	conditions := make([]GroupAccessCondition, 0, len(rule.Conditions))
	for _, condition := range rule.Conditions {
		normalized, conditionErr := normalizeCondition(condition)
		if conditionErr != nil {
			return GroupAccessRule{}, false, conditionErr
		}
		conditions = append(conditions, normalized)
	}
	rule.Conditions = conditions

	rules := make([]GroupAccessRule, 0, len(rule.Rules))
	for _, child := range rule.Rules {
		normalized, keep, childErr := normalizeRule(child, validGroups, false)
		if childErr != nil {
			return GroupAccessRule{}, false, childErr
		}
		if keep {
			rules = append(rules, normalized)
		}
	}
	rule.Rules = rules
	return rule, len(rule.Conditions) > 0 || len(rule.Rules) > 0, nil
}

// NormalizeGroupAccessRules validates the expression and drops rules for
// groups that no longer exist in GroupRatio before the option is persisted.
func NormalizeGroupAccessRules(value string) (string, error) {
	var rules []GroupAccessRule
	if err := common.UnmarshalJsonStr(value, &rules); err != nil {
		return "", err
	}
	validGroups := ratio_setting.GetGroupRatioCopy()
	normalized := make([]GroupAccessRule, 0, len(rules))
	for _, rule := range rules {
		clean, keep, err := normalizeRule(rule, validGroups, true)
		if err != nil {
			return "", err
		}
		if keep {
			normalized = append(normalized, clean)
		}
	}
	data, err := common.Marshal(normalized)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func GetGroupAccessRules() []GroupAccessRule {
	var rules []GroupAccessRule
	if err := common.UnmarshalJsonStr(consoleSetting.GroupAccessRules, &rules); err != nil {
		common.SysLog("failed to parse group access rules: " + err.Error())
		return nil
	}
	return rules
}

// IsCustomGroupAccessModeGlobal 读取全局分组管理模式喵。
// 只有显式配置为 custom 才启用"仅新分组管理"，空值、未知值一律按 legacy 处理，保证升级后行为不变喵。
func IsCustomGroupAccessModeGlobal() bool {
	return strings.TrimSpace(consoleSetting.GroupAccessMode) == "custom"
}

// GetModelSquareVisibleGroups returns only configured groups that still have
// a pricing ratio. This keeps deleted groups from leaking into the public plaza.
func GetModelSquareVisibleGroups() []string {
	groups, _, err := parseModelSquareVisibleGroups(consoleSetting.ModelSquareVisibleGroups)
	if err != nil {
		common.SysLog("failed to parse model square visible groups: " + err.Error())
		return nil
	}
	valid := ratio_setting.GetGroupRatioCopy()
	seen := make(map[string]struct{}, len(groups))
	result := make([]string, 0, len(groups))
	for _, group := range groups {
		group = strings.TrimSpace(group)
		if group == "" {
			continue
		}
		if _, exists := valid[group]; !exists {
			continue
		}
		if _, exists := seen[group]; exists {
			continue
		}
		seen[group] = struct{}{}
		result = append(result, group)
	}
	return result
}

// GetModelSquareVisibleGroupDescriptions returns descriptions carried by the
// object form of model_square_visible_groups. The legacy array form has no
// descriptions and remains fully supported.
func GetModelSquareVisibleGroupDescriptions() map[string]string {
	groups, descriptions, err := parseModelSquareVisibleGroups(consoleSetting.ModelSquareVisibleGroups)
	if err != nil {
		common.SysLog("failed to parse model square visible group descriptions: " + err.Error())
		return map[string]string{}
	}
	valid := ratio_setting.GetGroupRatioCopy()
	filtered := make(map[string]string, len(descriptions))
	for _, group := range groups {
		group = strings.TrimSpace(group)
		if _, exists := valid[group]; !exists {
			continue
		}
		if description, exists := descriptions[group]; exists {
			filtered[group] = description
		}
	}
	return filtered
}

func parseModelSquareVisibleGroups(value string) ([]string, map[string]string, error) {
	var raw any
	if err := common.UnmarshalJsonStr(value, &raw); err != nil {
		return nil, nil, err
	}
	groups := make([]string, 0)
	descriptions := make(map[string]string)
	switch parsed := raw.(type) {
	case []any:
		for _, item := range parsed {
			if group, ok := item.(string); ok {
				groups = append(groups, group)
			}
		}
	case map[string]any:
		for group, description := range parsed {
			groups = append(groups, group)
			if text, ok := description.(string); ok {
				descriptions[group] = text
			}
		}
	default:
		return nil, nil, fmt.Errorf("model square visible groups must be a JSON array or object")
	}
	return groups, descriptions, nil
}

// maxModelSquareGroupCategoryRunes 限制单个分组分类名的最大字符数（按 rune 计数，避免中文被截断）喵。
const maxModelSquareGroupCategoryRunes = 32

// parseModelSquareGroupCategories 解析「分组名 -> 分类名」的 JSON 对象喵。
// 输入：value 为控制台设置里保存的原始字符串，可能是空串、非法 JSON 或正常对象喵。
// 输出：清洗后的 map（分组名与分类名都去首尾空白），以及可能的错误喵。
// 边界：空串返回空 map 且不报错；非法 JSON 返回可读错误；分组名/分类名为空直接跳过；
// 分组在分组倍率表里不存在则跳过（保证已删除分组不会泄漏到广场）；分类名超长返回错误喵。
func parseModelSquareGroupCategories(value string) (map[string]string, error) {
	// 准备返回的分类映射表，默认空 map 保证调用方永远拿到可用值喵。
	categories := map[string]string{}
	// 喵~防御：空串或纯空白视为「未配置」，直接返回空 map，不当作 JSON 解析错误喵。
	if strings.TrimSpace(value) == "" {
		return categories, nil
	}
	// 声明原始 JSON 对象载体，键为分组名、值为分类名喵。
	var raw map[string]string
	// 喵~防御：解析失败时返回可读错误，避免脏配置导致后续逻辑拿到半截数据喵。
	if err := common.UnmarshalJsonStr(value, &raw); err != nil {
		// 喵~防御：本仓库没有 common.NewMessage，沿用同文件既有 fmt.Errorf 写法返回中性英文文案喵。
		return nil, fmt.Errorf("group categories must be a JSON object of group names to category names")
	}
	// 取出当前仍然存在的分组倍率表，用作「分组是否还存在」的判定依据喵。
	valid := ratio_setting.GetGroupRatioCopy()
	// 逐个清洗上游传进来的分组与分类名喵。
	for group, category := range raw {
		// 去掉分组名首尾空白，避免 " gpt-plus " 这种脏数据匹配不上倍率表喵。
		group = strings.TrimSpace(group)
		// 去掉分类名首尾空白，避免把纯空格当成有效分类名喵。
		category = strings.TrimSpace(category)
		// 喵~防御：分组名或分类名为空时跳过该条，属于无效配置喵。
		if group == "" || category == "" {
			continue
		}
		// 喵~防御：分组已从倍率表删除时跳过，避免广场出现不存在的分组喵。
		if _, exists := valid[group]; !exists {
			continue
		}
		// 喵~防御：分类名长度超过上限时报错，防止超长文案撑坏前端侧栏喵。
		if len([]rune(category)) > maxModelSquareGroupCategoryRunes {
			// 喵~防御：本仓库没有 common.NewMessage，用 fmt.Errorf 拼出同样的长度上限提示喵。
			return nil, fmt.Errorf("group category names are limited to %d characters", maxModelSquareGroupCategoryRunes)
		}
		// 记录该分组的分类名，同一分组重复出现时后写入的值覆盖先前值喵。
		categories[group] = category
	}
	// 返回清洗后的分类映射表喵。
	return categories, nil
}

// GetModelSquareGroupCategories 返回每个分组所属的广场分类，未配置分类的分组不会出现在结果里喵。
func GetModelSquareGroupCategories() map[string]string {
	// 用当前全局控制台设置里的原始字符串解析分类配置喵。
	categories, err := parseModelSquareGroupCategories(consoleSetting.ModelSquareGroupCategories)
	// 喵~防御：解析失败时记录日志并降级为空 map，保证定价接口仍能正常返回喵。
	if err != nil {
		common.SysLog("failed to parse model square group categories: " + err.Error())
		return map[string]string{}
	}
	// 返回解析成功的分类映射表喵。
	return categories
}

// NormalizeModelSquareGroupCategories 校验并规范化分类配置字符串，供保存选项前统一清洗喵。
// 注意：common.Marshal 对 map 按键名排序序列化，因此「改了又改回去」不会因为键顺序不同而重复保存喵。
func NormalizeModelSquareGroupCategories(value string) (string, error) {
	// 先解析清洗，得到只包含有效分组的分类映射喵。
	categories, err := parseModelSquareGroupCategories(value)
	// 喵~防御：解析失败直接向上抛出错误，由调用方决定如何提示喵。
	if err != nil {
		return "", err
	}
	// 把规范化后的映射重新序列化成字符串，键按字典序输出保证结果稳定喵。
	data, err := common.Marshal(categories)
	// 喵~防御：序列化理论上不会失败，仍显式处理以免返回空字符串造成脏配置喵。
	if err != nil {
		return "", err
	}
	// 返回规范化后的 JSON 字符串喵。
	return string(data), nil
}

func NormalizeModelSquareVisibleGroups(value string) (string, error) {
	groups, descriptions, err := parseModelSquareVisibleGroups(value)
	if err != nil {
		return "", err
	}
	valid := ratio_setting.GetGroupRatioCopy()
	seen := make(map[string]struct{}, len(groups))
	filtered := make([]string, 0, len(groups))
	for _, group := range groups {
		group = strings.TrimSpace(group)
		if group == "" {
			continue
		}
		if _, exists := valid[group]; !exists {
			continue
		}
		if _, exists := seen[group]; exists {
			continue
		}
		seen[group] = struct{}{}
		filtered = append(filtered, group)
	}
	var data []byte
	if len(descriptions) > 0 {
		filteredDescriptions := make(map[string]string, len(filtered))
		for _, group := range filtered {
			if description, ok := descriptions[group]; ok {
				filteredDescriptions[group] = description
			} else {
				filteredDescriptions[group] = ""
			}
		}
		data, err = common.Marshal(filteredDescriptions)
	} else {
		data, err = common.Marshal(filtered)
	}
	if err != nil {
		return "", err
	}
	return string(data), nil
}
