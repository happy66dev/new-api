package middleware

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

// globalVirtualModelRateLimitWindowSeconds 是全局虚拟模型 RPM 限流的固定窗口长度，单位：秒喵。
// 与需求约定的「每分钟」口径一致；固定窗口在窗口边界允许短时双倍突发，与既有全站限流行为保持一致喵。
const globalVirtualModelRateLimitWindowSeconds int64 = 60

// virtualModelModelRateLimitRedisKeyPrefix 是模型级（所有调用者共享）限流键的 Redis 前缀喵。
// 刻意使用 rateLimit:v3 新命名空间，避开既有 rateLimit:v2 与 rateLimit:MRRLS 键，互不覆盖喵。
const virtualModelModelRateLimitRedisKeyPrefix = "rateLimit:v3:vm-model"

// virtualModelUserRateLimitRedisKeyPrefix 是用户级（按调用者隔离）限流键的 Redis 前缀喵。
// 同样落在 rateLimit:v3 命名空间，保证与模型级键、既有键都不会碰撞喵。
const virtualModelUserRateLimitRedisKeyPrefix = "rateLimit:v3:vm-user"

// virtualModelModelRateLimitMemoryMark 是模型级限流在内存限流器里的键前缀喵。
const virtualModelModelRateLimitMemoryMark = "VM-M"

// virtualModelUserRateLimitMemoryMark 是用户级限流在内存限流器里的键前缀喵。
const virtualModelUserRateLimitMemoryMark = "VM-U"

// enforceGlobalVirtualModelRateLimit 在全局虚拟模型首个候选激活前做叠加式 RPM 限流检查喵。
// 输入：Gin 上下文与已解析出的虚拟模型实体；输出：true 表示放行，false 表示已写出响应并中止请求喵。
// 边界条件：个人虚拟模型、两个上限都为 0、调用者编号缺失时都不做用户级检查；
// 检查顺序为先模型级（全局共享）再用户级，模型级超限时不消耗用户级额度喵。
// 一次请求只在这里计一次，候选重试与回环不会重复计数，因为本函数只在请求进入虚拟层时调用一次喵。
func enforceGlobalVirtualModelRateLimit(c *gin.Context, virtualModel *model.VirtualModel) bool {
	// 喵~防御：上下文为空时无法安全写响应，直接判为已中止，避免调用方继续执行喵。
	if c == nil {
		return false
	}
	// 喵~防御：模型为空或不是全局虚拟模型时一律放行，个人虚拟模型不受这两个上限约束喵。
	if virtualModel == nil || !virtualModel.IsGlobalVirtualModel() {
		return true
	}
	// 两个上限都为 0 表示管理员没有配置任何限制，直接放行，不触碰 Redis 与内存限流器喵。
	if virtualModel.UserRPMLimit <= 0 && virtualModel.ModelRPMLimit <= 0 {
		return true
	}
	// 先做模型级检查：该额度由全部调用者共享，超限时不能让请求继续消耗用户级额度喵。
	if virtualModel.ModelRPMLimit > 0 {
		allowed, retryAfterSeconds, checkFailed := takeGlobalVirtualModelRateLimitSlot(
			c,
			virtualModelModelRateLimitRedisKeyPrefix+":"+strconv.Itoa(virtualModel.ID),
			virtualModelModelRateLimitMemoryMark+":"+strconv.Itoa(virtualModel.ID),
			virtualModel.ModelRPMLimit,
		)
		// 喵~防御：Redis 故障时下层已写出 500 并中止，这里直接停止候选激活，绝不能再叠加写一次 429 喵。
		if checkFailed {
			return false
		}
		// 喵~防御：超限时写出 429 并停止候选激活，不产生候选尝试记录喵。
		if !allowed {
			writeGlobalVirtualModelRateLimited(c, virtualModel.ModelRPMLimit, retryAfterSeconds)
			return false
		}
	}
	// 再做用户级检查：按「虚拟模型 + 调用者」独立计数，A 用户超限不影响 B 用户喵。
	if virtualModel.UserRPMLimit > 0 {
		callerUserID := c.GetInt("id")
		// 喵~防御：鉴权后理论上不会为 0，真为 0 时跳过用户级检查，避免所有匿名调用挤进同一个桶喵。
		if callerUserID > 0 {
			allowed, retryAfterSeconds, checkFailed := takeGlobalVirtualModelRateLimitSlot(
				c,
				virtualModelUserRateLimitRedisKeyPrefix+":"+strconv.Itoa(virtualModel.ID)+":"+strconv.Itoa(callerUserID),
				virtualModelUserRateLimitMemoryMark+":"+strconv.Itoa(virtualModel.ID)+":"+strconv.Itoa(callerUserID),
				virtualModel.UserRPMLimit,
			)
			// 喵~防御：Redis 故障时下层已写出 500 并中止，这里直接停止候选激活，不得再叠加写 429 喵。
			if checkFailed {
				return false
			}
			// 喵~防御：用户级超限同样立即停止候选激活，不再执行任何上游尝试喵。
			if !allowed {
				writeGlobalVirtualModelRateLimited(c, virtualModel.UserRPMLimit, retryAfterSeconds)
				return false
			}
		}
	}
	return true
}

// takeGlobalVirtualModelRateLimitSlot 在固定窗口里占用一个限流额度喵。
// 输入：Gin 上下文、Redis 键、内存限流器键与本次上限；输出：是否放行、超限时需要提示的重试秒数，以及检查本身是否失败喵。
// 边界条件：Redis 调用报错时与既有全站限流一致——记录错误并写 500 中止，绝不降级放行；
// 此时第三个返回值为 true，调用方不得再写任何响应喵。
func takeGlobalVirtualModelRateLimitSlot(c *gin.Context, redisKey string, memoryKey string, limit int) (bool, int64, bool) {
	// Redis 可用时走原子 Lua 固定窗口，保证多实例部署下计数一致喵。
	if common.RedisEnabled {
		allowed, _, ttlSeconds, takeError := redisFixedWindowTake(c.Request.Context(), redisKey, limit, globalVirtualModelRateLimitWindowSeconds)
		// 喵~防御：Redis 报错时按既有全站限流口径返回 500 并中止，避免限流失效后无限放量喵。
		if takeError != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("virtual model rate limit check failed (key=%s): %v", redisKey, takeError))
			c.Status(http.StatusInternalServerError)
			c.Abort()
			// 第三个返回值标记检查失败：响应已写出，调用方只需停止候选激活喵。
			return false, 0, true
		}
		return allowed, ttlSeconds, false
	}
	// 未启用 Redis 时回退到进程内限流器；该初始化可重复调用，与既有内存限流写法保持一致喵。
	inMemoryRateLimiter.Init(common.RateLimitKeyExpirationDuration)
	// 内存限流器无法回报窗口剩余时间，超限时用完整窗口长度作为保守的重试提示喵。
	if !inMemoryRateLimiter.Request(memoryKey, limit, globalVirtualModelRateLimitWindowSeconds) {
		return false, globalVirtualModelRateLimitWindowSeconds, false
	}
	return true, 0, false
}

// writeGlobalVirtualModelRateLimited 写出 429 与中性的多语言提示，并中止请求喵。
// 输入：Gin 上下文、被触发的上限值与重试秒数；输出：无（直接写响应）喵。
// 边界条件：刻意使用 virtual_model_rate_limited 错误码而不是 virtual_model_unavailable，
// 因为后者会触发 middleware/utils.go 里的虚拟模型整体失败日志喵。
func writeGlobalVirtualModelRateLimited(c *gin.Context, limit int, retryAfterSeconds int64) {
	// 喵~防御：只有正数重试秒数才写 Retry-After，避免下发 0 或负数让客户端立刻重试喵。
	if retryAfterSeconds > 0 {
		c.Header("Retry-After", strconv.FormatInt(retryAfterSeconds, 10))
	}
	// 面向最终用户的提示保持中性专业，模板变量只带被触发的每分钟上限值喵。
	abortWithOpenAiMessage(
		c,
		http.StatusTooManyRequests,
		i18n.T(c, i18n.MsgVirtualModelRateLimitReached, map[string]any{"Max": limit}),
		types.ErrorCode("virtual_model_rate_limited"),
	)
}
