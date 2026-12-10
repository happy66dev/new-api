/*
  Copyright (C) 2023-2026 QuantumNous

  This program is free software: you can redistribute it and/or modify
  it under the terms of the GNU Affero General Public License as published by
  the Free Software Foundation, either version 3 of the License, or
  (at your option) any later version.
*/
import { useQuery } from '@tanstack/react-query'
import { Settings2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { SideDrawerSection, SideDrawerSectionHeader } from '@/components/drawer-layout'
import { HelpHint } from '@/components/help-hint'
import { MultiSelect } from '@/components/multi-select'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { getGroups } from '@/features/users/api'
import { requireServerSuccess } from '@/lib/server-error-message'

import type { GlobalVirtualModelDraft } from '../lib/global-virtual-model'

// VirtualModelSquareFieldsProps 是模型广场展示配置的输入：草稿、局部更新回调与保存中状态喵。
type VirtualModelSquareFieldsProps = {
  draft: GlobalVirtualModelDraft
  onChange: (patch: Partial<GlobalVirtualModelDraft>) => void
  disabled: boolean
}

// VirtualModelSquareFields 编辑全局虚拟模型的广场展示配置：显示开关、注册地分组、别名、简介与图标喵。
// 它是受控展示组件，只把改动通过 onChange 交给抽屉统一保存，不自己发请求喵。
export function VirtualModelSquareFields(props: VirtualModelSquareFieldsProps) {
  const { t } = useTranslation()
  // 读取站点现存的真实分组列表；后端保存时会再校验一次分组是否存在喵。
  const groupsQuery = useQuery({
    queryKey: ['virtual-model-square-groups'],
    queryFn: async () => {
      // 喵~防御：业务失败（success: false）必须抛出，避免把空列表当成「站点没有分组」喵。
      const response = await getGroups()
      requireServerSuccess(response)
      // 喵~防御：响应缺省 data 时退回空数组，保证选项数组类型稳定喵。
      return response.data ?? []
    },
  })
  // 把分组名映射成多选框选项，分组名本身既是值也是展示名喵。
  const groupOptions = (groupsQuery.data ?? []).map((groupName) => ({
    label: groupName,
    value: groupName,
  }))

  return (
    <SideDrawerSection>
      <SideDrawerSectionHeader
        title={t('Model Square')}
        description={t('Configure how this virtual model is presented in the model square')}
        icon={<Settings2 className='size-4' />}
        iconTone='info'
      />
      {/* 喵~防御：不用 label 包住整行——帮助按钮的 aria-label 会被算进开关的无障碍名称，这里改用 aria-label 保证名称干净喵。 */}
      <div className='flex items-center justify-between gap-3 text-sm'>
        {/* 显示开关的帮助说明：只有能访问注册地分组的用户才会在广场看到它喵。 */}
        <span className='flex items-center gap-1'>
          {t('Show in model square')}
          <HelpHint hint={t('Controls whether this model appears in the model square.')}>
            <p>{t('When enabled, users who can access at least one registration group see this model in the model square. When disabled, the model is hidden from the square but can still be called by users with access to a registration group.')}</p>
          </HelpHint>
        </span>
        <Switch
          aria-label={t('Show in model square')}
          checked={props.draft.squareVisible}
          onCheckedChange={(squareVisible) => props.onChange({ squareVisible })}
          disabled={props.disabled}
        />
      </div>
      <div className='grid gap-1 text-sm font-medium'>
        {/* 注册地分组标签与帮助同排，说明「可见即可调用」的准入规则喵。 */}
        <span className='flex items-center gap-1'>
          {t('Registration groups')}
          <HelpHint hint={t('Real groups where this model is registered.')}>
            <p>{t('Only real groups of this site can be selected. A user can call this model and see it in the model square when they can access at least one registration group.')}</p>
          </HelpHint>
        </span>
        {groupsQuery.isLoading && (
          <p className='text-muted-foreground text-xs'>{t('Loading')}</p>
        )}
        {groupsQuery.isError && (
          <p className='text-destructive text-xs'>{t('Unable to load groups')}</p>
        )}
        <MultiSelect
          options={groupOptions}
          selected={props.draft.squareGroups}
          onChange={(squareGroups) => props.onChange({ squareGroups })}
          placeholder={t('Select registration groups')}
          disabled={props.disabled}
          maxVisibleChips={8}
        />
      </div>
      <label className='grid gap-1 text-sm font-medium'>
        {/* 别名帮助说明它在广场、日志与统计里的用途，并强调不要求唯一喵。 */}
        <span className='flex items-center gap-1'>
          {t('Alias')}
          <HelpHint hint={t('Display and statistics name of this model.')}>
            <p>{t('Used as the display name in the model square, the model name in logs, and the aggregation name in rankings and dashboards. It does not need to be unique. When it is empty, virtual/<name> is used. Maximum 64 characters.')}</p>
          </HelpHint>
        </span>
        <Input
          value={props.draft.alias}
          onChange={(event) => props.onChange({ alias: event.target.value })}
          placeholder={t('Leave blank to use virtual/<name>')}
          disabled={props.disabled}
        />
      </label>
      <label className='grid gap-1 text-sm font-medium'>
        {/* 简介帮助说明它出现在广场卡片与详情里喵。 */}
        <span className='flex items-center gap-1'>
          {t('Description')}
          <HelpHint hint={t('Short introduction shown in the model square.')}>
            <p>{t('Shown on the model square card and in the model detail view. Maximum 512 characters.')}</p>
          </HelpHint>
        </span>
        <Textarea
          value={props.draft.description}
          onChange={(event) => props.onChange({ description: event.target.value })}
          rows={3}
          disabled={props.disabled}
        />
      </label>
      <label className='grid gap-1 text-sm font-medium'>
        {/* 图标帮助说明填写的是图标键名而不是图片地址喵。 */}
        <span className='flex items-center gap-1'>
          {t('Icon')}
          <HelpHint hint={t('Icon key of the model square card.')}>
            <p>{t('An @lobehub/icons key name, not an image URL. Maximum 128 characters.')}</p>
          </HelpHint>
        </span>
        <Input
          value={props.draft.icon}
          onChange={(event) => props.onChange({ icon: event.target.value })}
          placeholder='OpenAI'
          disabled={props.disabled}
        />
      </label>
    </SideDrawerSection>
  )
}
