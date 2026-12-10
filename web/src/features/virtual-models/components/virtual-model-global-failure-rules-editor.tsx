/*
 Copyright (C) 2023-2026 QuantumNous

 This program is free software: you can redistribute it and/or modify
 it under the terms of the GNU Affero General Public License as published by
 the Free Software Foundation, either version 3 of the License, or
 (at your option) any later version.
*/
import { Add01Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { HelpHint } from '@/components/help-hint'
import { Button } from '@/components/ui/button'

import {
  replaceVirtualModelGlobalFailureRules,
  type VirtualModel,
  type VirtualModelScope,
} from '../api'
import {
  MAXIMUM_FAILURE_RULES,
  createFailureRuleDraft,
  toFailureRuleDraft,
  validateFailureRuleDraft,
  type FailureRuleDraft,
} from '../lib/failure-rules'
import { FailureRuleEditorRow } from './failure-rule-row'

// VirtualModelGlobalFailureRulesEditor 管理模型级全局兜底失败规则喵。
// 候选未配置自己的失效规则时，运行时按此组规则从上到下首条命中做失败决策喵。
export function VirtualModelGlobalFailureRulesEditor({
  model,
  scope = 'personal',
  onSaved,
}: {
  model: VirtualModel
  // scope 决定保存接口：全局虚拟模型的兜底规则走管理员接口喵。
  scope?: VirtualModelScope
  onSaved: () => void
}) {
  // 读取双语翻译函数，保持控制台文案与现有页面一致喵。
  const { t } = useTranslation()
  // 保存规则草稿顺序，数组下标就是规则首条命中优先级喵。
  const [draftRules, setDraftRules] = useState<FailureRuleDraft[]>([])
  // 保存中状态阻止并发编辑和重复提交喵。
  const [isSaving, setIsSaving] = useState(false)

  // 当服务端模型版本或全局规则变化时，以最新响应重建规则草稿喵。
  useEffect(() => {
    setDraftRules((model.global_failure_rules ?? []).map(toFailureRuleDraft))
  }, [model.id, model.version, model.global_failure_rules])

  // updateRule 精确更新指定规则的局部字段，其他规则保持原有顺序与内容喵。
  const updateRule = (index: number, patch: Partial<FailureRuleDraft>) => {
    setDraftRules((currentRules) =>
      currentRules.map((rule, ruleIndex) => (ruleIndex === index ? { ...rule, ...patch } : rule))
    )
  }

  // moveRule 在数组内交换规则，直观表达第一条命中优先级喵。
  const moveRule = (index: number, direction: 'up' | 'down') => {
    // 计算目标规则位置，上移减少下标、下移增加下标喵。
    const targetIndex = direction === 'up' ? index - 1 : index + 1
    // 喵~防御：第一条不能继续上移、最后一条不能继续下移，避免数组越界喵。
    if (targetIndex < 0 || targetIndex >= draftRules.length) return
    setDraftRules((currentRules) => {
      // 复制数组，避免直接修改 React state 喵。
      const nextRules = [...currentRules]
      // 交换当前规则和目标规则，以保存首条命中顺序喵。
      ;[nextRules[index], nextRules[targetIndex]] = [nextRules[targetIndex], nextRules[index]]
      // 返回新的规则数组触发界面更新喵。
      return nextRules
    })
  }

  // removeRule 从本地草稿中移除指定规则，保存前不会改变服务端配置喵。
  const removeRule = (index: number) => {
    setDraftRules((currentRules) => currentRules.filter((_, ruleIndex) => ruleIndex !== index))
  }

  // addRule 在规则数量未到安全上限时追加一条默认规则喵。
  const addRule = () => {
    // 喵~防御：前端同步后端的 32 条上限，避免用户编辑后才收到请求失败喵。
    if (draftRules.length >= MAXIMUM_FAILURE_RULES) {
      toast.error(t('A virtual model can contain at most 32 failure rules'))
      return
    }
    // 追加默认草稿，供用户选择匹配条件和动作喵。
    setDraftRules((currentRules) => [...currentRules, createFailureRuleDraft()])
  }

  // saveRules 将整个有序全局规则集与当前模型 version 一并原子替换喵。
  const saveRules = async () => {
    try {
      // 设置保存态，防止请求进行期间再次提交或重排喵。
      setIsSaving(true)
      // 在发请求前逐条校验，将草稿转换成 API 载荷喵。
      const validatedRules = draftRules.map((rule, index) => validateFailureRuleDraft(rule, index, t))
      // 通过模型级接口提交模型版本与完整全局规则链喵。
      const response = await replaceVirtualModelGlobalFailureRules(model.id, {
        version: model.version,
        rules: validatedRules,
      }, scope)
      // 喵~防御：业务失败响应必须显示后端消息，不能把过期版本伪装成保存成功喵。
      if (!response.success) {
        throw new Error(response.message || t('Unable to save failure rules'))
      }
      // 告知用户规则已落盘，再由父页面刷新最新模型版本与全局规则喵。
      toast.success(t('Failure rules saved'))
      onSaved()
    } catch (error) {
      // 喵~防御：网络、解析和业务错误统一显示安全错误消息，避免未处理 Promise 拒绝喵。
      toast.error(error instanceof Error ? error.message : t('Unable to save failure rules'))
    } finally {
      // 无论成功还是失败均解除保存态，允许用户修正后重试喵。
      setIsSaving(false)
    }
  }

  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <div>
          {/* 全局兜底标题带帮助图标，点击可查看与候选级规则的优先级说明喵。 */}
          <span className='flex items-center gap-1'>
            <h3 className='font-medium'>{t('Global fallback failure rules')}</h3>
            <HelpHint hint={t('Fallback rules used when a candidate has no failure rules of its own.')}>
              <p>{t('Used only when a candidate has no failure rules at all. If a candidate has its own rules but none match, the gateway moves to the next candidate instead of using these global rules. Within this global list, the first match from top to bottom decides the action.')}</p>
            </HelpHint>
          </span>
          <p className='text-muted-foreground text-sm'>{t('Used when a candidate has no failure rules of its own. Rules are evaluated from top to bottom.')}</p>
        </div>
        <Button type='button' size='sm' variant='outline' onClick={addRule} disabled={isSaving}>
          <HugeiconsIcon icon={Add01Icon} strokeWidth={2} aria-hidden='true' />
          {t('Add failure rule')}
        </Button>
      </div>

      {/* 常驻展示全局兜底默认动作：任何规则都未命中时按此动作处理候选失败喵 */}
      <div className='flex items-center gap-2 rounded-md border border-border bg-muted/50 px-3 py-2 text-sm'>
        {/* 默认动作标签旁补充帮助，说明未命中规则时的固定行为喵。 */}
        <span className='text-muted-foreground flex items-center gap-1'>
          {t('Default action when no rule matches')}:
          <HelpHint hint={t('The action used when no failure rule matches.')}>
            <p>{t('This value is fixed to Use next candidate. To retry, freeze, or return the upstream error, add a failure rule with the corresponding action.')}</p>
          </HelpHint>
        </span>
        <span className='font-medium'>{t('Use next candidate')}</span>
      </div>

      {draftRules.map((rule, index) => (
        <FailureRuleEditorRow
          key={rule.id ?? `new-rule-${index}`}
          index={index}
          total={draftRules.length}
          rule={rule}
          isSaving={isSaving}
          onChange={(patch) => updateRule(index, patch)}
          onMove={(direction) => moveRule(index, direction)}
          onRemove={() => removeRule(index)}
        />
      ))}

      {draftRules.length === 0 && <p className='text-muted-foreground text-sm'>{t('No global fallback rules configured. Candidates without rules use the next candidate on failure.')}</p>}
      <div className='flex justify-end'>
        <Button type='button' onClick={() => void saveRules()} disabled={isSaving}>
          {isSaving ? t('Saving') : t('Save failure rules')}
        </Button>
      </div>
    </div>
  )
}
