package virtual_model_setting

import (
	"fmt"
	"strconv"
	"sync/atomic"
)

// 虚拟模型请求级上游尝试预算的系统设置项键名喵。
// 管理员在系统设置的「Virtual Models」分类里调整，用于在"配置乘积可达数千次"的重试链上设硬上限喵。
const VirtualModelUpstreamAttemptLimitOptionKey = "VirtualModelUpstreamAttemptLimit"

// 预算的默认值与上下界喵。
// 默认值与引入预算时的硬编码常量保持一致，保证升级后行为不变喵。
// 下界 1 表示至少允许一次上游尝试；上界防止管理员把预算配成近似于"取消上限"而重新引入重试风暴喵。
const (
	DefaultVirtualModelUpstreamAttemptLimit = 32
	MinVirtualModelUpstreamAttemptLimit     = 1
	MaxVirtualModelUpstreamAttemptLimit     = 10000
)

var upstreamAttemptLimit atomic.Int64

func init() {
	upstreamAttemptLimit.Store(DefaultVirtualModelUpstreamAttemptLimit)
}

// GetUpstreamAttemptLimit 返回当前生效的单请求上游尝试预算喵。
func GetUpstreamAttemptLimit() int {
	return int(upstreamAttemptLimit.Load())
}

// ValidateUpstreamAttemptLimit 校验管理员提交的预算值是否为合法十进制整数且落在闭区间内喵。
func ValidateUpstreamAttemptLimit(value string) error {
	attemptLimit, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("%s must be an integer", VirtualModelUpstreamAttemptLimitOptionKey)
	}
	if attemptLimit < MinVirtualModelUpstreamAttemptLimit || attemptLimit > MaxVirtualModelUpstreamAttemptLimit {
		return fmt.Errorf("%s must be between %d and %d", VirtualModelUpstreamAttemptLimitOptionKey, MinVirtualModelUpstreamAttemptLimit, MaxVirtualModelUpstreamAttemptLimit)
	}
	return nil
}

// UpdateUpstreamAttemptLimit 校验并写入新的预算值喵。
func UpdateUpstreamAttemptLimit(value string) error {
	if err := ValidateUpstreamAttemptLimit(value); err != nil {
		return err
	}
	attemptLimit, _ := strconv.Atoi(value)
	upstreamAttemptLimit.Store(int64(attemptLimit))
	return nil
}
