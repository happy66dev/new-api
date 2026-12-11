// 本文件是 model 包的 DSN 门控三库并发回归测试喵。
//
// 门控语义（调查报告第 6 步「DSN 指向死端口时必须 skip 或 fail，而非静默假绿」的落地）：
//   - TestMain（task_cas_test.go）把 model 包锁死在 SQLite；本文件的 sqlite 子用例
//     沿用该 TestMain 连接恒跑，不读任何环境变量喵；
//   - mysql / postgres / postgres-min 子用例分别读取 TEST_MYSQL_DSN、
//     TEST_POSTGRES_DSN、TEST_POSTGRES_MIN_DSN（最后一个是新增的可选环境变量，
//     指向 PostgreSQL 9.6.24 最低支持版本实例 @15450），未设置则子用例 t.Skipf 跳过，
//     跳过信息里带上环境变量名与方言名，便于从 -v 输出分辨「没配」和「配了没跑」喵；
//   - 连接建立后显式 sqlDB.Ping()：gorm.Open 是懒连接，不 Ping 探不出死端口；
//     Ping 失败同样跳过并附底层错误喵；
//   - 设置 TEST_DB_STRICT=1 时，以上两种 skip 一律升级为 t.Fatalf：
//     让「DSN 配错/端口不通」显式红掉，而不是退回静默绿喵。
//   - PG DSN 必须是 postgres:// 或 postgresql:// 前缀的 URL 形式：chooseDB
//     （model/main.go:152）只按该前缀分派方言，key=value 形式会误入 MySQL 分支；
//     MySQL DSN 必须包含 parseTime 参数（chooseDB 对缺失时会自动补，但这里要求
//     显式给出，避免测试与生产行为漂移）喵。
//   - status_check_probe_states / entity_probe_states 在外部库实例里可能不存在，
//     openProbeStateTestDatabase 对这两张表执行 AutoMigrate（幂等），保证矩阵可跑；
//     测试结束后表留在实例里即可，不影响其它库表喵。
//
// 测试内容：对两处「UPDATE → DoNothing 插入 → 落败回放」写入路径
// （RecordStatusCheckProbeResult 与 RecordEntityProbeCounts）做 8 写者 × 20 轮冷启动
// 并发回归，断言回放使增量在四个引擎（SQLite / MySQL 5.7 / PG 16 / PG 9.6）上都不丢失喵。
package model

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// probeStateTestDBKind 描述一个三库矩阵成员：显示名与 DSN 环境变量喵。
// envKey 为空串表示走 TestMain 建好的 SQLite 包级连接（恒跑，不门控）喵。
type probeStateTestDBKind struct {
	name   string // 子用例显示名，如 "mysql"、"postgres-min"喵
	envKey string // DSN 环境变量名；空串表示 TestMain 的 SQLite 连接喵
}

// probeStateTestDBKinds 三库矩阵全集：SQLite 恒跑，其余按 DSN 环境变量门控喵。
var probeStateTestDBKinds = []probeStateTestDBKind{
	{name: "sqlite", envKey: ""},
	{name: "mysql", envKey: "TEST_MYSQL_DSN"},
	{name: "postgres", envKey: "TEST_POSTGRES_DSN"},
	{name: "postgres-min", envKey: "TEST_POSTGRES_MIN_DSN"},
}

// probeStateSkipOrFatal 按 TEST_DB_STRICT 决定跳过还是失败喵。
// strict（TEST_DB_STRICT=1）时把配置问题升级为 t.Fatalf，让死端口显红；
// 否则 t.Skipf 报告「哪个环境变量未配置、跳过哪个方言」喵。
func probeStateSkipOrFatal(t *testing.T, strict bool, envKey, name, reason string) {
	t.Helper()
	if strict {
		t.Fatalf("%s: %s", name, reason)
	}
	t.Skipf("%s 未配置或不可用，跳过 %s 方言喵（原因：%s）", envKey, name, reason)
}

// openProbeStateTestDatabase 按 envKey 打开测试数据库并保证探测状态两张表可写喵。
// envKey 为空时直接复用 TestMain 的包级 DB（SQLite 内存库），由 TestMain 管理生命周期；
// 否则读取环境变量并做 DSN 形态校验、显式 Ping、AutoMigrate 两张探测状态表，
// 并注册 t.Cleanup 关闭连接喵。
func openProbeStateTestDatabase(t *testing.T, name, envKey string) *gorm.DB {
	t.Helper()
	var db *gorm.DB
	if envKey == "" {
		// SQLite 子用例：恒跑，直接用 TestMain 的连接喵。
		db = DB
	} else {
		db = openProbeStateExternalDatabase(t, name, envKey)
	}
	// 探测状态两张表可能不存在（TestMain 未迁移 EntityProbeState、外部实例是空库）：
	// 幂等迁移一次，保证矩阵可跑喵。
	require.NoError(t, db.AutoMigrate(&StatusCheckProbeState{}, &EntityProbeState{}))
	return db
}

// openProbeStateExternalDatabase 按环境变量打开外部 MySQL/PostgreSQL 测试库喵。
// 未设置 → skip；PG DSN 非 URL 形式或 MySQL DSN 缺 parseTime → skip；Ping 失败 →
// skip 并附底层错误；TEST_DB_STRICT=1 时以上 skip 全部升级为 t.Fatalf，并注册
// t.Cleanup 关闭连接喵。
func openProbeStateExternalDatabase(t *testing.T, name, envKey string) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv(envKey))
	strict := os.Getenv("TEST_DB_STRICT") == "1"
	if dsn == "" {
		probeStateSkipOrFatal(t, strict, envKey, name, "DSN is not configured")
	}
	isPostgres := strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://")
	// DSN 形态门控：chooseDB 只按 postgres:// 前缀分派方言，key=value 形式的
	// PG DSN 会误入 MySQL 分支；MySQL DSN 必须显式带 parseTime 喵。
	var dialector gorm.Dialector
	if isPostgres {
		dialector = postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true})
	} else if strings.Contains(dsn, "parseTime") {
		dialector = mysql.Open(dsn)
	} else {
		probeStateSkipOrFatal(t, strict, envKey, name, "MySQL DSN must contain parseTime parameter")
	}
	db, err := gorm.Open(dialector, &gorm.Config{})
	if err != nil {
		probeStateSkipOrFatal(t, strict, envKey, name, "open failed: "+err.Error())
	}
	sqlDB, err := db.DB()
	if err != nil {
		probeStateSkipOrFatal(t, strict, envKey, name, "get sql.DB failed: "+err.Error())
	}
	// 显式 Ping：gorm.Open 懒连接，不 Ping 探不出死端口喵。
	if pingError := sqlDB.Ping(); pingError != nil {
		_ = sqlDB.Close()
		probeStateSkipOrFatal(t, strict, envKey, name, "ping failed: "+pingError.Error())
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

// probeStateUseDialectDB 把包级 DB（及派生列名）切换到指定连接并注册还原喵。
// RecordStatusCheckProbeResult / RecordEntityProbeCounts 写死引用包级 DB，
// 想让并发写者真正落到目标方言，必须像 withStatementRecorder 一样先替换 DB；
// commonGroupCol 按方言取带引号（PG）或反引号（MySQL/SQLite）的 group 列名喵。
func probeStateUseDialectDB(t *testing.T, name string, db *gorm.DB) {
	t.Helper()
	previous := DB
	previousGroupCol := commonGroupCol
	DB = db
	switch name {
	case "postgres", "postgres-min":
		common.SetDatabaseTypes(common.DatabaseTypePostgreSQL, common.DatabaseTypePostgreSQL)
	default:
		common.SetDatabaseTypes(common.DatabaseTypeMySQL, common.DatabaseTypeMySQL)
	}
	initCol()
	t.Cleanup(func() {
		DB = previous
		commonGroupCol = previousGroupCol
		common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
		initCol()
	})
}

// probeStateEngineVersion 读取目标库的引擎版本，供每轮日志核对喵。
// MySQL 与 PostgreSQL 都有 VERSION()；SQLite 没有该函数，用 sqlite_version() 等价取得喵。
func probeStateEngineVersion(t *testing.T, db *gorm.DB, name string) string {
	t.Helper()
	query := "SELECT VERSION()"
	if name == "sqlite" {
		query = "SELECT sqlite_version()"
	}
	var engineVersion string
	require.NoError(t, db.Raw(query).Scan(&engineVersion).Error)
	return engineVersion
}

// probeStateRunRounds 跑 20 轮冷启动并发：每轮先 DELETE 两张表（DELETE 完成后才放行
// 写者，避免轮间污染），随后 8 个 goroutine 并发各调一次 write，全部完成后回调 verify
// 做该轮断言，并 t.Logf 引擎版本喵。
func probeStateRunRounds(t *testing.T, db *gorm.DB, dialectName, engineVersion string, write func(round, index int), verify func(round int)) {
	t.Helper()

	const writers = 8
	const rounds = 20

	for round := range rounds {
		// 每轮清空两张表，让全部写者都走冷启动路径；DELETE 完成后才放行写者喵。
		require.NoError(t, db.Exec("DELETE FROM status_check_probe_states").Error)
		require.NoError(t, db.Exec("DELETE FROM entity_probe_states").Error)

		var waitGroup sync.WaitGroup
		for index := range writers {
			waitGroup.Go(func() {
				write(round, index)
			})
		}
		waitGroup.Wait()

		verify(round)
		t.Logf("%s round %d: engine %s, %d writers, counts conserved喵",
			dialectName, round, engineVersion, writers)
	}
}

// TestProbeStateReplayMatrixStatusCheck 验证 RecordStatusCheckProbeResult 的
// 「UPDATE → DoNothing 插入 → 落败回放」在四引擎上冷启动并发不丢增量喵。
// 每轮 8 个写者对同一 group 各写一次，最终 ConsecutiveProbeCount 必须等于 8；
// 若回放语句被删，落败者的增量会被静默吞掉，该断言在各外部方言上必然变红喵。
func TestProbeStateReplayMatrixStatusCheck(t *testing.T) {
	for _, kind := range probeStateTestDBKinds {
		t.Run(kind.name, func(t *testing.T) {
			db := openProbeStateTestDatabase(t, kind.name, kind.envKey)
			engineVersion := probeStateEngineVersion(t, db, kind.name)
			probeStateUseDialectDB(t, kind.name, db)

			probeStateRunRounds(t, db, kind.name, engineVersion,
				func(round, index int) {
					// 同一轮 8 个写者写同一个组名，断言 ConsecutiveProbeCount == 8 喵。
					group := fmt.Sprintf("matrix-status-%d", 1000+round*100)
					require.NoError(t, RecordStatusCheckProbeResult(group, int64(2000+index)))
				},
				func(round int) {
					var stored StatusCheckProbeState
					group := fmt.Sprintf("matrix-status-%d", 1000+round*100)
					require.NoError(t, DB.Where(commonGroupCol+" = ?", group).First(&stored).Error)
					require.Equal(t, 8, stored.ConsecutiveProbeCount, "%s round %d", kind.name, round)
				})
		})
	}
}

// TestProbeStateReplayMatrixEntityProbe 验证 RecordEntityProbeCounts 的同构回放
// 在四引擎上冷启动并发不丢增量喵。每轮 8 个写者对同一实体各写 RequestCount=1，
// 最终 RequestCount 必须等于 8 喵。
func TestProbeStateReplayMatrixEntityProbe(t *testing.T) {
	for _, kind := range probeStateTestDBKinds {
		t.Run(kind.name, func(t *testing.T) {
			db := openProbeStateTestDatabase(t, kind.name, kind.envKey)
			engineVersion := probeStateEngineVersion(t, db, kind.name)
			probeStateUseDialectDB(t, kind.name, db)

			probeStateRunRounds(t, db, kind.name, engineVersion,
				func(round, index int) {
					// 同一轮 8 个写者写同一个实体，断言 RequestCount == 8 喵。
					entityID := int64(1000 + round)
					require.NoError(t, RecordEntityProbeCounts(nil, []EntityProbeCount{{
						Scope:        EntityProbeScopeUpstream,
						EntityID:     entityID,
						OwnerUserID:  1,
						RequestCount: 1,
						SuccessCount: 1,
						LastAt:       int64(3000 + index),
						LastSuccess:  true,
					}}))
				},
				func(round int) {
					entityID := int64(1000 + round)
					var stored EntityProbeState
					require.NoError(t, DB.Where("scope = ? AND entity_id = ?", EntityProbeScopeUpstream, entityID).First(&stored).Error)
					require.Equal(t, int64(8), stored.RequestCount, "%s round %d", kind.name, round)
				})
		})
	}
}
