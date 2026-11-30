package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestVirtualModelRuntimeSnapshotQueries 验证候选、规则和手动冻结运行时快照的隔离与排序喵。
func TestVirtualModelRuntimeSnapshotQueries(t *testing.T) {
	// 使用独立内存数据库，避免运行时快照测试污染全局连接喵。
	database, openError := gorm.Open(sqlite.Open("file:virtual-model-runtime-snapshot-test?mode=memory&cache=shared"), &gorm.Config{})
	// 喵~防御：数据库初始化失败时立即终止测试，避免后续断言产生假阳性喵。
	require.NoError(t, openError)
	// 测试结束后关闭临时数据库连接，避免资源泄漏喵。
	t.Cleanup(func() {
		sqlDatabase, closeError := database.DB()
		if closeError == nil {
			_ = sqlDatabase.Close()
		}
	})
	// 创建运行时快照查询涉及的最小表集合喵。
	require.NoError(t, database.AutoMigrate(&VirtualModelCandidate{}, &VirtualModelInternalCandidate{}, &VirtualModelCustomCandidate{}, &VirtualModelFailureRule{}, &VirtualModelGlobalFailureRule{}, &VirtualModelManualFreeze{}, &VirtualModelCustomFreezeState{}))
	// 创建顺序靠前的内部候选及运行参数喵。
	internalCandidate := VirtualModelCandidate{VirtualModelID: 301, StableOrder: 0, SourceType: VirtualModelSourceInternal, Enabled: true, MaxRetries: 0, TimeoutSeconds: 30}
	require.NoError(t, database.Create(&internalCandidate).Error)
	require.NoError(t, database.Create(&VirtualModelInternalCandidate{CandidateID: internalCandidate.ID, GroupName: "default", RealModelName: "gpt-test"}).Error)
	// 创建顺序靠后的自定义候选并写入加密配置摘要喵。
	customCandidate := VirtualModelCandidate{VirtualModelID: 301, StableOrder: 1, SourceType: VirtualModelSourceCustom, Enabled: true, MaxRetries: 2, TimeoutSeconds: 45}
	require.NoError(t, database.Create(&customCandidate).Error)
	require.NoError(t, database.Create(&VirtualModelCustomCandidate{CandidateID: customCandidate.ID, EncryptedBaseURL: "url-cipher", EncryptedAPIKey: "key-cipher", BaseURLFingerprint: "url-digest", APIKeyFingerprint: "key-digest", CredentialVersion: 1, RealModelName: "custom-test", AuthStyle: VirtualModelAuthBearer}).Error)
	// 写入乱序规则，验证查询按照 candidate 和 rule_order 排序喵。
	require.NoError(t, database.Create(&VirtualModelFailureRule{CandidateID: customCandidate.ID, RuleOrder: 2, Action: VirtualModelActionNext}).Error)
	require.NoError(t, database.Create(&VirtualModelFailureRule{CandidateID: customCandidate.ID, RuleOrder: 1, Action: VirtualModelActionFreeze}).Error)
	// 写入有效、过期和未来开始的手动冻结，验证仅已开始且未到期的冻结阻断候选喵。
	require.NoError(t, database.Create(&VirtualModelManualFreeze{CandidateID: customCandidate.ID, OperatorID: 9, StartedAt: 10, ExpiresAt: 101}).Error)
	require.NoError(t, database.Create(&VirtualModelManualFreeze{CandidateID: internalCandidate.ID, OperatorID: 9, StartedAt: 10, ExpiresAt: 99}).Error)
	futureCandidate := VirtualModelCandidate{VirtualModelID: 301, StableOrder: 2, SourceType: VirtualModelSourceInternal, Enabled: true, MaxRetries: 0, TimeoutSeconds: 30}
	require.NoError(t, database.Create(&futureCandidate).Error)
	require.NoError(t, database.Create(&VirtualModelInternalCandidate{CandidateID: futureCandidate.ID, GroupName: "default", RealModelName: "future-test"}).Error)
	require.NoError(t, database.Create(&VirtualModelManualFreeze{CandidateID: futureCandidate.ID, OperatorID: 9, StartedAt: 200, ExpiresAt: 300}).Error)
	// 查询候选快照必须保留稳定顺序、内部目标和自定义密文摘要喵。
	candidateSnapshots, snapshotsError := GetEnabledVirtualModelCandidateSnapshotsWithDB(database, 301)
	require.NoError(t, snapshotsError)
	require.Len(t, candidateSnapshots, 3)
	require.Equal(t, internalCandidate.ID, candidateSnapshots[0].CandidateID)
	require.Equal(t, "default", candidateSnapshots[0].GroupName)
	require.Equal(t, customCandidate.ID, candidateSnapshots[1].CandidateID)
	require.Equal(t, "url-cipher", candidateSnapshots[1].EncryptedBaseURL)
	require.Equal(t, "key-digest", candidateSnapshots[1].APIKeyFingerprint)
	// 查询规则必须按 rule_order 返回，保证第一条命中语义稳定喵。
	failureRulesByCandidateID, rulesError := GetVirtualModelFailureRulesByCandidateIDsWithDB(database, []int{customCandidate.ID})
	require.NoError(t, rulesError)
	require.Len(t, failureRulesByCandidateID[customCandidate.ID], 2)
	require.Equal(t, 1, failureRulesByCandidateID[customCandidate.ID][0].RuleOrder)
	// 同一事务读取的执行快照必须同时携带有序候选与同一时刻的规则集合喵。
	originalDatabase := DB
	DB = database
	t.Cleanup(func() {
		DB = originalDatabase
	})
	executionSnapshot, executionSnapshotError := GetVirtualModelExecutionSnapshot(301)
	require.NoError(t, executionSnapshotError)
	require.Len(t, executionSnapshot.Candidates, 3)
	require.Len(t, executionSnapshot.FailureRulesByCandidateID[customCandidate.ID], 2)
	// 当前时间为一百时，只有自定义候选应位于有效手动冻结集合喵。
	frozenCandidateIDs, freezeError := GetActiveVirtualModelManualFreezeCandidateIDsWithDB(database, []int{internalCandidate.ID, customCandidate.ID, futureCandidate.ID}, 100)
	require.NoError(t, freezeError)
	require.False(t, frozenCandidateIDs[internalCandidate.ID])
	require.True(t, frozenCandidateIDs[customCandidate.ID])
	require.False(t, frozenCandidateIDs[futureCandidate.ID])
	// 写入自动冻结状态后，只有相同 owner 和身份摘要的活动状态可以被查询到喵。
	require.NoError(t, UpsertVirtualModelCustomFreezeStateWithDB(database, 7, "identity-one", 200, "rate_limited", 100))
	automaticFreezeStates, automaticFreezeError := GetVirtualModelCustomFreezeStatesWithDB(database, 7, []string{"identity-one", "identity-other"}, 100)
	require.NoError(t, automaticFreezeError)
	require.Equal(t, int64(200), automaticFreezeStates["identity-one"].FrozenUntil)
	require.Equal(t, 1, automaticFreezeStates["identity-one"].ConsecutiveFails)
	// 成功候选清理后，自动冻结查询不得继续返回已恢复身份喵。
	require.NoError(t, ClearVirtualModelCustomFreezeStateWithDB(database, 7, "identity-one", 100, 101))
	automaticFreezeStates, automaticFreezeError = GetVirtualModelCustomFreezeStatesWithDB(database, 7, []string{"identity-one"}, 101)
	require.NoError(t, automaticFreezeError)
	require.Empty(t, automaticFreezeStates)

	// 重新写入更长的自动冻结，模拟并发失败请求刚刚冻结同一个自定义身份喵。
	require.NoError(t, UpsertVirtualModelCustomFreezeStateWithDB(database, 7, "identity-one", 300, "rate_limited", 102))
	// 用请求开始时观察到的陈旧版本尝试清理，compare-and-clear 必须拒绝该操作喵。
	require.NoError(t, ClearVirtualModelCustomFreezeStateWithDB(database, 7, "identity-one", 100, 103))
	automaticFreezeStates, automaticFreezeError = GetVirtualModelCustomFreezeStatesWithDB(database, 7, []string{"identity-one"}, 103)
	require.NoError(t, automaticFreezeError)
	// 陈旧版本不匹配时新冻结必须完整保留，避免成功请求误删并发失败请求刚写入的冻结喵。
	require.Contains(t, automaticFreezeStates, "identity-one")
	require.Equal(t, int64(300), automaticFreezeStates["identity-one"].FrozenUntil)
	// 使用当前版本清理时必须真正解除冻结，保证成功调用后候选可以恢复参与调用喵。
	require.NoError(t, ClearVirtualModelCustomFreezeStateWithDB(database, 7, "identity-one", 102, 104))
	automaticFreezeStates, automaticFreezeError = GetVirtualModelCustomFreezeStatesWithDB(database, 7, []string{"identity-one"}, 104)
	require.NoError(t, automaticFreezeError)
	require.Empty(t, automaticFreezeStates)
}

// TestRecordVirtualModelCustomFailureThreshold 验证自定义候选自动避险：连续失败达到阈值才冻结、触发后计数清零喵。
func TestRecordVirtualModelCustomFailureThreshold(t *testing.T) {
	// 使用独立内存数据库，避免与全局连接互相污染喵。
	database, openError := gorm.Open(sqlite.Open("file:virtual-model-custom-hedge-test?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, openError)
	t.Cleanup(func() {
		sqlDatabase, closeError := database.DB()
		if closeError == nil {
			_ = sqlDatabase.Close()
		}
	})
	require.NoError(t, database.AutoMigrate(&VirtualModelCustomFreezeState{}))

	// 首次失败：阈值 3，计数 1，未达阈值不冻结喵。
	reached, err := RecordVirtualModelCustomFailureWithDB(database, 7, "hedge-identity", 3, 3000, "upstream_server_error", 1000)
	require.NoError(t, err)
	require.False(t, reached)
	// 未冻结时活动状态查询不返回该身份，证明没有产生冻结喵。
	states, err := GetVirtualModelCustomFreezeStatesWithDB(database, 7, []string{"hedge-identity"}, 1001)
	require.NoError(t, err)
	require.Empty(t, states)

	// 第二次失败：计数 2，仍未达阈值不冻结喵。
	reached, err = RecordVirtualModelCustomFailureWithDB(database, 7, "hedge-identity", 3, 3000, "upstream_server_error", 1002)
	require.NoError(t, err)
	require.False(t, reached)

	// 第三次失败：达到阈值触发冻结且计数清零，冻结到期后需重新攒满一轮喵。
	reached, err = RecordVirtualModelCustomFailureWithDB(database, 7, "hedge-identity", 3, 3000, "upstream_server_error", 1003)
	require.NoError(t, err)
	require.True(t, reached)
	states, err = GetVirtualModelCustomFreezeStatesWithDB(database, 7, []string{"hedge-identity"}, 1004)
	require.NoError(t, err)
	require.Equal(t, int64(3000), states["hedge-identity"].FrozenUntil)
	require.Equal(t, 0, states["hedge-identity"].ConsecutiveFails)

	// 非法输入：空身份与非正阈值按无操作返回，不产生冻结喵。
	reached, err = RecordVirtualModelCustomFailureWithDB(database, 7, "  ", 3, 3000, "upstream_server_error", 1005)
	require.NoError(t, err)
	require.False(t, reached)
	reached, err = RecordVirtualModelCustomFailureWithDB(database, 7, "hedge-identity", 0, 3000, "upstream_server_error", 1005)
	require.NoError(t, err)
	require.False(t, reached)
}

// setupSnapshotCacheTest 构造一个独立内存库并把包级 DB 指过去，供快照缓存用例使用喵。
func setupSnapshotCacheTest(t *testing.T) {
	t.Helper()
	database, openError := gorm.Open(sqlite.Open("file:virtual-model-snapshot-cache-test?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, openError)
	require.NoError(t, database.AutoMigrate(&VirtualModelCandidate{}, &VirtualModelInternalCandidate{}, &VirtualModelCustomCandidate{}, &VirtualModelFailureRule{}, &VirtualModelGlobalFailureRule{}))
	previous := DB
	DB = database
	ResetVirtualModelExecutionSnapshotCache()
	t.Cleanup(func() {
		DB = previous
		ResetVirtualModelExecutionSnapshotCache()
		sqlDatabase, closeError := database.DB()
		if closeError == nil {
			_ = sqlDatabase.Close()
		}
	})
}

// TestVirtualModelExecutionSnapshotCacheReuse 验证同一虚拟模型的连续读取只回源一次，且返回深拷贝喵。
func TestVirtualModelExecutionSnapshotCacheReuse(t *testing.T) {
	setupSnapshotCacheTest(t)

	candidate := VirtualModelCandidate{VirtualModelID: 401, StableOrder: 0, SourceType: VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 30}
	require.NoError(t, DB.Create(&candidate).Error)
	upstreamModelID := int64(77)
	require.NoError(t, DB.Create(&VirtualModelInternalCandidate{CandidateID: candidate.ID, GroupName: "default", RealModelName: "gpt-cache"}).Error)
	// 直接用候选快照表写入带 UpstreamModelID 的自定义候选，覆盖指针深拷贝路径喵。
	customCandidate := VirtualModelCandidate{VirtualModelID: 401, StableOrder: 1, SourceType: VirtualModelSourceCustom, Enabled: true, TimeoutSeconds: 30}
	require.NoError(t, DB.Create(&customCandidate).Error)
	require.NoError(t, DB.Create(&VirtualModelCustomCandidate{CandidateID: customCandidate.ID, RealModelName: "custom-cache", UpstreamModelID: &upstreamModelID}).Error)

	recorder := withStatementRecorder(t)
	first, firstError := GetVirtualModelExecutionSnapshot(401)
	require.NoError(t, firstError)
	firstQueries := recorder.countPrefix("SELECT") + recorder.countPrefix("BEGIN")
	require.Positive(t, firstQueries, "首次读取必须回源")

	// 第二次读取应完全命中缓存：不再产生任何语句喵。
	recorder.reset()
	second, secondError := GetVirtualModelExecutionSnapshot(401)
	require.NoError(t, secondError)
	require.Zero(t, recorder.countPrefix("SELECT"))
	require.Zero(t, recorder.countPrefix("BEGIN"))
	require.Len(t, second.Candidates, 2)

	// 深拷贝：改写第一次结果不得影响第二次结果喵。
	first.Candidates[0].RealModelName = "mutated"
	require.NotEqual(t, "mutated", second.Candidates[0].RealModelName)
	// 指针字段也必须各自独立喵。
	for index := range first.Candidates {
		if first.Candidates[index].UpstreamModelID != nil {
			*first.Candidates[index].UpstreamModelID = 999
		}
	}
	for index := range second.Candidates {
		if second.Candidates[index].UpstreamModelID != nil {
			require.Equal(t, int64(77), *second.Candidates[index].UpstreamModelID)
		}
	}
}

// TestVirtualModelExecutionSnapshotCacheInvalidation 验证失效后立即回源并读到新配置喵。
func TestVirtualModelExecutionSnapshotCacheInvalidation(t *testing.T) {
	setupSnapshotCacheTest(t)

	candidate := VirtualModelCandidate{VirtualModelID: 402, StableOrder: 0, SourceType: VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 30}
	require.NoError(t, DB.Create(&candidate).Error)
	require.NoError(t, DB.Create(&VirtualModelInternalCandidate{CandidateID: candidate.ID, GroupName: "default", RealModelName: "before-invalidate"}).Error)

	warmed, warmError := GetVirtualModelExecutionSnapshot(402)
	require.NoError(t, warmError)
	require.Equal(t, "before-invalidate", warmed.Candidates[0].RealModelName)

	require.NoError(t, DB.Model(&VirtualModelInternalCandidate{}).Where("candidate_id = ?", candidate.ID).Update("real_model_name", "after-invalidate").Error)
	// 未失效前仍读旧值（缓存语义）喵。
	stale, staleError := GetVirtualModelExecutionSnapshot(402)
	require.NoError(t, staleError)
	require.Equal(t, "before-invalidate", stale.Candidates[0].RealModelName)

	InvalidateVirtualModelExecutionSnapshot(402)
	fresh, freshError := GetVirtualModelExecutionSnapshot(402)
	require.NoError(t, freshError)
	require.Equal(t, "after-invalidate", fresh.Candidates[0].RealModelName)
}

// TestVirtualModelExecutionSnapshotCacheIsolatesModels 验证缓存按模型编号隔离，不跨模型串数据喵。
func TestVirtualModelExecutionSnapshotCacheIsolatesModels(t *testing.T) {
	setupSnapshotCacheTest(t)

	for modelID, modelName := range map[int]string{501: "model-a", 502: "model-b"} {
		candidate := VirtualModelCandidate{VirtualModelID: modelID, StableOrder: 0, SourceType: VirtualModelSourceInternal, Enabled: true, TimeoutSeconds: 30}
		require.NoError(t, DB.Create(&candidate).Error)
		require.NoError(t, DB.Create(&VirtualModelInternalCandidate{CandidateID: candidate.ID, GroupName: "default", RealModelName: modelName}).Error)
	}

	first, firstError := GetVirtualModelExecutionSnapshot(501)
	require.NoError(t, firstError)
	second, secondError := GetVirtualModelExecutionSnapshot(502)
	require.NoError(t, secondError)
	require.Equal(t, "model-a", first.Candidates[0].RealModelName)
	require.Equal(t, "model-b", second.Candidates[0].RealModelName)
}
