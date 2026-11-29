package perfmetrics

import (
	"context"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/perf_metrics_setting"
	"github.com/go-redis/redis/v8"
)

var hotBuckets sync.Map

// seriesSchema is a stable client cache/schema marker. Do not change it when
// hiding fields or making response-only privacy hardening changes.
const seriesSchema = "dbcd0a3c01b55203"

func Init() {
	go flushLoop()
}

func RecordRelaySample(info *relaycommon.RelayInfo, success bool, outputTokens int64, usage *dto.Usage) {
	if info == nil {
		return
	}
	if !info.IsChannelTest {
		NoteStatusCheckPassiveActivity(info.UsingGroup)
	}
	// 采样起点优先取尝试级起点：虚拟候选 retry 复用同一个 RelayInfo 时避免延迟跨 try 累加喵。
	sampleStartTime := info.StartTime
	if !info.PerfAttemptStartTime.IsZero() {
		sampleStartTime = info.PerfAttemptStartTime
	}
	now := time.Now()
	// 首字节必须晚于本次尝试起点才算本 try 的 TTFT，避免继承上一次尝试的首字节喵。
	hasTtft := info.IsStream && info.FirstResponseTime.After(sampleStartTime)
	ttftMs := int64(0)
	if hasTtft {
		ttftMs = info.FirstResponseTime.Sub(sampleStartTime).Milliseconds()
	}
	latencyMs := now.Sub(sampleStartTime).Milliseconds()
	generationMs := latencyMs
	if hasTtft {
		generationMs = now.Sub(info.FirstResponseTime).Milliseconds()
	}
	// 流转伪流：客户端首字节发生在全量回放时，原口径会把生成窗口压缩成毫秒级；
	// 上游首帧→上游结束帧才是真实生成窗口，仅用它覆盖 TPS 分母，延迟与 TTFT 仍保留客户端感知口径喵。
	if info.IsStream && !info.PerfUpstreamStreamStartTime.IsZero() && info.PerfUpstreamStreamEndTime.After(info.PerfUpstreamStreamStartTime) {
		generationMs = info.PerfUpstreamStreamEndTime.Sub(info.PerfUpstreamStreamStartTime).Milliseconds()
	}
	// 喵~防御：窗口非正时回退总延迟，避免零时长或负时长污染吞吐计算喵。
	if generationMs <= 0 {
		generationMs = latencyMs
	}
	cachedTokens, inputTokens := CacheTokenUsage(usage)
	Record(Sample{
		Model:        info.OriginModelName,
		Group:        info.UsingGroup,
		LatencyMs:    latencyMs,
		TtftMs:       ttftMs,
		HasTtft:      hasTtft,
		Success:      success,
		OutputTokens: outputTokens,
		GenerationMs: generationMs,
		CacheHit:     HasCacheHit(usage),
		CacheSample:  usage != nil,
		CachedTokens: cachedTokens,
		InputTokens:  inputTokens,
	})
}

// CacheTokenUsage 从 usage 提取缓存命中与输入 token 数，采用多厂商 fallback 口径喵。
// 供 perf 统计与实体被动统计共享同一缓存命中率口径喵。
func CacheTokenUsage(usage *dto.Usage) (int64, int64) {
	if usage == nil {
		return 0, 0
	}
	inputTokens := int64(usage.PromptTokens)
	if inputTokens <= 0 {
		inputTokens = int64(usage.InputTokens)
	}
	if inputTokens <= 0 {
		return 0, 0
	}
	cachedTokens := int64(usage.PromptTokensDetails.CachedTokens)
	if cachedTokens <= 0 {
		cachedTokens = int64(usage.PromptCacheHitTokens)
	}
	if cachedTokens <= 0 && usage.InputTokensDetails != nil {
		cachedTokens = int64(usage.InputTokensDetails.CachedTokens)
	}
	if cachedTokens < 0 {
		cachedTokens = 0
	}
	if cachedTokens > inputTokens {
		inputTokens = adjustedCacheInputTokens(inputTokens, cachedTokens)
	}
	return cachedTokens, inputTokens
}

const maxPerfMetricInt64 = int64(1<<63 - 1)

func adjustedCacheInputTokens(inputTokens int64, cachedTokens int64) int64 {
	if cachedTokens <= 0 {
		return inputTokens
	}
	if inputTokens > maxPerfMetricInt64-cachedTokens {
		return maxPerfMetricInt64
	}
	return inputTokens + cachedTokens
}

// HasCacheHit 判断 usage 是否包含缓存命中 token（任意厂商字段）喵。
func HasCacheHit(usage *dto.Usage) bool {
	if usage == nil {
		return false
	}
	if usage.PromptTokensDetails.CachedTokens > 0 || usage.PromptCacheHitTokens > 0 {
		return true
	}
	return usage.InputTokensDetails != nil && usage.InputTokensDetails.CachedTokens > 0
}

func Record(sample Sample) {
	key := recordHotBucket(sample)
	if key.model == "" {
		return
	}
	recordRedis(key, sample)
}

// recordHotBucket 把单个样本累加进内存小时桶并返回其桶键喵。
// 关闭采样或模型名为空时返回零值 bucketKey（model 为空），由调用方据此跳过 Redis 写入喵。
// 开关按样本逐个读取：批量入口也必须逐样本判活，不能只在一处判断喵。
func recordHotBucket(sample Sample) bucketKey {
	setting := perf_metrics_setting.GetSetting()
	if !setting.Enabled || sample.Model == "" {
		return bucketKey{}
	}
	if sample.Group == "" {
		sample.Group = "default"
	}
	if sample.LatencyMs < 0 {
		sample.LatencyMs = 0
	}

	key := bucketKey{
		model:    sample.Model,
		group:    sample.Group,
		bucketTs: bucketStart(time.Now().Unix()),
	}
	actual, _ := hotBuckets.LoadOrStore(key, &atomicBucket{})
	actual.(*atomicBucket).add(sample)
	return key
}

// pendingSample 记录一个待写入 Redis 的样本及其桶键喵。
type pendingSample struct {
	key    bucketKey
	sample Sample
}

// RecordBatch 把同一请求内产生的多个样本合并成一次内存累加与一次 Redis 管道喵。
// 语义与对每个样本依次调用 Record 完全等价：内存桶逐个累加，Redis 命令合成一个 MULTI/EXEC喵。
// 目的是避免每次候选尝试都各开一条同步管道（每次 1 秒超时、占用连接池）喵。
func RecordBatch(samples []Sample) {
	// 内存桶必须无条件累加：整批即使没开 Redis 也要写进小时桶喵。
	pending := make([]pendingSample, 0, len(samples))
	for _, sample := range samples {
		key := recordHotBucket(sample)
		if key.model == "" {
			continue
		}
		pending = append(pending, pendingSample{key: key, sample: sample})
	}
	if len(pending) == 0 {
		return
	}
	if !common.RedisEnabled || common.RDB == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	pipe := common.RDB.TxPipeline()
	for _, item := range pending {
		appendRedisSampleCommands(pipe, ctx, redisBucketKey(item.key), item.sample)
	}
	_, _ = pipe.Exec(ctx)
}

func Query(params QueryParams) (QueryResult, error) {
	if params.Hours <= 0 {
		params.Hours = 24
	}
	if params.Hours > 24*30 {
		params.Hours = 24 * 30
	}
	endTs := time.Now().Unix()
	startTs := endTs - int64(params.Hours)*3600

	merged := map[bucketKey]counters{}
	rows, err := model.GetPerfMetrics(params.Model, params.Group, startTs, endTs)
	if err != nil {
		return QueryResult{}, err
	}
	for _, row := range rows {
		mergeCounters(merged, bucketKey{
			model:    row.ModelName,
			group:    row.Group,
			bucketTs: row.BucketTs,
		}, counters{
			requestCount:          row.RequestCount,
			successCount:          row.SuccessCount,
			totalLatencyMs:        row.TotalLatencyMs,
			ttftSumMs:             row.TtftSumMs,
			ttftCount:             row.TtftCount,
			outputTokens:          row.OutputTokens,
			generationMs:          row.GenerationMs,
			cacheHitCount:         row.CacheHitCount,
			cacheSampleCount:      row.CacheSampleCount,
			cachedTokens:          row.CachedTokens,
			inputTokens:           row.InputTokens,
			cacheCreation5mTokens: row.CacheCreation5mTokens,
			cacheCreation1hTokens: row.CacheCreation1hTokens,
		})
	}

	hotBuckets.Range(func(key, value any) bool {
		k := key.(bucketKey)
		if k.model != params.Model || k.bucketTs < startTs || k.bucketTs > endTs {
			return true
		}
		if params.Group != "" && k.group != params.Group {
			return true
		}
		mergeCounters(merged, k, value.(*atomicBucket).snapshot())
		return true
	})

	return buildQueryResult(params.Model, merged), nil
}

func QuerySummaryAll(hours int, groups []string) (SummaryAllResult, error) {
	if hours <= 0 {
		hours = 24
	}
	if hours > 24*30 {
		hours = 24 * 30
	}
	endTs := time.Now().Unix()
	startTs := endTs - int64(hours)*3600
	allowedGroups := allowedGroupSet(groups)

	rows, err := model.GetPerfMetricsSummaryBucketsAll(startTs, endTs, groups)
	if err != nil {
		return SummaryAllResult{}, err
	}

	totals := map[string]counters{}
	modelBuckets := map[string]map[int64]counters{}
	for _, row := range rows {
		if row.ModelName == StatusCheckProbeModel {
			continue
		}
		value := counters{
			requestCount:   row.RequestCount,
			successCount:   row.SuccessCount,
			totalLatencyMs: row.TotalLatencyMs,
			outputTokens:   row.OutputTokens,
			generationMs:   row.GenerationMs,
		}
		mergeModelTotals(totals, row.ModelName, value)
		mergeModelBucket(modelBuckets, row.ModelName, row.BucketTs, value)
	}

	hotBuckets.Range(func(key, value any) bool {
		k := key.(bucketKey)
		if k.model == StatusCheckProbeModel {
			return true
		}
		if k.bucketTs < startTs || k.bucketTs > endTs {
			return true
		}
		if allowedGroups != nil {
			if _, ok := allowedGroups[k.group]; !ok {
				return true
			}
		}
		snap := value.(*atomicBucket).snapshot()
		if snap.requestCount == 0 {
			return true
		}
		mergeModelTotals(totals, k.model, snap)
		mergeModelBucket(modelBuckets, k.model, k.bucketTs, snap)
		return true
	})

	models := make([]ModelSummary, 0, len(totals))
	for name, total := range totals {
		if total.requestCount == 0 {
			continue
		}
		avgLatency := total.totalLatencyMs / total.requestCount
		successRate := float64(total.successCount) / float64(total.requestCount) * 100
		avgTps := 0.0
		if total.generationMs > 0 {
			avgTps = float64(total.outputTokens) / (float64(total.generationMs) / 1000.0)
		}
		models = append(models, ModelSummary{
			ModelName:           name,
			AvgLatencyMs:        avgLatency,
			SuccessRate:         math.Round(successRate*100) / 100,
			AvgTps:              math.Round(avgTps*100) / 100,
			RecentSuccessSeries: recentSuccessSeries(modelBuckets[name]),
			RequestCount:        total.requestCount,
		})
	}
	sort.Slice(models, func(i, j int) bool {
		return models[i].RequestCount > models[j].RequestCount
	})

	return SummaryAllResult{Models: models}, nil
}

func mergeModelTotals(totals map[string]counters, modelName string, value counters) {
	if value.requestCount == 0 {
		return
	}
	current := totals[modelName]
	current.requestCount += value.requestCount
	current.successCount += value.successCount
	current.totalLatencyMs += value.totalLatencyMs
	current.ttftSumMs += value.ttftSumMs
	current.ttftCount += value.ttftCount
	current.outputTokens += value.outputTokens
	current.generationMs += value.generationMs
	totals[modelName] = current
}

func mergeModelBucket(modelBuckets map[string]map[int64]counters, modelName string, bucketTs int64, value counters) {
	if value.requestCount == 0 {
		return
	}
	if _, ok := modelBuckets[modelName]; !ok {
		modelBuckets[modelName] = map[int64]counters{}
	}
	current := modelBuckets[modelName][bucketTs]
	current.requestCount += value.requestCount
	current.successCount += value.successCount
	current.totalLatencyMs += value.totalLatencyMs
	current.ttftSumMs += value.ttftSumMs
	current.ttftCount += value.ttftCount
	current.outputTokens += value.outputTokens
	current.generationMs += value.generationMs
	modelBuckets[modelName][bucketTs] = current
}

func recentSuccessSeries(buckets map[int64]counters) []SuccessRatePoint {
	if len(buckets) == 0 {
		return nil
	}
	hourly := map[int64]counters{}
	for ts, value := range buckets {
		hourTs := ts - ts%3600
		merged := hourly[hourTs]
		merged.requestCount += value.requestCount
		merged.successCount += value.successCount
		hourly[hourTs] = merged
	}
	timestamps := make([]int64, 0, len(hourly))
	for hourTs, value := range hourly {
		if value.requestCount == 0 {
			continue
		}
		timestamps = append(timestamps, hourTs)
	}
	if len(timestamps) == 0 {
		return nil
	}
	sort.Slice(timestamps, func(i, j int) bool {
		return timestamps[i] < timestamps[j]
	})
	points := make([]SuccessRatePoint, 0, len(timestamps))
	for _, hourTs := range timestamps {
		points = append(points, SuccessRatePoint{
			Ts:          hourTs,
			SuccessRate: math.Round(successRate(hourly[hourTs])*100) / 100,
		})
	}
	return points
}

func allowedGroupSet(groups []string) map[string]struct{} {
	if groups == nil {
		return nil
	}
	allowed := make(map[string]struct{}, len(groups))
	for _, group := range groups {
		allowed[group] = struct{}{}
	}
	return allowed
}

func bucketStart(ts int64) int64 {
	bucketSeconds := perf_metrics_setting.GetBucketSeconds()
	if bucketSeconds <= 0 {
		bucketSeconds = 3600
	}
	return ts - (ts % bucketSeconds)
}

func mergeCounters(merged map[bucketKey]counters, key bucketKey, value counters) {
	if value.requestCount == 0 {
		return
	}
	current := merged[key]
	current.requestCount += value.requestCount
	current.successCount += value.successCount
	current.totalLatencyMs += value.totalLatencyMs
	current.ttftSumMs += value.ttftSumMs
	current.ttftCount += value.ttftCount
	current.outputTokens += value.outputTokens
	current.generationMs += value.generationMs
	current.cacheHitCount += value.cacheHitCount
	current.cacheSampleCount += value.cacheSampleCount
	current.cachedTokens += value.cachedTokens
	current.inputTokens += value.inputTokens
	current.cacheCreation5mTokens += value.cacheCreation5mTokens
	current.cacheCreation1hTokens += value.cacheCreation1hTokens
	merged[key] = current
}

func buildQueryResult(modelName string, merged map[bucketKey]counters) QueryResult {
	groupBuckets := map[string]map[int64]counters{}
	for key, value := range merged {
		if value.requestCount == 0 {
			continue
		}
		if _, ok := groupBuckets[key.group]; !ok {
			groupBuckets[key.group] = map[int64]counters{}
		}
		groupBuckets[key.group][key.bucketTs] = value
	}

	groups := make([]string, 0, len(groupBuckets))
	for group := range groupBuckets {
		groups = append(groups, group)
	}
	sort.Strings(groups)

	results := make([]GroupResult, 0, len(groups))
	for _, group := range groups {
		buckets := groupBuckets[group]
		timestamps := make([]int64, 0, len(buckets))
		for ts := range buckets {
			timestamps = append(timestamps, ts)
		}
		sort.Slice(timestamps, func(i, j int) bool {
			return timestamps[i] < timestamps[j]
		})

		total := counters{}
		series := make([]BucketPoint, 0, len(timestamps))
		for _, ts := range timestamps {
			value := buckets[ts]
			total.requestCount += value.requestCount
			total.successCount += value.successCount
			total.totalLatencyMs += value.totalLatencyMs
			total.ttftSumMs += value.ttftSumMs
			total.ttftCount += value.ttftCount
			total.outputTokens += value.outputTokens
			total.generationMs += value.generationMs
			series = append(series, bucketPoint(ts, value))
		}

		results = append(results, GroupResult{
			Group:        group,
			AvgTtftMs:    avg(total.ttftSumMs, total.ttftCount),
			AvgLatencyMs: avg(total.totalLatencyMs, total.requestCount),
			SuccessRate:  successRate(total),
			AvgTps:       avgTps(total),
			Series:       series,
		})
	}

	return QueryResult{
		ModelName:    modelName,
		SeriesSchema: seriesSchema,
		Groups:       results,
	}
}

func bucketPoint(ts int64, value counters) BucketPoint {
	return BucketPoint{
		Ts:           ts,
		AvgTtftMs:    avg(value.ttftSumMs, value.ttftCount),
		AvgLatencyMs: avg(value.totalLatencyMs, value.requestCount),
		SuccessRate:  successRate(value),
		AvgTps:       avgTps(value),
	}
}

func avg(sum int64, count int64) int64 {
	if count <= 0 {
		return 0
	}
	return sum / count
}

func successRate(value counters) float64 {
	if value.requestCount <= 0 {
		return 0
	}
	return float64(value.successCount) / float64(value.requestCount) * 100
}

func avgTps(value counters) float64 {
	if value.outputTokens <= 0 || value.generationMs <= 0 {
		return 0
	}
	return float64(value.outputTokens) / (float64(value.generationMs) / 1000)
}

func recordRedis(key bucketKey, sample Sample) {
	if !common.RedisEnabled || common.RDB == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	pipe := common.RDB.TxPipeline()
	appendRedisSampleCommands(pipe, ctx, redisBucketKey(key), sample)
	_, _ = pipe.Exec(ctx)
}

// appendRedisSampleCommands 把单个样本的计数命令追加进调用方的管道，由调用方统一 Exec 喵。
// 单样本入口与批量入口共用这一份命令定义，避免两处口径漂移喵。
func appendRedisSampleCommands(pipe redis.Pipeliner, ctx context.Context, redisKey string, sample Sample) {
	pipe.HIncrBy(ctx, redisKey, "req", 1)
	if sample.Success {
		pipe.HIncrBy(ctx, redisKey, "ok", 1)
	}
	if sample.LatencyMs > 0 {
		pipe.HIncrBy(ctx, redisKey, "lat", sample.LatencyMs)
	}
	if sample.HasTtft && sample.TtftMs >= 0 {
		pipe.HIncrBy(ctx, redisKey, "ttft", sample.TtftMs)
		pipe.HIncrBy(ctx, redisKey, "ttft_n", 1)
	}
	if sample.OutputTokens > 0 && sample.GenerationMs > 0 {
		pipe.HIncrBy(ctx, redisKey, "out", sample.OutputTokens)
		pipe.HIncrBy(ctx, redisKey, "gen_ms", sample.GenerationMs)
	}
	if sample.CacheHit {
		pipe.HIncrBy(ctx, redisKey, "cache", 1)
	}
	if sample.CacheSample {
		pipe.HIncrBy(ctx, redisKey, "cache_n", 1)
	}
	if sample.InputTokens > 0 {
		pipe.HIncrBy(ctx, redisKey, "input_tok", sample.InputTokens)
		if sample.CachedTokens > 0 {
			pipe.HIncrBy(ctx, redisKey, "cache_tok", sample.CachedTokens)
		}
	}
	// 缓存写入分类 token 同步进 Redis 活跃桶，保证重启窗口查询口径一致喵。
	if sample.CacheCreation5mTokens > 0 {
		pipe.HIncrBy(ctx, redisKey, "cache_creation_5m", sample.CacheCreation5mTokens)
	}
	if sample.CacheCreation1hTokens > 0 {
		pipe.HIncrBy(ctx, redisKey, "cache_creation_1h", sample.CacheCreation1hTokens)
	}
	pipe.Expire(ctx, redisKey, time.Hour)
}

func redisBucketKey(key bucketKey) string {
	return fmt.Sprintf("perf:%s:%s:%d", key.model, key.group, key.bucketTs)
}
