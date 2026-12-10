/*
  Copyright (C) 2023-2026 QuantumNous

  This program is free software: you can redistribute it and/or modify
  it under the terms of the GNU Affero General Public License as published by
  the Free Software Foundation, either version 3 of the License, or
  (at your option) any later version.
*/
import { Settings2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { SideDrawerSection, SideDrawerSectionHeader } from '@/components/drawer-layout'
import { HelpHint } from '@/components/help-hint'
import { Input } from '@/components/ui/input'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Switch } from '@/components/ui/switch'

import type { VirtualModelPricingMode, VirtualModelStatsLevel } from '../api'
import {
  virtualModelPricingModeLabelKeys,
  virtualModelStatsLevelLabelKeys,
  type GlobalVirtualModelDraft,
} from '../lib/global-virtual-model'

// VirtualModelPricingFieldsProps 是计费、统计与导入配置的输入：草稿、局部更新回调与保存中状态喵。
type VirtualModelPricingFieldsProps = {
  draft: GlobalVirtualModelDraft
  onChange: (patch: Partial<GlobalVirtualModelDraft>) => void
  disabled: boolean
}

// PriceField 渲染单个金额输入：标签在左、单位在右，金额用文本保存避免输入中间态被吞掉喵。
function PriceField(props: {
  label: string
  unit: string
  value: string
  onChange: (value: string) => void
  disabled: boolean
}) {
  return (
    <label className='grid gap-1 text-sm font-medium'>
      {/* 单位与标签同排，明确这一项到底是按量还是按次计价；中间补一个空格让无障碍名称读作「标签 单位」喵。 */}
      <span className='flex items-center justify-between gap-2'>
        <span>{props.label}</span>{' '}
        <span className='text-muted-foreground text-xs font-normal'>{props.unit}</span>
      </span>
      <Input
        inputMode='decimal'
        value={props.value}
        onChange={(event) => props.onChange(event.target.value)}
        placeholder='0'
        disabled={props.disabled}
      />
    </label>
  )
}

// VirtualModelPricingFields 编辑全局虚拟模型的计费方式、独立定价金额、统计级别与导入开关喵。
// 它是受控展示组件，只把改动通过 onChange 交给抽屉统一保存，不自己发请求喵。
export function VirtualModelPricingFields(props: VirtualModelPricingFieldsProps) {
  const { t } = useTranslation()
  // pricingModes 固定两种计费方式，顺序与后端枚举一致喵。
  const pricingModes: VirtualModelPricingMode[] = ['candidate', 'fixed']
  // statsLevels 固定两种统计级别，顺序与后端枚举一致喵。
  const statsLevels: VirtualModelStatsLevel[] = ['virtual', 'candidate']

  return (
    <>
      <SideDrawerSection>
        <SideDrawerSectionHeader
          title={t('Pricing')}
          description={t('Configure how callers of this model are charged')}
          icon={<Settings2 className='size-4' />}
          iconTone='info'
        />
        <div className='grid gap-1.5 text-sm'>
          {/* 计费方式显式二选一：按候选价格或独立定价喵。 */}
          <span className='flex items-center gap-1 font-medium'>
            {t('Pricing mode')}
            <HelpHint hint={t('How callers of this model are charged.')}>
              <p>{t('Charge by candidate price bills the price of the candidate that actually served the request. Independent pricing ignores candidate prices and charges the amounts below for every request, no matter which candidate is matched.')}</p>
            </HelpHint>
          </span>
          <RadioGroup
            value={props.draft.pricingMode}
            onValueChange={(value) => props.onChange({ pricingMode: value as VirtualModelPricingMode })}
            disabled={props.disabled}
          >
            {pricingModes.map((pricingMode) => (
              <label className='flex items-center gap-2' key={pricingMode}>
                <RadioGroupItem value={pricingMode} />
                <span>{t(virtualModelPricingModeLabelKeys[pricingMode])}</span>
              </label>
            ))}
          </RadioGroup>
        </div>
        {/* 只有选择独立定价时才展示金额输入，避免管理员误以为按候选价格时这些金额也会生效喵。 */}
        {props.draft.pricingMode === 'fixed' && (
          <div className='space-y-3'>
            <div className='grid gap-3 sm:grid-cols-2'>
              <PriceField label={t('Input price')} unit={t('USD per 1M tokens')} value={props.draft.inputPrice} onChange={(inputPrice) => props.onChange({ inputPrice })} disabled={props.disabled} />
              <PriceField label={t('Output price')} unit={t('USD per 1M tokens')} value={props.draft.outputPrice} onChange={(outputPrice) => props.onChange({ outputPrice })} disabled={props.disabled} />
              <PriceField label={t('Cache read price')} unit={t('USD per 1M tokens')} value={props.draft.cacheReadPrice} onChange={(cacheReadPrice) => props.onChange({ cacheReadPrice })} disabled={props.disabled} />
              <PriceField label={t('Cache write price')} unit={t('USD per 1M tokens')} value={props.draft.cacheWritePrice} onChange={(cacheWritePrice) => props.onChange({ cacheWritePrice })} disabled={props.disabled} />
              <PriceField label={t('Per-call price')} unit={t('USD per request')} value={props.draft.perCallPrice} onChange={(perCallPrice) => props.onChange({ perCallPrice })} disabled={props.disabled} />
            </div>
            <p className='text-muted-foreground text-xs'>
              {t('When a per-call price is set, the request is charged per call and the token prices are ignored. The final price is multiplied by the group ratio of the caller.')}
            </p>
            <p className='text-muted-foreground text-xs'>
              {t('Skipped or failed candidates are not charged. Each request is charged once for the candidate that finally succeeds.')}
            </p>
          </div>
        )}
      </SideDrawerSection>

      <SideDrawerSection>
        <SideDrawerSectionHeader
          title={t('Statistics and import')}
          description={t('Configure how usage is aggregated and whether users can import this model')}
          icon={<Settings2 className='size-4' />}
          iconTone='info'
        />
        <div className='grid gap-1.5 text-sm'>
          {/* 统计级别显式二选一：按虚拟模型本身或按命中候选聚合喵。 */}
          <span className='flex items-center gap-1 font-medium'>
            {t('Statistics level')}
            <HelpHint hint={t('How rankings and dashboards aggregate usage of this model.')}>
              <p>{t('Aggregate by virtual model groups requests under the alias of this model and shows the candidate hit distribution on hover. Aggregate by matched candidate groups requests under the candidate that actually served them, and the alias is not used.')}</p>
            </HelpHint>
          </span>
          <RadioGroup
            value={props.draft.statsLevel}
            onValueChange={(value) => props.onChange({ statsLevel: value as VirtualModelStatsLevel })}
            disabled={props.disabled}
          >
            {statsLevels.map((statsLevel) => (
              <label className='flex items-center gap-2' key={statsLevel}>
                <RadioGroupItem value={statsLevel} />
                <span>{t(virtualModelStatsLevelLabelKeys[statsLevel])}</span>
              </label>
            ))}
          </RadioGroup>
        </div>
        {/* 喵~防御：不用 label 包住整行——帮助按钮的 aria-label 会被算进开关的无障碍名称，这里改用 aria-label 保证名称干净喵。 */}
        <div className='flex items-center justify-between gap-3 text-sm'>
          {/* 导入开关的帮助说明：导入是复制一份到用户名下，且副本只按候选价格计费喵。 */}
          <span className='flex items-center gap-1'>
            {t('Allow import')}
            <HelpHint hint={t('Whether users can import a copy of this model from the model square.')}>
              <p>{t('When enabled, users who can access a registration group can import a copy of this model into their own account. The copy keeps internal candidates and failure rules, drops custom candidates, and is charged by candidate price. When disabled, the model square does not show the import entry.')}</p>
            </HelpHint>
          </span>
          <Switch
            aria-label={t('Allow import')}
            checked={props.draft.importable}
            onCheckedChange={(importable) => props.onChange({ importable })}
            disabled={props.disabled}
          />
        </div>
      </SideDrawerSection>
    </>
  )
}
