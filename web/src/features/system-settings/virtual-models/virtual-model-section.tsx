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
import { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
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
import { useUpdateOption } from '../hooks/use-update-option'

const VIRTUAL_MODEL_UPSTREAM_ATTEMPT_LIMIT_KEY =
  'VirtualModelUpstreamAttemptLimit' as const

const virtualModelSchema = z.object({
  [VIRTUAL_MODEL_UPSTREAM_ATTEMPT_LIMIT_KEY]: z
    .number()
    .int()
    .min(1)
    .max(10000),
})

type VirtualModelFormValues = z.output<typeof virtualModelSchema>

type VirtualModelSectionProps = {
  defaultValues: VirtualModelFormValues
}

const buildFormDefaults = (
  defaults: VirtualModelSectionProps['defaultValues']
): VirtualModelFormValues => ({
  [VIRTUAL_MODEL_UPSTREAM_ATTEMPT_LIMIT_KEY]:
    defaults[VIRTUAL_MODEL_UPSTREAM_ATTEMPT_LIMIT_KEY],
})

export function VirtualModelSection({
  defaultValues,
}: VirtualModelSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const form = useForm<VirtualModelFormValues>({
    resolver: zodResolver(virtualModelSchema),
    mode: 'onChange',
    defaultValues: buildFormDefaults(defaultValues),
  })

  useEffect(() => {
    form.reset(buildFormDefaults(defaultValues))
  }, [defaultValues, form])

  const onSubmit = async (values: VirtualModelFormValues) => {
    const nextValue = values[VIRTUAL_MODEL_UPSTREAM_ATTEMPT_LIMIT_KEY]
    if (nextValue === defaultValues[VIRTUAL_MODEL_UPSTREAM_ATTEMPT_LIMIT_KEY]) {
      return
    }
    await updateOption.mutateAsync({
      key: VIRTUAL_MODEL_UPSTREAM_ATTEMPT_LIMIT_KEY,
      value: nextValue,
    })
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
          <FormField
            control={form.control}
            name={VIRTUAL_MODEL_UPSTREAM_ATTEMPT_LIMIT_KEY}
            render={({ field }) => (
              <FormItem>
                <FormLabel>
                  {t('Maximum upstream attempts per request')}
                </FormLabel>
                <FormControl>
                  <Input
                    type='number'
                    min={1}
                    max={10000}
                    step={1}
                    {...field}
                    onChange={(e) =>
                      field.onChange(Number.parseInt(e.target.value) || 1)
                    }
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
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
