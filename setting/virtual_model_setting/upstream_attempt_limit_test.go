package virtual_model_setting

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestValidateUpstreamAttemptLimit 验证预算值的类型与区间校验喵。
func TestValidateUpstreamAttemptLimit(t *testing.T) {
	cases := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "default value", value: "32"},
		{name: "lower bound", value: "1"},
		{name: "upper bound", value: "10000"},
		{name: "zero rejected", value: "0", wantErr: true},
		{name: "negative rejected", value: "-1", wantErr: true},
		{name: "above upper bound rejected", value: "10001", wantErr: true},
		{name: "non numeric rejected", value: "abc", wantErr: true},
		{name: "empty rejected", value: "", wantErr: true},
		{name: "float rejected", value: "32.5", wantErr: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := ValidateUpstreamAttemptLimit(testCase.value)
			if testCase.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
		})
	}
}

// TestUpdateUpstreamAttemptLimitAppliesValue 验证更新后 Get 立即读到新值，非法值不改变现状喵。
func TestUpdateUpstreamAttemptLimitAppliesValue(t *testing.T) {
	previous := GetUpstreamAttemptLimit()
	t.Cleanup(func() { require.NoError(t, UpdateUpstreamAttemptLimit(strconv.Itoa(previous))) })

	require.NoError(t, UpdateUpstreamAttemptLimit("64"))
	assert.Equal(t, 64, GetUpstreamAttemptLimit())

	// 非法值必须被拒绝且不污染当前生效值喵。
	assert.Error(t, UpdateUpstreamAttemptLimit("0"))
	assert.Equal(t, 64, GetUpstreamAttemptLimit())
}

// TestDefaultUpstreamAttemptLimitMatchesLegacyConstant 验证默认值与引入预算时的硬编码常量一致，
// 保证升级后没有配置该项的部署行为不变喵。
func TestDefaultUpstreamAttemptLimitMatchesLegacyConstant(t *testing.T) {
	assert.Equal(t, 32, DefaultVirtualModelUpstreamAttemptLimit)
}
