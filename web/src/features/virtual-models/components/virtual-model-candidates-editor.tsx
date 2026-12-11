/*
 Copyright (C) 2023-2026 QuantumNous

 This program is free software: you can redistribute it and/or modify
 it under the terms of the GNU Affero General Public License as published by
 the Free Software Foundation, either version 3 of the License, or
 (at your option) any later version.
*/
import {
  ArrowDown01Icon,
  ArrowUp01Icon,
  Cancel01Icon,
  Add01Icon,
  ChevronDownIcon,
  ChevronUpIcon,
} from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useQuery } from '@tanstack/react-query'
import { ShieldCheck, Snowflake } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { HelpHint } from '@/components/help-hint'
import { ModelGroupSelector } from '@/components/model-group-selector'
import {
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { getUserGroups, getUserModels } from '@/features/playground/api'
import { shouldClearModelForGroup } from '@/features/playground/lib/options/playground-option-utils'
import { EntityStatusDot, type EntityStatusSummary } from '@/features/status-check/entity-status-dot'
import { EntityPerformanceDrawer } from '@/features/status-check/entity-performance-drawer'
import { getUserUpstreamModels } from '@/features/upstream-models/api'

import {
  freezeVirtualModelCandidate,
  getVirtualModelCandidateStatus,
  replaceVirtualModelCandidates,
  unfreezeVirtualModelCandidate,
  type VirtualModel,
  type VirtualModelCandidate,
  type VirtualModelCandidateAuthStyle,
  type VirtualModelCandidateInput,
  type VirtualModelFailureRule,
  type VirtualModelMaskField,
  type VirtualModelScope,
} from '../api'
import { useVirtualModelAnomalies } from '../hooks/use-virtual-model-anomalies'
import {
  VIRTUAL_MODEL_CANDIDATE_REASONING_EFFORTS,
  VIRTUAL_MODEL_MASK_FIELDS,
  parseVirtualModelMaskFields,
  parseVirtualModelReasoningEffort,
  virtualModelReasoningEffortLabelKeys,
  type VirtualModelCandidateReasoningEffort,
} from '../lib/global-virtual-model'
import { VirtualModelCandidateFailureRulesEditor } from './virtual-model-candidate-failure-rules-editor'
import { VirtualModelCandidateGlobalSettings } from './virtual-model-candidate-global-settings'

// CandidateDraft 仅保存编辑候选链需要的字段；已有自定义候选的密钥不回填到草稿喵。
type CandidateDraft = {
  apiKey: string
  authStyle: VirtualModelCandidateAuthStyle
  baseURL: string
  // baseURLSummary 服务端返回的脱敏地址摘要（仅 scheme+host），只用于调用链展示，绝不参与保存喵。
  baseURLSummary: string
  enabled: boolean
  // frozenUntil 当前手动冻结到期时间（Unix 秒），零表示未冻结，用于展示已冻结徽章喵。
  frozenUntil: number
  groupName: string
  id?: number
  maxRetries: string
  realModelName: string
  sourceType: 'internal' | 'custom'
  timeoutSeconds: string
  // 引用用户上游模型条目时非空，凭据与真实模型名以该条目为准喵。
  upstreamModelID: number | null
  // allowCrossGroupCall 候选级跨权限调用开关，仅全局虚拟模型可编辑喵。
  allowCrossGroupCall: boolean
  // maskFields 候选级脱敏元素，仅全局虚拟模型可编辑喵。
  maskFields: VirtualModelMaskField[]
  // importable 候选是否允许被导入，仅全局虚拟模型可编辑喵。
  importable: boolean
  // reasoningEffort 候选命中后覆盖请求的推理强度，空串表示不覆盖喵。
  reasoningEffort: VirtualModelCandidateReasoningEffort
}

// DEFAULT_TIMEOUT_SECONDS 是新候选在未改动时的保守单次超时秒数喵。
const DEFAULT_TIMEOUT_SECONDS = '60'
// DEFAULT_MAX_RETRIES 是新候选默认的自定义上游重试次数喵。
const DEFAULT_MAX_RETRIES = '0'

// FREEZE_SECOND_PRESETS 冻结弹窗的快捷秒数预设，覆盖常见运维场景喵。
const FREEZE_SECOND_PRESETS: { labelKey: string; seconds: number }[] = [
  { labelKey: '60 seconds', seconds: 60 },
  { labelKey: '10 minutes', seconds: 600 },
  { labelKey: '1 hour', seconds: 3600 },
  { labelKey: '24 hours', seconds: 86400 },
]

// REASONING_EFFORT_PRESETS 是候选推理强度的快捷预设，覆盖最常见的四档选择喵。
// labelKey 是英文 i18n 键，value 为空串的预设表示恢复「不覆盖」喵。
const REASONING_EFFORT_PRESETS: { labelKey: string; value: VirtualModelCandidateReasoningEffort }[] = [
  { labelKey: 'Do not override', value: '' },
  { labelKey: 'Low', value: 'low' },
  { labelKey: 'Medium', value: 'medium' },
  { labelKey: 'High', value: 'high' },
]

// toCandidateDraft 把脱敏响应映射到可编辑草稿，绝不从响应读取 API Key 喵。
function toCandidateDraft(candidate: VirtualModelCandidate): CandidateDraft {
  return {
    apiKey: '',
    authStyle: candidate.auth_style ?? 'bearer',
    // 喵~防御：响应中的 base_url 仅是脱敏摘要，不能回传覆盖真实加密地址，因此既有候选草稿保持为空喵。
    baseURL: candidate.id ? '' : (candidate.base_url ?? ''),
    // 脱敏摘要单独留存：调用链候选行展示地址时只读它，保存时不会把它当真实地址回传喵。
    baseURLSummary: candidate.base_url ?? '',
    enabled: candidate.enabled,
    frozenUntil: candidate.frozen_until ?? 0,
    groupName: candidate.group_name ?? '',
    id: candidate.id,
    maxRetries: String(candidate.max_retries),
    realModelName: candidate.real_model_name ?? '',
    sourceType: candidate.source_type === 'custom' ? 'custom' : 'internal',
    timeoutSeconds: String(candidate.timeout_seconds),
    upstreamModelID: candidate.upstream_model_id ?? null,
    // 喵~防御：响应缺省候选级设置时按保守值回填（不跨权限、不脱敏、允许导入），避免误改既有配置喵。
    allowCrossGroupCall: candidate.allow_cross_group_call ?? false,
    maskFields: parseVirtualModelMaskFields(candidate.mask_fields),
    importable: candidate.importable ?? true,
    // 已有候选的推理强度原样回填；未知等级由解析函数回退为不覆盖喵。
    reasoningEffort: parseVirtualModelReasoningEffort(candidate.reasoning_effort),
  }
}

// createCandidateDraft 生成安全的空候选草稿，避免缺失字段被误解释为已有凭据喵。
function createCandidateDraft(sourceType: 'internal' | 'custom'): CandidateDraft {
  return {
    apiKey: '',
    authStyle: 'bearer',
    baseURL: '',
    baseURLSummary: '',
    enabled: true,
    frozenUntil: 0,
    groupName: '',
    maxRetries: DEFAULT_MAX_RETRIES,
    realModelName: '',
    sourceType,
    timeoutSeconds: DEFAULT_TIMEOUT_SECONDS,
    upstreamModelID: null,
    // 新建候选默认不跨权限、不脱敏、允许导入，与后端「新建默认允许导入」的口径一致喵。
    allowCrossGroupCall: false,
    maskFields: [],
    importable: true,
    // 新候选默认不覆盖推理强度，保持请求原本的推理配置喵。
    reasoningEffort: '',
  }
}

// InternalCandidateSelector 复用游乐场的模型/分组选择器，让内部候选直接选择当前用户可访问的分组与真实模型喵。
function InternalCandidateSelector({
  group,
  model,
  onGroupChange,
  onModelChange,
  disabled,
}: {
  group: string
  model: string
  onGroupChange: (group: string) => void
  onModelChange: (model: string) => void
  disabled?: boolean
}) {
  // 加载当前用户可访问的分组列表，数据源与游乐场选择器一致喵。
  const groupsQuery = useQuery({
    queryKey: ['virtual-model-groups'],
    queryFn: getUserGroups,
  })
  // 按候选当前分组加载该分组可用的模型，避免展示无权访问的真实模型喵。
  const modelsQuery = useQuery({
    queryKey: ['virtual-model-models', group],
    queryFn: () => getUserModels(group),
    enabled: group !== '',
  })
  // 模型列表就绪后，若已选模型不在当前分组可用列表内则清空，与游乐场分组切换行为一致喵。
  // 喵~防御：useRef 持有最新回调，避免内联回调导致 useEffect 每次渲染都触发清空。
  const onModelChangeRef = useRef(onModelChange)
  onModelChangeRef.current = onModelChange
  const shouldClearModel =
    !modelsQuery.isLoading && shouldClearModelForGroup(modelsQuery.data ?? [], model)
  useEffect(() => {
    if (shouldClearModel) {
      onModelChangeRef.current('')
    }
  }, [shouldClearModel])

  return (
    <ModelGroupSelector
      selectedGroup={group}
      groups={groupsQuery.data ?? []}
      onGroupChange={onGroupChange}
      selectedModel={model}
      models={modelsQuery.data ?? []}
      onModelChange={onModelChange}
      disabled={disabled}
    />
  )
}

// validateCandidateDraft 在提交前拦截空必填项、非法数值和未重新输入的自定义密钥喵。
// isGlobal 为 true 时额外提交候选级跨权限、脱敏与导入开关；个人模型省略这些字段以保持既有行为喵。
function validateCandidateDraft(
  candidate: CandidateDraft,
  index: number,
  t: (key: string, options?: Record<string, unknown>) => string,
  isGlobal: boolean
): VirtualModelCandidateInput {
  const maxRetries = Number(candidate.maxRetries)
  const timeoutSeconds = Number(candidate.timeoutSeconds)
  const realModelName = candidate.realModelName.trim()
  // 引用用户上游模型时真实模型名以条目为准，不要求草稿填写喵。
  if (!candidate.upstreamModelID && !realModelName) {
    throw new Error(t('Candidate {{index}} requires a real model name', { index: index + 1 }))
  }
  if (!Number.isInteger(maxRetries) || maxRetries < 0 || maxRetries > 20) {
    throw new Error(t('Candidate {{index}} retry count must be between 0 and 20', { index: index + 1 }))
  }
  if (!Number.isInteger(timeoutSeconds) || timeoutSeconds < 1 || timeoutSeconds > 600) {
    throw new Error(t('Candidate {{index}} timeout must be between 1 and 600 seconds', { index: index + 1 }))
  }
  // candidateInput 承载来源专属字段，校验通过后按作用域追加全局设置再返回喵。
  let candidateInput: VirtualModelCandidateInput
  if (candidate.sourceType === 'internal') {
    const groupName = candidate.groupName.trim()
    if (!groupName) {
      throw new Error(t('Candidate {{index}} requires a group', { index: index + 1 }))
    }
    candidateInput = {
      id: candidate.id,
      source_type: 'internal',
      enabled: candidate.enabled,
      max_retries: maxRetries,
      timeout_seconds: timeoutSeconds,
      group_name: groupName,
      real_model_name: realModelName,
      // 候选保存是整体替换，推理强度必须每次提交：空串即「不覆盖」喵。
      reasoning_effort: candidate.reasoningEffort,
    }
  } else {
    const baseURL = candidate.baseURL.trim()
    const apiKey = candidate.apiKey.trim()
    // 引用用户上游模型条目时只需提交引用编号，真实模型名与凭据以该条目为准喵。
    if (candidate.upstreamModelID) {
      candidateInput = {
        id: candidate.id,
        source_type: 'custom',
        enabled: candidate.enabled,
        max_retries: maxRetries,
        timeout_seconds: timeoutSeconds,
        upstream_model_id: candidate.upstreamModelID,
        // 引用上游条目的候选同样要带上推理强度，避免整体替换时被清空喵。
        reasoning_effort: candidate.reasoningEffort,
      }
    } else {
      // 喵~防御：新自定义候选需要 URL，已保存候选可不回传脱敏摘要以保留服务端加密地址喵。
      if (!candidate.id && !baseURL) {
        throw new Error(t('Candidate {{index}} requires an upstream URL', { index: index + 1 }))
      }
      // 喵~防御：新候选没有旧密文可以沿用，已有候选允许留空以让服务端保留加密凭据喵。
      if (!candidate.id && !apiKey) {
        throw new Error(t('Candidate {{index}} requires an upstream API Key', { index: index + 1 }))
      }
      candidateInput = {
        id: candidate.id,
        source_type: 'custom',
        enabled: candidate.enabled,
        max_retries: maxRetries,
        timeout_seconds: timeoutSeconds,
        base_url: baseURL || undefined,
        api_key: apiKey || undefined,
        auth_style: candidate.authStyle,
        real_model_name: realModelName,
        upstream_model_id: null,
        // 直填凭据的自定义候选也要带上推理强度，空串表示不覆盖喵。
        reasoning_effort: candidate.reasoningEffort,
      }
    }
  }
  // 个人模型到此为止：候选级全局设置不提交，后端也不会写入喵。
  if (!isGlobal) {
    return candidateInput
  }
  // 喵~防御：全局模型只允许直填凭据，不允许引用用户上游条目；历史引用一律按直填提交，由后端校验凭据是否完整喵。
  if (candidateInput.source_type === 'custom') {
    candidateInput.upstream_model_id = null
  }
  return {
    ...candidateInput,
    // 跨权限调用只对内部候选有意义，自定义候选没有分组概念，因此固定提交 false 喵。
    allow_cross_group_call: candidate.sourceType === 'internal' && candidate.allowCrossGroupCall,
    mask_fields: candidate.maskFields,
    // 隐藏模型名的候选不允许被导入：导入方看不到模型名，复制过去也没有意义喵。
    importable: candidate.importable && !candidate.maskFields.includes('model_name'),
  }
}

// CandidateStatusDot 为单个候选节点拉取状态并渲染健康圆点喵。
// 候选状态载荷含富系列，点击圆点打开该候选的性能抽屉喵。
function CandidateStatusDot({
  modelID,
  candidateID,
  scope,
}: {
  modelID: number
  candidateID: number
  scope: VirtualModelScope
}) {
  const { t } = useTranslation()
  // isDrawerOpen 记录候选性能抽屉的开关喵。
  const [isDrawerOpen, setIsDrawerOpen] = useState(false)
  const statusQuery = useQuery({
    // 查询键带上作用域，个人与全局的同编号候选各自缓存，避免互相读到对方的统计喵。
    queryKey: ['virtual-model-candidate-status', scope, modelID, candidateID],
    queryFn: () => getVirtualModelCandidateStatus(modelID, candidateID, scope),
    staleTime: 30 * 1000,
    retry: false,
    // 喵~防御：候选圆点自带错误态展示，失败时不得再弹全局错误弹窗，
    // 否则候选被删除后的在途请求会把「虚拟模型不存在」弹到界面右上角喵。
    meta: { errorToast: false },
  })
  const status = statusQuery.data?.data
  // 候选载荷字段较少，规整为摘要的公共形状喵。
  const summary: EntityStatusSummary | undefined = status
    ? {
        availability: status.availability,
        avg_latency_ms: status.avg_latency_ms,
        request_count: status.request_count,
        last_at: status.last_at,
        last_success: status.last_success,
        last_error: status.last_error,
      }
    : undefined
  return (
    <>
      <EntityStatusDot
        // 悬停摘要展示候选真实模型名，方便识别节点喵。
        label={status?.label}
        summary={summary}
        loading={statusQuery.isLoading}
        error={Boolean(statusQuery.isError)}
        // 候选行空间紧凑，只展示圆点不展示可用性百分比文字喵。
        showAvailabilityText={false}
        onOpenPerformance={() => setIsDrawerOpen(true)}
      />
      {/* 候选性能抽屉：展示 TTFT/缓存命中率/Token/请求量图表喵。 */}
      <EntityPerformanceDrawer
        open={isDrawerOpen}
        onOpenChange={setIsDrawerOpen}
        title={status?.label ?? t('Candidate performance')}
        description={t('Candidate performance over the last 24 hours')}
        data={status ?? null}
        loading={statusQuery.isLoading}
        error={Boolean(statusQuery.isError)}
      />
    </>
  )
}

// VirtualModelCandidatesEditor 管理候选链顺序；列表默认只显示模型名，点击候选行展开完整参数编辑喵。
// 内部候选显示 分组/真实模型，自定义候选显示真实模型并带 Custom 标记喵。
// scope 为 global 时额外展示候选级跨权限、脱敏与导入开关，并改走管理员接口喵。
export function VirtualModelCandidatesEditor({
  model,
  onSaved,
  scope = 'personal',
}: {
  model: VirtualModel
  onSaved: () => void
  scope?: VirtualModelScope
}) {
  // 喵~防御：按作用域与模型编号重挂载内部编辑器，让草稿、展开态与规则抽屉随切换同帧重建。
  // 否则切换那一帧仍用旧模型的候选 id 渲染，会向「新模型编号 + 旧候选编号」的状态接口发请求，
  // 后端按资源不存在返回 404「虚拟模型不存在」，用户看到报错却又能正常切换喵。
  return (
    <VirtualModelCandidatesEditorBody
      key={`${scope}-${model.id}`}
      model={model}
      onSaved={onSaved}
      scope={scope}
    />
  )
}

// VirtualModelCandidatesEditorBody 承载候选链编辑器的主体逻辑，只在作用域与模型编号不变时保持内部状态喵。
function VirtualModelCandidatesEditorBody({
  model,
  onSaved,
  scope,
}: {
  model: VirtualModel
  onSaved: () => void
  scope: VirtualModelScope
}) {
  const { t } = useTranslation()
  // isGlobal 标记当前是否在管理全局虚拟模型，决定候选级设置与提交接口喵。
  const isGlobal = scope === 'global'
  const [draftCandidates, setDraftCandidates] = useState<CandidateDraft[]>([])
  const [isSaving, setIsSaving] = useState(false)
  // expandedIndex 记录当前展开完整编辑的候选下标，同一时刻只展开一个喵。
  const [expandedIndex, setExpandedIndex] = useState<number | null>(null)
  // rulesCandidateIndex 记录正在编辑失败规则的候选下标，非空时打开候选级规则抽屉喵。
  const [rulesCandidateIndex, setRulesCandidateIndex] = useState<number | null>(null)
  // pendingDeleteIndex 记录等待确认删除的候选下标，非空时打开删除确认弹窗喵。
  const [pendingDeleteIndex, setPendingDeleteIndex] = useState<number | null>(null)
  // pendingFreezeIndex 记录等待设置冻结秒数的候选下标，非空时打开冻结弹窗喵。
  const [pendingFreezeIndex, setPendingFreezeIndex] = useState<number | null>(null)
  // freezeSecondsInput 冻结弹窗中的自定义秒数输入，默认 3600 秒喵。
  const [freezeSecondsInput, setFreezeSecondsInput] = useState('3600')

  // 加载当前用户的上游模型列表，供自定义候选引用选择喵。
  const upstreamModelsQuery = useQuery({
    queryKey: ['upstream-models'],
    queryFn: getUserUpstreamModels,
  })
  const upstreamModels = upstreamModelsQuery.data?.data ?? []

  // 当服务端模型版本变化时重新生成草稿，避免对已替换候选链进行过期编辑喵。
  useEffect(() => {
    setDraftCandidates((model.candidates ?? []).map(toCandidateDraft))
    // 列表数据刷新后收起展开态，避免展开内容与最新数据错位喵。
    setExpandedIndex(null)
    // 喵~防御：依赖只取编号与版本是有意为之：候选数组每次列表刷新都会换新引用，
    // 若把它列为依赖，窗口聚焦触发的重新拉取会清空正在编辑的草稿并收起展开态；
    // 服务端候选链任何变化都会推进版本号，因此不会漏掉需要重建草稿的时机喵。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [model.id, model.version])

  // reasoningEffortItems 是推理强度下拉的取值到文案映射，供 SelectValue 显示当前等级喵。
  // 依赖 t 是因为切换语言后需要重新生成已翻译的文案喵。
  const reasoningEffortItems = useMemo(() => {
    // items 以取值作为键，空串代表「不覆盖」喵。
    const items: Record<string, string> = { '': t('Do not override') }
    for (const reasoningEffort of VIRTUAL_MODEL_CANDIDATE_REASONING_EFFORTS) {
      // 逐个写入已翻译的等级文案，顺序与界面展示顺序一致喵。
      items[reasoningEffort] = t(virtualModelReasoningEffortLabelKeys[reasoningEffort])
    }
    return items
  }, [t])

  // candidateDisplayName 生成候选行紧凑显示的模型名喵。
  const candidateDisplayName = (candidate: CandidateDraft) => {
    // 内部候选显示 分组/模型，便于区分同真实模型不同分组的候选喵。
    if (candidate.sourceType === 'internal') {
      const groupName = candidate.groupName.trim()
      if (candidate.realModelName.trim()) {
        return groupName ? `${groupName}/${candidate.realModelName.trim()}` : candidate.realModelName.trim()
      }
      return groupName || t('Unnamed candidate')
    }
    // 自定义候选显示真实模型名；引用用户上游模型时显示 user/ 名称喵。
    if (candidate.upstreamModelID) {
      const referencedModel = upstreamModels.find((upstreamItem) => upstreamItem.id === candidate.upstreamModelID)
      return referencedModel ? `user/${referencedModel.normalized_name}` : t('Referenced upstream model')
    }
    return candidate.realModelName.trim() || t('Unnamed candidate')
  }

  // candidateBaseURL 生成调用链候选行展示的上游地址喵。
  // 内部候选没有上游地址，返回空串；引用用户上游模型时用条目地址；
  // 直填候选优先用服务端脱敏摘要（仅 scheme+host），新建草稿则用主人刚填写的地址喵。
  const candidateBaseURL = (candidate: CandidateDraft) => {
    if (candidate.sourceType !== 'custom') {
      return ''
    }
    if (candidate.upstreamModelID) {
      const referencedModel = upstreamModels.find((upstreamItem) => upstreamItem.id === candidate.upstreamModelID)
      return referencedModel?.base_url ?? ''
    }
    return candidate.baseURLSummary || candidate.baseURL.trim()
  }

  const updateCandidate = (index: number, patch: Partial<CandidateDraft>) => {
    setDraftCandidates((currentCandidates) =>
      currentCandidates.map((candidate, candidateIndex) =>
        candidateIndex === index ? { ...candidate, ...patch } : candidate
      )
    )
  }

  // toggleMaskField 勾选或取消某个脱敏元素；勾选「模型名」时联动关闭该候选的导入开关喵。
  // 输入：候选下标、脱敏元素与是否勾选；输出：无，直接更新草稿数组喵。
  // 边界条件：勾选模型名后导入开关被强制关闭且不可编辑；取消勾选后开关恢复可编辑但保持关闭，由管理员自行开启喵。
  const toggleMaskField = (index: number, maskField: VirtualModelMaskField, checked: boolean) => {
    setDraftCandidates((currentCandidates) =>
      currentCandidates.map((candidate, candidateIndex) => {
        // 只改动被操作的候选，其余候选保持原样喵。
        if (candidateIndex !== index) {
          return candidate
        }
        // 勾选时按白名单顺序重建列表，取消时移除该元素，保证提交顺序稳定喵。
        const nextMaskFields = checked
          ? VIRTUAL_MODEL_MASK_FIELDS.filter(
              (field) => field === maskField || candidate.maskFields.includes(field)
            )
          : candidate.maskFields.filter((field) => field !== maskField)
        // 隐藏模型名的候选不允许被导入：导入方看不到模型名，复制过去也无法使用喵。
        const hidesModelName = nextMaskFields.includes('model_name')
        return {
          ...candidate,
          maskFields: nextMaskFields,
          importable: hidesModelName ? false : candidate.importable,
        }
      })
    )
  }

  const moveCandidate = (index: number, direction: 'up' | 'down') => {
    const targetIndex = direction === 'up' ? index - 1 : index + 1
    if (targetIndex < 0 || targetIndex >= draftCandidates.length) return
    setDraftCandidates((currentCandidates) => {
      const nextCandidates = [...currentCandidates]
      ;[nextCandidates[index], nextCandidates[targetIndex]] = [
        nextCandidates[targetIndex],
        nextCandidates[index],
      ]
      return nextCandidates
    })
  }

  // removeCandidate 点击删除按钮：已保存候选打开确认弹窗，新增草稿直接移除喵。
  const removeCandidate = (index: number) => {
    const removedCandidate = draftCandidates[index]
    if (removedCandidate?.id) {
      setPendingDeleteIndex(index)
      return
    }
    performRemove(index)
  }

  // performRemove 实际从草稿链移除指定候选，并收起对应展开态喵。
  const performRemove = (index: number) => {
    setDraftCandidates((currentCandidates) =>
      currentCandidates.filter((_, candidateIndex) => candidateIndex !== index)
    )
    // 删除当前展开项后收起编辑区，避免留下指向已删候选的展开状态喵。
    if (expandedIndex === index) {
      setExpandedIndex(null)
    }
    setPendingDeleteIndex(null)
  }

  const addInternalCandidate = () => {
    if (draftCandidates.length >= 32) {
      toast.error(t('A virtual model can contain at most 32 candidates'))
      return
    }
    setDraftCandidates((currentCandidates) => [
      ...currentCandidates,
      createCandidateDraft('internal'),
    ])
    // 新候选追加后自动展开，方便立即选择模型喵。
    setExpandedIndex(draftCandidates.length)
  }

  const addCustomCandidate = () => {
    if (draftCandidates.length >= 32) {
      toast.error(t('A virtual model can contain at most 32 candidates'))
      return
    }
    setDraftCandidates((currentCandidates) => [
      ...currentCandidates,
      createCandidateDraft('custom'),
    ])
    setExpandedIndex(draftCandidates.length)
  }

  const saveCandidates = async () => {
    if (draftCandidates.length === 0) {
      toast.error(t('A virtual model needs at least one candidate'))
      return
    }
    try {
      setIsSaving(true)
      const candidates = draftCandidates.map((candidate, index) =>
        validateCandidateDraft(candidate, index, t, isGlobal)
      )
      const response = await replaceVirtualModelCandidates(
        model.id,
        {
          version: model.version,
          candidates,
        },
        scope
      )
      if (!response.success) {
        throw new Error(response.message || t('Unable to save candidate chain'))
      }
      toast.success(t('Candidate chain saved'))
      onSaved()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('Unable to save candidate chain'))
    } finally {
      setIsSaving(false)
    }
  }

  // openFreezeDialog 打开冻结弹窗并把秒数重置为默认值喵。
  const openFreezeDialog = (index: number) => {
    setFreezeSecondsInput('3600')
    setPendingFreezeIndex(index)
  }

  // freezeCandidate 对指定候选发起手动冻结，成功后本地即时回填到期时间并刷新喵。
  const freezeCandidate = async (index: number) => {
    const candidate = draftCandidates[index]
    if (!candidate?.id) return
    const freezeSeconds = Number(freezeSecondsInput)
    // 喵~防御：秒数必须为 1 到 86400 之间的整数，与后端冻结上限保持一致喵。
    if (!Number.isInteger(freezeSeconds) || freezeSeconds < 1 || freezeSeconds > 86400) {
      toast.error(t('Freeze seconds must be between 1 and 86400'))
      return
    }
    try {
      setIsSaving(true)
      const response = await freezeVirtualModelCandidate(model.id, candidate.id, freezeSeconds, model.version, scope)
      if (!response.success) {
        throw new Error(response.message || t('Unable to freeze candidate'))
      }
      // 本地即时回填冻结到期时间，让徽章立刻出现，刷新后再校准喵。
      updateCandidate(index, { frozenUntil: response.data?.expires_at ?? Math.floor(Date.now() / 1000) + freezeSeconds })
      toast.success(t('Candidate frozen'))
      setPendingFreezeIndex(null)
      onSaved()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('Unable to freeze candidate'))
    } finally {
      setIsSaving(false)
    }
  }

  // unfreezeCandidate 解除指定候选的手动冻结喵。
  const unfreezeCandidate = async (index: number) => {
    const candidate = draftCandidates[index]
    if (!candidate?.id) return
    try {
      setIsSaving(true)
      const response = await unfreezeVirtualModelCandidate(model.id, candidate.id, model.version, scope)
      if (!response.success) {
        throw new Error(response.message || t('Unable to unfreeze candidate'))
      }
      // 本地清空冻结到期时间，让徽章立刻消失喵。
      updateCandidate(index, { frozenUntil: 0 })
      toast.success(t('Candidate unfrozen'))
      onSaved()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('Unable to unfreeze candidate'))
    } finally {
      setIsSaving(false)
    }
  }

  // 规则抽屉当前选中的候选 id，非空时才从服务端数据中取失败规则喵。
  const selectedCandidateID =
    rulesCandidateIndex !== null ? draftCandidates[rulesCandidateIndex]?.id : undefined
  // 候选无失败规则时统一复用同一空数组，避免父组件每次渲染生成新引用喵。
  const stableEmptyFailureRules = useMemo<VirtualModelFailureRule[]>(() => [], [])
  // 用 useMemo 稳定失败规则数组引用：候选无规则时返回共享空数组，
  // 这样父组件因窗口聚焦 refetch 重渲染也不会触发编辑器草稿重置喵。
  const selectedCandidateFailureRules = useMemo(
    () => {
      if (selectedCandidateID === undefined) return stableEmptyFailureRules
      return (
        (model.candidates ?? []).find((candidate) => candidate.id === selectedCandidateID)
          ?.failure_rules ?? stableEmptyFailureRules
      )
    },
    [selectedCandidateID, model.candidates, stableEmptyFailureRules]
  )
  // 候选被动变化未读异常：逐候选红点提示不可用原因喵。
  const { unreadByCandidateId } = useVirtualModelAnomalies()

  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <div>
          <h3 className='font-medium'>{t('Call chain')}</h3>
          <p className='text-muted-foreground text-sm'>{t('Candidates run from top to bottom when a request fails.')}</p>
        </div>
        <div className='flex gap-2'>
          <Button type='button' size='sm' variant='outline' onClick={addInternalCandidate} disabled={isSaving}>
            <HugeiconsIcon icon={Add01Icon} strokeWidth={2} aria-hidden='true' />
            {t('Add internal candidate')}
          </Button>
          <Button type='button' size='sm' variant='outline' onClick={addCustomCandidate} disabled={isSaving}>
            <HugeiconsIcon icon={Add01Icon} strokeWidth={2} aria-hidden='true' />
            {t('Add custom candidate')}
          </Button>
        </div>
      </div>

      {draftCandidates.some((candidate) => candidate.sourceType === 'custom') && (
        <p className='rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-sm text-amber-800 dark:text-amber-300'>
          {t('Saved upstream URLs and API Keys are never displayed. Leave either field blank to retain a saved custom candidate value, or enter a new value to rotate it.')}
        </p>
      )}

      {draftCandidates.map((candidate, index) => (
        <div className='overflow-hidden rounded-md border' key={candidate.id ?? `new-${index}`}>
          {/* 候选行折叠态只显示模型名与状态，点击整行展开或收起完整参数编辑喵。 */}
          <div className='flex flex-wrap items-center justify-between gap-2 p-3'>
            <button
              className='flex min-w-0 flex-1 items-center gap-2 text-left'
              type='button'
              onClick={() => setExpandedIndex(expandedIndex === index ? null : index)}
              aria-expanded={expandedIndex === index}
            >
              <Badge variant='secondary'>{index + 1}</Badge>
              <Badge variant={candidate.sourceType === 'internal' ? 'outline' : 'secondary'}>
                {candidate.sourceType === 'internal' ? t('Internal') : t('Custom')}
              </Badge>
              {/* 候选被动变化未读红点：悬停显示后端原因说明；异常扫描只覆盖个人模型，全局范围不展示喵。 */}
              {!isGlobal && candidate.id !== undefined && unreadByCandidateId.has(candidate.id) && (
                <TooltipProvider delay={300}>
                  <Tooltip>
                    <TooltipTrigger
                      render={
                        <span className='size-2 shrink-0 rounded-full bg-red-500' aria-hidden='true' />
                      }
                    />
                    <TooltipContent>
                      {unreadByCandidateId.get(candidate.id)?.reason_message}
                    </TooltipContent>
                  </Tooltip>
                </TooltipProvider>
              )}
              <span className='min-w-0 flex-1 truncate font-medium'>{candidateDisplayName(candidate)}</span>
              {/* url+key 候选节点补显示上游地址摘要，方便区分同名不同上游的节点喵。 */}
              {candidateBaseURL(candidate) && (
                <span className='text-muted-foreground max-w-[14rem] min-w-0 truncate text-xs' title={candidateBaseURL(candidate)}>
                  {candidateBaseURL(candidate)}
                </span>
              )}
              <Badge variant={candidate.enabled ? 'default' : 'secondary'}>{candidate.enabled ? t('Enabled') : t('Disabled')}</Badge>
              {/* 已冻结候选展示冻结徽章与剩余分钟，方便运维快速识别不可用节点喵。 */}
              {candidate.frozenUntil > Math.floor(Date.now() / 1000) && (
                <Badge variant='secondary' className='border-blue-500/40 bg-blue-500/10 text-blue-700 dark:text-blue-300'>
                  {t('Frozen')} · {Math.max(0, Math.ceil((candidate.frozenUntil - Math.floor(Date.now() / 1000)) / 60))}m
                </Badge>
              )}
              <HugeiconsIcon icon={expandedIndex === index ? ChevronUpIcon : ChevronDownIcon} strokeWidth={2} className='size-4 shrink-0 text-muted-foreground' aria-hidden='true' />
            </button>
            <div className='flex gap-1'>
              <Button type='button' size='icon-sm' variant='ghost' disabled={isSaving || index === 0} onClick={() => moveCandidate(index, 'up')} aria-label={t('Move candidate up')}>
                <HugeiconsIcon icon={ArrowUp01Icon} strokeWidth={2} aria-hidden='true' />
              </Button>
              <Button type='button' size='icon-sm' variant='ghost' disabled={isSaving || index === draftCandidates.length - 1} onClick={() => moveCandidate(index, 'down')} aria-label={t('Move candidate down')}>
                <HugeiconsIcon icon={ArrowDown01Icon} strokeWidth={2} aria-hidden='true' />
              </Button>
              {/* 候选状态点：已有候选展示健康圆点，新增草稿（无 id）不展示喵。 */}
              {candidate.id !== undefined && (
                <span className='flex items-center px-1'>
                  <CandidateStatusDot modelID={model.id} candidateID={candidate.id} scope={scope} />
                </span>
              )}
              {/* 手动冻结/解冻按钮：未冻结时打开秒数弹窗，已冻结时直接解除喵。 */}
              {candidate.id !== undefined && (
                <Button
                  type='button'
                  size='icon-sm'
                  variant='ghost'
                  disabled={isSaving}
                  onClick={() =>
                    candidate.frozenUntil > Math.floor(Date.now() / 1000)
                      ? unfreezeCandidate(index)
                      : openFreezeDialog(index)
                  }
                  aria-label={candidate.frozenUntil > Math.floor(Date.now() / 1000) ? t('Unfreeze candidate') : t('Freeze candidate')}
                >
                  <Snowflake className='size-4' />
                </Button>
              )}
              <Button type='button' size='icon-sm' variant='ghost' disabled={isSaving || candidate.id === undefined} onClick={() => setRulesCandidateIndex(index)} aria-label={t('Candidate failure rules')}>
                <ShieldCheck className='size-4' />
              </Button>
              <Button type='button' size='icon-sm' variant='ghost' disabled={isSaving} onClick={() => removeCandidate(index)} aria-label={t('Remove candidate')}>
                <HugeiconsIcon icon={Cancel01Icon} strokeWidth={2} aria-hidden='true' />
              </Button>
            </div>
          </div>

          {/* 展开后展示该候选的完整参数编辑，保证原有配置能力不丢失喵。 */}
          {expandedIndex === index && (
            <div className='space-y-3 border-t p-3'>
              {candidate.sourceType === 'internal' ? (
                <InternalCandidateSelector
                  group={candidate.groupName}
                  model={candidate.realModelName}
                  onGroupChange={(groupName) => updateCandidate(index, { groupName })}
                  onModelChange={(realModelName) => updateCandidate(index, { realModelName })}
                  disabled={isSaving}
                />
              ) : (
                <div className='grid gap-3 sm:grid-cols-2'>
                  {/* 引用用户上游模型只属于个人模型；全局模型只允许直填凭据，因此全局范围不展示该选择器喵。 */}
                  {!isGlobal && (
                    <label className='grid gap-1 text-sm font-medium sm:col-span-2'>
                      {t('Use user upstream model (optional)')}
                      <select
                        className='border-input bg-background h-9 rounded-md border px-3 text-sm'
                        value={candidate.upstreamModelID ?? ''}
                        disabled={isSaving}
                        onChange={(event) => {
                          const selectedID = event.target.value ? Number(event.target.value) : null
                          updateCandidate(index, { upstreamModelID: selectedID, realModelName: '', baseURL: '', apiKey: '' })
                        }}
                      >
                        <option value=''>{t('Direct fill upstream URL and API Key')}</option>
                        {upstreamModels.map((upstreamItem) => (
                          <option key={upstreamItem.id} value={upstreamItem.id}>
                            user/{upstreamItem.normalized_name} · {upstreamItem.real_model_name}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}
                  {candidate.upstreamModelID && !isGlobal ? (
                    <p className='text-muted-foreground text-xs sm:col-span-2'>
                      {t('Credentials and real model name are resolved from the selected user upstream model.')}
                    </p>
                  ) : (
                    <>
                      <label className='grid gap-1 text-sm font-medium'>
                        {t('Upstream URL')}
                        <Input value={candidate.baseURL} disabled={isSaving} placeholder={candidate.id ? t('Leave blank to retain the saved upstream URL') : 'https://api.example.com'} onChange={(event) => updateCandidate(index, { baseURL: event.target.value })} />
                      </label>
                      <label className='grid gap-1 text-sm font-medium'>
                        {t('Real model name')}
                        <Input value={candidate.realModelName} disabled={isSaving} onChange={(event) => updateCandidate(index, { realModelName: event.target.value })} />
                      </label>
                      <label className='grid gap-1 text-sm font-medium'>
                        {t('Upstream API Key')}
                        <Input type='password' autoComplete='new-password' value={candidate.apiKey} disabled={isSaving} placeholder={candidate.id ? t('Enter a new API Key to save this custom candidate') : t('Enter upstream API Key')} onChange={(event) => updateCandidate(index, { apiKey: event.target.value })} />
                      </label>
                      <label className='grid gap-1 text-sm font-medium'>
                        {t('Authentication style')}
                        <select className='border-input bg-background h-9 rounded-md border px-3 text-sm' value={candidate.authStyle} disabled={isSaving} onChange={(event) => updateCandidate(index, { authStyle: event.target.value as VirtualModelCandidateAuthStyle })}>
                          <option value='bearer'>{t('Bearer token')}</option>
                          <option value='api_key'>{t('API Key header')}</option>
                          <option value='anthropic'>{t('Anthropic API Key')}</option>
                        </select>
                      </label>
                      {candidate.id && <p className='text-muted-foreground text-xs sm:col-span-2'>{t('For security, the saved upstream URL and API Key are never displayed. Leave either field blank to retain it, or enter a new value to rotate it.')}</p>}
                    </>
                  )}
                </div>
              )}

              <div className='grid gap-3 sm:grid-cols-3'>
                <label className='grid gap-1 text-sm font-medium'>
                  {/* 候选单次超时带帮助，说明它只作为自定义候选的兜底并被规则与总超时约束喵。 */}
                  <span className='flex items-center gap-1'>
                    {t('Timeout seconds')}
                    <HelpHint hint={t('Fallback timeout for direct custom candidates; failure rules can override it.')}>
                      <p>{t('Range: 1 to 600 seconds. For direct custom candidates, this value applies when no failure rule sets Timeout seconds. Referenced user upstream models use their own timeout instead. Internal candidates are bounded by the virtual model total timeout. The final per-attempt timeout is capped at 600 seconds and by the remaining total timeout.')}</p>
                      <p>
                        {t(
                          'Timeout priority, innermost first: the failure rule Timeout seconds if greater than 0, otherwise this candidate Timeout seconds, both hard-capped at 600 seconds; then the stream probe budgets (Stall timeout, default 60, and Probe total timeout, default 300); then the virtual model Total timeout as the outermost limit; and after the stream has been released, the gateway streaming idle timeout (STREAMING_TIMEOUT, default 300 seconds of silence). A timeout during the probe phase writes no bytes to the client, so the gateway can switch to the next candidate; a timeout after the stream has been released ends the response and cannot switch candidates.'
                        )}
                      </p>
                    </HelpHint>
                  </span>
                  <Input inputMode='numeric' value={candidate.timeoutSeconds} disabled={isSaving} onChange={(event) => updateCandidate(index, { timeoutSeconds: event.target.value })} />
                </label>
                <label className='grid gap-1 text-sm font-medium'>
                  {/* 候选默认重试次数带帮助，说明规则级重试次数会覆盖它喵。 */}
                  <span className='flex items-center gap-1'>
                    {t('Maximum retries')}
                    <HelpHint hint={t('Default retries when the matching failure rule has no retry count.')}>
                      <p>{t("Range: 0 to 20. Used when a failure rule matches with Retry current candidate and that rule's Max retries is 0. A rule Max retries greater than 0 replaces this value. Retries stop when the virtual model total timeout is exhausted or auto hedge freezes the candidate.")}</p>
                      <p>
                        {t(
                          'Retry priority: a failure rule Max retries greater than 0 replaces this value; otherwise this candidate value is used. Retries also stop early when the virtual model Total timeout is exhausted, when the candidate chain is exhausted and looping is disabled or out of rounds, when auto hedge or a consecutive failure threshold freezes the candidate, or when the client disconnects.'
                        )}
                      </p>
                    </HelpHint>
                  </span>
                  <Input inputMode='numeric' value={candidate.maxRetries} disabled={isSaving} onChange={(event) => updateCandidate(index, { maxRetries: event.target.value })} />
                </label>
                <label className='flex items-end justify-between gap-3 pb-2 text-sm'>
                  <span>{t('Enabled')}</span>
                  <Switch checked={candidate.enabled} disabled={isSaving} onCheckedChange={(enabled) => updateCandidate(index, { enabled })} />
                </label>
              </div>

              {/* 推理强度：候选命中后覆盖请求的推理强度；个人与全局作用域、内部与自定义候选都展示喵。 */}
              <div className='grid gap-2 rounded-md border border-dashed p-3'>
                <div className='flex flex-wrap items-center justify-between gap-2'>
                  <span className='flex items-center gap-1 text-sm font-medium'>
                    {t('Reasoning effort')}
                    <HelpHint hint={t('Overrides the reasoning effort of a request when this candidate is used.')}>
                      <p>{t('When this candidate serves a request, its reasoning effort replaces the value sent by the client. Leave it at Do not override to keep the client value. If the request explicitly turns thinking off, that choice is respected and no override is applied.')}</p>
                    </HelpHint>
                  </span>
                  {/* 推理强度下拉：空串表示不覆盖，其余为六个等级喵。 */}
                  {/* 喵~防御：不给 SelectValue 传子节点——Base UI 会用子节点接管触发器文本，导致选择后仍显示旧值喵。 */}
                  <Select
                    value={candidate.reasoningEffort}
                    // items 提供取值到展示文案的映射，SelectValue 才能显示当前等级的中性文案喵。
                    items={reasoningEffortItems}
                    disabled={isSaving}
                    onValueChange={(value) =>
                      updateCandidate(index, {
                        // 喵~防御：只接受白名单内的等级，未知取值按不覆盖处理，避免把脏值提交给后端喵。
                        reasoningEffort: parseVirtualModelReasoningEffort(value),
                      })
                    }
                  >
                    <SelectTrigger
                      className='w-40'
                      // 喵~防御：help-hint 的帮助按钮也叫 Reasoning effort，这里给下拉一个更具体的无障碍名称，避免读屏与测试按名称定位时撞车喵。
                      aria-label={t('Reasoning effort override')}
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value=''>{t('Do not override')}</SelectItem>
                      {VIRTUAL_MODEL_CANDIDATE_REASONING_EFFORTS.map((reasoningEffort) => (
                        <SelectItem key={reasoningEffort} value={reasoningEffort}>
                          {t(virtualModelReasoningEffortLabelKeys[reasoningEffort])}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                {/* 预设强度快速填入：点击即填入对应等级，当前值等于某个预设时该预设呈选中态喵。 */}
                <span className='flex flex-wrap items-center gap-1'>
                  <span className='text-muted-foreground text-xs'>{t('Quick presets')}</span>
                  {REASONING_EFFORT_PRESETS.map((preset) => {
                    // active 标记当前推理强度是否正好等于该预设，用于高亮选中态喵。
                    const active = candidate.reasoningEffort === preset.value
                    return (
                      <button
                        type='button'
                        key={preset.labelKey}
                        disabled={isSaving}
                        aria-pressed={active}
                        className={cn(
                          'rounded-full border px-2 py-0.5 text-xs transition-colors',
                          active ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:bg-muted'
                        )}
                        onClick={() => updateCandidate(index, { reasoningEffort: preset.value })}
                      >
                        {t(preset.labelKey)}
                      </button>
                    )
                  })}
                </span>
              </div>

              {/* 全局模型专属：候选级跨权限调用、脱敏元素与允许导入；隐藏模型名时导入开关联动关闭喵。 */}
              {isGlobal && (
                <VirtualModelCandidateGlobalSettings
                  candidate={candidate}
                  disabled={isSaving}
                  onChange={(patch) => updateCandidate(index, patch)}
                  onToggleMaskField={(maskField, checked) => toggleMaskField(index, maskField, checked)}
                />
              )}
            </div>
          )}
        </div>
      ))}

      {draftCandidates.length === 0 && <p className='text-muted-foreground text-sm'>{t('No candidates configured')}</p>}
      <div className='flex justify-end'>
        <Button type='button' onClick={() => void saveCandidates()} disabled={isSaving}>
          {isSaving ? t('Saving') : t('Save candidate chain')}
        </Button>
      </div>

      {/* 候选级失败规则抽屉：为选中候选配置独立规则，未配置时运行时回退模型级全局兜底喵。 */}
      <Sheet
        open={rulesCandidateIndex !== null}
        onOpenChange={(open) => {
          if (!open) setRulesCandidateIndex(null)
        }}
      >
        <SheetContent className={sideDrawerContentClassName('max-w-none sm:!max-w-[620px]')}>
          <SheetHeader className={sideDrawerHeaderClassName()}>
            <SheetTitle>{t('Candidate failure rules')}</SheetTitle>
            <SheetDescription>{t('Configure the failure rules used when this candidate fails.')}</SheetDescription>
          </SheetHeader>
          <div className={sideDrawerFormClassName('gap-5')}>
            {rulesCandidateIndex !== null && draftCandidates[rulesCandidateIndex] && draftCandidates[rulesCandidateIndex].id !== undefined && (
              <VirtualModelCandidateFailureRulesEditor
                model={model}
                scope={scope}
                candidateID={draftCandidates[rulesCandidateIndex].id ?? 0}
                candidateLabel={candidateDisplayName(draftCandidates[rulesCandidateIndex])}
                rules={selectedCandidateFailureRules}
                hedgeThreshold={(model.candidates ?? []).find((candidate) => candidate.id === draftCandidates[rulesCandidateIndex].id)?.hedge_threshold ?? 0}
                hedgeFreezeSeconds={(model.candidates ?? []).find((candidate) => candidate.id === draftCandidates[rulesCandidateIndex].id)?.hedge_freeze_seconds ?? 0}
                onSaved={() => {
                  // 保存成功后刷新父级模型数据并关闭抽屉喵。
                  onSaved()
                  setRulesCandidateIndex(null)
                }}
              />
            )}
          </div>
          <SheetFooter className={sideDrawerFooterClassName()}>
            <SheetClose render={<Button variant='outline' className='w-full sm:w-auto' />}>
              {t('Close')}
            </SheetClose>
          </SheetFooter>
        </SheetContent>
      </Sheet>

      {/* 删除候选确认弹窗：与服务端已有候选的破坏性删除语义对齐喵。 */}
      <AlertDialog open={pendingDeleteIndex !== null} onOpenChange={(open) => { if (!open) setPendingDeleteIndex(null) }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('Remove candidate')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('Removing this candidate permanently deletes its failure rules, manual freezes, and encrypted credentials. Continue?')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          {pendingDeleteIndex !== null && draftCandidates[pendingDeleteIndex] && (
            <Badge variant='secondary'>{candidateDisplayName(draftCandidates[pendingDeleteIndex])}</Badge>
          )}
          <AlertDialogFooter>
            <AlertDialogCancel disabled={isSaving}>{t('Cancel')}</AlertDialogCancel>
            <AlertDialogAction variant='destructive' disabled={isSaving} onClick={() => performRemove(pendingDeleteIndex ?? 0)}>
              {t('Remove')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* 手动冻结弹窗：输入自定义秒数或点击预设快捷冻结，确认后发起请求喵。 */}
      <Sheet
        open={pendingFreezeIndex !== null}
        onOpenChange={(open) => {
          if (!open) setPendingFreezeIndex(null)
        }}
      >
        <SheetContent className={sideDrawerContentClassName()}>
          <SheetHeader className={sideDrawerHeaderClassName()}>
            <SheetTitle>{t('Freeze candidate')}</SheetTitle>
            <SheetDescription>{t('Frozen candidates are skipped until the duration elapses.')}</SheetDescription>
          </SheetHeader>
          <div className={sideDrawerFormClassName('gap-4')}>
            {/* 弹窗顶部展示待冻结候选名称，避免误冻结其他节点喵。 */}
            {pendingFreezeIndex !== null && draftCandidates[pendingFreezeIndex] && (
              <Badge variant='secondary' className='self-start'>{candidateDisplayName(draftCandidates[pendingFreezeIndex])}</Badge>
            )}
            <label className='grid gap-1 text-sm font-medium'>
              {t('Freeze seconds')}
              <Input inputMode='numeric' value={freezeSecondsInput} disabled={isSaving} onChange={(event) => setFreezeSecondsInput(event.target.value)} />
            </label>
            {/* 快捷秒数预设：点击填入，再次点击同值清除喵。 */}
            <span className='flex flex-wrap gap-1'>
              {FREEZE_SECOND_PRESETS.map((preset) => {
                const active = Number(freezeSecondsInput) === preset.seconds
                return (
                  <button
                    type='button'
                    key={preset.seconds}
                    disabled={isSaving}
                    className={cn(
                      'rounded-full border px-2 py-0.5 text-xs transition-colors',
                      active ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:bg-muted'
                    )}
                    onClick={() => setFreezeSecondsInput(active ? '' : String(preset.seconds))}
                  >
                    {t(preset.labelKey)}
                  </button>
                )
              })}
            </span>
          </div>
          <SheetFooter className={sideDrawerFooterClassName()}>
            <SheetClose render={<Button variant='outline' disabled={isSaving} />}>
              {t('Cancel')}
            </SheetClose>
            <Button disabled={isSaving} onClick={() => pendingFreezeIndex !== null && freezeCandidate(pendingFreezeIndex)}>
              {t('Freeze')}
            </Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>
    </div>
  )
}
