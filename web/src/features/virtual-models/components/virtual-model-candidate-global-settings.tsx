/*
  Copyright (C) 2023-2026 QuantumNous

  This program is free software: you can redistribute it and/or modify
  it under the terms of the GNU Affero General Public License as published by
  the Free Software Foundation, either version 3 of the License, or
  (at your option) any later version.
*/
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import { HelpHint } from '@/components/help-hint'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

import type { VirtualModelMaskField } from '../api'
import {
  VIRTUAL_MODEL_MASK_FIELDS,
  virtualModelMaskFieldLabelKeys,
} from '../lib/global-virtual-model'

// CandidateGlobalSettingsDraft 是该组件关心的候选草稿字段，结构上是候选链编辑器草稿的子集喵。
export type CandidateGlobalSettingsDraft = {
  sourceType: 'internal' | 'custom'
  allowCrossGroupCall: boolean
  maskFields: VirtualModelMaskField[]
  importable: boolean
}

// VirtualModelCandidateGlobalSettings 编辑全局虚拟模型候选的三项专属设置：跨权限调用、脱敏元素与允许导入喵。
// 它是受控展示组件：只通过 onChange 与 onToggleMaskField 上报改动，不自己发请求喵。
// 边界条件：隐藏模型名时导入开关固定为关闭且不可编辑；跨权限开关只对内部候选展示喵。
export function VirtualModelCandidateGlobalSettings(props: {
  candidate: CandidateGlobalSettingsDraft
  disabled: boolean
  onChange: (patch: Partial<CandidateGlobalSettingsDraft>) => void
  onToggleMaskField: (maskField: VirtualModelMaskField, checked: boolean) => void
}) {
  const { t } = useTranslation()
  // maskFieldIdPrefix 生成每个脱敏复选框的唯一编号，供 Label 关联到对应控件喵。
  const maskFieldIdPrefix = useId()
  // isModelNameMasked 表示该候选隐藏了模型名；此时导入开关固定关闭且不可编辑喵。
  const isModelNameMasked = props.candidate.maskFields.includes('model_name')
  // isImportable 是导入开关的实际展示值，与保存时强制提交 false 的口径保持一致喵。
  const isImportable = props.candidate.importable && !isModelNameMasked

  return (
    <div className='space-y-3 rounded-md border border-dashed p-3'>
      <span className='flex items-center gap-1'>
        <h4 className='font-medium'>{t('Global candidate settings')}</h4>
        <HelpHint hint={t('Settings that only apply to candidates of a global virtual model.')}>
          <p>{t('These settings control how callers of the global virtual model see and use this candidate. They do not apply to personal virtual models.')}</p>
        </HelpHint>
      </span>
      {/* 跨权限调用只对内部候选有意义：自定义候选没有分组概念，保存时固定提交关闭喵。 */}
      {props.candidate.sourceType === 'internal' && (
        // 喵~防御：不用 label 包住整行——帮助按钮的 aria-label 会被算进开关的无障碍名称，这里改用 aria-label 保证名称干净喵。
        <div className='flex items-center justify-between gap-3 text-sm'>
          <span className='flex items-center gap-1'>
            {t('Allow cross-group calls')}
            <HelpHint hint={t('Lets callers without access to this candidate group call it and be charged.')}>
              <p>{t('When enabled, a caller who cannot access the group of this candidate can still call it and is charged for it. When disabled, this candidate is skipped for callers without access to its group, and the next candidate is tried. The request is rejected only when no candidate can be called.')}</p>
            </HelpHint>
          </span>
          <Switch
            aria-label={t('Allow cross-group calls')}
            checked={props.candidate.allowCrossGroupCall}
            disabled={props.disabled}
            onCheckedChange={(allowCrossGroupCall) => props.onChange({ allowCrossGroupCall })}
          />
        </div>
      )}
      <div className='grid gap-1.5 text-sm'>
        <span className='flex items-center gap-1 font-medium'>
          {t('Masked fields')}
          <HelpHint hint={t('Elements of this candidate that are hidden from regular users.')}>
            <p>{t('Selected elements are hidden from regular users in the model square, rankings, and dashboards. Administrators always see the full information. A candidate whose model name is hidden is shown as a numbered placeholder in statistics.')}</p>
          </HelpHint>
        </span>
        <div className='grid gap-2 sm:grid-cols-2'>
          {VIRTUAL_MODEL_MASK_FIELDS.map((maskField) => {
            // 每个复选框用独立编号关联标签，保证读屏与键盘用户能按名称定位控件喵。
            const checkboxID = `${maskFieldIdPrefix}-${maskField}`
            return (
              <div className='flex items-center gap-2' key={maskField}>
                <Checkbox
                  id={checkboxID}
                  checked={props.candidate.maskFields.includes(maskField)}
                  disabled={props.disabled}
                  onCheckedChange={(checked) => props.onToggleMaskField(maskField, checked === true)}
                />
                <Label htmlFor={checkboxID}>{t(virtualModelMaskFieldLabelKeys[maskField])}</Label>
              </div>
            )
          })}
        </div>
      </div>
      {/* 导入开关同样用 aria-label 提供无障碍名称，隐藏模型名时固定关闭且不可编辑喵。 */}
      <div className='flex items-center justify-between gap-3 text-sm'>
        <span className='flex items-center gap-1'>
          {t('Allow import')}
          <HelpHint hint={t('Whether users can import this candidate from the model square.')}>
            <p>{t('When enabled, users who can access the group of this candidate can import it into their own virtual model. When disabled, this candidate is skipped during import.')}</p>
          </HelpHint>
        </span>
        <Switch
          aria-label={t('Allow import')}
          checked={isImportable}
          disabled={props.disabled || isModelNameMasked}
          onCheckedChange={(importable) => props.onChange({ importable })}
        />
      </div>
      {/* 隐藏模型名时给出显式说明，避免管理员误以为导入开关坏了喵。 */}
      {isModelNameMasked && (
        <p className='text-muted-foreground text-xs'>
          {t('Import is turned off while the model name is hidden.')}
        </p>
      )}
    </div>
  )
}
