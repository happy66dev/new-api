/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { zodResolver } from '@hookform/resolvers/zod'
import { useMemo } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as z from 'zod'

import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'

import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useResetForm } from '../hooks/use-reset-form'
import { useUpdateOption } from '../hooks/use-update-option'
import { safeNumberFieldProps } from '../utils/numeric-field'

// 最低重试间隔的允许下限，单位：秒，与后端 ValidateVirtualModelRetryMinIntervalSeconds 保持一致喵。
const MIN_RETRY_INTERVAL_SECONDS = 1
// 最低重试间隔的允许上限，单位：秒，与后端 MaxVirtualModelRetryMinIntervalSeconds 保持一致喵。
const MAX_RETRY_INTERVAL_SECONDS = 30

// 单请求上游尝试上限的允许下限，单位：次，与后端 ValidateUpstreamAttemptLimit 保持一致喵。
const MIN_UPSTREAM_ATTEMPT_LIMIT = 1
// 单请求上游尝试上限的允许上限，单位：次，与后端 ValidateUpstreamAttemptLimit 保持一致喵。
const MAX_UPSTREAM_ATTEMPT_LIMIT = 10000

// 表单契约：三个字段都声明为可选，因为不同入口只展示自己负责的那一个喵。
const virtualModelSchema = z.object({
  // 用户（个人）虚拟模型功能开关喵。
  UserVirtualModelEnabled: z.boolean().optional(),
  // 虚拟模型失败重试的最低间隔，单位：秒喵。
  VirtualModelRetryMinIntervalSeconds: z.coerce
    .number()
    .int('Enter a whole number of seconds')
    .min(
      MIN_RETRY_INTERVAL_SECONDS,
      'Minimum retry interval must be between 1 and 30 seconds'
    )
    .max(
      MAX_RETRY_INTERVAL_SECONDS,
      'Minimum retry interval must be between 1 and 30 seconds'
    )
    .optional(),
  // 虚拟模型单请求的上游调用次数上限，单位：次喵。
  VirtualModelUpstreamAttemptLimit: z.coerce
    .number()
    .int()
    .min(MIN_UPSTREAM_ATTEMPT_LIMIT)
    .max(MAX_UPSTREAM_ATTEMPT_LIMIT)
    .optional(),
})

// 表单提交后经过 schema 转换得到的值类型喵。
type VirtualModelFormValues = z.output<typeof virtualModelSchema>
// 表单输入阶段的值类型，数字输入框编辑过程中可能是字符串喵。
type VirtualModelFormInput = z.input<typeof virtualModelSchema>

// 组件入参：调用方只传自己负责的设置项，未传的字段不会渲染喵。
type VirtualModelSectionProps = {
  defaultValues: VirtualModelFormValues
}

const buildFormDefaults = (
  defaults: VirtualModelSectionProps['defaultValues']
): VirtualModelFormInput => ({
  // 仅回填调用方提供的字段，未提供的字段保持 undefined，避免渲染无关输入框喵。
  UserVirtualModelEnabled: defaults.UserVirtualModelEnabled,
  VirtualModelRetryMinIntervalSeconds:
    defaults.VirtualModelRetryMinIntervalSeconds,
  // 上游尝试上限同理，models 页入口不传该字段，保持 undefined 即可喵。
  VirtualModelUpstreamAttemptLimit: defaults.VirtualModelUpstreamAttemptLimit,
})

export function VirtualModelSection(props: VirtualModelSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  // 表单默认值随服务端配置变化才重建，避免每次渲染都生成新对象喵。
  const formDefaults = useMemo(
    () => buildFormDefaults(props.defaultValues),
    [props.defaultValues]
  )
  const form = useForm<VirtualModelFormInput, unknown, VirtualModelFormValues>({
    resolver: zodResolver(virtualModelSchema),
    mode: 'onChange',
    defaultValues: formDefaults,
  })

  // 服务端配置刷新后同步到表单，避免保存后仍显示旧值喵。
  useResetForm(form, formDefaults)

  // 是否展示用户虚拟模型开关，由调用方是否传入该字段决定喵。
  const showsUserSwitch =
    props.defaultValues.UserVirtualModelEnabled !== undefined
  // 是否展示最低重试间隔输入框，由调用方是否传入该字段决定喵。
  const showsRetryInterval =
    props.defaultValues.VirtualModelRetryMinIntervalSeconds !== undefined
  // 是否展示上游尝试上限输入框，由调用方是否传入该字段决定喵。
  const showsAttemptLimit =
    props.defaultValues.VirtualModelUpstreamAttemptLimit !== undefined

  const onSubmit = async (values: VirtualModelFormValues) => {
    // 收集本次真正发生变化的设置项，未变化的字段不写库喵。
    const changedOptions: { key: string; value: number | boolean }[] = []
    // 喵~防御：开关可能为 undefined（该入口不展示它），必须先判空再比较喵。
    if (
      values.UserVirtualModelEnabled !== undefined &&
      values.UserVirtualModelEnabled !==
        props.defaultValues.UserVirtualModelEnabled
    ) {
      changedOptions.push({
        key: 'UserVirtualModelEnabled',
        value: values.UserVirtualModelEnabled,
      })
    }
    // 喵~防御：字段可能为 undefined（该入口不展示它），必须先判空再比较喵。
    if (
      values.VirtualModelRetryMinIntervalSeconds !== undefined &&
      values.VirtualModelRetryMinIntervalSeconds !==
        props.defaultValues.VirtualModelRetryMinIntervalSeconds
    ) {
      changedOptions.push({
        key: 'VirtualModelRetryMinIntervalSeconds',
        value: values.VirtualModelRetryMinIntervalSeconds,
      })
    }
    // 喵~防御：同上，先判空再比较，避免把 undefined 误判成修改喵。
    if (
      values.VirtualModelUpstreamAttemptLimit !== undefined &&
      values.VirtualModelUpstreamAttemptLimit !==
        props.defaultValues.VirtualModelUpstreamAttemptLimit
    ) {
      changedOptions.push({
        key: 'VirtualModelUpstreamAttemptLimit',
        value: values.VirtualModelUpstreamAttemptLimit,
      })
    }
    // 喵~防御：没有任何变化时直接提示，避免无意义的写库与审计记录喵。
    if (changedOptions.length === 0) {
      toast.info(t('No changes to save'))
      return
    }
    // 逐项提交，任一失败都会让 mutateAsync 抛出并由统一错误处理提示喵。
    for (const option of changedOptions) {
      await updateOption.mutateAsync(option)
    }
  }

  return (
    <SettingsSection title={t('Virtual Models')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
            saveLabel='Save virtual model settings'
          />
          {showsUserSwitch ? (
            <FormField
              control={form.control}
              name='UserVirtualModelEnabled'
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>
                      {t('Allow users to use personal virtual models')}
                    </FormLabel>
                    <FormDescription>
                      {t(
                        'Controls whether users can create, edit, share, import and call their own virtual models (virtual/...). Turning it off makes personal virtual models unavailable and rejects calls to them. Global virtual models managed by administrators are not affected.'
                      )}
                    </FormDescription>
                  </SettingsSwitchContent>
                  <FormControl>
                    {/* 喵~防御：字段可能为 undefined，开关按关闭渲染避免受控组件警告喵。 */}
                    <Switch
                      checked={field.value ?? false}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </SettingsSwitchItem>
              )}
            />
          ) : null}
          {showsRetryInterval ? (
            <FormField
              control={form.control}
              name='VirtualModelRetryMinIntervalSeconds'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Minimum retry interval (seconds)')}</FormLabel>
                  <FormControl>
                    <Input
                      type='number'
                      min={MIN_RETRY_INTERVAL_SECONDS}
                      max={MAX_RETRY_INTERVAL_SECONDS}
                      step={1}
                      {...safeNumberFieldProps(field)}
                    />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'Lower bound for the wait before a failed virtual model candidate is retried. Each subsequent retry doubles the wait, capped at 30 seconds. Default 1 second.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          ) : null}
          {showsAttemptLimit ? (
            <FormField
              control={form.control}
              name='VirtualModelUpstreamAttemptLimit'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    {t('Maximum upstream attempts per request')}
                  </FormLabel>
                  <FormControl>
                    <Input
                      type='number'
                      min={MIN_UPSTREAM_ATTEMPT_LIMIT}
                      max={MAX_UPSTREAM_ATTEMPT_LIMIT}
                      step={1}
                      {...safeNumberFieldProps(field)}
                    />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'Hard cap on how many upstream calls one virtual-model request may make. Candidate count, failure-rule retries, loop rounds and native channel retries multiply together, so without a cap a single request can trigger thousands of upstream attempts and exhaust a small server. Default 32. Lowering it cuts load and latency but may reduce the success rate for badly degraded upstreams.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          ) : null}
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
