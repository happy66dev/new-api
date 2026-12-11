package model

import (
	"context"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 实体状态检测的作用域常量喵。
const (
	// EntityProbeScopeUpstream 用户上游模型自用维度喵。
	EntityProbeScopeUpstream = "upstream"
	// EntityProbeScopeUpstreamShared 用户上游模型共享调用维度喵。
	EntityProbeScopeUpstreamShared = "virtual_shared"
	// EntityProbeScopeVirtual 虚拟模型整体喵。
	EntityProbeScopeVirtual = "virtual"
	// EntityProbeScopeVirtualCandidate 虚拟模型候选节点喵。
	EntityProbeScopeVirtualCandidate = "virtual_candidate"
	// EntityProbeSharedGroupName 实体探测共享维度在 perf_metrics 表的固定分组名，与 perf_metrics 包常量对齐喵。
	EntityProbeSharedGroupName = "__entity_probe_shared__"
	// EntityProbeSelfGroupName 实体探测自用维度在 perf_metrics 表的固定分组名，与 perf_metrics 包 EntityProbeGroupSelf 对齐喵。
	// model 包不能 import perfmetrics（避免环依赖），故以对齐注释的重复字面量提供喵。
	EntityProbeSelfGroupName = "__entity_probe__"
)

// EntityProbeState 存储单个被检测实体的最近一次调用与累计计数喵。
// 最近一次时间由本表提供（perf_metrics 小时桶太粗），可用性/延迟/24h 序列由 perf_metrics 聚合喵。
// 最近一次失败单独保留，即使最近一次调用成功也不覆盖，供用户查看失败历史喵。
type EntityProbeState struct {
	ID            int64  `json:"id" gorm:"primaryKey"`
	Scope         string `json:"scope" gorm:"size:32;uniqueIndex:idx_eps_scope_entity,priority:1"`
	EntityID      int64  `json:"entity_id" gorm:"uniqueIndex:idx_eps_scope_entity,priority:2"`
	VirtualID     int64  `json:"virtual_id" gorm:"index;default:0"`
	OwnerUserID   int    `json:"owner_user_id" gorm:"index;default:0"`
	LastAt        int64  `json:"last_at" gorm:"bigint;default:0"`
	LastSuccess   bool   `json:"last_success" gorm:"default:false"`
	LastLatencyMs int64  `json:"last_latency_ms" gorm:"bigint;default:0"`
	LastError     string `json:"last_error" gorm:"size:512;default:''"`
	// LastFailureAt 最近一次失败调用的时间戳，最近一次调用成功时保留上次失败时刻喵。
	LastFailureAt int64 `json:"last_failure_at" gorm:"bigint;default:0"`
	// LastFailureError 最近一次失败调用的错误分类，最近一次调用成功时保留上次失败原因喵。
	LastFailureError string `json:"last_failure_error" gorm:"size:512;default:''"`
	RequestCount     int64  `json:"request_count" gorm:"bigint;default:0"`
	SuccessCount     int64  `json:"success_count" gorm:"bigint;default:0"`
}

func (EntityProbeState) TableName() string {
	return "entity_probe_states"
}

// EntityProbeCount 汇总一次请求内同一实体的多次调用结果，供请求收尾一次性落库喵。
// 折合口径（与逐次调用 RecordEntityProbeCounted 完全等价）：
//   - RequestCount / SuccessCount 为增量，累加到既有计数上；
//   - LastAt / LastSuccess / LastLatencyMs / LastError 取该批最后一条样本；
//   - LastFailureAt / LastFailureError 取该批最后一条**失败**样本；批内没有失败时必须保持原值，
//     由调用方把 HasFailure 置 false（或把 LastFailureAt 留 0）来表达喵。
type EntityProbeCount struct {
	Scope            string
	EntityID         int64
	VirtualID        int64
	OwnerUserID      int
	RequestCount     int64
	SuccessCount     int64
	LastAt           int64
	LastSuccess      bool
	LastLatencyMs    int64
	LastError        string
	HasFailure       bool
	LastFailureAt    int64
	LastFailureError string
}

// RecordEntityProbeCounts 把一批已折合的实体调用结果各用一条语句落库喵。
// 每个实体一条 OnConflict upsert：不开启事务、不持锁，实体之间互不阻塞喵。
// 单个实体失败会继续处理其余实体，最后返回首个错误，避免一个坏实体吞掉整批样本喵。
func RecordEntityProbeCounts(ctx context.Context, counts []EntityProbeCount) error {
	// 喵~防御：数据库未初始化或没有样本时静默跳过，状态检测绝不影响请求主流程喵。
	if DB == nil || len(counts) == 0 {
		return nil
	}
	session := DB.Session(&gorm.Session{SkipDefaultTransaction: true})
	if ctx != nil {
		session = session.WithContext(ctx)
	}
	var firstError error
	for _, count := range counts {
		// 喵~防御：作用域或实体标识无效、或增量为零时跳过，避免产生空行或无意义写喵。
		if strings.TrimSpace(count.Scope) == "" || count.EntityID <= 0 || count.RequestCount <= 0 {
			continue
		}
		// 喵~防御：只有"本批确有失败且时间戳有效"时才允许覆盖失败历史，
		// 否则任何调用方都无法误清空既有失败记录喵。
		hasFailure := count.HasFailure && count.LastFailureAt > 0
		lastFailureAtForInsert := int64(0)
		lastFailureErrorForInsert := ""
		// 喵~防御：这里刻意不用 ON CONFLICT DO UPDATE 做自增——DO UPDATE 里任何对旧列的引用
		// 在 PostgreSQL 上都会被判为歧义（42702：新行与旧行同名），且该错误在计划分析阶段抛出，
		// 表里没有行也照样失败；表限定写法三方言可用，但已合入的多步形态按终审决议（调查报告 §2.5）维持不重写。
		// 拆成普通 UPDATE + 缺失时 INSERT + 冲突落败时回放 UPDATE，三方言都合法喵。
		updates := map[string]any{
			"last_at":         count.LastAt,
			"last_success":    count.LastSuccess,
			"last_latency_ms": count.LastLatencyMs,
			"last_error":      count.LastError,
			"request_count":   gorm.Expr("request_count + ?", count.RequestCount),
			"success_count":   gorm.Expr("success_count + ?", count.SuccessCount),
		}
		if hasFailure {
			lastFailureAtForInsert = count.LastFailureAt
			lastFailureErrorForInsert = count.LastFailureError
			updates["last_failure_at"] = count.LastFailureAt
			updates["last_failure_error"] = count.LastFailureError
		}
		updated := session.Model(&EntityProbeState{}).
			Where("scope = ? AND entity_id = ?", count.Scope, count.EntityID).
			Updates(updates)
		if updated.Error != nil {
			if firstError == nil {
				firstError = updated.Error
			}
			continue
		}
		if updated.RowsAffected > 0 {
			continue
		}
		// 行不存在：用 DoNothing 占位插入；并发对手抢先建行时本次增量被吞，必须回放补回喵。
		inserted := session.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "scope"}, {Name: "entity_id"}},
			DoNothing: true,
		}).Create(&EntityProbeState{
			Scope:            count.Scope,
			EntityID:         count.EntityID,
			VirtualID:        count.VirtualID,
			OwnerUserID:      count.OwnerUserID,
			LastAt:           count.LastAt,
			LastSuccess:      count.LastSuccess,
			LastLatencyMs:    count.LastLatencyMs,
			LastError:        count.LastError,
			LastFailureAt:    lastFailureAtForInsert,
			LastFailureError: lastFailureErrorForInsert,
			RequestCount:     count.RequestCount,
			SuccessCount:     count.SuccessCount,
		})
		if inserted.Error != nil {
			if firstError == nil {
				firstError = inserted.Error
			}
			continue
		}
		// 回放：INSERT 命中唯一键（RowsAffected==0）说明对手抢先建行，上面的 UPDATE 增量落空；
		// 直接复用同一份 updates map 再执行一次同语义 UPDATE 补回增量。复用 map 保住了
		// 「无失败批不写失败列」的条件结构，重建 map 会误清既有失败历史喵。
		if inserted.RowsAffected == 0 {
			replayed := session.Model(&EntityProbeState{}).
				Where("scope = ? AND entity_id = ?", count.Scope, count.EntityID).
				Updates(updates)
			if replayed.Error != nil && firstError == nil {
				firstError = replayed.Error
			}
		}
	}
	return firstError
}

// RecordEntityProbeCount 记录一次计入成功率的真实调用结果（成功/失败都累计请求数）喵。
// 使用 OnConflict 条件更新保证并发请求原子累加，不覆盖他人已写入的计数喵。
func RecordEntityProbeCounted(scope string, entityID int64, virtualID int64, ownerUserID int, now int64, success bool, latencyMs int64, lastError string) error {
	// 喵~防御：数据库未初始化时静默跳过，状态检测是观察性副作用，绝不影响请求主流程喵。
	if DB == nil {
		return nil
	}
	// 喵~防御：作用域或实体标识无效时跳过记录，避免产生空行或歧义行喵。
	if strings.TrimSpace(scope) == "" || entityID <= 0 {
		return nil
	}
	// 只有成功才让 success_count 递增，失败保持原值喵。
	successIncrement := int64(0)
	if success {
		successIncrement = 1
	}
	// 单次调用折合成一条一批，与批量入口共用同一份折合与写库实现，避免两处口径漂移喵。
	return RecordEntityProbeCounts(nil, []EntityProbeCount{{
		Scope:            scope,
		EntityID:         entityID,
		VirtualID:        virtualID,
		OwnerUserID:      ownerUserID,
		RequestCount:     1,
		SuccessCount:     successIncrement,
		LastAt:           now,
		LastSuccess:      success,
		LastLatencyMs:    latencyMs,
		LastError:        lastError,
		HasFailure:       !success,
		LastFailureAt:    now,
		LastFailureError: lastError,
	}})
}

// TouchEntityProbeLastAt 记录一次不计入成功率（配置态请求）的最近调用时间喵。
// 配置态请求（余额不足、模型停用等）只更新 last_at，不改动成功/失败计数喵。
func TouchEntityProbeLastAt(scope string, entityID int64, virtualID int64, ownerUserID int, now int64) error {
	// 喵~防御：数据库未初始化时静默跳过，状态检测是观察性副作用，绝不影响请求主流程喵。
	if DB == nil {
		return nil
	}
	// 喵~防御：作用域或实体标识无效时跳过记录喵。
	if strings.TrimSpace(scope) == "" || entityID <= 0 {
		return nil
	}
	return DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "scope"}, {Name: "entity_id"}},
		DoUpdates: clause.Assignments(map[string]any{
			"last_at": now,
		}),
	}).Create(&EntityProbeState{
		Scope:       scope,
		EntityID:    entityID,
		VirtualID:   virtualID,
		OwnerUserID: ownerUserID,
		LastAt:      now,
	}).Error
}

// GetEntityProbeState 返回指定实体的最近调用状态喵。
func GetEntityProbeState(scope string, entityID int64) (*EntityProbeState, error) {
	// 喵~防御：无效参数直接返回记录不存在喵。
	if strings.TrimSpace(scope) == "" || entityID <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var state EntityProbeState
	if err := DB.Where("scope = ? AND entity_id = ?", scope, entityID).First(&state).Error; err != nil {
		return nil, err
	}
	return &state, nil
}

// GetEntityProbeStatesByVirtual 返回某虚拟模型下所有候选节点的状态行喵。
func GetEntityProbeStatesByVirtual(scope string, virtualID int64) ([]EntityProbeState, error) {
	var states []EntityProbeState
	// 喵~防御：无效虚拟模型标识返回空列表喵。
	if virtualID <= 0 {
		return states, nil
	}
	if err := DB.Where("scope = ? AND virtual_id = ?", scope, virtualID).Find(&states).Error; err != nil {
		return nil, err
	}
	return states, nil
}

// DeleteEntityProbeStates 删除指定实体的全部状态行（上游模型/虚拟模型删除时联动清理）喵。
func DeleteEntityProbeStates(scope string, entityID int64) error {
	// 喵~防御：无效参数直接返回，避免空条件误删全表喵。
	if strings.TrimSpace(scope) == "" || entityID <= 0 {
		return nil
	}
	return DB.Where("scope = ? AND entity_id = ?", scope, entityID).Delete(&EntityProbeState{}).Error
}

// DeleteVirtualEntityProbeStates 删除虚拟模型整体及其全部候选节点的状态行喵。
func DeleteVirtualEntityProbeStates(virtualModelID int64) error {
	// 喵~防御：无效虚拟模型标识直接返回，避免空条件误删全表喵。
	if virtualModelID <= 0 {
		return nil
	}
	// 整体行按 entity_id 匹配，候选行按 virtual_id 匹配喵。
	return DB.Where("(scope = ? AND entity_id = ?) OR (scope = ? AND virtual_id = ?)",
		EntityProbeScopeVirtual, virtualModelID, EntityProbeScopeVirtualCandidate, virtualModelID).
		Delete(&EntityProbeState{}).Error
}
