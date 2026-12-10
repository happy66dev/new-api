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
import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'

import type { VirtualPriceView } from '../lib/virtual-model-price'
import type { TokenUnit } from '../types'

// ----------------------------------------------------------------------------
// 全局虚拟模型的价格展示组件：表格单元格、卡片与详情共用同一份价格视图喵。
// ----------------------------------------------------------------------------

/**
 * 渲染虚拟模型的价格条目与说明文案喵。
 * stacked 用于表格单元格与详情，inline 用于卡片的紧凑价格行喵。
 */
export function VirtualPriceEntries(props: {
  /** 由 buildVirtualPriceView 构造的价格视图喵。 */
  view: VirtualPriceView
  /** token 展示单位喵。 */
  tokenUnit: TokenUnit
  /** 展示币种标签，仅 stacked 布局用它拼单位说明喵。 */
  currencyLabel?: string
  /** 布局：stacked 纵向堆叠，inline 横向紧凑喵。 */
  variant: 'stacked' | 'inline'
  /** 追加的容器类名喵。 */
  className?: string
}) {
  const { t } = useTranslation()
  const view = props.view
  // token 单位标签与普通模型价格单元格保持一致喵。
  const tokenUnitLabel = props.tokenUnit === 'K' ? '1K' : '1M'
  // 单位说明按存在的计价方式拼接，按量与按次同时存在时两段都显示喵。
  const currencyLabel = props.currencyLabel ?? ''
  const captionParts: string[] = []
  if (view.hasTokenEntry) {
    captionParts.push(
      t('{{currency}} / {{unit}} tokens', {
        currency: currencyLabel,
        unit: tokenUnitLabel,
      })
    )
  }
  if (view.hasPerCallEntry) {
    captionParts.push(`${currencyLabel} / ${t('request')}`)
  }
  // 说明文案逐条收集：不计费候选、分组倍率与按次优先喵。
  const notes: string[] = []
  if (view.freeCandidateCount > 0) {
    notes.push(
      t('{{count}} candidate(s) not billed', { count: view.freeCandidateCount })
    )
  }
  if (view.mode === 'fixed') {
    // 实扣价已乘调用者分组倍率，只注明金额来源，不展示原始金额以免用户误以为会被扣原始金额喵；
    // 后端没下发实扣价时展示的是原始金额，提示最终价还要乘分组倍率喵。
    notes.push(
      view.isBilled
        ? t('Listed price × your group ratio')
        : t('Final price is multiplied by your group ratio')
    )
  }
  if (view.perCallTakesPriority) {
    notes.push(t('Per-call pricing takes priority'))
  }
  // 没有任何价格条目（全部候选都不计费）时给出中性文案，避免出现空白价格区喵。
  const emptyPriceText = t('Not billed')

  if (props.variant === 'inline') {
    return (
      <>
        {view.entries.length === 0 && (
          <span className='text-muted-foreground whitespace-nowrap'>
            {emptyPriceText}
          </span>
        )}
        {view.entries.map((entry) => (
          <span
            key={entry.key}
            className='text-muted-foreground whitespace-nowrap'
          >
            {t(entry.labelKey)}{' '}
            <span className='text-foreground font-mono font-semibold'>
              {entry.value}
            </span>
            {entry.unit === 'request' && <> / {t('request')}</>}
          </span>
        ))}
        {notes.map((note) => (
          <span
            key={note}
            className='text-muted-foreground/70 max-w-full min-w-0 truncate text-xs'
          >
            {note}
          </span>
        ))}
      </>
    )
  }

  return (
    <span
      className={cn(
        'block w-full max-w-full min-w-0 space-y-1.5',
        props.className
      )}
    >
      {view.entries.length === 0 ? (
        <span className='text-muted-foreground block text-sm'>
          {emptyPriceText}
        </span>
      ) : (
        <span
          className={
            view.entries.length > 1 ? 'grid grid-cols-2 gap-x-4' : 'grid'
          }
        >
          {view.entries.map((entry) => (
            <span
              key={entry.key}
              className='flex min-w-0 flex-col items-start gap-y-0.5 sm:flex-row sm:flex-wrap sm:items-baseline sm:gap-x-1.5'
            >
              <span
                className='text-muted-foreground min-w-0 truncate text-xs font-normal'
                title={t(entry.labelKey)}
              >
                {t(entry.labelKey)}
              </span>
              <span
                className='min-w-0 font-mono text-sm break-words whitespace-normal tabular-nums'
                title={entry.value}
              >
                {entry.value}
              </span>
            </span>
          ))}
        </span>
      )}
      {captionParts.length > 0 && (
        <span
          className='text-muted-foreground block text-xs font-normal break-words whitespace-normal sm:truncate'
          title={captionParts.join(' · ')}
        >
          {captionParts.join(' · ')}
        </span>
      )}
      {notes.map((note) => (
        <span
          key={note}
          className='text-muted-foreground/80 block text-xs font-normal break-words whitespace-normal'
        >
          {note}
        </span>
      ))}
    </span>
  )
}
