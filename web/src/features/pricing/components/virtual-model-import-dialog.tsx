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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'

import { useImportGlobalVirtualModel } from '../hooks/use-global-virtual-model-square'
import {
  describeVirtualImportError,
  getVirtualImportSkippedCandidates,
  normalizeVirtualImportName,
} from '../lib/virtual-model-square'
import type {
  GlobalVirtualModelSquareImportResult,
  GlobalVirtualModelSquareImportSkippedCandidate,
} from '../types'
import { VirtualModelImportSkippedList } from './virtual-model-import-skipped-list'

// ----------------------------------------------------------------------------
// 从模型广场把全局虚拟模型导入到自己名下的对话框喵。
// 成功时展示导入的候选数量与被跳过的候选及原因；失败时按稳定错误码给出中性提示喵。
// ----------------------------------------------------------------------------

/** 导入失败时展示在对话框里的错误信息与跳过清单喵。 */
type ImportFailureState = {
  /** 中性可读的失败原因喵。 */
  message: string
  /** 后端附带的被跳过候选清单（没有可导入候选时用于解释原因）喵。 */
  skippedCandidates: GlobalVirtualModelSquareImportSkippedCandidate[]
}

/** 渲染导入对话框喵。 */
export function VirtualModelImportDialog(props: {
  /** 对话框是否打开喵。 */
  open: boolean
  /** 打开状态变化回调喵。 */
  onOpenChange: (open: boolean) => void
  /** 全局虚拟模型编号喵。 */
  virtualModelId: number
  /** 导入后的展示名称默认值，取全局模型的展示名称喵。 */
  defaultDisplayName: string
}) {
  const { t } = useTranslation()
  // normalizedName 是导入后对外使用的模型标识（virtual/ 后面那段），由用户填写喵。
  const [normalizedName, setNormalizedName] = useState('')
  // displayName 是导入后的显示名，默认沿用全局模型的展示名称喵。
  const [displayName, setDisplayName] = useState(props.defaultDisplayName)
  // result 保存导入成功后的结果，用于展示导入数量与跳过清单喵。
  const [result, setResult] =
    useState<GlobalVirtualModelSquareImportResult | null>(null)
  // failure 保存导入失败后的提示与跳过清单喵。
  const [failure, setFailure] = useState<ImportFailureState | null>(null)
  // 导入变更：非 2xx 时错误原样抛出，由下面的回调读取错误码与跳过清单喵。
  const importMutation = useImportGlobalVirtualModel()

  // 标识校验与后端同一套规则；为空时不报错，提交按钮直接禁用喵。
  const nameResult = normalizeVirtualImportName(normalizedName)
  // 显示名去掉首尾空白后才是提交值喵。
  const trimmedDisplayName = displayName.trim()
  // 只有用户已经输入但不合规时才显示标识错误，避免一打开就飘红喵。
  let nameError: string | null = null
  if (normalizedName.trim() !== '' && !nameResult.ok) {
    nameError = t(
      'Model ID can only contain ASCII letters, digits, hyphens and underscores (up to 96 characters)'
    )
  }
  // 两个必填项都合法且没有进行中的请求时才允许提交喵。
  const canSubmit =
    nameResult.ok && trimmedDisplayName !== '' && !importMutation.isPending
  // 预览最终对外调用名：标识合法时用规范化结果，否则用原始输入或占位符喵。
  let previewName = t('my-model-id')
  if (nameResult.ok) {
    previewName = nameResult.name
  } else if (normalizedName.trim() !== '') {
    previewName = normalizedName.trim()
  }

  // resetDraft 清空对话框内的临时状态，避免上一次的结果与输入残留到下次打开喵。
  const resetDraft = () => {
    setNormalizedName('')
    setDisplayName(props.defaultDisplayName)
    setResult(null)
    setFailure(null)
  }

  // 关闭时清空草稿，保证下次打开是干净的导入流程喵。
  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) resetDraft()
    props.onOpenChange(nextOpen)
  }

  // 提交导入：本地校验通过后才发请求，成功与失败都给出明确提示喵。
  const handleSubmit = () => {
    // 喵~防御：标识非法或显示名为空时本地拦下，避免发出注定失败的请求喵。
    if (!nameResult.ok || trimmedDisplayName === '') return
    setFailure(null)
    importMutation.mutate(
      {
        virtualModelId: props.virtualModelId,
        normalizedName: nameResult.name,
        displayName: trimmedDisplayName,
      },
      {
        onSuccess: (response) => {
          // 喵~防御：HTTP 200 但业务失败时不能当成功，按失败提示处理喵。
          if (!response.success || !response.data) {
            const message =
              response.message || t('Unable to import the virtual model')
            setResult(null)
            setFailure({ message, skippedCandidates: [] })
            toast.error(message)
            return
          }
          setFailure(null)
          setResult(response.data)
          toast.success(
            t('Imported {{count}} candidate(s)', {
              count: response.data.imported_candidate_count,
            })
          )
        },
        onError: (error) => {
          // 失败时清掉旧结果，按错误码取中性文案，并展示后端附带的跳过清单喵。
          setResult(null)
          const message = describeVirtualImportError(
            error,
            t,
            t('Unable to import the virtual model')
          )
          setFailure({
            message,
            skippedCandidates: getVirtualImportSkippedCandidates(error),
          })
          toast.error(message)
        },
      }
    )
  }

  return (
    <Dialog open={props.open} onOpenChange={handleOpenChange}>
      <DialogContent className='max-h-[85vh] overflow-auto sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>{t('Import virtual model')}</DialogTitle>
          <DialogDescription>
            {t(
              'Importing copies the internal candidates and failure rules to your account. Custom upstream candidates, freezes and failure counts are not copied, and the new model is disabled by default.'
            )}
          </DialogDescription>
        </DialogHeader>

        {result ? (
          <div className='space-y-3'>
            <Alert>
              <AlertDescription>
                <p>
                  {t('Imported {{count}} candidate(s)', {
                    count: result.imported_candidate_count,
                  })}
                </p>
                <p className='mt-1'>
                  {t(
                    'The imported model is disabled by default. Review and enable it in Virtual Models.'
                  )}
                </p>
              </AlertDescription>
            </Alert>
            <VirtualModelImportSkippedList
              skippedCandidates={result.skipped_candidates}
            />
          </div>
        ) : (
          <div className='space-y-3'>
            <label className='grid gap-1 text-sm font-medium'>
              {t('Model ID')}
              <Input
                value={normalizedName}
                onChange={(event) => setNormalizedName(event.target.value)}
                placeholder={t('my-model-id')}
                aria-invalid={nameError !== null}
              />
              <span className='text-muted-foreground text-xs'>
                {/* 前缀是固定的，用户只需要填后面那段，这里把最终调用名展示出来避免歧义喵。 */}
                {t(
                  'The model will be available as virtual/{{name}}. Only ASCII letters, digits, hyphens and underscores are allowed, and the name must be free.',
                  { name: previewName }
                )}
              </span>
              {nameError !== null && (
                <span className='text-destructive text-xs'>{nameError}</span>
              )}
            </label>

            <label className='grid gap-1 text-sm font-medium'>
              {t('Display name')}
              <Input
                value={displayName}
                maxLength={128}
                onChange={(event) => setDisplayName(event.target.value)}
              />
            </label>

            {failure !== null && (
              <Alert variant='destructive'>
                <AlertDescription>
                  <p>{failure.message}</p>
                  <VirtualModelImportSkippedList
                    skippedCandidates={failure.skippedCandidates}
                  />
                </AlertDescription>
              </Alert>
            )}
          </div>
        )}

        <DialogFooter>
          {result ? (
            <Button onClick={() => handleOpenChange(false)}>
              {t('Close')}
            </Button>
          ) : (
            <>
              <Button
                variant='outline'
                disabled={importMutation.isPending}
                onClick={() => handleOpenChange(false)}
              >
                {t('Cancel')}
              </Button>
              <Button disabled={!canSubmit} onClick={handleSubmit}>
                {importMutation.isPending
                  ? t('Importing')
                  : t('Confirm import')}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
