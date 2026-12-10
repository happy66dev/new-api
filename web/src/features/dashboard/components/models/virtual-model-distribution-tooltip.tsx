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

import { useVirtualModelDistribution } from '@/features/dashboard/hooks/use-virtual-model-distribution'
import { normalizeVirtualModelDistributionRows } from '@/features/dashboard/lib/virtual-model-distribution'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

type VirtualModelDistributionTooltipProps = {
  // 图表行上的模型名；为空时表示指针不在任何模型上。
  modelName: string
  // 当前图表的时间窗口，单位：小时。
  windowHours: number
}

/**
 * 图表悬停提示里的「实际命中的候选」明细。
 * 整体思路：组件由图表的 tooltipRender 回调渲染进原生 tooltip 内部，原生内容保持不变；
 * 挂载时按模型名拉取一次分布，拿到结果后把候选的显示名、请求数、成功率与平均延迟追加到 tooltip 末尾。
 * 输入：模型名与时间窗口小时数。
 * 输出：候选明细表格；没有可展示的分布时不渲染任何节点，tooltip 与原来完全一致。
 * 边界条件：加载中、404（不是全局虚拟模型或不可见）、请求失败、候选为空时都不渲染，且不弹提示。
 */
export function VirtualModelDistributionTooltip(
  props: VirtualModelDistributionTooltipProps
) {
  // 文案与当前语言由组件自己订阅，语言切换后 tooltip 内的文字会跟着更新。
  const { t, i18n } = useTranslation()
  // 悬停时才挂载，因此请求只在这里发出；同一模型的结果由 React Query 缓存。
  const distributionQuery = useVirtualModelDistribution(
    props.modelName,
    props.windowHours
  )
  // 把后端返回的候选数组清洗成可渲染的行；不是数组或没有候选时得到空数组。
  const rows = normalizeVirtualModelDistributionRows(
    distributionQuery.data?.candidates
  )
  // 喵~防御：没有候选行（加载中、404、失败、空候选）时返回 null，tooltip 不追加任何内容，也不会闪烁。
  if (rows.length === 0) {
    return null
  }
  // 把界面语言转换成 Intl 能接受的地区标记，避免非法标记抛错。
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  // 成功率按百分比展示，保留一位小数。
  const percentFormatter = new Intl.NumberFormat(locale, {
    style: 'percent',
    maximumFractionDigits: 1,
  })

  return (
    <table className='mt-1.5 w-full border-collapse border-t border-current/20'>
      <thead>
        <tr>
          {/* 第一列表头同时充当分组标题，说明这些行是实际命中的候选。 */}
          <th scope='col' className='pt-1.5 pr-3 text-left font-medium'>
            {t('Matched candidates')}
          </th>
          <th scope='col' className='pt-1.5 pr-3 text-right font-medium'>
            {t('Requests')}
          </th>
          <th scope='col' className='pt-1.5 pr-3 text-right font-medium'>
            {t('Success rate')}
          </th>
          <th scope='col' className='pt-1.5 text-right font-medium'>
            {t('Latency')}
          </th>
        </tr>
      </thead>
      <tbody>
        {rows.map((row) => {
          // 显示名由后端下发（被脱敏时为「候选 N」）；后端没给时回退到「候选 + 序号」。
          const displayLabel = row.label || `${t('Candidates')} ${row.order}`
          // 没有请求就没有成功率与延迟可言，用短横线占位，避免把 0% 与 0 毫秒误读成实测值。
          const hasRequests = row.requestCount > 0
          return (
            <tr key={row.key}>
              {/* 候选名过长时截断，防止 tooltip 被撑得过宽。 */}
              <td className='max-w-[220px] truncate pr-3'>{displayLabel}</td>
              <td className='pr-3 text-right tabular-nums'>
                {formatNumber(row.requestCount, locale)}
              </td>
              <td className='pr-3 text-right tabular-nums'>
                {hasRequests ? percentFormatter.format(row.successRate) : '-'}
              </td>
              <td className='text-right tabular-nums'>
                {hasRequests
                  ? `${formatNumber(row.avgLatencyMs, locale)} ${t('ms')}`
                  : '-'}
              </td>
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}
