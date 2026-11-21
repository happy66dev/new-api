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

import { SettingsForm } from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useResetForm } from '../hooks/use-reset-form'
import { useUpdateOption } from '../hooks/use-update-option'
import { safeNumberFieldProps } from '../utils/numeric-field'

// 最低重试间隔的允许区间，单位：秒，与后端 ValidateVirtualModelRetryMinIntervalSeconds 保持一致喵。
const MIN_RETRY_INTERVAL_SECONDS = 1
const MAX_RETRY_INTERVAL_SECONDS = 30

const virtualModelSchema = z.object({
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
    ),
})

type VirtualModelFormValues = z.output<typeof virtualModelSchema>
type VirtualModelFormInput = z.input<typeof virtualModelSchema>

type NormalizedVirtualModelValues = {
  // 最低重试间隔，单位：秒喵。
  VirtualModelRetryMinIntervalSeconds: number
}

type VirtualModelSectionProps = {
  defaultValues: NormalizedVirtualModelValues
}

const buildFormDefaults = (
  defaults: VirtualModelSectionProps['defaultValues']
): VirtualModelFormInput => ({
  VirtualModelRetryMinIntervalSeconds:
    defaults.VirtualModelRetryMinIntervalSeconds,
})

const normalizeFormValues = (
  values: VirtualModelFormValues
): NormalizedVirtualModelValues => ({
  VirtualModelRetryMinIntervalSeconds:
    values.VirtualModelRetryMinIntervalSeconds,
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

  const onSubmit = async (values: VirtualModelFormValues) => {
    const normalized = normalizeFormValues(values)
    // 喵~防御：值未变化时直接提示，避免无意义的写库与审计记录喵。
    if (
      normalized.VirtualModelRetryMinIntervalSeconds ===
      props.defaultValues.VirtualModelRetryMinIntervalSeconds
    ) {
      toast.info(t('No changes to save'))
      return
    }
    await updateOption.mutateAsync({
      key: 'VirtualModelRetryMinIntervalSeconds',
      value: normalized.VirtualModelRetryMinIntervalSeconds,
    })
  }

  return (
    <SettingsSection title={t('Virtual Models')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
          />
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
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
