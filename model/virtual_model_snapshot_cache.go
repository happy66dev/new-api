package model

import (
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

// virtualModelSnapshotCacheTTL 是虚拟模型执行快照的进程内缓存有效期喵。
// 多节点部署下写节点的失效广播到不了其它节点，因此 TTL 就是其它节点的最大陈旧窗口；
// 5 秒是刻意取的短值：管理员改完候选链最多等 5 秒即可见，换来的每请求 3 次查询归零喵。
const virtualModelSnapshotCacheTTL = 5 * time.Second

// virtualModelSnapshotCacheEntry 保存一个已缓存快照及其过期时刻与写入时的代数喵。
// generation 用于挡住"读事务读到旧数据、却被安排到失效之后才写回缓存"的竞态喵。
type virtualModelSnapshotCacheEntry struct {
	snapshot   *VirtualModelExecutionSnapshot
	expiresAt  time.Time
	generation uint64
}

// virtualModelSnapshotCache 按虚拟模型编号缓存执行快照喵。
// 键必须用全局唯一的虚拟模型编号，绝不能用模型名——模型名只在单个 owner 内唯一喵。
var virtualModelSnapshotCache sync.Map // map[int]*virtualModelSnapshotCacheEntry

// virtualModelSnapshotGenerations 记录每个虚拟模型的失效代数，供缓存写入方校验喵。
var virtualModelSnapshotGenerations sync.Map // map[int]*atomic.Uint64

// virtualModelSnapshotLoads 合并同一虚拟模型的并发回源，避免缓存击穿时同时打库喵。
var virtualModelSnapshotLoads singleflight.Group

// virtualModelSnapshotGeneration 取回（或惰性创建）指定虚拟模型的失效代数计数器喵。
func virtualModelSnapshotGeneration(virtualModelID int) *atomic.Uint64 {
	if existing, found := virtualModelSnapshotGenerations.Load(virtualModelID); found {
		return existing.(*atomic.Uint64)
	}
	actual, _ := virtualModelSnapshotGenerations.LoadOrStore(virtualModelID, new(atomic.Uint64))
	return actual.(*atomic.Uint64)
}

// cloneVirtualModelExecutionSnapshot 深拷贝快照，保证每个请求拿到互不影响的独立视图喵。
// 候选切片元素按值复制，其中 UpstreamModelID 是指针需要另开一块内存；
// 候选级规则按切片逐个复制，避免调用方追加或改写元素时污染缓存喵。
func cloneVirtualModelExecutionSnapshot(source *VirtualModelExecutionSnapshot) *VirtualModelExecutionSnapshot {
	if source == nil {
		return nil
	}
	cloned := &VirtualModelExecutionSnapshot{
		Candidates:                make([]VirtualModelCandidateSnapshot, len(source.Candidates)),
		FailureRulesByCandidateID: make(map[int][]VirtualModelFailureRule, len(source.FailureRulesByCandidateID)),
		GlobalFailureRules:        make([]VirtualModelFailureRule, len(source.GlobalFailureRules)),
	}
	copy(cloned.Candidates, source.Candidates)
	for index := range cloned.Candidates {
		if source.Candidates[index].UpstreamModelID == nil {
			continue
		}
		upstreamModelID := *source.Candidates[index].UpstreamModelID
		cloned.Candidates[index].UpstreamModelID = &upstreamModelID
	}
	for candidateID, rules := range source.FailureRulesByCandidateID {
		copiedRules := make([]VirtualModelFailureRule, len(rules))
		copy(copiedRules, rules)
		cloned.FailureRulesByCandidateID[candidateID] = copiedRules
	}
	copy(cloned.GlobalFailureRules, source.GlobalFailureRules)
	return cloned
}

// InvalidateVirtualModelExecutionSnapshot 让指定虚拟模型的缓存立即失效喵。
// 先递增代数再删缓存：即使有并发回源正在读旧数据，它写回时也会因代数不匹配而被后续读取拒绝喵。
// 必须在控制面写操作的事务提交成功之后调用，回滚的事务不得驱逐缓存喵。
func InvalidateVirtualModelExecutionSnapshot(virtualModelID int) {
	if virtualModelID <= 0 {
		return
	}
	virtualModelSnapshotGeneration(virtualModelID).Add(1)
	virtualModelSnapshotCache.Delete(virtualModelID)
}

// InvalidateAllVirtualModelExecutionSnapshots 清空全部虚拟模型快照缓存喵。
// 用于无法枚举受影响模型的批量操作（例如关闭用户上游总开关时的全站引用清理）喵。
func InvalidateAllVirtualModelExecutionSnapshots() {
	virtualModelSnapshotGenerations.Range(func(key, value any) bool {
		if counter, ok := value.(*atomic.Uint64); ok {
			counter.Add(1)
		}
		return true
	})
	virtualModelSnapshotCache.Range(func(key, _ any) bool {
		virtualModelSnapshotCache.Delete(key)
		return true
	})
}

// ResetVirtualModelExecutionSnapshotCache 清空缓存与代数表，仅用于测试隔离喵。
func ResetVirtualModelExecutionSnapshotCache() {
	virtualModelSnapshotCache.Range(func(key, _ any) bool {
		virtualModelSnapshotCache.Delete(key)
		return true
	})
	virtualModelSnapshotGenerations.Range(func(key, _ any) bool {
		virtualModelSnapshotGenerations.Delete(key)
		return true
	})
}

// GetVirtualModelExecutionSnapshot 在单个只读事务中构造候选和规则的不可变执行快照喵。
// 命中进程内缓存时直接返回深拷贝，避免每个虚拟模型请求都付 3 次查询与一个只读事务喵。
func GetVirtualModelExecutionSnapshot(virtualModelID int) (*VirtualModelExecutionSnapshot, error) {
	// 喵~防御：无效模型编号直接拒绝，避免开始无意义事务或查询全表喵。
	if virtualModelID <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	generation := virtualModelSnapshotGeneration(virtualModelID)
	if entry, found := virtualModelSnapshotCache.Load(virtualModelID); found {
		cachedEntry, _ := entry.(*virtualModelSnapshotCacheEntry)
		if cachedEntry != nil && time.Now().Before(cachedEntry.expiresAt) && cachedEntry.generation == generation.Load() {
			return cloneVirtualModelExecutionSnapshot(cachedEntry.snapshot), nil
		}
	}
	loaded, loadError, _ := virtualModelSnapshotLoads.Do(strconv.Itoa(virtualModelID), func() (any, error) {
		// 喵~防御：回源前记录代数，写回时若已被失效则丢弃本次结果，避免把旧配置写进缓存喵。
		loadGeneration := generation.Load()
		snapshot, snapshotError := loadVirtualModelExecutionSnapshot(DB, virtualModelID)
		if snapshotError != nil {
			return nil, snapshotError
		}
		virtualModelSnapshotCache.Store(virtualModelID, &virtualModelSnapshotCacheEntry{
			snapshot:   snapshot,
			expiresAt:  time.Now().Add(virtualModelSnapshotCacheTTL),
			generation: loadGeneration,
		})
		return snapshot, nil
	})
	if loadError != nil {
		return nil, loadError
	}
	return cloneVirtualModelExecutionSnapshot(loaded.(*VirtualModelExecutionSnapshot)), nil
}

// loadVirtualModelExecutionSnapshot 在单个只读事务中回源读取候选与失败规则喵。
// 事务内三次读取保证同一请求看到的是同一版本配置，不与控制面写入混版喵。
func loadVirtualModelExecutionSnapshot(database *gorm.DB, virtualModelID int) (*VirtualModelExecutionSnapshot, error) {
	// 喵~防御：无效模型编号直接拒绝，避免开始无意义事务或查询全表喵。
	if virtualModelID <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	executionSnapshot := &VirtualModelExecutionSnapshot{Candidates: make([]VirtualModelCandidateSnapshot, 0), FailureRulesByCandidateID: make(map[int][]VirtualModelFailureRule), GlobalFailureRules: make([]VirtualModelFailureRule, 0)}
	transactionError := database.Transaction(func(transactionDatabase *gorm.DB) error {
		candidateSnapshots, candidateError := GetEnabledVirtualModelCandidateSnapshotsWithDB(transactionDatabase, virtualModelID)
		if candidateError != nil {
			return candidateError
		}
		candidateIDs := make([]int, 0, len(candidateSnapshots))
		for _, candidateSnapshot := range candidateSnapshots {
			candidateIDs = append(candidateIDs, candidateSnapshot.CandidateID)
		}
		failureRulesByCandidateID, rulesError := GetVirtualModelFailureRulesByCandidateIDsWithDB(transactionDatabase, candidateIDs)
		if rulesError != nil {
			return rulesError
		}
		// 候选级规则与模型级全局兜底规则在同一只读事务内读取，保证一次请求的快照一致性喵。
		globalFailureRules, globalRulesError := GetVirtualModelGlobalFailureRulesWithDB(transactionDatabase, virtualModelID)
		if globalRulesError != nil {
			return globalRulesError
		}
		executionSnapshot.Candidates = candidateSnapshots
		executionSnapshot.FailureRulesByCandidateID = failureRulesByCandidateID
		executionSnapshot.GlobalFailureRules = globalFailureRules
		return nil
	})
	if transactionError != nil {
		return nil, transactionError
	}
	return executionSnapshot, nil
}
