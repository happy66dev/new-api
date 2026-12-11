package model

import (
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// StatusCheckProbeState stores the idle and backoff state for one explicitly
// configured status-check group. It deliberately stores timestamps rather than
// request details, so automatic probes cannot expose request content.
type StatusCheckProbeState struct {
	Group                 string `json:"group" gorm:"column:group;size:64;primaryKey"`
	LastPassiveAt         int64  `json:"last_passive_at" gorm:"bigint;default:0"`
	LastProbeAt           int64  `json:"last_probe_at" gorm:"bigint;default:0"`
	ConsecutiveProbeCount int    `json:"consecutive_probe_count" gorm:"default:0"`
}

func (StatusCheckProbeState) TableName() string {
	return "status_check_probe_states"
}

func GetStatusCheckProbeStates(groups []string) (map[string]StatusCheckProbeState, error) {
	states := make(map[string]StatusCheckProbeState, len(groups))
	if len(groups) == 0 {
		return states, nil
	}

	var rows []StatusCheckProbeState
	if err := DB.Where(commonGroupCol+" IN ?", groups).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		states[row.Group] = row
	}
	return states, nil
}

// InitializeStatusCheckProbeState establishes the idle window when flexible
// probing is first enabled for a group. The first probe therefore waits for
// the configured idle interval instead of charging immediately after enable.
func InitializeStatusCheckProbeState(group string, now int64) error {
	group = strings.TrimSpace(group)
	if group == "" {
		return nil
	}
	return DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&StatusCheckProbeState{
		Group:       group,
		LastProbeAt: now,
	}).Error
}

// TouchStatusCheckProbePassiveActivity advances the last real-request time.
// The conditional update preserves newer activity written by another node.
func TouchStatusCheckProbePassiveActivity(group string, timestamp int64) error {
	group = strings.TrimSpace(group)
	if group == "" || timestamp <= 0 {
		return nil
	}
	// PostgreSQL 会把 ON CONFLICT DO UPDATE 里未限定的旧列判为歧义（SQLSTATE 42702），
	// 且该错误在计划分析阶段抛出，表里没有行也照样失败，因此改用「UPDATE → 缺失则 INSERT」喵。
	session := DB.Session(&gorm.Session{SkipDefaultTransaction: true})
	updated := session.Model(&StatusCheckProbeState{}).
		Where(commonGroupCol+" = ?", group).
		Update("last_passive_at", gorm.Expr("CASE WHEN last_passive_at < ? THEN ? ELSE last_passive_at END", timestamp, timestamp))
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected > 0 {
		return nil
	}
	// 喵~防御：DoNothing 插入在 MySQL 上 RowsAffected==0 有两种含义（成功静默插入 / 唯一键被并发占掉），
	// 无论哪种都直接按「已存在」处理；插入失败时 Error 会先行返回，这里不做二次判断喵。
	inserted := session.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "group"}},
		DoNothing: true,
	}).Create(&StatusCheckProbeState{
		Group:         group,
		LastPassiveAt: timestamp,
	})
	if inserted.Error != nil {
		return inserted.Error
	}
	// 喵~防御：INSERT 被并发的先到者占掉时（RowsAffected==0），上面那次 UPDATE 的增量丢失，
	// 回放一次与首步完全同语义的 UPDATE 把它补回来；CASE 保证 last_passive_at 只前进不回退喵。
	// 回放沿用 SkipDefaultTransaction 的普通 UPDATE，不引入事务或行锁；命中 0 行（行又被删除）时
	// 按 fire-and-forget 处理，不依赖其 RowsAffected 做二次决策喵。
	if inserted.RowsAffected == 0 {
		replayed := session.Model(&StatusCheckProbeState{}).
			Where(commonGroupCol+" = ?", group).
			Update("last_passive_at", gorm.Expr("CASE WHEN last_passive_at < ? THEN ? ELSE last_passive_at END", timestamp, timestamp))
		if replayed.Error != nil {
			return replayed.Error
		}
	}
	return nil
}

// RecordStatusCheckProbeResult increments the automatic-probe backoff count.
// A real request after the previous probe resets the count to this probe.
func RecordStatusCheckProbeResult(group string, timestamp int64) error {
	group = strings.TrimSpace(group)
	if group == "" || timestamp <= 0 {
		return nil
	}
	// 同一 42702 缺陷：旧列未限定引用在 PostgreSQL 上不可用，改为「UPDATE → 缺失则 INSERT」喵。
	// 另外把"上次探测前是否有真实请求"的比较放在 UPDATE 里，避免 CASE 依赖同一语句内的赋值顺序喵。
	session := DB.Session(&gorm.Session{SkipDefaultTransaction: true})
	updated := session.Model(&StatusCheckProbeState{}).
		Where(commonGroupCol+" = ?", group).
		Updates(map[string]any{
			"last_probe_at": timestamp,
			"consecutive_probe_count": gorm.Expr(
				"CASE WHEN last_passive_at > last_probe_at THEN 1 ELSE consecutive_probe_count + 1 END",
			),
		})
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected > 0 {
		return nil
	}
	// 喵~防御：DoNothing 插入在 MySQL 上 RowsAffected==0 有两种含义（成功静默插入 / 唯一键被并发占掉），
	// 无论哪种都直接按「已存在」处理；插入失败时 Error 会先行返回，这里不做二次判断喵。
	inserted := session.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "group"}},
		DoNothing: true,
	}).Create(&StatusCheckProbeState{
		Group:                 group,
		LastProbeAt:           timestamp,
		ConsecutiveProbeCount: 1,
	})
	if inserted.Error != nil {
		return inserted.Error
	}
	// 喵~防御：INSERT 被并发的先到者占掉时（RowsAffected==0），上面那次 UPDATE 的增量丢失，
	// 回放一次与首步完全同语义的 UPDATE 把它补回来喵。
	// map 键按字母序排列时 consecutive_probe_count 排在 last_probe_at 之前：MySQL 的 SET 从左到右
	// 求值且能看到新值，必须让依赖旧 last_probe_at 的 CASE 先求值，才能保住三方言一致的「重置为 1」语义喵。
	// 回放沿用 SkipDefaultTransaction 的普通 UPDATE，不引入事务或行锁；命中 0 行时按 fire-and-forget
	// 处理，不依赖其 RowsAffected 做二次决策喵。
	if inserted.RowsAffected == 0 {
		replayed := session.Model(&StatusCheckProbeState{}).
			Where(commonGroupCol+" = ?", group).
			Updates(map[string]any{
				"last_probe_at": timestamp,
				"consecutive_probe_count": gorm.Expr(
					"CASE WHEN last_passive_at > last_probe_at THEN 1 ELSE consecutive_probe_count + 1 END",
				),
			})
		if replayed.Error != nil {
			return replayed.Error
		}
	}
	return nil
}
