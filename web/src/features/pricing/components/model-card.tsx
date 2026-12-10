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
import { ChevronRight, Copy } from 'lucide-react'
import { memo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { getLobeIcon } from '@/lib/lobe-icon'
import { unitsToYuan } from '@/lib/upstream-model-units'
import { cn } from '@/lib/utils'

import { DEFAULT_TOKEN_UNIT } from '../constants'
// 阶梯表达式含时间函数时，卡片价格需要按「当前计费时刻」预览，上游引入的分钟级时钟喵。
import { useBillingTime } from '../hooks/use-billing-time'
import {
  getCardExamplePrice,
  getDynamicDisplayGroupRatio,
  getDynamicPriceUnitLabelKey,
  getDynamicPricingSummary,
  isUnconfiguredTaskUsageModel,
} from '../lib/dynamic-price'
import { getTaskNumberFields } from '../lib/task-expr'
import { parseTags } from '../lib/filters'
import {
  isTokenBasedModel,
  resolveGroupPricingModel,
} from '../lib/model-helpers'
import { formatPrice, formatRequestPrice } from '../lib/price'
import { buildVirtualPriceView } from '../lib/virtual-model-price'
import {
  getVirtualCandidateCount,
  isGlobalVirtualModel,
} from '../lib/virtual-model-square'
import type { PricingModel, TokenUnit } from '../types'
import { ModelBillingModeBadge } from './model-billing-mode-badge'
import { ModelPerfBadge, type ModelPerfBadgeData } from './model-perf-badge'
import { VirtualModelBadge } from './virtual-model-badge'
import { VirtualPriceEntries } from './virtual-model-price'

export interface ModelCardProps {
  model: PricingModel
  onClick: () => void
  priceRate?: number
  usdExchangeRate?: number
  tokenUnit?: TokenUnit
  showRechargePrice?: boolean
  selectedGroup?: string
  perf?: ModelPerfBadgeData
}

export const ModelCard = memo(function ModelCard(props: ModelCardProps) {
  const { t } = useTranslation()
  const { copyToClipboard } = useCopyToClipboard()
  const tokenUnit = props.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const priceRate = props.priceRate ?? 1
  const usdExchangeRate = props.usdExchangeRate ?? 1
  const showRechargePrice = props.showRechargePrice ?? false
  // 选中了具体分组时，卡片价格要按该分组的定制价展示，而不是模型的全局价喵。
  // 没有定制的分组会原样返回同一个对象，行为与改造前完全一致喵。
  const priceModel = resolveGroupPricingModel(props.model, props.selectedGroup)
  const isTokenBased = isTokenBasedModel(priceModel)
  const tokenUnitLabel = tokenUnit === 'K' ? '1K' : '1M'
  const tags = parseTags(props.model.tags)
  const groups = props.model.enable_groups || []
  const endpoints = props.model.supported_endpoint_types || []
  const modelIconKey = props.model.icon || props.model.vendor_icon
  const modelIcon = modelIconKey ? getLobeIcon(modelIconKey, 28) : null
  const initial = props.model.model_name?.charAt(0).toUpperCase() || '?'
  const isDynamicPricing =
    priceModel.billing_mode === 'tiered_expr' &&
    Boolean(priceModel.billing_expr)
  const isUnconfiguredTaskUsage = isUnconfiguredTaskUsageModel(priceModel)
  const hasCachedPrice = isTokenBased && priceModel.cache_ratio != null
  // 表达式不含时间函数时返回 undefined，此时下游会退回「当前本地时间」喵。
  const billingTime = useBillingTime(priceModel.billing_expr)
  const dynamicPriceOptions = {
    // 上游引入：把计费时刻传给定价预览，分时段阶梯价才能显示当下生效的那一档喵。
    now: billingTime === undefined ? undefined : new Date(billingTime),
    tokenUnit,
    showRechargePrice,
    priceRate,
    usdExchangeRate,
    groupRatioMultiplier: getDynamicDisplayGroupRatio(
      props.model,
      props.selectedGroup
    ),
  }
  const dynamicSummary = isDynamicPricing
    ? getDynamicPricingSummary(priceModel, dynamicPriceOptions)
    : null
  const cardExamplePrice = getCardExamplePrice(priceModel, dynamicPriceOptions)
  const showTaskFieldLabels =
    getTaskNumberFields(priceModel.billing_usage_schema).length > 1
  // 全局虚拟模型走专用价格展示：按候选价格时显示实扣范围，独立定价时显示原始金额并注明分组倍率喵。
  const isVirtualModel = isGlobalVirtualModel(props.model)
  const virtualPriceView = isVirtualModel
    ? buildVirtualPriceView(props.model, {
        tokenUnit,
        showRechargePrice,
        priceRate,
        usdExchangeRate,
        showCurrencySymbol: true,
      })
    : null
  // 候选数量只在虚拟模型条目上展示，字段缺失或非法时不渲染喵。
  const virtualCandidateCount = isVirtualModel
    ? getVirtualCandidateCount(props.model)
    : null
  // token 单位角标：虚拟模型只在存在按量条目时展示，其余模型沿用原有判断喵。
  const showTokenUnitLabel = virtualPriceView
    ? virtualPriceView.hasTokenEntry
    : !dynamicSummary?.isTaskUsage && !isUnconfiguredTaskUsage

  const primaryGroup = groups[0]
  const bottomTags = [...endpoints.slice(0, 2), ...tags.slice(0, 2)]
  const hiddenCount =
    Math.max(groups.length - 1, 0) +
    Math.max(endpoints.length - 2, 0) +
    Math.max(tags.length - 2, 0)

  const handleCopy = (e: React.MouseEvent) => {
    e.stopPropagation()
    copyToClipboard(props.model.model_name || '')
  }

  let priceSummary: ReactNode
  if (virtualPriceView) {
    priceSummary = (
      <VirtualPriceEntries
        view={virtualPriceView}
        tokenUnit={tokenUnit}
        variant='inline'
      />
    )
  } else if (dynamicSummary) {
    if (dynamicSummary.isSpecialExpression) {
      priceSummary = (
        <span className='min-w-0'>
          <span className='text-amber-700 dark:text-amber-300'>
            {t('Special billing expression')}
          </span>
          <code className='text-muted-foreground/70 mt-0.5 line-clamp-1 block font-mono text-[11px] break-all'>
            {dynamicSummary.rawExpression}
          </code>
        </span>
      )
    } else if (dynamicSummary.primaryEntries.length > 0) {
      priceSummary = (
        <>
          {dynamicSummary.primaryEntries.map((entry) => {
            const unitLabelKey = getDynamicPriceUnitLabelKey(entry)
            let fieldPrefix: ReactNode = null
            if (entry.labelKind !== 'schema') {
              fieldPrefix = <>{t(entry.shortLabel)} </>
            } else if (showTaskFieldLabels) {
              fieldPrefix = (
                <>
                  <code className='font-mono text-[11px]'>
                    {entry.shortLabel}
                  </code>{' '}
                </>
              )
            }
            return (
              <span
                key={entry.key}
                className='text-muted-foreground whitespace-nowrap'
              >
                {fieldPrefix}
                <span className='text-foreground font-mono font-semibold'>
                  {entry.formattedRange ?? entry.formatted}
                  {unitLabelKey && <>/{t(unitLabelKey)}</>}
                </span>
              </span>
            )
          })}
          {cardExamplePrice && (
            <span className='text-muted-foreground/70 min-w-0 max-w-full truncate text-xs'>
              {cardExamplePrice.label} ≈ {cardExamplePrice.formatted}
            </span>
          )}
          {dynamicSummary.isTaskUsage &&
            dynamicSummary.tier?.label &&
            !dynamicSummary.primaryEntries.some(
              (entry) => entry.formattedRange
            ) && (
              <span className='text-muted-foreground text-xs'>
                ({dynamicSummary.tier.label})
              </span>
            )}
        </>
      )
    } else {
      priceSummary = (
        <span className='text-muted-foreground text-sm'>
          {t('Dynamic Pricing')}
        </span>
      )
    }
  } else if (isUnconfiguredTaskUsage) {
    priceSummary = (
      <span className='text-muted-foreground text-sm'>
        {t('Usage-based billing · price not configured')}
      </span>
    )
  } else if (isTokenBased) {
    priceSummary = (
      <>
        <span className='text-muted-foreground whitespace-nowrap'>
          {t('Input')}{' '}
          <span className='text-foreground font-mono font-semibold'>
            {formatPrice(
              priceModel,
              'input',
              tokenUnit,
              showRechargePrice,
              priceRate,
              usdExchangeRate,
              props.selectedGroup
            )}
          </span>
        </span>
        <span className='text-muted-foreground whitespace-nowrap'>
          {t('Output')}{' '}
          <span className='text-foreground font-mono font-semibold'>
            {formatPrice(
              priceModel,
              'output',
              tokenUnit,
              showRechargePrice,
              priceRate,
              usdExchangeRate,
              props.selectedGroup
            )}
          </span>
        </span>
        {hasCachedPrice && (
          <span className='text-muted-foreground whitespace-nowrap'>
            {t('Cached')}{' '}
            <span className='text-foreground font-mono font-semibold'>
              {formatPrice(
                priceModel,
                'cache',
                tokenUnit,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                props.selectedGroup
              )}
            </span>
          </span>
        )}
      </>
    )
  } else {
    priceSummary = (
      <span className='text-muted-foreground whitespace-nowrap'>
        <span className='text-foreground font-mono font-semibold'>
          {formatRequestPrice(
            priceModel,
            showRechargePrice,
            priceRate,
            usdExchangeRate,
            props.selectedGroup
          )}
        </span>{' '}
        / {t('request')}
      </span>
    )
  }

  return (
    <div
      className={cn(
        // 卡片底色统一用 bg-card：设置背景图时由布局层的
        // [data-console-background='image'] .bg-card 规则统一做半透明与模糊，
        // 卡片自身不再单独处理背景图喵。
        'group relative flex flex-col rounded-xl border p-3 transition-colors sm:p-5',
        'bg-card',
        'hover:bg-muted/20'
      )}
    >
      {/* Header: icon + name + price + actions */}
      <div className='flex items-start justify-between gap-2.5 sm:gap-3'>
        <div className='flex min-w-0 items-start gap-2.5 sm:gap-3'>
          <div
            className={cn(
              // 图标底板固定 40% 透明度：本身已是半透明，无需再按背景图切换喵。
              'flex size-9 shrink-0 items-center justify-center rounded-lg bg-muted/40 sm:size-10 sm:rounded-xl'
            )}
          >
            {modelIcon || (
              <span className='text-muted-foreground text-sm font-bold'>
                {initial}
              </span>
            )}
          </div>
          <div className='min-w-0'>
            <div className='flex min-w-0 items-center gap-1.5'>
              <h3 className='text-foreground truncate font-mono text-[15px] leading-tight font-bold'>
                {props.model.model_name}
              </h3>
            </div>
            <div className='mt-0.5 flex flex-wrap items-baseline gap-x-2 gap-y-0.5 text-sm sm:mt-1 sm:gap-x-3'>
              {priceSummary}
            </div>
          </div>
        </div>

        <div className='flex shrink-0 items-center gap-1.5'>
          <button
            type='button'
            onClick={props.onClick}
            className='text-muted-foreground hover:text-foreground hover:bg-muted inline-flex items-center gap-1 rounded-md border px-2 py-1 text-xs transition-colors sm:px-2.5 sm:py-1.5'
          >
            {t('Details')}
            <ChevronRight className='size-3.5' />
          </button>
          <button
            type='button'
            onClick={handleCopy}
            className='text-muted-foreground hover:text-foreground hover:bg-muted rounded-md border p-1.5 transition-colors'
            title={t('Copy')}
          >
            <Copy className='size-3.5' />
          </button>
        </div>
      </div>

      {/* Description */}
      <p className='text-muted-foreground mt-2 line-clamp-1 flex-1 text-[13px] leading-relaxed sm:mt-4 sm:line-clamp-2 sm:min-h-[2.5rem]'>
        {props.model.description || t('No description available.')}
      </p>

      {/* 用户共享模型的免责说明：提示非本站提供、本站不担保安全喵。 */}
      {props.model.owner_by === 'user-shared' && (
        <p className='text-muted-foreground/60 mt-1.5 flex items-start gap-1.5 rounded-md border border-amber-300/50 bg-amber-50/50 px-2 py-1.5 text-[11px] leading-4 dark:border-amber-400/20 dark:bg-amber-400/10'>
          <span className='mt-0.5 text-amber-600/70 dark:text-amber-300/70'>
            ⚠
          </span>
          <span>
            {t(
              'These are user-shared upstream models, not provided by this site. We do not guarantee their availability or safety.'
            )}
          </span>
        </p>
      )}

      {/* Footer: left metadata and right performance summary share row alignment */}
      <div className='mt-2 grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-2 gap-y-1 sm:mt-4'>
        <div className='flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1'>
          {primaryGroup && (
            <span className='text-muted-foreground text-sm font-medium'>
              {primaryGroup === 'user-shared' ? t('User Shared') : primaryGroup}
            </span>
          )}
          {isVirtualModel ? (
            <VirtualModelBadge />
          ) : (
            <ModelBillingModeBadge model={priceModel} />
          )}
        </div>
        <ModelPerfBadge perf={props.perf} className='row-span-2 self-start' />

        <div className='flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-0.5 sm:gap-x-3 sm:gap-y-1'>
          {virtualCandidateCount !== null && (
            <span className='text-muted-foreground/70 text-xs'>
              {t('{{count}} candidates', { count: virtualCandidateCount })}
            </span>
          )}
          {bottomTags.map((item) => (
            <span key={item} className='text-muted-foreground/70 text-xs'>
              {item}
            </span>
          ))}
          {showTokenUnitLabel && (
            <span className='text-muted-foreground/50 text-xs'>
              {tokenUnitLabel}
            </span>
          )}
          {hiddenCount > 0 && (
            <span className='text-muted-foreground/40 text-xs'>
              +{hiddenCount}
            </span>
          )}
        </div>
      </div>

      {/* 用户共享模型：共享剩余/上限/余额独立成行，置于延迟吞吐状态下方，避免在窄卡片内折行喵。 */}
      {props.model.owner_by === 'user-shared' && (
        <div className='mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1'>
          <span className='text-muted-foreground/80 inline-flex items-center gap-1 text-xs'>
            {t('Shared remaining')}
            <span className='font-mono font-semibold whitespace-nowrap'>
              ¥{unitsToYuan(props.model.share_remaining_cents ?? 0)}
            </span>
          </span>
          {props.model.share_limit_cents != null && (
            <span className='text-muted-foreground/50 text-xs whitespace-nowrap'>
              / ¥{unitsToYuan(props.model.share_limit_cents)}
            </span>
          )}
          {props.model.balance_cents != null && (
            <span className='text-muted-foreground/80 inline-flex items-center gap-1 text-xs'>
              {t('Balance')}
              <span className='font-mono font-semibold whitespace-nowrap'>
                ¥{unitsToYuan(props.model.balance_cents)}
              </span>
            </span>
          )}
        </div>
      )}
    </div>
  )
})
