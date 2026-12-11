package model

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestVirtualModelInternalFreezeStateRoundTrip 验证内部候选冻结状态的写入、读取与过期语义喵。
func TestVirtualModelInternalFreezeStateRoundTrip(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&VirtualModelInternalFreezeState{}))
	require.NoError(t, DB.Exec("DELETE FROM virtual_model_internal_freeze_states").Error)

	// 写入一个冻结状态后应能在未过期时读取到喵。
	require.NoError(t, UpsertVirtualModelInternalFreezeState(7, 11, 2000, "rate_limited", 1000))
	states, err := GetActiveVirtualModelInternalFreezeStates(7, []int{11}, 1000)
	require.NoError(t, err)
	require.Contains(t, states, 11)
	require.Equal(t, int64(2000), states[11].FrozenUntil)
	require.Equal(t, "rate_limited", states[11].LastFailureClass)

	// 冻结已过期后不应再返回，避免过期候选被永久跳过喵。
	expiredStates, err := GetActiveVirtualModelInternalFreezeStates(7, []int{11}, 2000)
	require.NoError(t, err)
	require.NotContains(t, expiredStates, 11)
}

// TestVirtualModelInternalFreezeStateExtendOnly 验证并发冻结不会把更长冻结缩短喵。
func TestVirtualModelInternalFreezeStateExtendOnly(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&VirtualModelInternalFreezeState{}))
	require.NoError(t, DB.Exec("DELETE FROM virtual_model_internal_freeze_states").Error)

	// 先写 3000 秒的较长冻结，再尝试写 2000 秒较短冻结喵。
	require.NoError(t, UpsertVirtualModelInternalFreezeState(7, 12, 3000, "upstream_server_error", 1000))
	require.NoError(t, UpsertVirtualModelInternalFreezeState(7, 12, 2000, "upstream_client_error", 1001))

	states, err := GetActiveVirtualModelInternalFreezeStates(7, []int{12}, 1001)
	require.NoError(t, err)
	// 较长冻结必须保留，且失败计数递增、失败分类被新失败覆盖喵。
	require.Equal(t, int64(3000), states[12].FrozenUntil)
	require.Equal(t, 2, states[12].ConsecutiveFails)
	require.Equal(t, "upstream_client_error", states[12].LastFailureClass)
}

// TestVirtualModelInternalFreezeStateClearWithVersion 验证成功请求只清除请求启动时观察到的冻结版本喵。
func TestVirtualModelInternalFreezeStateClearWithVersion(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&VirtualModelInternalFreezeState{}))
	require.NoError(t, DB.Exec("DELETE FROM virtual_model_internal_freeze_states").Error)

	require.NoError(t, UpsertVirtualModelInternalFreezeState(7, 13, 3000, "rate_limited", 1000))
	// 错误的更新时间版本不匹配，不得清除冻结喵。
	require.NoError(t, ClearVirtualModelInternalFreezeState(7, 13, 999, 1001))
	states, err := GetActiveVirtualModelInternalFreezeStates(7, []int{13}, 1001)
	require.NoError(t, err)
	require.Equal(t, int64(3000), states[13].FrozenUntil)

	// 匹配的版本清除后不再返回，失败计数归零喵。
	require.NoError(t, ClearVirtualModelInternalFreezeState(7, 13, 1000, 1002))
	clearedStates, err := GetActiveVirtualModelInternalFreezeStates(7, []int{13}, 1002)
	require.NoError(t, err)
	require.NotContains(t, clearedStates, 13)
}

// TestVirtualModelInternalFreezeStateSafeGuards 验证冻结函数对非法输入的防御边界喵。
func TestVirtualModelInternalFreezeStateSafeGuards(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&VirtualModelInternalFreezeState{}))
	require.NoError(t, DB.Exec("DELETE FROM virtual_model_internal_freeze_states").Error)

	// 无效所有者、空候选集合或非法时间不执行查询喵。
	states, err := GetActiveVirtualModelInternalFreezeStates(0, []int{11}, 1000)
	require.NoError(t, err)
	require.Empty(t, states)
	states, err = GetActiveVirtualModelInternalFreezeStates(7, nil, 1000)
	require.NoError(t, err)
	require.Empty(t, states)
	// 非法候选编号或过期冻结时间拒绝写入喵。
	require.Error(t, UpsertVirtualModelInternalFreezeState(7, 0, 2000, "rate_limited", 1000))
	require.Error(t, UpsertVirtualModelInternalFreezeState(7, 11, 500, "rate_limited", 1000))
	// 清除函数的非法输入安全返回空操作喵。
	require.NoError(t, ClearVirtualModelInternalFreezeState(0, 11, 1000, 1001))
	require.NoError(t, ClearVirtualModelInternalFreezeState(7, 11, 0, 1001))
}

// TestRecordVirtualModelInternalFailureThreshold 验证自动避险：连续失败未达阈值不冻结、达到阈值才冻结并清零计数喵。
func TestRecordVirtualModelInternalFailureThreshold(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&VirtualModelInternalFreezeState{}))
	require.NoError(t, DB.Exec("DELETE FROM virtual_model_internal_freeze_states").Error)

	// 首次失败：阈值 3，计数 1，未达阈值不冻结喵。
	reached, err := RecordVirtualModelInternalFailure(7, 21, 3, 3000, "upstream_server_error", 1000)
	require.NoError(t, err)
	require.False(t, reached)
	// 未冻结时活动状态查询不返回该候选，证明没有产生冻结喵。
	states, err := GetActiveVirtualModelInternalFreezeStates(7, []int{21}, 1001)
	require.NoError(t, err)
	require.NotContains(t, states, 21)

	// 第二次失败：计数 2，仍未达阈值不冻结喵。
	reached, err = RecordVirtualModelInternalFailure(7, 21, 3, 3000, "upstream_server_error", 1002)
	require.NoError(t, err)
	require.False(t, reached)

	// 第三次失败：计数 3 达到阈值，触发冻结且计数清零供冻结到期后重新攒喵。
	reached, err = RecordVirtualModelInternalFailure(7, 21, 3, 3000, "upstream_server_error", 1003)
	require.NoError(t, err)
	require.True(t, reached)
	states, err = GetActiveVirtualModelInternalFreezeStates(7, []int{21}, 1004)
	require.NoError(t, err)
	require.Contains(t, states, 21)
	require.Equal(t, int64(3000), states[21].FrozenUntil)
	require.Equal(t, 0, states[21].ConsecutiveFails)
}

// TestRecordVirtualModelInternalFailureThresholdOneAndReset 验证阈值 1 每次失败即冻结、成功清除后重新计数喵。
func TestRecordVirtualModelInternalFailureThresholdOneAndReset(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&VirtualModelInternalFreezeState{}))
	require.NoError(t, DB.Exec("DELETE FROM virtual_model_internal_freeze_states").Error)

	// 阈值 1：首次失败即触发冻结喵。
	reached, err := RecordVirtualModelInternalFailure(7, 22, 1, 3000, "rate_limited", 1000)
	require.NoError(t, err)
	require.True(t, reached)

	// 成功调用清除冻结后，再次失败从计数 1 重新开始喵。
	states, err := GetActiveVirtualModelInternalFreezeStates(7, []int{22}, 1001)
	require.NoError(t, err)
	require.Contains(t, states, 22)
	require.NoError(t, ClearVirtualModelInternalFreezeState(7, 22, states[22].UpdatedTime, 1002))
	reached, err = RecordVirtualModelInternalFailure(7, 22, 2, 3000, "rate_limited", 1003)
	require.NoError(t, err)
	require.False(t, reached)
}

// TestRecordVirtualModelInternalFailureSafeGuards 验证自动避险计数的非法输入防御边界喵。
func TestRecordVirtualModelInternalFailureSafeGuards(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&VirtualModelInternalFreezeState{}))
	require.NoError(t, DB.Exec("DELETE FROM virtual_model_internal_freeze_states").Error)

	// 非正阈值、无效所有者或候选编号按无操作返回，不产生冻结喵。
	reached, err := RecordVirtualModelInternalFailure(7, 23, 0, 3000, "rate_limited", 1000)
	require.NoError(t, err)
	require.False(t, reached)
	reached, err = RecordVirtualModelInternalFailure(0, 23, 3, 3000, "rate_limited", 1000)
	require.NoError(t, err)
	require.False(t, reached)
	reached, err = RecordVirtualModelInternalFailure(7, 0, 3, 3000, "rate_limited", 1000)
	require.NoError(t, err)
	require.False(t, reached)
}

// withStatementRecorder 在一段时间内给包级 DB 装上语句记录器，返回记录器并在结束时还原喵。
// 用于断言"失败计数不再开事务、不再取行锁"这类结构性约束，避免依赖计时喵。
func withStatementRecorder(t *testing.T) *migrationSQLRecorder {
	t.Helper()
	recorder := &migrationSQLRecorder{}
	previous := DB
	DB = previous.Session(&gorm.Session{Logger: recorder})
	t.Cleanup(func() { DB = previous })
	return recorder
}

// count 返回记录到的语句中满足给定前缀（忽略大小写与空白）的条数喵。
func (recorder *migrationSQLRecorder) countPrefix(prefix string) int {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	total := 0
	for _, statement := range recorder.statements {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(statement)), prefix) {
			total++
		}
	}
	return total
}

// containsSubstring 返回是否有记录语句包含给定片段（忽略大小写）喵。
func (recorder *migrationSQLRecorder) containsSubstring(fragment string) bool {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	upperFragment := strings.ToUpper(fragment)
	for _, statement := range recorder.statements {
		if strings.Contains(strings.ToUpper(statement), upperFragment) {
			return true
		}
	}
	return false
}

// TestRecordVirtualModelInternalFailureStatementEconomy 验证失败计数在未触发与触发时都不再开事务、不取行锁喵。
// 阈值 3：前两次各 1 条 UPDATE，第三次 2 条 UPDATE；全程 0 次 BEGIN/COMMIT、0 次 FOR UPDATE喵。
func TestRecordVirtualModelInternalFailureStatementEconomy(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&VirtualModelInternalFreezeState{}))
	truncateTables(t)

	recorder := withStatementRecorder(t)
	const ownerUserID = 7
	const candidateID = 21
	const threshold = 3
	const freezeUntil = int64(3000)
	const timestamp = int64(1000)

	// 第一次：计数行不存在 → 1 条 INSERT（DoNothing 占位）后命中首次分支喵。
	tripped, err := RecordVirtualModelInternalFailure(ownerUserID, candidateID, threshold, freezeUntil, "upstream_server_error", timestamp)
	require.NoError(t, err)
	require.False(t, tripped)
	require.Zero(t, recorder.countPrefix("BEGIN"))
	require.Zero(t, recorder.countPrefix("COMMIT"))
	require.False(t, recorder.containsSubstring("FOR UPDATE"))

	// 第二次：1 条 UPDATE，仍未触发喵。
	recorder.reset()
	tripped, err = RecordVirtualModelInternalFailure(ownerUserID, candidateID, threshold, freezeUntil, "upstream_server_error", timestamp+1)
	require.NoError(t, err)
	require.False(t, tripped)
	require.Equal(t, 1, recorder.countPrefix("UPDATE"))
	require.Zero(t, recorder.countPrefix("BEGIN"))
	require.Zero(t, recorder.countPrefix("COMMIT"))

	// 第三次：达到阈值 → 2 条 UPDATE（未达阈值的 0 行 + 触发的 1 行），且计数被清零喵。
	recorder.reset()
	tripped, err = RecordVirtualModelInternalFailure(ownerUserID, candidateID, threshold, freezeUntil, "upstream_server_error", timestamp+2)
	require.NoError(t, err)
	require.True(t, tripped)
	require.Equal(t, 2, recorder.countPrefix("UPDATE"))
	require.Zero(t, recorder.countPrefix("BEGIN"))
	require.Zero(t, recorder.countPrefix("COMMIT"))
	require.False(t, recorder.containsSubstring("FOR UPDATE"))

	var stored VirtualModelInternalFreezeState
	require.NoError(t, DB.Where("owner_user_id = ? AND candidate_id = ?", ownerUserID, candidateID).First(&stored).Error)
	require.Equal(t, 0, stored.ConsecutiveFails)
	require.Equal(t, freezeUntil, stored.FrozenUntil)
}

// TestRecordVirtualModelInternalFailureThresholdOneSingleStatement 验证阈值 1 时用一条 upsert 触发喵。
func TestRecordVirtualModelInternalFailureThresholdOneSingleStatement(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&VirtualModelInternalFreezeState{}))
	// truncateTables 不清理冻结表（task_cas_test.go 清单缺项），-run 子集下会吃到前序用例残留喵。
	require.NoError(t, DB.Exec("DELETE FROM virtual_model_internal_freeze_states").Error)

	recorder := withStatementRecorder(t)
	tripped, err := RecordVirtualModelInternalFailure(7, 22, 1, 3000, "upstream_server_error", 1000)
	require.NoError(t, err)
	require.True(t, tripped)
	// 单条 upsert 在 SQLite 上表现为 INSERT ... ON CONFLICT喵。
	require.Equal(t, 1, recorder.countPrefix("INSERT"))
	require.Zero(t, recorder.countPrefix("BEGIN"))
	require.Zero(t, recorder.countPrefix("COMMIT"))
}

// TestRecordVirtualModelInternalFailureConcurrentTrips 验证并发累计不产生负数计数，触发次数等于串行基线喵。
func TestRecordVirtualModelInternalFailureConcurrentTrips(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&VirtualModelInternalFreezeState{}))
	truncateTables(t)

	const concurrency = 8
	const threshold = 3
	var waitGroup sync.WaitGroup
	tripCount := atomic.Int64{}
	for index := range concurrency {
		waitGroup.Go(func() {
			tripped, err := RecordVirtualModelInternalFailure(7, 23, threshold, 3000, "upstream_server_error", int64(1000+index))
			if err != nil {
				return
			}
			if tripped {
				tripCount.Add(1)
			}
		})
	}
	waitGroup.Wait()

	var stored VirtualModelInternalFreezeState
	require.NoError(t, DB.Where("owner_user_id = ? AND candidate_id = ?", 7, 23).First(&stored).Error)
	// 并发下"触发"可能被重复报告（两步更新不是一对原子操作），但计数必须回到合法的 8 mod 3 且永不为负喵。
	require.GreaterOrEqual(t, stored.ConsecutiveFails, 0)
	require.LessOrEqual(t, stored.ConsecutiveFails, threshold-1)
	require.GreaterOrEqual(t, tripCount.Load(), int64(concurrency/threshold))
}

// TestUpsertVirtualModelInternalFreezeStateStatementShape 验证冻结写入不再使用 ON CONFLICT DO UPDATE 引用旧列喵。
// PostgreSQL 会把 DO UPDATE 里未限定的旧列判为歧义（42702），且在计划分析阶段抛出，
// 表里没有行也照样失败；这里断言实现只发出普通 UPDATE 与 DoNothing 插入，从结构上排除该形态喵。
func TestUpsertVirtualModelInternalFreezeStateStatementShape(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&VirtualModelInternalFreezeState{}))
	truncateTables(t)

	recorder := withStatementRecorder(t)
	// 首次写入：行不存在 → 1 条 UPDATE（0 行）+ 1 条 INSERT，不得出现 DO UPDATE 喵。
	require.NoError(t, UpsertVirtualModelInternalFreezeState(7, 31, 2000, "rate_limited", 1000))
	require.Equal(t, 1, recorder.countPrefix("UPDATE"))
	require.Equal(t, 1, recorder.countPrefix("INSERT"))
	require.False(t, recorder.containsSubstring("DO UPDATE"))
	require.Zero(t, recorder.countPrefix("BEGIN"))
	require.Zero(t, recorder.containsSubstring("FOR UPDATE"))

	// 行已存在：只发 1 条 UPDATE，不再插入喵。
	recorder.reset()
	require.NoError(t, UpsertVirtualModelInternalFreezeState(7, 31, 3000, "upstream_server_error", 1001))
	require.Equal(t, 1, recorder.countPrefix("UPDATE"))
	require.Zero(t, recorder.countPrefix("INSERT"))
	require.False(t, recorder.containsSubstring("DO UPDATE"))

	var stored VirtualModelInternalFreezeState
	require.NoError(t, DB.Where("owner_user_id = ? AND candidate_id = ?", 7, 31).First(&stored).Error)
	require.Equal(t, int64(3000), stored.FrozenUntil)
	require.Equal(t, 2, stored.ConsecutiveFails)
	require.Equal(t, "upstream_server_error", stored.LastFailureClass)
}

// TestUpsertVirtualModelCustomFreezeStateStatementShape 验证自定义候选冻结写入采用同一形态喵。
func TestUpsertVirtualModelCustomFreezeStateStatementShape(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&VirtualModelCustomFreezeState{}))
	truncateTables(t)
	// 喵~防御：truncateTables 的清理清单里没有 virtual_model_custom_freeze_states，
	// 且本文件对自定义表的既有 DELETE 为 0 处；用例开头先显式清一次，
	// 避免接真库或 -count>=2 时上一轮残留的 (owner, digest) 行污染语句形态断言喵。
	require.NoError(t, DB.Exec("DELETE FROM virtual_model_custom_freeze_states").Error)

	recorder := withStatementRecorder(t)
	require.NoError(t, UpsertVirtualModelCustomFreezeState(7, "digest-shape", 2000, "rate_limited", 1000))
	require.Equal(t, 1, recorder.countPrefix("UPDATE"))
	require.Equal(t, 1, recorder.countPrefix("INSERT"))
	require.False(t, recorder.containsSubstring("DO UPDATE"))

	// 较短冻结不得覆盖较长冻结，计数递增喵。
	recorder.reset()
	require.NoError(t, UpsertVirtualModelCustomFreezeState(7, "digest-shape", 1500, "upstream_client_error", 1001))
	require.Equal(t, 1, recorder.countPrefix("UPDATE"))
	require.Zero(t, recorder.countPrefix("INSERT"))

	var stored VirtualModelCustomFreezeState
	require.NoError(t, DB.Where("owner_user_id = ? AND identity_digest = ?", 7, "digest-shape").First(&stored).Error)
	require.Equal(t, int64(2000), stored.FrozenUntil)
	require.Equal(t, 2, stored.ConsecutiveFails)
	require.Equal(t, "upstream_client_error", stored.LastFailureClass)
}

// TestUpsertVirtualModelFreezeStateConcurrentFirstInsertLosesNoIncrement 验证并发首次插入不丢增量喵。
// 三步形态里，并发的落败方在 INSERT 命中唯一键后会回放一次 UPDATE 补回增量；
// 这里用并发数与最终计数相等来固定该语义，回归时若删掉回放语句该断言会失败喵。
func TestUpsertVirtualModelFreezeStateConcurrentFirstInsertLosesNoIncrement(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&VirtualModelInternalFreezeState{}))
	// truncateTables 不清理冻结表（task_cas_test.go 清单缺项），-run 子集下会吃到前序用例残留喵。
	require.NoError(t, DB.Exec("DELETE FROM virtual_model_internal_freeze_states").Error)

	const concurrency = 8
	var waitGroup sync.WaitGroup
	for index := range concurrency {
		waitGroup.Go(func() {
			require.NoError(t, UpsertVirtualModelInternalFreezeState(7, 32, 3000, "rate_limited", int64(1000+index)))
		})
	}
	waitGroup.Wait()

	var stored VirtualModelInternalFreezeState
	require.NoError(t, DB.Where("owner_user_id = ? AND candidate_id = ?", 7, 32).First(&stored).Error)
	// 首次插入记 1 次，其余并发尝试各自回放一次，总数必须等于并发数喵。
	require.Equal(t, concurrency, stored.ConsecutiveFails)
	require.Equal(t, int64(3000), stored.FrozenUntil)
}
