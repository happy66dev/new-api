package constant

type ContextKey string

const (
	ContextKeyTokenCountMeta  ContextKey = "token_count_meta"
	ContextKeyPromptTokens    ContextKey = "prompt_tokens"
	ContextKeyEstimatedTokens ContextKey = "estimated_tokens"

	ContextKeyOriginalModel ContextKey = "original_model"
	// ContextKeySelectedModel is the concrete model selected by Auto routing
	// for the current channel. OriginalModel remains the client-facing model
	// used for billing, logs, and retry accounting.
	ContextKeySelectedModel              ContextKey = "selected_model"
	ContextKeyRequestStartTime           ContextKey = "request_start_time"
	ContextKeyVirtualModelName           ContextKey = "virtual_model_name"
	ContextKeyVirtualModelExecutionState ContextKey = "virtual_model_execution_state"
	ContextKeyInternalCandidateApplied   ContextKey = "virtual_model_internal_candidate_applied"
	// ContextKeyVirtualModelProbeParameters 保存当前内部候选解析出的流式探测参数，供 relay 层放流前探测使用喵。
	ContextKeyVirtualModelProbeParameters ContextKey = "virtual_model_probe_parameters"
	// ContextKeyVirtualModelFakeStream 标记内部候选开启流转伪流，relay 层全量缓存到 [DONE] 再一次性伪流回放喵。
	ContextKeyVirtualModelFakeStream ContextKey = "virtual_model_fake_stream"
	// ContextKeyVirtualLogType 标记虚拟模型请求应写入的日志类型（=LogTypeVirtualModel）喵。
	ContextKeyVirtualLogType ContextKey = "virtual_model_log_type"
	// ContextKeyVirtualCandidateSeq 记录当前命中的候选链序号（1 起），供日志渠道字段展示「候选n」喵。
	ContextKeyVirtualCandidateSeq ContextKey = "virtual_model_candidate_seq"
	// ContextKeyVirtualCandidateAttempts 保存本次请求全部候选尝试的可审计摘要，供最终日志落库喵。
	ContextKeyVirtualCandidateAttempts ContextKey = "virtual_model_candidate_attempts"
	// ContextKeyVirtualCandidateGroup 保存当前激活的内部候选目标分组名，供个人虚拟模型日志的候选尝试记录展示分组喵。
	// 每次候选激活都会整体覆盖写入，非内部候选、全局虚拟模型与自定义候选一律写入空串，避免上一个候选的分组残留喵。
	ContextKeyVirtualCandidateGroup ContextKey = "virtual_model_candidate_group"
	// ContextKeyVirtualModelSuccessUsage 保存内部候选成功结算后的 usage，供虚拟模型整体/候选状态探测填充 token 喵。
	ContextKeyVirtualModelSuccessUsage ContextKey = "virtual_model_success_usage"
	// ContextKeyVirtualModelFirstWriteAt 记录虚拟模型 custom/user-xxx 候选首次向客户端写响应的时刻，供请求级首字统计喵。
	ContextKeyVirtualModelFirstWriteAt ContextKey = "virtual_model_first_write_at"
	// ContextKeyVirtualModelStartTime 记录虚拟模型请求进入虚拟层的时刻（所有候选尝试时间总和的基准），供日志与候选序列改请求级口径喵。
	ContextKeyVirtualModelStartTime ContextKey = "virtual_model_start_time"
	// ContextKeyVirtualModelFailureLogged 标记虚拟模型整体失败日志已写入，防止集中式失败日志在多个收尾路径重复落库喵。
	ContextKeyVirtualModelFailureLogged ContextKey = "virtual_model_failure_logged"
	// ContextKeyVirtualBilling 承载虚拟模型请求的候选级与请求级计费累计，供候选级日志与总体累计额度使用喵。
	ContextKeyVirtualBilling ContextKey = "virtual_model_billing"
	// ContextKeyVirtualModelFixedPricing 保存全局虚拟模型独立定价的执行期快照，供 relay 层取价覆盖使用喵。
	// 只有开启独立定价的全局虚拟模型请求会写入该键，普通请求与按候选价格计费的请求读不到它喵。
	ContextKeyVirtualModelFixedPricing ContextKey = "virtual_model_fixed_pricing"
	// ContextKeyVirtualModelStatsScope 标记虚拟模型日志行的统计口径来源：global_virtual 表示全局虚拟模型，空表示个人模型喵。
	ContextKeyVirtualModelStatsScope ContextKey = "virtual_model_stats_scope"
	// ContextKeyVirtualModelLogModelName 保存全局虚拟模型日志行应写入的模型名（别名或 virtual/<名字>）喵。
	ContextKeyVirtualModelLogModelName ContextKey = "virtual_model_log_model_name"
	// ContextKeyVirtualModelStatsModelName 保存全局虚拟模型统计聚合应使用的模型名（按统计级别可能是虚拟模型名或命中候选名）喵。
	ContextKeyVirtualModelStatsModelName ContextKey = "virtual_model_stats_model_name"
	// ContextKeyVirtualModelReasoningEffort 保存当前命中候选配置的推理强度等级，供 relay 层覆盖请求里的推理强度喵。
	// 只有候选显式配置了等级时才有值；每次候选激活都会重写，没有配置时写入空串以清掉上一个候选的设置喵。
	ContextKeyVirtualModelReasoningEffort ContextKey = "virtual_model_reasoning_effort"
	// ContextKeyUpstreamModelRelay 标记请求已注入自定义上游临时渠道，后续由原生 relay 中转链执行（自动格式转换）喵。
	ContextKeyUpstreamModelRelay ContextKey = "upstream_model_relay"
	// ContextKeyUpstreamModelRelayContext 保存自定义上游 relay 执行的结算上下文（模型/预扣/共享等）喵。
	ContextKeyUpstreamModelRelayContext ContextKey = "upstream_model_relay_context"
	// ContextKeyUpstreamModelUsage 保存自定义上游 relay 执行成功后的 usage，供 middleware 独立 RMB 结算喵。
	ContextKeyUpstreamModelUsage ContextKey = "upstream_model_usage"
	// ContextKeyLoopGuardFromSelf 标记入站请求携带本实例发出的回环标记，等待分发层按命名空间裁定是否为真实递归喵。
	ContextKeyLoopGuardFromSelf ContextKey = "loop_guard_from_self"
	// ContextKeyLoopGuardValue 保存本实例发出的回环标记原文，供回环诊断日志排查喵。
	ContextKeyLoopGuardValue ContextKey = "loop_guard_value"

	/* token related keys */
	ContextKeyTokenUnlimited         ContextKey = "token_unlimited_quota"
	ContextKeyTokenKey               ContextKey = "token_key"
	ContextKeyTokenId                ContextKey = "token_id"
	ContextKeyTokenGroup             ContextKey = "token_group"
	ContextKeyOriginTasks            ContextKey = "origin_tasks"
	ContextKeyChannelConstraints     ContextKey = "channel_constraints"
	ContextKeyTokenModelLimitEnabled ContextKey = "token_model_limit_enabled"
	ContextKeyTokenModelLimit        ContextKey = "token_model_limit"
	ContextKeyTokenCrossGroupRetry   ContextKey = "token_cross_group_retry"
	ContextKeyTokenAutoGroups        ContextKey = "token_auto_groups"

	/* channel related keys */
	ContextKeyChannelId                ContextKey = "channel_id"
	ContextKeyChannelName              ContextKey = "channel_name"
	ContextKeyChannelCreateTime        ContextKey = "channel_create_time"
	ContextKeyChannelBaseUrl           ContextKey = "base_url"
	ContextKeyChannelType              ContextKey = "channel_type"
	ContextKeyChannelSetting           ContextKey = "channel_setting"
	ContextKeyChannelOtherSetting      ContextKey = "channel_other_setting"
	ContextKeyChannelParamOverride     ContextKey = "param_override"
	ContextKeyChannelHeaderOverride    ContextKey = "header_override"
	ContextKeyChannelOrganization      ContextKey = "channel_organization"
	ContextKeyChannelAutoBan           ContextKey = "auto_ban"
	ContextKeyChannelModelMapping      ContextKey = "model_mapping"
	ContextKeyChannelStatusCodeMapping ContextKey = "status_code_mapping"
	ContextKeyChannelIsMultiKey        ContextKey = "channel_is_multi_key"
	ContextKeyChannelMultiKeyIndex     ContextKey = "channel_multi_key_index"
	ContextKeyChannelKey               ContextKey = "channel_key"

	ContextKeyAutoGroup           ContextKey = "auto_group"
	ContextKeyAutoGroupIndex      ContextKey = "auto_group_index"
	ContextKeyAutoGroupRetryIndex ContextKey = "auto_group_retry_index"

	/* user related keys */
	ContextKeyUserId          ContextKey = "id"
	ContextKeyUserSetting     ContextKey = "user_setting"
	ContextKeyUserQuota       ContextKey = "user_quota"
	ContextKeyUserStatus      ContextKey = "user_status"
	ContextKeyUserEmail       ContextKey = "user_email"
	ContextKeyUserGroup       ContextKey = "user_group"
	ContextKeyUserGroupAccess ContextKey = "user_group_access"
	ContextKeyUsingGroup      ContextKey = "group"
	ContextKeyUserName        ContextKey = "username"

	ContextKeyLocalCountTokens ContextKey = "local_count_tokens"

	ContextKeySystemPromptOverride ContextKey = "system_prompt_override"

	// ContextKeyFileSourcesToCleanup stores file sources that need cleanup when request ends
	ContextKeyFileSourcesToCleanup ContextKey = "file_sources_to_cleanup"

	// ContextKeyAdminRejectReason stores an admin-only reject/block reason extracted from upstream responses.
	// It is not returned to end users, but can be persisted into consume/error logs for debugging.
	ContextKeyAdminRejectReason ContextKey = "admin_reject_reason"

	// ContextKeyLanguage stores the user's language preference for i18n
	ContextKeyLanguage ContextKey = "language"
	ContextKeyIsStream ContextKey = "is_stream"

	// ContextKeyAuditLogged marks that the current request has already recorded
	// a manage/operation audit log inside the handler. When set, the admin-audit
	// fallback in authHelper (finishAdminAudit) skips its record to avoid
	// duplicate entries.
	ContextKeyAuditLogged ContextKey = "audit_logged"

	// ContextKeyTokenAuditParams contains only the API token operation's safe metadata.
	ContextKeyTokenAuditParams ContextKey = "token_audit_params"
	// ContextKeyTokenAuditSucceeded disambiguates token responses that exceed the audit buffer.
	ContextKeyTokenAuditSucceeded ContextKey = "token_audit_succeeded"
)
