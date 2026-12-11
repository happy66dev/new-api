package model

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStatusCheckProbeStateResetsStreakAfterPassiveActivity(t *testing.T) {
	truncateTables(t)
	require.NoError(t, InitializeStatusCheckProbeState("default", 100))
	require.NoError(t, TouchStatusCheckProbePassiveActivity("default", 120))
	require.NoError(t, RecordStatusCheckProbeResult("default", 130))
	require.NoError(t, RecordStatusCheckProbeResult("default", 140))

	states, err := GetStatusCheckProbeStates([]string{"default"})
	require.NoError(t, err)
	assert.Equal(t, 2, states["default"].ConsecutiveProbeCount)
	assert.Equal(t, int64(140), states["default"].LastProbeAt)

	require.NoError(t, TouchStatusCheckProbePassiveActivity("default", 150))
	require.NoError(t, RecordStatusCheckProbeResult("default", 160))

	states, err = GetStatusCheckProbeStates([]string{"default"})
	require.NoError(t, err)
	assert.Equal(t, 1, states["default"].ConsecutiveProbeCount)
	assert.Equal(t, int64(150), states["default"].LastPassiveAt)
	assert.Equal(t, int64(160), states["default"].LastProbeAt)
}

// TestStatusCheckProbeStateStatementShape 验证探测状态写入不使用 ON CONFLICT DO UPDATE 引用旧列喵。
// PostgreSQL 会把 DO UPDATE 里未限定的旧列判为歧义（42702），且在计划分析阶段抛出，
// 表里没有行也照样失败；这里断言实现只发出普通 UPDATE 与 DoNothing 插入喵。
func TestStatusCheckProbeStateStatementShape(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&StatusCheckProbeState{}))
	truncateTables(t)

	recorder := withStatementRecorder(t)
	// 行不存在：先 1 条 UPDATE（0 行），再 1 条 DoNothing 插入喵。
	require.NoError(t, TouchStatusCheckProbePassiveActivity("shape", 120))
	require.Equal(t, 1, recorder.countPrefix("UPDATE"))
	require.Equal(t, 1, recorder.countPrefix("INSERT"))
	require.False(t, recorder.containsSubstring("DO UPDATE"))
	require.Zero(t, recorder.countPrefix("BEGIN"))

	// 行已存在：只发 1 条 UPDATE，不再插入喵。
	recorder.reset()
	require.NoError(t, RecordStatusCheckProbeResult("shape", 130))
	require.Equal(t, 1, recorder.countPrefix("UPDATE"))
	require.Zero(t, recorder.countPrefix("INSERT"))
	require.False(t, recorder.containsSubstring("DO UPDATE"))

	states, err := GetStatusCheckProbeStates([]string{"shape"})
	require.NoError(t, err)
	assert.Equal(t, 1, states["shape"].ConsecutiveProbeCount)
	assert.Equal(t, int64(130), states["shape"].LastProbeAt)
}

// TestStatusCheckProbeStateColdStartRecordsProbe 验证表为空时首次探测结果仍能落库喵。
// 修复前该路径在 PostgreSQL 上必然 42702 失败，导致退避计数永远停在 0、每分钟重复触发探测喵。
func TestStatusCheckProbeStateColdStartRecordsProbe(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&StatusCheckProbeState{}))
	truncateTables(t)

	// 不先 Initialize，直接记录探测结果，覆盖冷启动路径喵。
	require.NoError(t, RecordStatusCheckProbeResult("cold", 200))

	states, err := GetStatusCheckProbeStates([]string{"cold"})
	require.NoError(t, err)
	require.Contains(t, states, "cold")
	assert.Equal(t, 1, states["cold"].ConsecutiveProbeCount)
	assert.Equal(t, int64(200), states["cold"].LastProbeAt)

	// 连续记录必须能递增，退避才可能生效喵。
	require.NoError(t, RecordStatusCheckProbeResult("cold", 260))
	states, err = GetStatusCheckProbeStates([]string{"cold"})
	require.NoError(t, err)
	assert.Equal(t, 2, states["cold"].ConsecutiveProbeCount)
}

// TestStatusCheckProbeStateConcurrentFirstInsertLosesNoIncrement 验证并发首次插入不丢增量喵。
// 两处写入在三步形态里，并发的落败方在 DoNothing 插入命中唯一键后会回放一次 UPDATE 补回增量；
// 这里用并发数与最终计数相等来固定该语义，回归时若删掉回放语句该断言会失败喵。
// 只覆盖 RecordStatusCheckProbeResult：TouchStatusCheckProbePassiveActivity 的回放共用同一结构，
// 且其冷启动落败方不产生可从外部观测的计数增量（last_passive_at 由先到者的较大值保留）喵。
func TestStatusCheckProbeStateConcurrentFirstInsertLosesNoIncrement(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&StatusCheckProbeState{}))
	truncateTables(t)

	const concurrency = 8
	const rounds = 20
	for round := range rounds {
		// 每轮清空表，回到冷启动形态：所有写入方都从空表出发喵。
		require.NoError(t, DB.Exec("DELETE FROM status_check_probe_states").Error)

		var waitGroup sync.WaitGroup
		for index := range concurrency {
			waitGroup.Go(func() {
				require.NoError(t, RecordStatusCheckProbeResult("concurrent-cold", int64(1000+index)))
			})
		}
		waitGroup.Wait()

		var stored StatusCheckProbeState
		require.NoError(t, DB.Where(commonGroupCol+" = ?", "concurrent-cold").First(&stored).Error)
		// 首次插入记 1 次，其余并发尝试各自回放一次，总数必须等于并发数喵。
		assert.Equal(t, concurrency, stored.ConsecutiveProbeCount, "round %d", round)
	}
}
