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

import { GroupBadge } from '@/components/group-badge'
import { LoadingState } from '@/components/loading-state'
import { StatusBadge } from '@/components/status-badge'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { getCurrencyLabel } from '@/lib/currency'
import { useAuthStore } from '@/stores/auth-store'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { useGlobalVirtualModelSquareDetail } from '../hooks/use-global-virtual-model-square'
import {
  buildVirtualPriceView,
  type VirtualPriceFormatOptions,
} from '../lib/virtual-model-price'
import { partitionVirtualCandidates } from '../lib/virtual-model-square'
import type {
  GlobalVirtualModelSquareCandidate,
  GlobalVirtualModelSquareDetail,
  PricingModel,
  TokenUnit,
} from '../types'
import { VirtualModelCandidateCard } from './virtual-model-candidate-card'
import { VirtualModelImportDialog } from './virtual-model-import-dialog'
import { VirtualPriceEntries } from './virtual-model-price'

// ----------------------------------------------------------------------------
// 全局虚拟模型在模型广场的详情：价格、注册地分组、导入入口与逐候选详情喵。
// ----------------------------------------------------------------------------

/** 详情里的小节标题样式喵。 */
const SECTION_TITLE_CLASS_NAME =
  'text-muted-foreground text-xs font-semibold tracking-wider uppercase'

/**
 * 把详情接口下发的独立定价金额合并进列表条目喵。
 * 详情接口的金额比列表缓存更新，优先采用；详情没下发时保留列表条目自带的金额喵。
 */
function mergeFixedPrices(
  model: PricingModel,
  detail: GlobalVirtualModelSquareDetail
): PricingModel {
  // 只有独立定价才需要合并，按候选价格计费时原样返回同一个对象喵。
  if (detail.pricing_mode !== 'fixed') return model
  // 原始金额优先用详情接口的，它没下发时沿用列表条目自带的原始金额喵。
  const fixedPrices = detail.fixed_prices ?? model.virtual_fixed_prices
  // 实扣价以详情接口为准（可能为 null，表示调用者分组未配置倍率）；字段缺失时回落到列表条目的实扣价喵。
  let fixedPricesBilled = model.virtual_fixed_prices_billed
  if (detail.fixed_prices_billed !== undefined) {
    fixedPricesBilled = detail.fixed_prices_billed
  }
  return {
    ...model,
    virtual_fixed_prices: fixedPrices,
    virtual_fixed_prices_billed: fixedPricesBilled,
  }
}

/** 渲染一组候选卡片；该组为空时显示中性占位，避免出现空白区块喵。 */
function VirtualModelCandidateGroup(props: {
  /** 分组标题，例如「可以命中的候选」喵。 */
  title: string
  /** 该组的候选列表喵。 */
  candidates: GlobalVirtualModelSquareCandidate[]
  /** 价格格式化选项喵。 */
  priceOptions: VirtualPriceFormatOptions
}) {
  const { t } = useTranslation()

  return (
    <div className='space-y-2'>
      <h3 className='text-foreground flex items-center gap-2 text-sm font-semibold'>
        <span>{props.title}</span>
        <span className='text-muted-foreground font-mono text-xs'>
          {props.candidates.length}
        </span>
      </h3>
      {props.candidates.length === 0 ? (
        <p className='text-muted-foreground text-sm'>{t('No data')}</p>
      ) : (
        <div className='space-y-3'>
          {props.candidates.map((candidate) => (
            <VirtualModelCandidateCard
              key={candidate.candidate_id}
              candidate={candidate}
              priceOptions={props.priceOptions}
            />
          ))}
        </div>
      )}
    </div>
  )
}

/** 渲染全局虚拟模型的详情内容喵。 */
export function GlobalVirtualModelSquareDetail(props: {
  /** 模型广场里的虚拟模型条目，提供价格与模型编号喵。 */
  model: PricingModel
  /** 充值折扣：充值多少本地货币得到 1 美元额度喵。 */
  priceRate: number
  /** 美元兑本地货币汇率喵。 */
  usdExchangeRate: number
  /** token 展示单位喵。 */
  tokenUnit: TokenUnit
  /** 是否按充值价展示喵。 */
  showRechargePrice: boolean
}) {
  const { t } = useTranslation()
  // 详情接口需要登录：未登录时不发请求，避免匿名访问被重定向到登录页喵。
  const isAuthenticated = useAuthStore((state) => Boolean(state.auth.user))
  // 导入对话框的打开状态喵。
  const [importOpen, setImportOpen] = useState(false)
  // 展示币种标签：额度按 token 展示时价格仍用美元标价喵。
  const currency = useSystemConfigStore((state) => state.config.currency)
  const currencyLabel =
    currency.quotaDisplayType === 'TOKENS' ? 'USD' : getCurrencyLabel()
  // 价格格式化选项：表格、卡片与详情共用同一套开关喵。
  const priceOptions: VirtualPriceFormatOptions = {
    tokenUnit: props.tokenUnit,
    showRechargePrice: props.showRechargePrice,
    priceRate: props.priceRate,
    usdExchangeRate: props.usdExchangeRate,
    showCurrencySymbol: true,
  }
  // 模型编号必须是正整数才发请求，缺失时直接给出不可用提示喵。
  const virtualModelId = props.model.virtual_model_id
  const hasValidModelId =
    typeof virtualModelId === 'number' &&
    Number.isInteger(virtualModelId) &&
    virtualModelId > 0
  // 候选详情查询：失败时在卡片里内联展示并提供重试喵。
  const detailQuery = useGlobalVirtualModelSquareDetail(
    virtualModelId,
    isAuthenticated
  )

  // 喵~防御：未登录时不请求详情，给出中性的登录提示喵。
  if (!isAuthenticated) {
    return (
      <Alert>
        <AlertDescription>
          {t('Sign in to view candidate details')}
        </AlertDescription>
      </Alert>
    )
  }

  // 喵~防御：条目缺少模型编号时无法定位详情，直接给出中性提示而不是发无效请求喵。
  if (!hasValidModelId) {
    return (
      <Alert>
        <AlertDescription>
          {t('This model is no longer available.')}
        </AlertDescription>
      </Alert>
    )
  }

  // 首次加载时显示加载态喵。
  if (detailQuery.isPending) {
    return <LoadingState message={t('Loading...')} />
  }

  // 加载失败或响应缺少数据时显示错误态并提供重试喵。
  const detail = detailQuery.data
  if (detailQuery.isError || !detail) {
    return (
      <Alert variant='destructive'>
        <AlertDescription className='space-y-2'>
          <p>{t('Unable to load candidate details.')}</p>
          <Button
            variant='outline'
            size='sm'
            onClick={() => void detailQuery.refetch()}
          >
            {t('Retry')}
          </Button>
        </AlertDescription>
      </Alert>
    )
  }

  // 价格视图：按候选价格时是实扣范围；独立定价时优先用详情接口下发的实扣价，没有实扣价才用原始金额喵。
  const priceView = buildVirtualPriceView(
    mergeFixedPrices(props.model, detail),
    priceOptions
  )
  // 候选按「可以命中 / 无法命中」分成两堆，保持链上顺序喵。
  const partition = partitionVirtualCandidates(detail.candidates)
  // 注册地分组列表：缺失或不是数组时按空列表处理喵。
  const squareGroups = Array.isArray(detail.square_groups)
    ? detail.square_groups
    : []
  // 每用户每分钟请求上限：缺失或非法值一律按 0（不限）处理，避免渲染出 NaN 喵。
  const userRpmLimit =
    typeof detail.user_rpm_limit === 'number' &&
    Number.isFinite(detail.user_rpm_limit) &&
    detail.user_rpm_limit > 0
      ? Math.floor(detail.user_rpm_limit)
      : 0
  // 模型级每分钟请求上限：同样把缺失与非法值按 0（不限）处理喵。
  const modelRpmLimit =
    typeof detail.model_rpm_limit === 'number' &&
    Number.isFinite(detail.model_rpm_limit) &&
    detail.model_rpm_limit > 0
      ? Math.floor(detail.model_rpm_limit)
      : 0
  // 计费方式徽标：只有后端明确给出两种已知方式时才展示喵。
  let pricingModeLabel: string | null = null
  if (detail.pricing_mode === 'fixed') {
    pricingModeLabel = t('Fixed pricing')
  } else if (detail.pricing_mode === 'candidate') {
    pricingModeLabel = t('Candidate pricing')
  }

  return (
    <div className='space-y-6'>
      <section className='bg-card/60 space-y-4 rounded-xl border p-4 shadow-sm'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <h2 className={SECTION_TITLE_CLASS_NAME}>{t('Pricing')}</h2>
          {pricingModeLabel !== null && (
            <StatusBadge
              label={pricingModeLabel}
              variant='info'
              copyable={false}
              size='sm'
            />
          )}
        </div>

        {priceView ? (
          <VirtualPriceEntries
            view={priceView}
            tokenUnit={props.tokenUnit}
            currencyLabel={currencyLabel}
            variant='stacked'
          />
        ) : (
          <p className='text-muted-foreground text-sm'>{t('Unset price')}</p>
        )}

        {detail.pricing_mode === 'fixed' && (
          <p className='text-muted-foreground text-xs'>
            {t(
              'Requests are billed at the fixed price above, not at the candidate price.'
            )}
          </p>
        )}

        {squareGroups.length > 0 && (
          <div>
            <h3 className='text-muted-foreground mb-1.5 text-xs font-medium'>
              {t('Registration groups')}
            </h3>
            <div className='flex flex-wrap gap-1.5'>
              {squareGroups.map((groupName) => (
                <GroupBadge key={groupName} group={groupName} size='sm' />
              ))}
            </div>
          </div>
        )}

        {/* 频率限制与注册地分组同处详情头部区域，零表示不限喵。 */}
        <div>
          <h3 className='text-muted-foreground mb-1.5 text-xs font-medium'>
            {t('Rate limits')}
          </h3>
          <div className='flex flex-wrap gap-x-6 gap-y-1.5'>
            <div className='flex items-baseline gap-2'>
              <span className='text-muted-foreground text-xs'>
                {t('Per-user RPM limit')}
              </span>
              <span className='font-mono text-xs tabular-nums'>
                {/* 零表示不限，正数按每分钟请求数展示喵。 */}
                {userRpmLimit > 0
                  ? t('{{count}} requests/min', { count: userRpmLimit })
                  : t('Unlimited')}
              </span>
            </div>
            <div className='flex items-baseline gap-2'>
              <span className='text-muted-foreground text-xs'>
                {t('Model RPM limit')}
              </span>
              <span className='font-mono text-xs tabular-nums'>
                {/* 零表示不限，正数按每分钟请求数展示喵。 */}
                {modelRpmLimit > 0
                  ? t('{{count}} requests/min', { count: modelRpmLimit })
                  : t('Unlimited')}
              </span>
            </div>
          </div>
        </div>
      </section>

      {/* 模型级导入开关为真时才显示导入入口喵。 */}
      {detail.importable && (
        <section className='bg-muted/20 flex flex-wrap items-center justify-between gap-3 rounded-xl border p-4'>
          <div className='min-w-0 space-y-1'>
            <p className='text-foreground text-sm font-semibold'>
              {t('Import to my models')}
            </p>
            <p className='text-muted-foreground text-xs leading-relaxed'>
              {t(
                'Importing copies the internal candidates and failure rules to your account. Custom upstream candidates, freezes and failure counts are not copied, and the new model is disabled by default.'
              )}
            </p>
          </div>
          <Button size='sm' onClick={() => setImportOpen(true)}>
            {t('Import')}
          </Button>
        </section>
      )}

      <section className='space-y-4'>
        <h2 className={SECTION_TITLE_CLASS_NAME}>{t('Candidates')}</h2>
        <VirtualModelCandidateGroup
          title={t('Candidates that can be matched')}
          candidates={partition.hittable}
          priceOptions={priceOptions}
        />
        <VirtualModelCandidateGroup
          title={t('Candidates that cannot be matched')}
          candidates={partition.unhittable}
          priceOptions={priceOptions}
        />
      </section>

      {detail.importable && (
        <VirtualModelImportDialog
          open={importOpen}
          onOpenChange={setImportOpen}
          virtualModelId={virtualModelId}
          defaultDisplayName={detail.display_name}
        />
      )}
    </div>
  )
}
