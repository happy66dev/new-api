/*
 Copyright (C) 2023-2026 QuantumNous

 This program is free software: you can redistribute it and/or modify
 it under the terms of the GNU Affero General Public License as published by
 the Free Software Foundation, either version 3 of the License, or
 (at your option) any later version.
*/
import { useQueryClient } from '@tanstack/react-query'
import { Settings2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  SideDrawerSection,
  SideDrawerSectionHeader,
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { HelpHint } from '@/components/help-hint'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

import { createServerError } from '@/lib/server-error-message'

import {
  createVirtualModel,
  updateVirtualModel,
  type VirtualModel,
  type VirtualModelInput,
  type VirtualModelScope,
} from '../api'
import {
  createGlobalVirtualModelDraft,
  isVirtualModelNameConflictError,
  validateGlobalVirtualModelDraft,
  type GlobalVirtualModelDraft,
} from '../lib/global-virtual-model'
import { VirtualModelPricingFields } from './virtual-model-pricing-fields'
import { VirtualModelRateLimitFields } from './virtual-model-rate-limit-fields'
import { VirtualModelSquareFields } from './virtual-model-square-fields'

// VirtualModelDrawer 提供创建/编辑虚拟模型基本信息的一体化抽屉喵。
// 抽屉只承载模型编辑这一个功能；候选链、失效规则与授权仍在页面选项卡中配置喵。
// scope 为 global 时额外展示「模型广场」选项卡，并改走管理员接口喵。
export function VirtualModelDrawer({
  open,
  onOpenChange,
  model,
  scope = 'personal',
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  model?: VirtualModel | null
  scope?: VirtualModelScope
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  // isGlobal 标记当前抽屉是否在管理全局虚拟模型，决定选项卡、名称可编辑性与提交接口喵。
  const isGlobal = scope === 'global'
  // 基本信息表单的受控状态，字符串字段避免输入中间态被过早截断喵。
  const [normalizedName, setNormalizedName] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [enabled, setEnabled] = useState(true)
  const [loopEnabled, setLoopEnabled] = useState(false)
  const [totalTimeoutSeconds, setTotalTimeoutSeconds] = useState('120')
  const [maxLoopRounds, setMaxLoopRounds] = useState('1')
  // 流转伪流配置：全量缓存到 [DONE] 后一次性伪流发出，断流失败由全局兜底失败规则统一决策喵。
  const [fakeStreamEnabled, setFakeStreamEnabled] = useState(false)
  // 全局专属草稿：广场展示、注册地分组、计费方式、统计级别与导入开关喵。
  const [globalDraft, setGlobalDraft] = useState<GlobalVirtualModelDraft>(() =>
    createGlobalVirtualModelDraft(model)
  )
  const [isSavingBasics, setIsSavingBasics] = useState(false)

  // 打开状态或编辑对象变化时重置本地草稿，避免把上一次模型字段带入新模型喵。
  useEffect(() => {
    if (!open) return
    setNormalizedName(model?.normalized_name ?? '')
    setDisplayName(model?.display_name ?? '')
    setEnabled(model?.enabled ?? true)
    setLoopEnabled(model?.loop_enabled ?? false)
    setTotalTimeoutSeconds(String(model?.total_timeout_seconds ?? 120))
    setMaxLoopRounds(String(model?.max_loop_rounds ?? 1))
    setFakeStreamEnabled(model?.fake_stream_enabled ?? false)
    // 全局草稿同样按当前模型重建，切换模型时不会残留上一个模型的广场与定价配置喵。
    setGlobalDraft(createGlobalVirtualModelDraft(model))
  }, [model, open])

  // updateGlobalDraft 只覆盖被改动的字段，其余全局配置保持草稿里的原值喵。
  const updateGlobalDraft = (patch: Partial<GlobalVirtualModelDraft>) => {
    setGlobalDraft((currentDraft) => ({ ...currentDraft, ...patch }))
  }

  // saveBasics 保存或创建模型基本信息，成功后刷新列表让选项卡展示最新配置喵。
  const saveBasics = async () => {
    // 喵~防御：资源名必须是合法字符且长度受限；全局模型允许改名，因此编辑模式也要重新校验喵。
    const trimmedNormalizedName = normalizedName.trim()
    if (!/^[A-Za-z0-9_-]{1,96}$/.test(trimmedNormalizedName)) {
      toast.error(t('Virtual model name can only contain letters, numbers, hyphens, and underscores'))
      return
    }
    // 喵~防御：显示名不能为空且长度受限，避免保存无意义的空白模型喵。
    if (!displayName.trim() || displayName.trim().length > 128) {
      toast.error(t('Virtual model display name is required'))
      return
    }
    // 喵~防御：总超时必须是 1 到 3600 秒的整数，阻止越界值写入后端喵。
    const totalTimeout = Number(totalTimeoutSeconds)
    if (!Number.isInteger(totalTimeout) || totalTimeout < 1 || totalTimeout > 3600) {
      toast.error(t('Total timeout must be between 1 and 3600 seconds'))
      return
    }
    // 喵~防御：最大循环轮数必须是 1 到 100 的整数喵。
    const maxRounds = Number(maxLoopRounds)
    if (!Number.isInteger(maxRounds) || maxRounds < 1 || maxRounds > 100) {
      toast.error(t('Maximum loop rounds must be between 1 and 100'))
      return
    }
    // 组装创建或更新请求载荷，编辑模式携带版本号做乐观并发控制喵。
    const input: VirtualModelInput = {
      normalized_name: trimmedNormalizedName,
      display_name: displayName.trim(),
      enabled,
      loop_enabled: loopEnabled,
      total_timeout_seconds: totalTimeout,
      max_loop_rounds: maxRounds,
      fake_stream_enabled: fakeStreamEnabled,
      ...(model ? { version: model.version } : {}),
    }
    try {
      setIsSavingBasics(true)
      // 全局模型在基础字段之上追加广场展示、注册地分组、计费与统计配置；校验失败会抛出可展示的错误喵。
      const payload: VirtualModelInput = isGlobal
        ? {
            ...input,
            // 喵~防御：全局接口会整体覆盖断流处理措施与重试次数，而抽屉没有对应输入，
            // 因此原样回传已保存的值，避免管理员改别的字段时把这两项静默清零喵。
            stream_cut_action: model?.stream_cut_action ?? '',
            stream_cut_retries: model?.stream_cut_retries ?? 0,
            ...validateGlobalVirtualModelDraft(globalDraft, t),
          }
        : input
      const response = model
        ? await updateVirtualModel(model.id, payload, scope)
        : await createVirtualModel(payload, scope)
      // 喵~防御：业务失败必须抛出后端消息，不能把过期版本伪装成保存成功喵。
      if (!response.success) {
        throw createServerError(response, t('Unable to save virtual model'))
      }
      toast.success(t('Virtual model saved'))
      // 刷新列表让选项卡拿到最新模型版本与配置喵。
      void queryClient.invalidateQueries({ queryKey: ['virtual-models'] })
      onOpenChange(false)
    } catch (error) {
      // 全局模型与个人模型共用调用名空间，撞名时给出说明互斥规则的中性提示喵。
      if (isVirtualModelNameConflictError(error)) {
        toast.error(
          t('This virtual model name is already used by a personal or global virtual model. Please choose another name.')
        )
        return
      }
      toast.error(error instanceof Error ? error.message : t('Unable to save virtual model'))
    } finally {
      setIsSavingBasics(false)
    }
  }

  // saveButtonLabel 按保存中、编辑、创建三种状态给出按钮文案，用 if-else 避免嵌套三元表达式喵。
  let saveButtonLabel = t('Create virtual model')
  if (isSavingBasics) {
    saveButtonLabel = t('Saving')
  } else if (model) {
    saveButtonLabel = t('Save changes')
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className={sideDrawerContentClassName('max-w-none sm:!max-w-[560px]')}>
        <SheetHeader className={sideDrawerHeaderClassName()}>
          <SheetTitle>{model ? t('Edit virtual model') : t('Create virtual model')}</SheetTitle>
          <SheetDescription>
            {model ? t('Update the virtual model by providing necessary info.') : t('Add a new virtual model by providing necessary info.')}
          </SheetDescription>
        </SheetHeader>

        <div className={sideDrawerFormClassName('gap-5')}>
          <Tabs defaultValue='basic' className='w-full'>
            <TabsList className='w-full justify-start'>
              <TabsTrigger value='basic'>{t('Basic Information')}</TabsTrigger>
              {/* 目标模式选项卡承载候选循环重试配置，参考 autoapi 的 target_mode 语义喵。 */}
              <TabsTrigger value='target'>{t('Target Mode')}</TabsTrigger>
              {/* 全局虚拟模型专属：广场展示、注册地分组、计费方式与统计级别喵。 */}
              {isGlobal && <TabsTrigger value='square'>{t('Model Square')}</TabsTrigger>}
            </TabsList>
            {/* 基本信息选项卡：只保留名称信息与是否启用喵。 */}
            <TabsContent className='mt-4' value='basic'>
              <SideDrawerSection>
                <SideDrawerSectionHeader
                  title={t('Basic Information')}
                  description={t('Set virtual model name and enable state')}
                  icon={<Settings2 className='size-4' />}
                  iconTone='info'
                />
                <label className='grid gap-1 text-sm font-medium'>
                  {/* 名称标签与帮助图标同排，悬停看短提示、点击看完整教程喵。 */}
                  <span className='flex items-center gap-1'>
                    {t('Virtual model name')}
                    {/* 个人模型沿用「创建后不可改」的口径；全局模型允许改名，帮助改为强调全站唯一喵。 */}
                    {isGlobal ? (
                      <HelpHint hint={t('The model identifier after virtual/. It must be unique across all personal and global virtual models.')}>
                        <p>{t('Only ASCII letters, digits, hyphens, and underscores are allowed, up to 96 characters. API calls use the full name virtual/<name>. The name must be unique across all personal and global virtual models. Changing it changes the call name for every user.')}</p>
                      </HelpHint>
                    ) : (
                      <HelpHint hint={t('The model identifier after virtual/. It cannot be changed after creation.')}>
                        <p>{t('Only ASCII letters, digits, hyphens, and underscores are allowed, up to 96 characters. API calls use the full name virtual/<name>. Choose a stable name because it cannot be modified after creation.')}</p>
                      </HelpHint>
                    )}
                  </span>
                  <Input
                    value={normalizedName}
                    onChange={(event) => setNormalizedName(event.target.value)}
                    placeholder='research-route'
                    // 个人模型编辑时禁止改名（保持既有行为）；全局模型允许改名，由后端校验全站唯一喵。
                    disabled={(!isGlobal && Boolean(model)) || isSavingBasics}
                  />
                </label>
                <label className='grid gap-1 text-sm font-medium'>
                  {/* 显示名帮助说明只影响管理界面、不进入 API 调用喵。 */}
                  <span className='flex items-center gap-1'>
                    {t('Display name')}
                    <HelpHint hint={t('The human-readable name shown in the management console.')}>
                      <p>{t('The display name is only used in the management UI and can be changed at any time. It does not affect API calls. Maximum 128 characters.')}</p>
                    </HelpHint>
                  </span>
                  <Input value={displayName} onChange={(event) => setDisplayName(event.target.value)} disabled={isSavingBasics} />
                </label>
                <label className='flex items-center justify-between gap-3 text-sm'>
                  {/* 启用开关帮助说明关闭后的调用与数据保留行为喵。 */}
                  <span className='flex items-center gap-1'>
                    {t('Enabled')}
                    <HelpHint hint={t('Controls whether this virtual model accepts API requests.')}>
                      <p>{t('When disabled, requests to virtual/<name> are rejected and the model cannot be selected for new calls. Existing candidates, rules, and statistics are kept, so you can enable it again at any time.')}</p>
                    </HelpHint>
                  </span>
                  <Switch checked={enabled} onCheckedChange={setEnabled} disabled={isSavingBasics} />
                </label>
              </SideDrawerSection>
            </TabsContent>
            {/* 目标模式选项卡：候选链循环重试的等待与轮数配置喵。 */}
            <TabsContent className='mt-4' value='target'>
              <SideDrawerSection>
                <SideDrawerSectionHeader
                  title={t('Target Mode')}
                  description={t('Configure candidate loop retry behavior')}
                  icon={<Settings2 className='size-4' />}
                  iconTone='info'
                />
                <label className='flex items-center justify-between gap-3 text-sm'>
                  {/* 循环开关帮助说明用尽候选链后的重试行为喵。 */}
                  <span className='flex items-center gap-1'>
                    {t('Enable candidate loop')}
                    <HelpHint hint={t('Starts again from the first candidate after the chain is exhausted.')}>
                      <p>{t('When enabled, the gateway loops through the candidate chain up to the maximum loop rounds instead of returning a failure after the last candidate. Each round still respects the total timeout.')}</p>
                    </HelpHint>
                  </span>
                  <Switch checked={loopEnabled} onCheckedChange={setLoopEnabled} disabled={isSavingBasics} />
                </label>
                <div className='grid grid-cols-2 gap-3'>
                  <label className='grid gap-1 text-sm font-medium'>
                    {/* 总超时帮助说明它是所有候选、重试与循环都无法突破的最外层硬上限喵。 */}
                    <span className='flex items-center gap-1'>
                      {t('Total timeout seconds')}
                      <HelpHint hint={t('Outermost hard limit for one request; no candidate, retry, or loop can exceed it.')}>
                        <p>{t('Range: 1 to 3600 seconds. The deadline starts when the request enters the virtual model. Candidate timeouts, failure-rule timeouts, retry backoff, and loop rounds all draw from this budget and cannot extend it. When the budget is exhausted, the request fails immediately.')}</p>
                        <p>
                          {t(
                            'Timeout priority, outermost last: the stream probe budgets come first (Stall timeout, default 60, and Probe total timeout, default 300), then the per-attempt timeout of the candidate actually running (failure rule Timeout seconds or the candidate Timeout seconds, hard-capped at 600), and this Total timeout closes the request no matter which candidate or round is running. A timeout during the probe phase writes no bytes to the client, so the gateway can switch to the next candidate; a timeout after the stream has been released forcibly ends the response and cannot switch candidates.'
                          )}
                        </p>
                      </HelpHint>
                    </span>
                    <Input inputMode='numeric' value={totalTimeoutSeconds} onChange={(event) => setTotalTimeoutSeconds(event.target.value)} disabled={isSavingBasics} />
                  </label>
                  <label className='grid gap-1 text-sm font-medium'>
                    {/* 循环轮数帮助说明一轮等于完整遍历一次候选链喵。 */}
                    <span className='flex items-center gap-1'>
                      {t('Maximum loop rounds')}
                      <HelpHint hint={t('How many times the candidate chain may loop (1 to 100).')}>
                        <p>{t('Only used when Enable candidate loop is on. One round means one full pass through the enabled candidates in order. The total timeout takes precedence, so a loop may end earlier.')}</p>
                      </HelpHint>
                    </span>
                    <Input inputMode='numeric' value={maxLoopRounds} onChange={(event) => setMaxLoopRounds(event.target.value)} disabled={isSavingBasics} />
                  </label>
                </div>
                <div className='border-border/60 bg-muted/25 space-y-3 rounded-lg border p-3'>
                  <label className='flex items-center justify-between gap-3 text-sm'>
                    {/* 流转伪流帮助说明缓存回放带来的延迟与内存权衡喵。 */}
                    <span className='flex items-center gap-1.5'>
                      {t('Fake stream (cache then replay)')}
                      <HelpHint hint={t('Buffers the upstream stream and replays it after [DONE].')}>
                        <p>{t('When enabled, chunks are not forwarded as they arrive. The gateway keeps the complete upstream stream in memory until [DONE], then sends it to the client at once. This resists intermittent upstream disconnects, but increases first-token latency and memory use for long responses. Logs still record the request as streaming, and stream-cut failures are handled by the global fallback failure rules.')}</p>
                      </HelpHint>
                    </span>
                    <Switch checked={fakeStreamEnabled} onCheckedChange={setFakeStreamEnabled} disabled={isSavingBasics} />
                  </label>
                  <p className='text-muted-foreground text-xs'>
                    {t('When enabled, upstream streaming is fully buffered until [DONE] then replayed to the client at once, resisting network fluctuation cut-offs. Logs still record streaming. Stream cut failures are handled by the global fallback failure rules.')}
                  </p>
                </div>
              </SideDrawerSection>
            </TabsContent>
            {/* 模型广场选项卡：只在全局范围出现，承载广场展示、注册地分组、计费与统计配置喵。 */}
            {isGlobal && (
              <TabsContent className='mt-4' value='square'>
                <div className='space-y-6'>
                  <VirtualModelSquareFields
                    draft={globalDraft}
                    onChange={updateGlobalDraft}
                    disabled={isSavingBasics}
                  />
                  <VirtualModelPricingFields
                    draft={globalDraft}
                    onChange={updateGlobalDraft}
                    disabled={isSavingBasics}
                  />
                  {/* 限流配置与广场、定价字段放在同一选项卡，只在全局作用域出现喵。 */}
                  <VirtualModelRateLimitFields
                    draft={globalDraft}
                    onChange={updateGlobalDraft}
                    disabled={isSavingBasics}
                  />
                </div>
              </TabsContent>
            )}
          </Tabs>
        </div>

        <SheetFooter className={sideDrawerFooterClassName()}>
          <SheetClose render={<Button variant='outline' className='w-full sm:w-auto' />}>
            {t('Close')}
          </SheetClose>
          <Button type='button' onClick={() => void saveBasics()} disabled={isSavingBasics} className='w-full sm:w-auto'>
            {saveButtonLabel}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}
