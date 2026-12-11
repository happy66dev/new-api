package console_setting

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeGroupAccessRulesFiltersUnknownGroups(t *testing.T) {
	previous := ratio_setting.GetGroupRatioCopy()
	t.Cleanup(func() {
		data, err := common.Marshal(previous)
		require.NoError(t, err)
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(string(data)))
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"free":1,"go":1}`))

	normalized, err := NormalizeGroupAccessRules(`[
		{"group":"missing","conditions":[{"type":"balance","min_quota":10}]},
		{"group":"free","logic":"OR","rules":[
			{"conditions":[{"type":"oauth","providers":[" GitHub ","github"]}]},
			{"logic":"and","conditions":[{"type":"github_days","days":90}]}
		]}
	]`)
	require.NoError(t, err)
	assert.JSONEq(t, `[{"group":"free","logic":"or","rules":[{"logic":"and","conditions":[{"type":"oauth","providers":["github"]}]},{"logic":"and","conditions":[{"type":"github_registration_days","days":90}]}]}]`, normalized)
}

func TestNormalizeGroupAccessRulesRejectsInvalidCondition(t *testing.T) {
	_, err := NormalizeGroupAccessRules(`[{"group":"default","conditions":[{"type":"unknown"}]}]`)
	assert.Error(t, err)
}

func TestNormalizeGroupAccessRulesSupportsSpendCondition(t *testing.T) {
	previous := ratio_setting.GetGroupRatioCopy()
	t.Cleanup(func() {
		data, err := common.Marshal(previous)
		require.NoError(t, err)
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(string(data)))
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1}`))
	normalized, err := NormalizeGroupAccessRules(`[{"group":"default","conditions":[{"type":"spend","min_spend":100}]}]`)
	require.NoError(t, err)
	assert.Contains(t, normalized, `"type":"spend"`)
}

func TestNormalizeModelSquareGroupCategoriesKeepsKnownGroups(t *testing.T) {
	// 先备份当前分组倍率表，测试结束后恢复，避免污染其他用例喵。
	previous := ratio_setting.GetGroupRatioCopy()
	t.Cleanup(func() {
		// 把备份的倍率表序列化回字符串喵。
		data, err := common.Marshal(previous)
		require.NoError(t, err)
		// 用备份数据还原全局倍率表，保证用例可重复运行喵。
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(string(data)))
	})
	// 准备两个已知分组，其中 claude-max 会被配置分类，gpt-plus 的分类为空会被丢弃喵。
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"claude-max":1,"gpt-plus":2}`))

	// 输入包含首尾空白、空分类以及不存在的分组，验证清洗行为喵。
	normalized, err := NormalizeModelSquareGroupCategories(`{" claude-max ":" Claude ","gpt-plus":"   ","missing":"GPT"}`)
	// 合法输入不应报错喵。
	require.NoError(t, err)
	// 只保留已知且分类非空的分组，并去掉名称首尾空白喵。
	assert.JSONEq(t, `{"claude-max":"Claude"}`, normalized)

	// 喵~防御：数组形式不是「分组->分类」对象，应当报错喵。
	_, err = NormalizeModelSquareGroupCategories(`["claude-max"]`)
	assert.Error(t, err)
	// 喵~防御：分类名超过 32 个字符时应当报错喵。
	_, err = NormalizeModelSquareGroupCategories(`{"claude-max":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`)
	assert.Error(t, err)
}

func TestNormalizeModelSquareVisibleGroupsPreservesDescriptions(t *testing.T) {
	previous := ratio_setting.GetGroupRatioCopy()
	t.Cleanup(func() {
		data, err := common.Marshal(previous)
		require.NoError(t, err)
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(string(data)))
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"hidden":2}`))

	normalized, err := NormalizeModelSquareVisibleGroups(`{"hidden":"line one\nline two","missing":"drop me"}`)
	require.NoError(t, err)
	assert.JSONEq(t, `{"hidden":"line one\nline two"}`, normalized)
}
