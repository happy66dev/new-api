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

import { StaticDataTable } from '@/components/data-table'

import {
  getVirtualErrorClassLabel,
  getVirtualFailureActionLabel,
  getVirtualFailureStatusText,
  type TranslateFn,
} from '../lib/virtual-model-square'
import type { GlobalVirtualModelSquareFailureRule } from '../types'

// ----------------------------------------------------------------------------
// 候选级失败规则的只读表格：模型广场详情里逐条展示匹配条件与失败后的动作喵。
// ----------------------------------------------------------------------------

/** 表头单元格样式：窄屏下允许换行，避免长表头把表格撑破喵。 */
const HEADER_CLASS_NAME =
  'text-muted-foreground py-2 text-xs font-medium whitespace-normal break-words'

/** 冻结秒数与连续失败阈值都是零表示未启用，统一显示「无」而不是空白喵。 */
function formatOptionalCount(count: number, t: TranslateFn): string {
  // 喵~防御：非有限数或非正数一律按未启用处理，避免渲染出 NaN 喵。
  if (typeof count !== 'number' || !Number.isFinite(count) || count <= 0) {
    return t('None')
  }
  return String(count)
}

/** 渲染一个候选的失败规则列表；调用方保证数组非空喵。 */
export function VirtualModelFailureRulesTable(props: {
  /** 候选级失败规则，按匹配优先级排列喵。 */
  rules: GlobalVirtualModelSquareFailureRule[]
}) {
  const { t } = useTranslation()

  return (
    // 抽屉宽度有限，表格过宽时允许横向滚动而不是把布局撑破喵。
    <div className='overflow-x-auto'>
      <StaticDataTable
        className='rounded-none border-0'
        tableClassName='text-xs'
        headerRowClassName='hover:bg-transparent'
        data={props.rules}
        getRowKey={(rule, index) => `${rule.rule_order}-${index}`}
        columns={[
          {
            id: 'order',
            header: '#',
            className: HEADER_CLASS_NAME,
            cell: (rule) => String(rule.rule_order),
          },
          {
            id: 'status',
            header: t('Status code'),
            className: HEADER_CLASS_NAME,
            cell: (rule) =>
              getVirtualFailureStatusText(rule) ?? t('Any status'),
          },
          {
            id: 'error-class',
            header: t('Error class'),
            className: HEADER_CLASS_NAME,
            cell: (rule) =>
              getVirtualErrorClassLabel(rule.error_class, t) ?? t('None'),
          },
          {
            id: 'action',
            header: t('Action'),
            className: HEADER_CLASS_NAME,
            cell: (rule) => getVirtualFailureActionLabel(rule.action, t),
          },
          {
            id: 'freeze-seconds',
            header: t('Freeze seconds'),
            className: HEADER_CLASS_NAME,
            cell: (rule) => formatOptionalCount(rule.freeze_seconds, t),
          },
          {
            id: 'threshold',
            header: t('Rule consecutive failure threshold'),
            className: HEADER_CLASS_NAME,
            cell: (rule) =>
              formatOptionalCount(rule.consecutive_failure_threshold, t),
          },
        ]}
      />
    </div>
  )
}
