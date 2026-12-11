package model

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/console_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"

	"gorm.io/gorm"
)

func applyExplicitLogTextFilter(tx *gorm.DB, column string, value string) (*gorm.DB, error) {
	if value == "" {
		return tx, nil
	}
	if strings.Contains(value, "%") {
		condition, pattern, err := buildLogLikeCondition(column, value)
		if err != nil {
			return nil, err
		}
		return tx.Where(condition, pattern), nil
	}
	return tx.Where(column+" = ?", value), nil
}

func buildLogLikeCondition(column string, value string) (string, string, error) {
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		pattern, err := sanitizeClickHouseLikePattern(value)
		if err != nil {
			return "", "", err
		}
		return column + " LIKE ?", pattern, nil
	}

	pattern, err := sanitizeLikePattern(value)
	if err != nil {
		return "", "", err
	}
	return column + " LIKE ? ESCAPE '!'", pattern, nil
}

func sanitizeClickHouseLikePattern(input string) (string, error) {
	input = strings.ReplaceAll(input, `\`, `\\`)
	input = strings.ReplaceAll(input, `_`, `\_`)

	if err := validateLikePattern(input); err != nil {
		return "", err
	}
	return input, nil
}

type Log struct {
	Id                int    `json:"id" gorm:"index:idx_created_at_id,priority:2;index:idx_user_id_id,priority:2"`
	UserId            int    `json:"user_id" gorm:"index;index:idx_user_id_id,priority:1"`
	CreatedAt         int64  `json:"created_at" gorm:"bigint;index:idx_created_at_id,priority:1;index:idx_created_at_type"`
	Type              int    `json:"type" gorm:"index:idx_created_at_type"`
	Content           string `json:"content"`
	Username          string `json:"username" gorm:"index;index:index_username_model_name,priority:2;default:''"`
	TokenName         string `json:"token_name" gorm:"index;default:''"`
	ModelName         string `json:"model_name" gorm:"index;index:index_username_model_name,priority:1;default:''"`
	Quota             int    `json:"quota" gorm:"default:0"`
	PromptTokens      int    `json:"prompt_tokens" gorm:"default:0"`
	CompletionTokens  int    `json:"completion_tokens" gorm:"default:0"`
	UseTime           int    `json:"use_time" gorm:"default:0"`
	IsStream          bool   `json:"is_stream"`
	ChannelId         int    `json:"channel" gorm:"index"`
	ChannelName       string `json:"channel_name" gorm:"->"`
	TokenId           int    `json:"token_id" gorm:"default:0;index"`
	Group             string `json:"group" gorm:"index"`
	Ip                string `json:"ip" gorm:"index;default:''"`
	RequestId         string `json:"request_id,omitempty" gorm:"type:varchar(64);index:idx_logs_request_id;default:''"`
	UpstreamRequestId string `json:"upstream_request_id,omitempty" gorm:"type:varchar(128);index:idx_logs_upstream_request_id;default:''"`
	Other             string `json:"other"`
	// StatsScope 标记日志行的统计口径来源：global_virtual 表示全局虚拟模型，空表示普通请求或个人虚拟模型喵。
	// 实时吞吐统计据此决定是否把 virtual/ 前缀的行计入，历史行默认空串喵。
	StatsScope   string `json:"stats_scope" gorm:"type:varchar(32);index;default:''"`
	ModelIcon    string `json:"model_icon,omitempty" gorm:"-"`
	ProviderIcon string `json:"provider_icon,omitempty" gorm:"-"`
}

// GetLogMultiKeyIndex returns the submit-time multi-key index recorded in a
// task consumption log so async polling can recover the original credential.
func GetLogMultiKeyIndex(requestID string, channelID int) (int, bool, error) {
	if LOG_DB == nil || requestID == "" || channelID == 0 {
		return 0, false, nil
	}
	var entry Log
	err := LOG_DB.Select("other").
		Where("request_id = ? AND channel_id = ? AND type = ?", requestID, channelID, LogTypeConsume).
		Take(&entry).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	var payload struct {
		AdminInfo struct {
			MultiKeyIndex *int `json:"multi_key_index"`
		} `json:"admin_info"`
	}
	if err := common.UnmarshalJsonStr(entry.Other, &payload); err != nil {
		return 0, false, err
	}
	if payload.AdminInfo.MultiKeyIndex == nil {
		return 0, false, nil
	}
	return *payload.AdminInfo.MultiKeyIndex, true, nil
}

// don't use iota, avoid change log type value
const (
	LogTypeUnknown        = 0
	LogTypeTopup          = 1
	LogTypeConsume        = 2
	LogTypeManage         = 3
	LogTypeSystem         = 4
	LogTypeError          = 5
	LogTypeRefund         = 6
	LogTypeLogin          = 7
	LogTypeCustomUpstream = 8  // 自定上游：用户上游模型的使用日志（自用与共享都归入此类型）喵。
	LogTypeVirtualModel   = 9  // 虚拟模型：所有虚拟模型请求（internal 与 custom 候选）都归入此类型喵。
	LogTypeTransfer       = 10 // 用户间转账：转出方与收款方各记一条，便于双方与管理端查看明细喵。
)

func ensureLogRequestId(log *Log) {
	if log != nil && log.RequestId == "" {
		log.RequestId = common.NewRequestId()
	}
}

func createLog(log *Log) error {
	ensureLogRequestId(log)
	return LOG_DB.Create(log).Error
}

func clickHouseLogOrder(prefix string) string {
	return prefix + "created_at desc, " + prefix + "request_id desc"
}

func assignDisplayLogIds(logs []*Log, startIdx int) {
	for i := range logs {
		logs[i].Id = startIdx + i + 1
	}
}

func formatUserLogs(logs []*Log, startIdx int) {
	for i := range logs {
		logs[i].ChannelName = ""
		logs[i].Other = formatLogOtherJSON(logs[i].Other, logOtherVisibilityUser)
	}
	assignDisplayLogIds(logs, startIdx)
}

// FormatAdminLogs removes root-only diagnostics while retaining operational
// admin_info. Root callers must not pass their results through this formatter.
func FormatAdminLogs(logs []*Log) {
	for i := range logs {
		logs[i].Other = formatLogOtherJSON(logs[i].Other, logOtherVisibilityAdmin)
	}
}

// FormatRootLogs normalizes legacy metadata into the current scoped shape
// without removing root-only diagnostics.
func FormatRootLogs(logs []*Log) {
	for i := range logs {
		logs[i].Other = formatLogOtherJSON(logs[i].Other, logOtherVisibilityRoot)
	}
}

func GetLogByTokenId(tokenId int) (logs []*Log, err error) {
	order := "id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("")
	}
	err = LOG_DB.Model(&Log{}).Where("token_id = ?", tokenId).Order(order).Limit(common.MaxRecentItems).Find(&logs).Error
	formatUserLogs(logs, 0)
	fillLogModelIcons(logs)
	return logs, err
}

func RecordLog(userId int, logType int, content string) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(userId, false)
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   content,
	}
	err := createLog(log)
	if err != nil {
		common.SysLog("failed to record log: " + err.Error())
	}
}

// RecordLogWithAdminInfo stores operator metadata under other.admin_info and
// an optional, user-visible operation descriptor under other.op for localization.
func RecordLogWithAdminInfo(userId int, logType int, content string, adminInfo *AuditAdminInfo, operation *AuditOperation, request ...*gin.Context) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(userId, false)
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   content,
	}
	if logType == LogTypeManage {
		var c *gin.Context
		if len(request) > 0 {
			c = request[0]
		}
		actorRole := 0
		if c != nil {
			actorRole = c.GetInt("role")
		}
		RecordAuditLog(c, AuditLog{UserId: userId, Username: username, ActorRole: actorRole, Category: AuditCategoryOperation, Content: content, Other: AuditOther{AdminInfo: adminInfo, Op: operation}, Success: true})
		return
	}
	if len(request) > 0 && request[0] != nil {
		log.RequestId = request[0].GetString(common.RequestIdKey)
	}
	if adminInfo != nil || operation != nil {
		data, err := common.Marshal(AuditOther{AdminInfo: adminInfo, Op: operation})
		if err != nil {
			common.SysError("failed to encode log admin info: " + err.Error())
			return
		}
		log.Other = string(data)
	}
	if err := createLog(log); err != nil {
		common.SysLog("failed to record log: " + err.Error())
	}
}

// RecordLoginLog writes new login events to the independent audit table.
// username 由调用方传入（登录流程已持有用户对象），避免额外的数据库查询。
// content 为英文兜底文本（用于导出）；action+params 供前端本地化渲染。
// other 包含 login_method、user_agent 等结构化信息。
func RecordLoginLog(userId, actorRole int, username string, content string, ip string, action string, params map[string]any, other AuditOther, request ...*gin.Context) {
	other.Op = &AuditOperation{Action: action, Params: params}
	var c *gin.Context
	if len(request) > 0 {
		c = request[0]
	}
	RecordAuditLog(c, AuditLog{UserId: userId, Username: username, ActorRole: actorRole, Category: AuditCategoryLogin, Action: action, Content: content, Ip: ip, Other: other, Success: true})
}

// RecordOperationAuditLog writes new operation/security events to the audit table.
// logUserId 为日志归属者，管理审计日志应归属实际操作者；目标资源/用户放入
// action params。username 内部按 logUserId 查询。content 为英文兜底文本（供导出使用）。
// action+params 写入 Other.op，供前端本地化渲染（普通用户可见，不含敏感信息）。
// adminInfo 存放操作者身份（写入 Other.admin_info，普通用户查询时剥离）；
// auditInfo 存放路由/方法/结果等中间件兜底信息（写入 Other.audit_info，普通用户查询时剥离）。
func RecordOperationAuditLog(logUserId, actorRole int, content string, ip string, action string, params map[string]any, adminInfo *AuditAdminInfo, auditInfo *AuditRequestInfo, request ...*gin.Context) {
	username, _ := GetUsernameById(logUserId, false)
	other := AuditOther{
		Op:        &AuditOperation{Action: action, Params: params},
		AdminInfo: adminInfo,
		AuditInfo: auditInfo,
	}
	var c *gin.Context
	if len(request) > 0 {
		c = request[0]
	}
	category := AuditCategoryOperation
	if adminInfo == nil {
		category = AuditCategorySecurity
	}
	status, success := 200, true
	if auditInfo != nil {
		status = auditInfo.Status
		success = auditInfo.Success
	}
	RecordAuditLog(c, AuditLog{UserId: logUserId, Username: username, ActorRole: actorRole, Category: category, Action: action, Content: content, Ip: ip, Status: status, Success: success, Other: other})
}

func RecordTopupLog(userId int, content string, callerIp string, paymentMethod string, callbackPaymentMethod string) {
	username, _ := GetUsernameById(userId, false)
	other := NewLogOther()
	other.MergeAdmin(map[string]any{
		"server_ip":               common.GetIp(),
		"node_name":               common.NodeName,
		"caller_ip":               callerIp,
		"payment_method":          paymentMethod,
		"callback_payment_method": callbackPaymentMethod,
		"version":                 common.Version,
	})
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeTopup,
		Content:   content,
		Ip:        callerIp,
		Other:     other.JSONString(),
	}
	err := createLog(log)
	if err != nil {
		common.SysLog("failed to record topup log: " + err.Error())
	}
}

func RecordErrorLog(c *gin.Context, userId int, channelId int, modelName string, tokenName string, content string, tokenId int, useTimeSeconds int,
	isStream bool, group string, other *LogOther) {
	logger.LogInfo(c, fmt.Sprintf("record error log: userId=%d, channelId=%d, modelName=%s, tokenName=%s, content=%s", userId, channelId, modelName, tokenName, common.LocalLogPreview(content)))
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	upstreamRequestId := c.GetString(common.UpstreamRequestIdKey)
	otherStr := other.JSONString()
	// 判断是否需要记录 IP
	needRecordIp := false
	if settingMap, err := GetUserSetting(userId, false); err == nil {
		if settingMap.RecordIpLog {
			needRecordIp = true
		}
	}
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        common.GetTimestamp(),
		Type:             LogTypeError,
		Content:          content,
		PromptTokens:     0,
		CompletionTokens: 0,
		TokenName:        tokenName,
		ModelName:        modelName,
		Quota:            0,
		ChannelId:        channelId,
		TokenId:          tokenId,
		UseTime:          useTimeSeconds,
		IsStream:         isStream,
		Group:            group,
		Ip: func() string {
			if needRecordIp {
				return c.ClientIP()
			}
			return ""
		}(),
		RequestId:         requestId,
		UpstreamRequestId: upstreamRequestId,
		Other:             otherStr,
	}
	err := createLog(log)
	if err != nil {
		logger.LogError(c, "failed to record log: "+err.Error())
	}
}

type RecordConsumeLogParams struct {
	ChannelId        int `json:"channel_id"`
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	// DataTokenUsed 是记入数据看板/排行榜（quota_data.token_used）的 token 计数喵。
	// 为 0 时回退为 PromptTokens+CompletionTokens；anthropic 语义请求由计费层把
	// 缓存读取 token 补进此值，但消费日志行的输入列仍保持 input_tokens（不含缓存）语义喵。
	DataTokenUsed  int    `json:"-"`
	ModelName      string `json:"model_name"`
	TokenName      string `json:"token_name"`
	Quota          int    `json:"quota"`
	Content        string `json:"content"`
	TokenId        int    `json:"token_id"`
	UseTimeSeconds int    `json:"use_time_seconds"`
	// UseTimeMs 请求级总耗时的毫秒精确值，仅虚拟模型 internal 候选注入候选尝试序列使用，普通请求为零喵。
	UseTimeMs int64 `json:"-"`
	// FirstByteMs 请求级首字耗时（毫秒），仅虚拟模型 internal 候选注入候选尝试序列使用，普通请求为零喵。
	FirstByteMs int64 `json:"-"`
	// CacheTokens 本次消费的缓存命中 token 数，仅用于写入虚拟模型 internal 候选尝试序列，普通请求为零喵。
	CacheTokens int `json:"-"`
	// CacheCreationTokens 本次消费的缓存写入 token 数，同样仅用于候选尝试序列展示喵。
	CacheCreationTokens int    `json:"-"`
	IsStream            bool   `json:"is_stream"`
	Group               string `json:"group"`
	// Other 为上游引入的强类型元数据容器（按 user/admin/root 可见性分区存储）喵。
	Other *LogOther `json:"other"`
}

// InjectVirtualModelAttempts 若请求处于虚拟模型上下文，把候选尝试摘要写入 other 的 candidates 字段喵。
// 供各日志记录函数统一附加候选链故障转移过程，普通请求上下文无副作用喵。
func InjectVirtualModelAttempts(c *gin.Context, other map[string]interface{}) {
	// 喵~防御：空上下文或空 other 直接返回喵。
	if c == nil || other == nil {
		return
	}
	attempts, found := common.GetContextKeyType[*[]VirtualModelCandidateAttemptRecord](c, constant.ContextKeyVirtualCandidateAttempts)
	// 喵~防御：尝试切片未初始化时不写入，避免引入空数组噪声喵。
	if !found || attempts == nil || *attempts == nil {
		return
	}
	other["candidates"] = *attempts
}

// appendVirtualModelSuccessAttempt 在 internal 候选成功结算时把成功尝试追加到候选尝试切片喵。
// elapsedMs 与 ttftMs 分别为请求级总耗时与首字耗时（毫秒），由调用点按 relayInfo 计算喵。
// quota 与 token 为该成功候选自己结算出的额度与用量，供日志详情逐候选对账喵。
// cachedTokens 与 cacheCreationTokens 为该成功候选自己的缓存读写 token 数喵。
func appendVirtualModelSuccessAttempt(c *gin.Context, candidateModelName string, elapsedMs int64, ttftMs int64, quota int, promptTokens int, completionTokens int, cachedTokens int, cacheCreationTokens int) {
	// 喵~防御：空上下文时直接返回喵。
	if c == nil {
		return
	}
	attempts, found := common.GetContextKeyType[*[]VirtualModelCandidateAttemptRecord](c, constant.ContextKeyVirtualCandidateAttempts)
	// 喵~防御：尝试切片未初始化时静默跳过，成功记录是日志增强不阻塞主流程喵。
	if !found || attempts == nil || *attempts == nil {
		return
	}
	*attempts = append(*attempts, VirtualModelCandidateAttemptRecord{
		Seq:        common.GetContextKeyInt(c, constant.ContextKeyVirtualCandidateSeq),
		Source:     "internal",
		Label:      candidateModelName,
		Success:    true,
		StatusCode: 200,
		ElapsedMs:  elapsedMs,
		TtftMs:     ttftMs,
		// 该候选自己的额度与用量：虚拟模型日志行的 Quota 是全候选累计，候选级明细在这里喵。
		Quota:            quota,
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		// 缓存读写随候选尝试落库，详情页才能按候选展示缓存命中与写入喵。
		CachedTokens:        cachedTokens,
		CacheCreationTokens: cacheCreationTokens,
		// 个人虚拟模型的内部候选带上目标分组名，前端据此把 internal 换成显示分组；全局模型与自定义候选为空喵。
		GroupName: common.GetContextKeyString(c, constant.ContextKeyVirtualCandidateGroup),
	})
}

// virtualModelCumulativeBilling 读取本次虚拟模型请求全部候选已结算的累计额度与 token 喵。
//
// 用途喵：虚拟模型的日志行代表整次请求，因此它的额度列要写「全候选累计计费」而不是最后一个候选的额度喵。
// 输出：累计额度、输入 token、输出 token 与是否存在非零累计；普通请求或没有累计时返回零值喵。
func virtualModelCumulativeBilling(c *gin.Context) relaycommon.VirtualBillingAmount {
	// 喵~防御：空上下文没有计费累计喵。
	if c == nil {
		return relaycommon.VirtualBillingAmount{}
	}
	value, found := common.GetContextKey(c, constant.ContextKeyVirtualBilling)
	// 喵~防御：普通请求没有该 key，返回零值让调用方保持原有额度语义喵。
	if !found {
		return relaycommon.VirtualBillingAmount{}
	}
	billing, ok := value.(*relaycommon.VirtualBilling)
	// 喵~防御：类型不符时按无累计处理，避免类型断言 panic 影响日志写入喵。
	if !ok || billing == nil {
		return relaycommon.VirtualBillingAmount{}
	}
	total := billing.Total()
	return relaycommon.VirtualBillingAmount{
		Quota:            total.Quota,
		PromptTokens:     total.PromptTokens,
		CompletionTokens: total.CompletionTokens,
	}
}

// RecordConsumeLog 记录普通消费日志；虚拟模型 internal 候选请求写 type=虚拟模型 并附加候选尝试序列喵。
func RecordConsumeLog(c *gin.Context, userId int, params RecordConsumeLogParams) {
	// 喵~防御：空上下文不记录日志，避免空指针喵。
	if c == nil {
		return
	}
	if !common.LogConsumeEnabled {
		return
	}
	logger.LogInfo(c, fmt.Sprintf("record consume log: userId=%d, params=%s", userId, common.GetJsonString(params)))
	// 虚拟模型请求写 type=9 日志；渠道字段保留真实服务渠道 id，供前端据此解析渠道名喵。
	logType := LogTypeConsume
	if virtualLogType := common.GetContextKeyInt(c, constant.ContextKeyVirtualLogType); virtualLogType > 0 {
		logType = virtualLogType
		// 虚拟模型 internal 候选成功：先追加成功尝试（带该候选自己的额度与用量），再注入全部候选尝试序列到 Other 喵。
		appendVirtualModelSuccessAttempt(c, params.ModelName, params.UseTimeMs, params.FirstByteMs, params.Quota, params.PromptTokens, params.CompletionTokens, params.CacheTokens, params.CacheCreationTokens)
		// 上游把消费日志的 Other 改成强类型 *LogOther：候选尝试先收集成 map，再合并进 public 可见区喵。
		candidateAttemptsOther := make(map[string]interface{}, 1)
		InjectVirtualModelAttempts(c, candidateAttemptsOther)
		params.Other.MergePublic(candidateAttemptsOther)
		// 日志行代表整次虚拟模型请求：额度与 token 改写为全候选累计，候选级明细由 candidates 序列承载喵。
		cumulativeBilling := virtualModelCumulativeBilling(c)
		if cumulativeBilling.Quota > 0 {
			params.Quota = cumulativeBilling.Quota
		}
		if cumulativeBilling.PromptTokens > 0 || cumulativeBilling.CompletionTokens > 0 {
			params.PromptTokens = cumulativeBilling.PromptTokens
			params.CompletionTokens = cumulativeBilling.CompletionTokens
		}
	}
	// 渠道字段恒为真实服务渠道 id（internal 候选即实际 relay 的 new-api 渠道），候选链序号由 candidates 序列承载喵。
	channelId := params.ChannelId
	// 全局虚拟模型的日志行统一写统计模型名（别名或 virtual/<名字>），候选明细仍在 other.candidates 里喵。
	// 个人虚拟模型没有统计口径标记，日志模型名保持候选真实模型名的既有行为喵。
	statsScope := common.GetContextKeyString(c, constant.ContextKeyVirtualModelStatsScope)
	logModelName := params.ModelName
	if statsScope != "" {
		if configuredLogModelName := common.GetContextKeyString(c, constant.ContextKeyVirtualModelLogModelName); configuredLogModelName != "" {
			logModelName = configuredLogModelName
		}
	}
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	upstreamRequestId := c.GetString(common.UpstreamRequestIdKey)
	createdAt := common.GetTimestamp()
	otherStr := params.Other.JSONString()
	// 判断是否需要记录 IP
	needRecordIp := false
	if settingMap, err := GetUserSetting(userId, false); err == nil {
		if settingMap.RecordIpLog {
			needRecordIp = true
		}
	}
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        createdAt,
		Type:             logType,
		Content:          params.Content,
		PromptTokens:     params.PromptTokens,
		CompletionTokens: params.CompletionTokens,
		TokenName:        params.TokenName,
		ModelName:        logModelName,
		Quota:            params.Quota,
		ChannelId:        channelId,
		TokenId:          params.TokenId,
		UseTime:          params.UseTimeSeconds,
		IsStream:         params.IsStream,
		Group:            params.Group,
		Ip: func() string {
			if needRecordIp {
				return c.ClientIP()
			}
			return ""
		}(),
		RequestId:         requestId,
		UpstreamRequestId: upstreamRequestId,
		Other:             otherStr,
		StatsScope:        statsScope,
	}
	err := createLog(log)
	if err != nil {
		logger.LogError(c, "failed to record log: "+err.Error())
	}
	// 看板/排行榜 token 计数：默认同日志列（prompt+completion）；
	// 计费层显式给出 DataTokenUsed（anthropic 补了缓存读取）时以其为准喵。
	tokenUsed := params.PromptTokens + params.CompletionTokens
	if params.DataTokenUsed > 0 {
		tokenUsed = params.DataTokenUsed
	}
	if common.DataExportEnabled {
		// 统计聚合名按级别取：全局虚拟模型按虚拟模型本身时用统计模型名，按候选时用命中的候选名喵。
		quotaDataModelName := params.ModelName
		if statsScope != "" {
			if statsModelName := common.GetContextKeyString(c, constant.ContextKeyVirtualModelStatsModelName); statsModelName != "" {
				quotaDataModelName = statsModelName
			}
		}
		LogQuotaDataWithScope(QuotaDataLogParams{
			UserID:    userId,
			Username:  username,
			ModelName: quotaDataModelName,
			Quota:     params.Quota,
			CreatedAt: createdAt,
			TokenUsed: tokenUsed,
			UseGroup:  params.Group,
			TokenID:   params.TokenId,
			ChannelID: params.ChannelId,
			NodeName:  common.NodeName,
		}, statsScope != "")
	}
}

// RecordUserUpstreamModelLogParams 描述自定上游日志的可写字段喵。
type RecordUserUpstreamModelLogParams struct {
	PromptTokens     int                    `json:"prompt_tokens"`
	CompletionTokens int                    `json:"completion_tokens"`
	ModelName        string                 `json:"model_name"`
	TokenName        string                 `json:"token_name"`
	TokenId          int                    `json:"token_id"`
	Content          string                 `json:"content"`
	UseTimeSeconds   int                    `json:"use_time_seconds"`
	IsStream         bool                   `json:"is_stream"`
	Group            string                 `json:"group"`
	Other            map[string]interface{} `json:"other"`
}

// RecordUserUpstreamModelLog 记录用户上游模型的独立计费日志（type=自定上游）喵。
// 共享调用与自用调用都归入该类型，通过 Group 字段区分（共享=user-shared）喵。
// 虚拟模型 custom 候选引用上游模型时，上下文标记虚拟模型日志类型则写 type=虚拟模型喵。
func RecordUserUpstreamModelLog(c *gin.Context, userId int, params RecordUserUpstreamModelLogParams) {
	// 喵~防御：空上下文或空模型名不写日志，避免脏数据喵。
	if c == nil || params.ModelName == "" {
		return
	}
	logType := LogTypeCustomUpstream
	if virtualLogType := common.GetContextKeyInt(c, constant.ContextKeyVirtualLogType); virtualLogType > 0 {
		logType = virtualLogType
		// 虚拟模型 custom 候选引用上游模型时附加候选尝试序列喵。
		InjectVirtualModelAttempts(c, params.Other)
	}
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	createdAt := common.GetTimestamp()
	otherStr := common.MapToJsonStr(params.Other)
	// 独立 RMB 计费系统不走 new-api quota，Quota 固定为 0 喵。
	logQuota := 0
	// 虚拟模型上下文下该日志行代表整次请求：额度改写为全候选累计（含被跳过但仍计费的候选）喵。
	if common.GetContextKeyInt(c, constant.ContextKeyVirtualLogType) > 0 {
		if cumulativeBilling := virtualModelCumulativeBilling(c); cumulativeBilling.Quota > 0 {
			logQuota = cumulativeBilling.Quota
		}
	}
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        createdAt,
		Type:             logType,
		Content:          params.Content,
		PromptTokens:     params.PromptTokens,
		CompletionTokens: params.CompletionTokens,
		TokenName:        params.TokenName,
		ModelName:        params.ModelName,
		Quota:            logQuota,
		TokenId:          params.TokenId,
		UseTime:          params.UseTimeSeconds,
		IsStream:         params.IsStream,
		Group:            params.Group,
		RequestId:        requestId,
		Other:            otherStr,
	}
	if err := createLog(log); err != nil {
		logger.LogError(c, "failed to record user upstream model log: "+err.Error())
	}
}

// RecordVirtualModelLogParams 描述虚拟模型日志的可写字段喵。
type RecordVirtualModelLogParams struct {
	PromptTokens     int                    `json:"prompt_tokens"`
	CompletionTokens int                    `json:"completion_tokens"`
	ModelName        string                 `json:"model_name"`
	TokenName        string                 `json:"token_name"`
	TokenId          int                    `json:"token_id"`
	Content          string                 `json:"content"`
	UseTimeSeconds   int                    `json:"use_time_seconds"`
	IsStream         bool                   `json:"is_stream"`
	Group            string                 `json:"group"`
	Quota            int                    `json:"quota"`
	Other            map[string]interface{} `json:"other"`
}

// RecordVirtualModelLog 记录虚拟模型请求日志（type=虚拟模型）喵。
// internal 候选走原生消费日志（type 覆盖为 9），此函数服务于 custom 候选（引用上游或纯直填）喵。
func RecordVirtualModelLog(c *gin.Context, userId int, params RecordVirtualModelLogParams) {
	// 喵~防御：空上下文或空模型名不写日志，避免脏数据喵。
	if c == nil || params.ModelName == "" {
		return
	}
	// 附加候选尝试序列，供日志详情展示候选链故障转移过程喵。
	InjectVirtualModelAttempts(c, params.Other)
	// 日志行代表整次虚拟模型请求：额度改写为全候选累计（含被跳过但仍计费的候选），候选级明细由 candidates 承载喵。
	cumulativeBilling := virtualModelCumulativeBilling(c)
	if cumulativeBilling.Quota > 0 {
		params.Quota = cumulativeBilling.Quota
	}
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	createdAt := common.GetTimestamp()
	otherStr := common.MapToJsonStr(params.Other)
	// 全局虚拟模型的日志行统一写统计模型名（别名或 virtual/<名字>），并打上统计口径标记喵。
	// 个人虚拟模型没有统计口径标记，日志模型名保持既有行为喵。
	statsScope := common.GetContextKeyString(c, constant.ContextKeyVirtualModelStatsScope)
	logModelName := params.ModelName
	if statsScope != "" {
		if configuredLogModelName := common.GetContextKeyString(c, constant.ContextKeyVirtualModelLogModelName); configuredLogModelName != "" {
			logModelName = configuredLogModelName
		}
	}
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        createdAt,
		Type:             LogTypeVirtualModel,
		Content:          params.Content,
		PromptTokens:     params.PromptTokens,
		CompletionTokens: params.CompletionTokens,
		TokenName:        params.TokenName,
		ModelName:        logModelName,
		Quota:            params.Quota,
		TokenId:          params.TokenId,
		UseTime:          params.UseTimeSeconds,
		IsStream:         params.IsStream,
		Group:            params.Group,
		RequestId:        requestId,
		Other:            otherStr,
		StatsScope:       statsScope,
	}
	if err := createLog(log); err != nil {
		logger.LogError(c, "failed to record virtual model log: "+err.Error())
	}
	// 全局虚拟模型的成功请求也要进看板与排行榜：请求数照常计数，自定义候选的 token 不计入总量喵。
	finalSuccess, _ := params.Other["final_success"].(bool)
	if common.DataExportEnabled && statsScope != "" && finalSuccess {
		quotaDataModelName := logModelName
		// 统计级别为按候选时，统计聚合改用命中的候选模型名喵。
		if statsModelName := common.GetContextKeyString(c, constant.ContextKeyVirtualModelStatsModelName); statsModelName != "" {
			quotaDataModelName = statsModelName
		}
		LogQuotaDataWithScope(QuotaDataLogParams{
			UserID:    userId,
			Username:  username,
			ModelName: quotaDataModelName,
			Quota:     params.Quota,
			CreatedAt: createdAt,
			// 自定义候选不向调用者计费，token 总量也不计入，只计请求数喵。
			TokenUsed: 0,
			UseGroup:  params.Group,
			TokenID:   params.TokenId,
			NodeName:  common.NodeName,
		}, true)
	}
}

type RecordTaskBillingLogParams struct {
	UserId    int
	LogType   int
	Content   string
	ChannelId int
	ModelName string
	Quota     int
	TokenId   int
	Group     string
	Other     *LogOther
	NodeName  string // 任务发起节点；为空时回退当前节点
}

func RecordTaskBillingLog(params RecordTaskBillingLogParams) {
	if params.LogType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(params.UserId, false)
	tokenName := ""
	if params.TokenId > 0 {
		if token, err := GetTokenById(params.TokenId); err == nil {
			tokenName = token.Name
		}
	}
	createdAt := common.GetTimestamp()
	log := &Log{
		UserId:    params.UserId,
		Username:  username,
		CreatedAt: createdAt,
		Type:      params.LogType,
		Content:   params.Content,
		TokenName: tokenName,
		ModelName: params.ModelName,
		Quota:     params.Quota,
		ChannelId: params.ChannelId,
		TokenId:   params.TokenId,
		Group:     params.Group,
		Other:     params.Other.JSONString(),
	}
	err := createLog(log)
	if err != nil {
		common.SysLog("failed to record task billing log: " + err.Error())
	}
	if params.LogType == LogTypeConsume && common.DataExportEnabled {
		nodeName := params.NodeName
		if nodeName == "" {
			nodeName = common.NodeName
		}
		LogQuotaData(QuotaDataLogParams{
			UserID:    params.UserId,
			Username:  username,
			ModelName: params.ModelName,
			Quota:     params.Quota,
			CreatedAt: createdAt,
			UseGroup:  params.Group,
			TokenID:   params.TokenId,
			ChannelID: params.ChannelId,
			NodeName:  nodeName,
		})
	}
}

func GetAllLogs(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string, startIdx int, num int, channel int, group string, requestId string, upstreamRequestId string) (logs []*Log, total int64, err error) {
	var tx *gorm.DB
	if logType == LogTypeUnknown {
		tx = LOG_DB
	} else {
		tx = LOG_DB.Where("logs.type = ?", logType)
	}

	if tx, err = applyExplicitLogTextFilter(tx, "logs.model_name", modelName); err != nil {
		return nil, 0, err
	}
	if tx, err = applyExplicitLogTextFilter(tx, "logs.username", username); err != nil {
		return nil, 0, err
	}
	if tokenName != "" {
		tx = tx.Where("logs.token_name = ?", tokenName)
	}
	if requestId != "" {
		tx = tx.Where("logs.request_id = ?", requestId)
	}
	if upstreamRequestId != "" {
		tx = tx.Where("logs.upstream_request_id = ?", upstreamRequestId)
	}
	if startTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", endTimestamp)
	}
	if channel != 0 {
		tx = tx.Where("logs.channel_id = ?", channel)
	}
	if group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", group)
	}
	err = tx.Model(&Log{}).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}
	order := "logs.created_at desc, logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	err = tx.Order(order).Limit(num).Offset(startIdx).Find(&logs).Error
	if err != nil {
		return nil, 0, err
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		assignDisplayLogIds(logs, startIdx)
	}

	channelIds := types.NewSet[int]()
	for _, log := range logs {
		if log.ChannelId != 0 {
			channelIds.Add(log.ChannelId)
		}
	}

	if channelIds.Len() > 0 {
		var channels []struct {
			Id   int    `gorm:"column:id"`
			Name string `gorm:"column:name"`
		}
		if common.MemoryCacheEnabled {
			// Cache get channel
			for _, channelId := range channelIds.Items() {
				if cacheChannel, err := CacheGetChannel(channelId); err == nil {
					channels = append(channels, struct {
						Id   int    `gorm:"column:id"`
						Name string `gorm:"column:name"`
					}{
						Id:   channelId,
						Name: cacheChannel.Name,
					})
				}
			}
		} else {
			// Bulk query channels from DB
			if err = DB.Table("channels").Select("id, name").Where("id IN ?", channelIds.Items()).Find(&channels).Error; err != nil {
				return logs, total, err
			}
		}
		channelMap := make(map[int]string, len(channels))
		for _, channel := range channels {
			channelMap[channel.Id] = channel.Name
		}
		for i := range logs {
			logs[i].ChannelName = channelMap[logs[i].ChannelId]
		}
	}

	fillLogModelIcons(logs)

	return logs, total, err
}

const logSearchCountLimit = 10000

func GetUserLogs(userId int, sharedModelNames []string, logType int, startTimestamp int64, endTimestamp int64, modelName string, tokenName string, startIdx int, num int, group string, requestId string, upstreamRequestId string) (logs []*Log, total int64, err error) {
	var tx *gorm.DB
	// 喵~防御：共享模型名集合非空时按「全部」范围查询：自己的调用（按所选类型过滤）+ 别人调用我的共享模型（user-shared 分组、type=8）喵。
	if len(sharedModelNames) > 0 {
		if logType == LogTypeUnknown {
			// 「全部」类型：自己的任意类型调用与共享被调日志取并集，共享被调恒为 type=8 喵。
			tx = LOG_DB.Where("(logs.user_id = ?) OR (logs.model_name IN ? AND logs."+logGroupCol+" = ? AND logs.type = ?)", userId, sharedModelNames, constant.GroupUserShared, LogTypeCustomUpstream)
		} else {
			// 指定类型：自己的该类型调用 + 共享被调日志（恒为 type=8），保证筛选与统计口径一致喵。
			tx = LOG_DB.Where("(logs.user_id = ? AND logs.type = ?) OR (logs.model_name IN ? AND logs."+logGroupCol+" = ? AND logs.type = ?)", userId, logType, sharedModelNames, constant.GroupUserShared, LogTypeCustomUpstream)
		}
	} else if logType == LogTypeUnknown {
		tx = LOG_DB.Where("logs.user_id = ?", userId)
	} else {
		tx = LOG_DB.Where("logs.user_id = ? and logs.type = ?", userId, logType)
	}

	if tx, err = applyExplicitLogTextFilter(tx, "logs.model_name", modelName); err != nil {
		return nil, 0, err
	}
	if tokenName != "" {
		tx = tx.Where("logs.token_name = ?", tokenName)
	}
	if requestId != "" {
		tx = tx.Where("logs.request_id = ?", requestId)
	}
	if upstreamRequestId != "" {
		tx = tx.Where("logs.upstream_request_id = ?", upstreamRequestId)
	}
	if startTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", endTimestamp)
	}
	if group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", group)
	}
	err = tx.Model(&Log{}).Limit(logSearchCountLimit).Count(&total).Error
	if err != nil {
		common.SysError("failed to count user logs: " + err.Error())
		return nil, 0, errors.New("查询日志失败")
	}
	order := "logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	err = tx.Order(order).Limit(num).Offset(startIdx).Find(&logs).Error
	if err != nil {
		common.SysError("failed to search user logs: " + err.Error())
		return nil, 0, errors.New("查询日志失败")
	}

	formatUserLogs(logs, startIdx)
	fillLogModelIcons(logs)
	if console_setting.GetConsoleSetting().HideUpstreamRequestID {
		for _, entry := range logs {
			entry.UpstreamRequestId = ""
		}
	}
	return logs, total, err
}

type Stat struct {
	Quota int `json:"quota"`
	Rpm   int `json:"rpm"`
	Tpm   int `json:"tpm"`
}

// fillLogModelIcons populates the transient model/provider icon fields on each
// log row from the model metadata tables so the log UI can render icons without
// an extra request. Icons are not persisted on the log table (gorm:"-").
func fillLogModelIcons(logs []*Log) {
	if len(logs) == 0 || DB == nil {
		return
	}
	names := make([]string, 0, len(logs))
	seen := make(map[string]struct{}, len(logs))
	for _, entry := range logs {
		if entry.ModelName == "" {
			continue
		}
		if _, ok := seen[entry.ModelName]; ok {
			continue
		}
		seen[entry.ModelName] = struct{}{}
		names = append(names, entry.ModelName)
	}
	if len(names) == 0 {
		return
	}
	var models []Model
	if err := DB.Select("model_name", "icon", "vendor_id").Where("model_name IN ?", names).Find(&models).Error; err != nil {
		return
	}
	icons := make(map[string]string, len(models))
	vendorIDs := make([]int, 0, len(models))
	seenVendors := make(map[int]struct{})
	for _, item := range models {
		icons[item.ModelName] = item.Icon
		if item.VendorID > 0 {
			if _, ok := seenVendors[item.VendorID]; !ok {
				seenVendors[item.VendorID] = struct{}{}
				vendorIDs = append(vendorIDs, item.VendorID)
			}
		}
	}
	vendorIcons := make(map[int]string, len(vendorIDs))
	if len(vendorIDs) > 0 {
		var vendors []Vendor
		if err := DB.Select("id", "icon").Where("id IN ?", vendorIDs).Find(&vendors).Error; err == nil {
			for _, vendor := range vendors {
				vendorIcons[vendor.Id] = vendor.Icon
			}
		}
	}
	for _, entry := range logs {
		entry.ModelIcon = icons[entry.ModelName]
		for _, item := range models {
			if item.ModelName == entry.ModelName {
				entry.ProviderIcon = vendorIcons[item.VendorID]
				break
			}
		}
	}
}

// GetTokenRPM returns consume-log counts for the last minute in one grouped query.
func GetTokenRPM(tokenIDs []int) (map[int]int, error) {
	result := make(map[int]int, len(tokenIDs))
	if len(tokenIDs) == 0 {
		return result, nil
	}
	for _, tokenID := range tokenIDs {
		result[tokenID] = 0
	}
	if LOG_DB == nil {
		return result, errors.New("日志数据库未初始化")
	}
	var rows []struct {
		TokenID int `gorm:"column:token_id"`
		RPM     int `gorm:"column:rpm"`
	}
	err := LOG_DB.Table("logs").
		Select("token_id, COUNT(*) AS rpm").
		Where("type = ? AND created_at >= ? AND token_id IN ?", LogTypeConsume, time.Now().Add(-60*time.Second).Unix(), tokenIDs).
		Group("token_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.TokenID] = row.RPM
	}
	return result, nil
}

// GetUserTokenRPM limits token RPM results to tokens owned by the user.
func GetUserTokenRPM(userID int, tokenIDs []int) (map[int]int, error) {
	result := make(map[int]int, len(tokenIDs))
	if userID <= 0 || len(tokenIDs) == 0 {
		return result, nil
	}
	if DB == nil {
		return result, errors.New("主数据库未初始化")
	}
	ownedTokenIDs := make([]int, 0, len(tokenIDs))
	if err := DB.Model(&Token{}).
		Where("user_id = ? AND id IN ?", userID, tokenIDs).
		Pluck("id", &ownedTokenIDs).Error; err != nil {
		return nil, err
	}
	return GetTokenRPM(ownedTokenIDs)
}

func SumUsedQuota(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string, channel int, group string, sharedModelNames ...string) (stat Stat, err error) {
	// quota 求和与 rpm/tpm 统计分开查询，因为 rpm/tpm 只统计最近 60 秒的调用量喵。
	quotaQuery := LOG_DB.Table("logs").Select("COALESCE(sum(quota), 0) quota")
	// rpm/tpm 改为逐行取数：anthropic 语义的缓存读 token 不在 prompt_tokens 里，需要读 other 才能补进 TPM 喵。
	// COALESCE 保证老库中 other 为 NULL 时也能安全扫进字符串喵。
	rpmTpmQuery := LOG_DB.Table("logs").Select("prompt_tokens, completion_tokens, COALESCE(other, '') AS other")
	// quotaLogTypes 是「用量」统计口径下应当求和额度的日志类型集合，单位：日志类型枚举喵。
	// 原因喵：充值(1)、管理(3)、系统(4)、错误(5)、退款(6)、登录(7) 这些行也带 quota，但它们不是模型用量，
	// 若一并求和会让「用量」徽章把充值与退款算进去；这里只保留消费(2) 与虚拟模型(9)，新增用量型日志必须显式加进来喵。
	quotaLogTypes := []int{LogTypeConsume, LogTypeVirtualModel}

	// quota 求和维持原口径：普通用户「全部」范围 = 自己的消费日志 + 别人调用自己共享模型的消费日志（user-shared 分组、type=8）取并集喵。
	if len(sharedModelNames) > 0 {
		// 喵~防御：type 条件内嵌进 OR 表达式，避免外层的 type 集合条件误杀共享被调日志喵。
		if logType == LogTypeUnknown {
			// 「全部」类型：自己的用量类日志（消费 + 虚拟模型）与共享被调日志取并集，与 GetUserLogs 列表口径一致喵。
			scopeCondition := "(username = ? AND type IN ?) OR (model_name IN ? AND " + logGroupCol + " = ? AND type = ?)"
			// 仅对 quota 子查询应用共享并集范围；rpm/tpm 的范围见下方独立构建喵。
			quotaQuery = quotaQuery.Where(scopeCondition, username, quotaLogTypes, sharedModelNames, constant.GroupUserShared, LogTypeCustomUpstream)
		} else {
			// 指定类型：自己的该类型调用 + 共享被调日志（恒为 type=8），与 GetUserLogs 列表口径一致喵。
			scopeCondition := "(username = ? AND type = ?) OR (model_name IN ? AND " + logGroupCol + " = ? AND type = ?)"
			// 仅对 quota 子查询应用共享并集范围喵。
			quotaQuery = quotaQuery.Where(scopeCondition, username, logType, sharedModelNames, constant.GroupUserShared, LogTypeCustomUpstream)
		}
	} else {
		// 其余范围（管理员全量 / 仅自己）：quota 按用户名过滤喵。
		if quotaQuery, err = applyExplicitLogTextFilter(quotaQuery, "username", username); err != nil {
			return stat, err
		}
		// 喵~防御：「全部类型」(0) 不是真实类型，不能直接当 type=0 查询，否则用量恒为 0；改为查询用量类型集合喵。
		if logType == LogTypeUnknown {
			quotaQuery = quotaQuery.Where("type IN ?", quotaLogTypes)
		}
	}

	// rpm/tpm 范围与 quota 解耦：恒按被查询用户名过滤（空用户名=管理员全量），不并入「被别人调用的共享上游」日志喵。
	// 共享被调日志恒为 user/ 前缀的自定义上游，按新口径（下方前缀过滤）本就不计入 rpm/tpm，故此处无需 OR 并集喵。
	if rpmTpmQuery, err = applyExplicitLogTextFilter(rpmTpmQuery, "username", username); err != nil {
		return stat, err
	}
	if tokenName != "" {
		quotaQuery = quotaQuery.Where("token_name = ?", tokenName)
		rpmTpmQuery = rpmTpmQuery.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		quotaQuery = quotaQuery.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		quotaQuery = quotaQuery.Where("created_at <= ?", endTimestamp)
	}
	if quotaQuery, err = applyExplicitLogTextFilter(quotaQuery, "model_name", modelName); err != nil {
		return stat, err
	}
	if rpmTpmQuery, err = applyExplicitLogTextFilter(rpmTpmQuery, "model_name", modelName); err != nil {
		return stat, err
	}
	if channel != 0 {
		quotaQuery = quotaQuery.Where("channel_id = ?", channel)
		rpmTpmQuery = rpmTpmQuery.Where("channel_id = ?", channel)
	}
	if group != "" {
		quotaQuery = quotaQuery.Where(logGroupCol+" = ?", group)
		rpmTpmQuery = rpmTpmQuery.Where(logGroupCol+" = ?", group)
	}

	// quota 求和：非共享范围的「全部类型」已在上面按 quotaLogTypes 限定；这里只处理指定类型的分支喵。
	if len(sharedModelNames) == 0 {
		// 喵~防御：指定类型时按该类型求和，虚拟模型(9) 也必须能统计到，不能再写死 type=2 喵。
		if logType != LogTypeUnknown {
			quotaQuery = quotaQuery.Where("type = ?", logType)
		}
	}

	// rpm/tpm 口径（与看板 model/usedata.go 的 user//virtual/ 前缀判据一致）：只反映 new-api 内部模型的实时吞吐喵。
	// 计入：普通消费(type=2) + 虚拟模型内部候选(type=9，真实模型名无前缀)；忽略前端 logType 过滤，恒取这两类喵。
	rpmTpmQuery = rpmTpmQuery.Where("type IN ?", []int{LogTypeConsume, LogTypeVirtualModel})
	// 喵~防御：前缀以字面量绑定为 LIKE 参数，不含 % / _ 通配，SQLite/MySQL/PostgreSQL 均按纯前缀匹配，无需 ESCAPE 子句喵。
	// 排除：用户自定义上游(user/ 前缀，含「被别人调用的共享上游」) 与 虚拟模型自定义候选(virtual/ 前缀)喵。
	// 主人注意：NOT LIKE 无法走索引，但本条件在「created_at >= now-60s」窗口过滤之后执行，扫描行数极小，无性能风险喵。
	// 用户自定义上游（user/ 前缀，含「被别人调用的共享上游」）始终排除喵。
	rpmTpmQuery = rpmTpmQuery.Where("model_name NOT LIKE ?", "user/%")
	// 全局虚拟模型（stats_scope = global_virtual）计入实时吞吐，个人虚拟模型的 virtual/ 行仍然排除喵。
	// COALESCE 兜住历史行的空值，三种主库与 ClickHouse 日志库都支持该写法喵。
	rpmTpmQuery = rpmTpmQuery.Where("NOT (model_name LIKE ? AND COALESCE(stats_scope, '') <> ?)", "virtual/%", GlobalVirtualModelStatsScope)

	// 只统计最近60秒的rpm和tpm
	rpmTpmQuery = rpmTpmQuery.Where("created_at >= ?", time.Now().Add(-60*time.Second).Unix())

	// 执行查询
	if err := quotaQuery.Scan(&stat).Error; err != nil {
		common.SysError("failed to query log stat: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}
	// 喵~防御：逐行扫描最近 60 秒的调用记录，扫描失败时返回明确错误而不是部分统计喵。
	var rateRows []struct {
		PromptTokens     int    // 该次请求的输入 token；anthropic 语义下不含缓存读喵。
		CompletionTokens int    // 该次请求的输出 token 喵。
		Other            string // 日志扩展 JSON，含 usage_semantic 与 cache_tokens 喵。
	}
	if err := rpmTpmQuery.Scan(&rateRows).Error; err != nil {
		common.SysError("failed to query rpm/tpm stat: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}
	// rpm 直接等于窗口内的调用条数喵。
	stat.Rpm = len(rateRows)
	// tpm 先累计每次请求的输入+输出，再按需补上 anthropic 缓存读喵。
	totalTpm := 0
	for _, row := range rateRows {
		totalTpm += row.PromptTokens + row.CompletionTokens
		var otherPayload struct {
			UsageSemantic string `json:"usage_semantic"` // 用量语义；anthropic 表示缓存读未计入 prompt_tokens 喵。
			CacheTokens   int    `json:"cache_tokens"`   // 缓存命中的输入 token 数，单位：个喵。
			CachedTokens  int    `json:"cached_tokens"`  // 自定上游/虚拟候选使用的同义缓存命中键，单位：个喵。
		}
		// 喵~防御：other 可能为空串或历史脏数据，解析失败时按无缓存处理，不能让整次统计失败喵。
		if err := common.UnmarshalJsonStr(row.Other, &otherPayload); err != nil {
			continue
		}
		// 只有 anthropic 语义才补缓存读：OpenAI 等语义的 prompt_tokens 已包含缓存命中，重复相加会虚高喵。
		if otherPayload.UsageSemantic != "anthropic" {
			continue
		}
		// 两种缓存命中键都兼容：内部日志写 cache_tokens，自定上游/虚拟候选写 cached_tokens喵。
		cacheTokens := otherPayload.CacheTokens
		// 喵~防御：cache_tokens 缺失时才回退同义键，避免同一行被重复累加喵。
		if cacheTokens <= 0 {
			cacheTokens = otherPayload.CachedTokens
		}
		// 喵~防御：异常日志可能写入负值，仅在大于 0 时累加，避免 TPM 被扣成负数喵。
		if cacheTokens > 0 {
			totalTpm += cacheTokens
		}
	}
	// 主人注意：这里会在最近 60 秒窗口内把 other 一并读回 Go 解析；窗口外数据已被 created_at 过滤，
	// 正常流量下开销很小。若单窗口调用量达到每分钟上万条且 other 很长，可考虑落独立列或改用各库 JSON 函数喵。
	stat.Tpm = totalTpm

	return stat, nil
}

func SumUsedToken(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string) (token int) {
	tx := LOG_DB.Table("logs").Select("COALESCE(sum(prompt_tokens), 0) + COALESCE(sum(completion_tokens), 0)")
	if username != "" {
		tx = tx.Where("username = ?", username)
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if modelName != "" {
		tx = tx.Where("model_name = ?", modelName)
	}
	tx.Where("type = ?", LogTypeConsume).Scan(&token)
	return token
}

func CountOldLog(ctx context.Context, targetTimestamp int64) (int64, error) {
	var total int64
	if err := LOG_DB.WithContext(ctx).Model(&Log{}).Where("created_at < ?", targetTimestamp).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func DeleteOldLogBatch(ctx context.Context, targetTimestamp int64, limit int) (int64, error) {
	if limit <= 0 {
		limit = 100
	}
	if nil != ctx.Err() {
		return 0, ctx.Err()
	}

	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		// ClickHouse DELETE is a heavy mutation that rewrites data parts, so
		// per-batch mutations would be pathologically slow. Remove all matching
		// rows in a single synchronous mutation regardless of limit; the reported
		// count lets the caller's progress loop complete in one pass.
		total, err := CountOldLog(ctx, targetTimestamp)
		if err != nil {
			return 0, err
		}
		if total == 0 {
			return 0, nil
		}
		if err := LOG_DB.WithContext(ctx).Exec(
			"ALTER TABLE logs DELETE WHERE created_at < ? SETTINGS mutations_sync = 1",
			targetTimestamp,
		).Error; err != nil {
			return 0, err
		}
		return total, nil
	}

	result := LOG_DB.WithContext(ctx).Where("created_at < ?", targetTimestamp).Limit(limit).Delete(&Log{})
	if nil != result.Error {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}
