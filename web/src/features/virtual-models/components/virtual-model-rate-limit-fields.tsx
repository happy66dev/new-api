/*
  Copyright (C) 2023-2026 QuantumNous

  This program is free software: you can redistribute it and/or modify
  it under the terms of the GNU Affero General Public License as published by
  the Free Software Foundation, either version 3 of the License, or
  (at your option) any later version.
*/
import { Gauge } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { SideDrawerSection, SideDrawerSectionHeader } from '@/components/drawer-layout'
import { HelpHint } from '@/components/help-hint'
import { Input } from '@/components/ui/input'

import type { GlobalVirtualModelDraft } from '../lib/global-virtual-model'

// VirtualModelRateLimitFieldsProps 是限流配置的输入：全局草稿、局部更新回调与保存中状态喵。
type VirtualModelRateLimitFieldsProps = {
  draft: GlobalVirtualModelDraft
  onChange: (patch: Partial<GlobalVirtualModelDraft>) => void
  disabled: boolean
}

// RateLimitField 渲染单个 RPM 输入：标签在左、单位在右，取值用文本保存避免输入中间态被吞掉喵。
// 边界条件：标签里嵌着帮助按钮，因此这里用 aria-label 直接给出「标签 + 单位」的完整无障碍名称喵。
function RateLimitField(props: {
  label: string
  unit: string
  value: string
  onChange: (value: string) => void
  disabled: boolean
  // hint 是悬停短提示，detail 是点击帮助图标后的完整说明，均由调用方传入已翻译文案喵。
  hint: string
  detail: string
}) {
  return (
    <div className='grid gap-1 text-sm font-medium'>
      {/* 标签与帮助图标同排，单位靠右，明确这一项限制的是每分钟请求数喵。 */}
      <span className='flex items-center justify-between gap-2'>
        <span className='flex items-center gap-1'>
          {props.label}
          <HelpHint hint={props.hint}>
            <p>{props.detail}</p>
            <p>{props.unit}</p>
          </HelpHint>
        </span>{' '}
        <span className='text-muted-foreground text-xs font-normal'>{props.unit}</span>
      </span>
      <Input
        inputMode='numeric'
        value={props.value}
        onChange={(event) => props.onChange(event.target.value)}
        placeholder='0'
        disabled={props.disabled}
        aria-label={`${props.label} ${props.unit}`}
      />
    </div>
  )
}

// VirtualModelRateLimitFields 编辑全局虚拟模型的每用户 RPM 与模型整体 RPM 限制喵。
// 它是受控展示组件，只把改动通过 onChange 交给抽屉统一保存，不自己发请求喵。
// 边界条件：0 表示不限；两项限制都是在站点与用户分组限流之外的叠加限制喵。
export function VirtualModelRateLimitFields(props: VirtualModelRateLimitFieldsProps) {
  const { t } = useTranslation()

  return (
    <SideDrawerSection>
      <SideDrawerSectionHeader
        title={t('Rate limits')}
        description={t('Limit how many requests this model accepts per minute')}
        icon={<Gauge className='size-4' />}
        iconTone='info'
      />
      <div className='grid gap-3 sm:grid-cols-2'>
        <RateLimitField
          label={t('Per-user RPM limit')}
          unit={t('requests / minute')}
          value={props.draft.userRpmLimit}
          onChange={(userRpmLimit) => props.onChange({ userRpmLimit })}
          disabled={props.disabled}
          hint={t('Maximum requests per minute for a single user of this model.')}
          detail={t(
            'Range: 0 to 1000000. 0 means unlimited. Both limits are additional restrictions applied on top of the site-wide rate limits and the per-user-group rate limits, so the effective limit is the most restrictive one.'
          )}
        />
        <RateLimitField
          label={t('Model RPM limit')}
          unit={t('requests / minute')}
          value={props.draft.modelRpmLimit}
          onChange={(modelRpmLimit) => props.onChange({ modelRpmLimit })}
          disabled={props.disabled}
          hint={t('Maximum requests per minute for this model across all users.')}
          detail={t(
            'Range: 0 to 1000000. 0 means unlimited. Both limits are additional restrictions applied on top of the site-wide rate limits and the per-user-group rate limits, so the effective limit is the most restrictive one.'
          )}
        />
      </div>
      {/* 上限提示单独成行，明确 0 表示不限以及这两项都是叠加限制，避免管理员误以为它们会放宽其它限流喵。 */}
      <p className='text-muted-foreground text-xs'>
        {t('Range: 0 to 1000000. 0 means unlimited. Both limits are additional restrictions applied on top of the site-wide rate limits and the per-user-group rate limits, so the effective limit is the most restrictive one.')}
      </p>
    </SideDrawerSection>
  )
}
