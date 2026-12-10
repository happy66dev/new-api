/*
  Copyright (C) 2023-2026 QuantumNous

  This program is free software: you can redistribute it and/or modify
  it under the terms of the GNU Affero General Public License as published by
  the Free Software Foundation, either version 3 of the License, or
  (at your option) any later version.
*/
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { createServerError } from '@/lib/server-error-message'

import { cloneGlobalVirtualModel, type VirtualModel } from '../api'
import { isVirtualModelNameConflictError } from '../lib/global-virtual-model'

// VIRTUAL_MODEL_NAME_PATTERN 与后端名称规则一致：只允许 ASCII 字母、数字、短横线与下划线喵。
const VIRTUAL_MODEL_NAME_PATTERN = /^[A-Za-z0-9_-]{1,96}$/
// MAX_VIRTUAL_MODEL_DISPLAY_NAME_LENGTH 是显示名最大长度，单位：字符，与后端校验一致喵。
const MAX_VIRTUAL_MODEL_DISPLAY_NAME_LENGTH = 128

// VirtualModelCloneDialog 让管理员克隆一个全局虚拟模型，方便批量创建喵。
// 克隆会连同候选、加密凭据与失败规则一起复制；克隆体默认不在模型广场显示，需管理员确认后再开启喵。
export function VirtualModelCloneDialog(props: {
  model: VirtualModel | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  // normalizedName 是克隆体的资源名（virtual/ 后面的部分），全站唯一喵。
  const [normalizedName, setNormalizedName] = useState('')
  // displayName 是克隆体的展示名，留空时后端沿用源模型的展示名喵。
  const [displayName, setDisplayName] = useState('')
  // isCloning 标记克隆请求进行中，阻止重复提交喵。
  const [isCloning, setIsCloning] = useState(false)

  // 打开弹窗时用「源名称-copy」预填建议名，管理员批量创建时只需改后缀喵。
  useEffect(() => {
    if (!props.open) return
    // 喵~防御：源名称为空时不预填，避免把空串拼成 "-copy" 这种无意义建议喵。
    const suggestedName = props.model ? `${props.model.normalized_name}-copy` : ''
    // 喵~防御：建议名按后端上限截断，保证预填值一定能通过名称校验喵。
    setNormalizedName(suggestedName.slice(0, 96))
    setDisplayName('')
  }, [props.model, props.open])

  // cloneModel 提交克隆请求；成功后刷新全局模型列表并关闭弹窗喵。
  const cloneModel = async () => {
    // 喵~防御：没有源模型时不产生请求，避免用零值编号克隆出不存在的资源喵。
    if (!props.model) {
      toast.error(t('Select a virtual model first'))
      return
    }
    // 喵~防御：名称必须符合后端规则，避免把注定失败的请求发出去喵。
    const trimmedNormalizedName = normalizedName.trim()
    if (!VIRTUAL_MODEL_NAME_PATTERN.test(trimmedNormalizedName)) {
      toast.error(t('Virtual model name can only contain letters, numbers, hyphens, and underscores'))
      return
    }
    // 展示名可留空；填写时不能超过后端上限喵。
    const trimmedDisplayName = displayName.trim()
    if (trimmedDisplayName.length > MAX_VIRTUAL_MODEL_DISPLAY_NAME_LENGTH) {
      toast.error(t('Virtual model display name is required'))
      return
    }
    try {
      setIsCloning(true)
      // 展示名留空时不提交该字段，由后端沿用源模型展示名喵。
      const response = await cloneGlobalVirtualModel(props.model.id, {
        normalized_name: trimmedNormalizedName,
        ...(trimmedDisplayName ? { display_name: trimmedDisplayName } : {}),
      })
      // 喵~防御：业务失败必须抛出后端消息，不能把失败结果当作克隆成功喵。
      if (!response.success) {
        throw createServerError(response, t('Unable to clone virtual model'))
      }
      toast.success(t('Virtual model cloned'))
      // 刷新列表让新克隆的模型出现在全局列表顶部喵。
      void queryClient.invalidateQueries({ queryKey: ['virtual-models'] })
      props.onOpenChange(false)
    } catch (error) {
      // 全局模型与个人模型共用调用名空间，撞名时给出说明互斥规则的中性提示喵。
      if (isVirtualModelNameConflictError(error)) {
        toast.error(
          t('This virtual model name is already used by a personal or global virtual model. Please choose another name.')
        )
        return
      }
      toast.error(error instanceof Error ? error.message : t('Unable to clone virtual model'))
    } finally {
      setIsCloning(false)
    }
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Clone virtual model')}
      description={t('The clone copies all settings, candidates, credentials, and failure rules. It is hidden from the model square by default.')}
      contentHeight='auto'
      bodyClassName='space-y-4'
      footer={
        <>
          <Button variant='outline' onClick={() => props.onOpenChange(false)} disabled={isCloning}>
            {t('Cancel')}
          </Button>
          <Button onClick={() => void cloneModel()} disabled={isCloning || !props.model}>
            {isCloning ? t('Cloning') : t('Clone')}
          </Button>
        </>
      }
    >
      {/* 源模型标识放在最上方，避免克隆错对象喵。 */}
      {props.model && <Badge variant='secondary'>{`virtual/${props.model.normalized_name}`}</Badge>}
      <div className='grid gap-2'>
        <Label htmlFor='virtual-model-clone-name'>{t('Virtual model name')}</Label>
        <Input
          id='virtual-model-clone-name'
          value={normalizedName}
          onChange={(event) => setNormalizedName(event.target.value)}
          placeholder='research-route-copy'
          disabled={isCloning}
        />
        <p className='text-muted-foreground text-xs'>
          {t('The name must be unique across all personal and global virtual models.')}
        </p>
      </div>
      <div className='grid gap-2'>
        <Label htmlFor='virtual-model-clone-display-name'>{t('Display name')}</Label>
        <Input
          id='virtual-model-clone-display-name'
          value={displayName}
          onChange={(event) => setDisplayName(event.target.value)}
          placeholder={t('Leave blank to reuse the display name of the source model')}
          disabled={isCloning}
        />
      </div>
    </Dialog>
  )
}
