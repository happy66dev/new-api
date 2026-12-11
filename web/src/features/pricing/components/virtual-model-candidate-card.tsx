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
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { GroupBadge } from '@/components/group-badge'
import { StatusBadge } from '@/components/status-badge'
import { formatLatency } from '@/features/performance-metrics/lib/format'
import { cn } from '@/lib/utils'

import {
  formatVirtualUsdAmount,
  type VirtualPriceFormatOptions,
} from '../lib/virtual-model-price'
import {
  formatVirtualFreezeTime,
  getVirtualCandidateLabel,
  getVirtualCandidateSourceLabel,
  getVirtualErrorClassLabel,
  getVirtualReasoningEffortLabel,
  getVirtualRuleFailureCountEntries,
  getVirtualUnhittableReasonLabel,
  isVirtualFreezeActive,
  type TranslateFn,
} from '../lib/virtual-model-square'
import type { GlobalVirtualModelSquareCandidate } from '../types'
import { VirtualModelFailureRulesTable } from './virtual-model-failure-rules-table'

// ----------------------------------------------------------------------------
// 模型广场详情里的单个候选卡片：价格、实况、冻结、失败计数与失败规则喵。
// 被脱敏或后端未下发的元素显示中性提示，不渲染空白喵。
// ----------------------------------------------------------------------------

/** 一行「名称 - 数值」的展示条目喵。 */
type CandidateMetricRow = {
  /** 稳定键，用作列表渲染的 key喵。 */
  key: string
  /** 条目名称喵。 */
  label: string
  /** 条目数值，已格式化成文本喵。 */
  value: string
}

/** 把冻结到期时间描述成「冻结至某时」或「未冻结」喵。 */
function describeFreezeUntil(
  untilSeconds: number,
  nowSeconds: number,
  t: TranslateFn
): string {
  // 未生效的冻结（含零值与已到期）统一显示未冻结喵。
  if (!isVirtualFreezeActive(untilSeconds, nowSeconds)) return t('Not frozen')
  return t('Frozen until {{time}}', {
    time: formatVirtualFreezeTime(untilSeconds),
  })
}

/** 渲染一组「名称 - 数值」条目喵。 */
function CandidateMetricList(props: { rows: CandidateMetricRow[] }) {
  return (
    <dl className='space-y-1'>
      {props.rows.map((row) => (
        <div
          key={row.key}
          className='flex items-baseline justify-between gap-3'
        >
          <dt className='text-muted-foreground min-w-0 text-xs'>{row.label}</dt>
          <dd className='min-w-0 text-right font-mono text-xs break-words tabular-nums'>
            {row.value}
          </dd>
        </div>
      ))}
    </dl>
  )
}

/** 候选卡片里的一个信息区块喵。 */
function CandidateBlock(props: {
  title: string
  children: ReactNode
  className?: string
}) {
  return (
    <div className={cn('bg-muted/20 rounded-lg border p-2.5', props.className)}>
      <h4 className='text-muted-foreground mb-1.5 text-[11px] font-medium tracking-wider uppercase'>
        {props.title}
      </h4>
      {props.children}
    </div>
  )
}

/** 渲染模型广场详情里的单个候选喵。 */
export function VirtualModelCandidateCard(props: {
  /** 候选详情喵。 */
  candidate: GlobalVirtualModelSquareCandidate
  /** 价格格式化选项（币种、token 单位与充值价开关）喵。 */
  priceOptions: VirtualPriceFormatOptions
}) {
  const { t } = useTranslation()
  const candidate = props.candidate
  // 冻结是否生效按当前时间判断，单位：秒喵。
  const nowSeconds = Math.floor(Date.now() / 1000)
  // 缺失元素的中性提示：被脱敏时提示已隐藏，否则提示暂无数据喵。
  const missingText = candidate.masked
    ? t('Some information is hidden')
    : t('No data')
  // token 单位标签与价格列保持一致喵。
  const tokenUnitLabel = props.priceOptions.tokenUnit === 'K' ? '1K' : '1M'
  // 显示名：后端占位名换成本地化文案喵。
  const candidateLabel = getVirtualCandidateLabel(candidate, t)

  // 价格：缺失显示提示，不计费显示「不计费」，否则按计费方式展示单价喵。
  let priceContent: ReactNode
  if (!candidate.price) {
    priceContent = (
      <p className='text-muted-foreground text-xs'>{missingText}</p>
    )
  } else if (!candidate.price.billable) {
    priceContent = (
      <p className='text-muted-foreground text-xs'>{t('Not billed')}</p>
    )
  } else if (candidate.price.use_price) {
    priceContent = (
      <CandidateMetricList
        rows={[
          {
            key: 'per-call',
            label: t('Per-request'),
            value: `${formatVirtualUsdAmount(candidate.price.per_call_price, 'request', props.priceOptions)} / ${t('request')}`,
          },
        ]}
      />
    )
  } else {
    priceContent = (
      <CandidateMetricList
        rows={[
          {
            key: 'input',
            label: t('Input'),
            value: `${formatVirtualUsdAmount(candidate.price.per_token_input_price, 'token', props.priceOptions)} / ${tokenUnitLabel}`,
          },
        ]}
      />
    )
  }

  // 实况：成功率、平均延迟、请求数与最近一次结果喵。
  let statusContent: ReactNode
  if (!candidate.status) {
    statusContent = (
      <p className='text-muted-foreground text-xs'>{missingText}</p>
    )
  } else {
    const status = candidate.status
    // 成功率按 0~1 换算成百分比并夹在 0~100 之间，没有请求时显示暂无数据喵。
    let successRateText = t('No data')
    if (status.request_count > 0 && Number.isFinite(status.availability)) {
      const successRatePercent = Math.min(
        100,
        Math.max(0, status.availability * 100)
      )
      successRateText = `${successRatePercent.toFixed(1)}%`
    }
    // 最近一次结果：成功、失败（带分类）或暂无数据喵。
    const lastErrorLabel = getVirtualErrorClassLabel(status.last_error, t)
    let lastRequestText = t('No data')
    if (status.last_success) {
      lastRequestText = t('Succeeded')
    } else if (lastErrorLabel) {
      lastRequestText = `${t('Failed')} · ${lastErrorLabel}`
    }
    statusContent = (
      <CandidateMetricList
        rows={[
          {
            key: 'success-rate',
            label: t('Success rate'),
            value: successRateText,
          },
          {
            key: 'latency',
            label: t('Average latency'),
            value: formatLatency(status.avg_latency_ms),
          },
          {
            key: 'requests',
            label: t('Requests'),
            // 喵~防御：请求数非有限数时显示暂无数据，避免渲染 NaN 喵。
            value: Number.isFinite(status.request_count)
              ? status.request_count.toLocaleString()
              : t('No data'),
          },
          {
            key: 'last-request',
            label: t('Last request'),
            value: lastRequestText,
          },
        ]}
      />
    )
  }

  // 冻结：手动冻结到期、自动冻结到期与最近失败分类喵。
  let freezeContent: ReactNode
  if (!candidate.freeze) {
    freezeContent = (
      <p className='text-muted-foreground text-xs'>{missingText}</p>
    )
  } else {
    const freeze = candidate.freeze
    freezeContent = (
      <CandidateMetricList
        rows={[
          {
            key: 'manual',
            label: t('Manual freeze'),
            value: describeFreezeUntil(
              freeze.manual_frozen_until,
              nowSeconds,
              t
            ),
          },
          {
            key: 'auto',
            label: t('Auto freeze'),
            value: describeFreezeUntil(freeze.auto_frozen_until, nowSeconds, t),
          },
          {
            key: 'last-failure-class',
            label: t('Last failure class'),
            value:
              getVirtualErrorClassLabel(freeze.last_failure_class, t) ??
              t('None'),
          },
        ]}
      />
    )
  }

  // 失败次数：候选级连续失败次数与各规则的连续失败次数喵。
  let failureCountContent: ReactNode
  if (!candidate.failure_count) {
    failureCountContent = (
      <p className='text-muted-foreground text-xs'>{missingText}</p>
    )
  } else {
    const failureCount = candidate.failure_count
    // 候选级连续失败次数先行展示，非有限数时显示暂无数据喵。
    const failureCountRows: CandidateMetricRow[] = [
      {
        key: 'consecutive',
        label: t('Consecutive failures'),
        value: Number.isFinite(failureCount.consecutive_fails)
          ? String(failureCount.consecutive_fails)
          : t('No data'),
      },
    ]
    // 各规则的连续失败次数按规则序号追加；后端没下发的规则不补零，避免误导喵。
    for (const entry of getVirtualRuleFailureCountEntries(
      failureCount.rule_failure_counts
    )) {
      failureCountRows.push({
        key: `rule-${entry.ruleOrder}`,
        label: t('Rule {{order}}', { order: entry.ruleOrder }),
        value: String(entry.count),
      })
    }
    failureCountContent = <CandidateMetricList rows={failureCountRows} />
  }

  // 推理强度展示值：被脱敏时提示已隐藏，未设置时提示不覆盖，否则显示等级文案喵。
  let reasoningEffortValue: string
  if (candidate.reasoning_effort_masked === true) {
    reasoningEffortValue = t('Hidden')
  } else {
    reasoningEffortValue = getVirtualReasoningEffortLabel(
      candidate.reasoning_effort,
      t
    )
  }

  // 失败规则：缺失显示提示，空列表显示未配置，否则渲染规则表格喵。
  let failureRulesContent: ReactNode
  if (!candidate.failure_rules) {
    failureRulesContent = (
      <p className='text-muted-foreground text-xs'>{missingText}</p>
    )
  } else if (candidate.failure_rules.length === 0) {
    failureRulesContent = (
      <p className='text-muted-foreground text-xs'>{t('No failure rules')}</p>
    )
  } else {
    failureRulesContent = (
      <VirtualModelFailureRulesTable rules={candidate.failure_rules} />
    )
  }

  return (
    <article
      aria-label={t('Candidate {{index}}', { index: candidate.order })}
      className='bg-card rounded-lg border p-3'
    >
      <header className='flex flex-wrap items-center gap-x-2 gap-y-1'>
        <span className='text-muted-foreground font-mono text-xs'>
          #{candidate.order}
        </span>
        <span className='font-mono text-sm font-medium break-all'>
          {candidateLabel}
        </span>
        <StatusBadge
          label={getVirtualCandidateSourceLabel(candidate.source_type, t)}
          variant='neutral'
          copyable={false}
          size='sm'
        />
        {candidate.group_name && (
          <GroupBadge group={candidate.group_name} size='sm' />
        )}
        {candidate.hittable ? (
          <StatusBadge
            label={t('Can be matched')}
            variant='success'
            copyable={false}
            size='sm'
          />
        ) : (
          <StatusBadge
            label={t('Cannot be matched')}
            variant='warning'
            copyable={false}
            size='sm'
          />
        )}
      </header>

      {!candidate.hittable && (
        <p className='text-muted-foreground mt-1.5 text-xs'>
          {t('Currently unavailable: {{reason}}', {
            reason: getVirtualUnhittableReasonLabel(
              candidate.unhittable_reason,
              t
            ),
          })}
        </p>
      )}

      {candidate.masked && (
        <p className='text-muted-foreground mt-1.5 text-xs'>
          {t('Some information is hidden')}
        </p>
      )}

      <div className='mt-3 grid gap-2 sm:grid-cols-2'>
        <CandidateBlock title={t('Candidate price')}>
          {priceContent}
        </CandidateBlock>
        <CandidateBlock title={t('Candidate status')}>
          {statusContent}
        </CandidateBlock>
        <CandidateBlock title={t('Candidate freeze')}>
          {freezeContent}
        </CandidateBlock>
        <CandidateBlock title={t('Candidate failure count')}>
          {failureCountContent}
        </CandidateBlock>
        <CandidateBlock title={t('Candidate reasoning effort')}>
          <CandidateMetricList
            rows={[
              {
                key: 'reasoning-effort',
                label: t('Reasoning effort'),
                value: reasoningEffortValue,
              },
            ]}
          />
        </CandidateBlock>
      </div>

      <CandidateBlock title={t('Candidate failure rules')} className='mt-2'>
        {failureRulesContent}
      </CandidateBlock>
    </article>
  )
}
