package helper

import (
	"math"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// TestBuildVirtualModelFixedPricingExpressionPerCall 验证按次单价优先于按量价格喵。
func TestBuildVirtualModelFixedPricingExpressionPerCall(t *testing.T) {
	// 同时给出按次单价与按量价时必须只按次计费，与现有计费方式口径一致喵。
	expression, buildError := buildVirtualModelFixedPricingExpression(&relaycommon.VirtualModelFixedPricing{
		InputPrice:   2.5,
		OutputPrice:  10,
		PerCallPrice: 0.04,
	})
	require.NoError(t, buildError)
	require.Equal(t, `v1:tier("virtual_fixed", fixed(0.04))`, expression)
}

// TestBuildVirtualModelFixedPricingExpressionPerToken 验证按量定价生成真实美元价系数的表达式喵。
func TestBuildVirtualModelFixedPricingExpressionPerToken(t *testing.T) {
	// 输入价必填，输出价与缓存价按配置写入，未配置的缓存价不写入表达式喵。
	expression, buildError := buildVirtualModelFixedPricingExpression(&relaycommon.VirtualModelFixedPricing{
		InputPrice:      2.5,
		OutputPrice:     10,
		CacheReadPrice:  0.3,
		CacheWritePrice: 3.75,
	})
	require.NoError(t, buildError)
	require.Equal(t, `v1:tier("virtual_fixed", p * 2.5 + c * 10 + cr * 0.3 + cc * 3.75 + cc1h * 3.75)`, expression)

	// 只给输入价时表达式只有 p 项，输出与缓存 token 不会按零系数单独计价喵。
	inputOnlyExpression, inputOnlyError := buildVirtualModelFixedPricingExpression(&relaycommon.VirtualModelFixedPricing{InputPrice: 1.5})
	require.NoError(t, inputOnlyError)
	require.Equal(t, `v1:tier("virtual_fixed", p * 1.5)`, inputOnlyExpression)
}

// TestBuildVirtualModelFixedPricingExpressionRejectsInvalidInput 验证缺少价格与空快照时拒绝生成表达式喵。
func TestBuildVirtualModelFixedPricingExpressionRejectsInvalidInput(t *testing.T) {
	// 空快照必须拒绝，避免写出空表达式喵。
	_, nilError := buildVirtualModelFixedPricingExpression(nil)
	require.Error(t, nilError)
	// 按量计费没有输入价时必须拒绝，避免请求算出零价喵。
	_, missingInputError := buildVirtualModelFixedPricingExpression(&relaycommon.VirtualModelFixedPricing{OutputPrice: 10})
	require.Error(t, missingInputError)
	// 全部为零同样必须拒绝喵。
	_, allZeroError := buildVirtualModelFixedPricingExpression(&relaycommon.VirtualModelFixedPricing{})
	require.Error(t, allZeroError)
}

// TestFormatVirtualModelPriceCoefficient 验证价格系数格式化对异常数值回退为零喵。
func TestFormatVirtualModelPriceCoefficient(t *testing.T) {
	// 正常价格必须格式化为不含指数的十进制字面量喵。
	require.Equal(t, "2.5", formatVirtualModelPriceCoefficient(2.5))
	require.Equal(t, "0.0001", formatVirtualModelPriceCoefficient(0.0001))
	// NaN、无穷与非正数一律回退为 0，避免生成无法编译或算出异常额度的表达式喵。
	require.Equal(t, "0", formatVirtualModelPriceCoefficient(math.NaN()))
	require.Equal(t, "0", formatVirtualModelPriceCoefficient(math.Inf(1)))
	require.Equal(t, "0", formatVirtualModelPriceCoefficient(math.Inf(-1)))
	require.Equal(t, "0", formatVirtualModelPriceCoefficient(0))
	require.Equal(t, "0", formatVirtualModelPriceCoefficient(-1))
}

// TestVirtualModelFixedPricingExpressionComputesExpectedCost 验证生成的表达式能按真实美元价算出费用喵。
func TestVirtualModelFixedPricingExpressionComputesExpectedCost(t *testing.T) {
	// 按量：100 万输入 token × 2.5 美元 + 10 万输出 token × 10 美元 = 3.5 美元，对应 1,750,000 quota喵。
	perTokenExpression, perTokenError := buildVirtualModelFixedPricingExpression(&relaycommon.VirtualModelFixedPricing{InputPrice: 2.5, OutputPrice: 10})
	require.NoError(t, perTokenError)
	perTokenCost, perTokenTrace, perTokenRunError := billingexpr.RunExprWithRequest(perTokenExpression, billingexpr.TokenParams{
		P:   1_000_000,
		C:   100_000,
		Len: 1_000_000,
	}, billingexpr.RequestInput{})
	require.NoError(t, perTokenRunError)
	require.InDelta(t, 3_500_000, perTokenCost, 0.001)
	require.Equal(t, billingexpr.BillingUnitToken, perTokenTrace.BillingUnit)

	// 按次：固定 0.04 美元，折算为 20,000 quota，且计费单位必须标记为按次喵。
	perCallExpression, perCallError := buildVirtualModelFixedPricingExpression(&relaycommon.VirtualModelFixedPricing{PerCallPrice: 0.04})
	require.NoError(t, perCallError)
	perCallCost, perCallTrace, perCallRunError := billingexpr.RunExprWithRequest(perCallExpression, billingexpr.TokenParams{
		P:   1_000_000,
		C:   100_000,
		Len: 1_000_000,
	}, billingexpr.RequestInput{})
	require.NoError(t, perCallRunError)
	require.InDelta(t, 40_000, perCallCost, 0.001)
	require.Equal(t, billingexpr.BillingUnitRequest, perCallTrace.BillingUnit)
}

// TestModelPriceHelperUsesVirtualModelFixedPricing 验证取价入口在独立定价下忽略候选价格并乘调用者分组倍率喵。
func TestModelPriceHelperUsesVirtualModelFixedPricing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(ctx, constant.ContextKeyVirtualModelFixedPricing, &relaycommon.VirtualModelFixedPricing{
		InputPrice:  2.5,
		OutputPrice: 10,
	})
	// 调用者属于 vip 分组，候选把使用分组改写成 edit_this（该组合存在 0.9 的特殊倍率）喵。
	relayInfo := &relaycommon.RelayInfo{UserId: 7, UserGroup: "vip", UsingGroup: "edit_this", OriginModelName: "gpt-4o"}
	priceData, priceError := ModelPriceHelper(ctx, relayInfo, 1000, &types.TokenCountMeta{})
	require.NoError(t, priceError)
	// 审计字段必须标记独立定价来源喵。
	require.Equal(t, "virtual_fixed", priceData.PricingGroupOverride)
	// 分组倍率必须取调用者自己的用户分组倍率，而不是候选分组的特殊倍率喵。
	require.Equal(t, ratio_setting.GetGroupRatio("vip"), priceData.GroupRatioInfo.GroupRatio)
	specialRatio, hasSpecialRatio := ratio_setting.GetGroupGroupRatio("vip", "edit_this")
	require.True(t, hasSpecialRatio)
	require.NotEqual(t, specialRatio, priceData.GroupRatioInfo.GroupRatio)
	// 必须写入阶梯结算快照，结算侧才能按同一份表达式与倍率算实际额度喵。
	require.NotNil(t, relayInfo.TieredBillingSnapshot)
	require.Contains(t, relayInfo.TieredBillingSnapshot.ExprString, "virtual_fixed")
	require.Greater(t, priceData.QuotaToPreConsume, 0)
}

// TestModelPriceHelperWithoutFixedPricingKeepsCandidatePricing 验证没有独立定价上下文时取价行为不变喵。
func TestModelPriceHelperWithoutFixedPricingKeepsCandidatePricing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	relayInfo := &relaycommon.RelayInfo{UserId: 7, UserGroup: "default", UsingGroup: "default", OriginModelName: "gpt-4o"}
	// 允许未定价模型，避免这个用例依赖内置价格表喵。
	relayInfo.UserSetting.AcceptUnsetRatioModel = true
	priceData, priceError := ModelPriceHelper(ctx, relayInfo, 1000, &types.TokenCountMeta{})
	require.NoError(t, priceError)
	// 普通取价不会写入独立定价标记，也不会生成阶梯快照喵。
	require.NotEqual(t, "virtual_fixed", priceData.PricingGroupOverride)
	require.Nil(t, relayInfo.TieredBillingSnapshot)
}
