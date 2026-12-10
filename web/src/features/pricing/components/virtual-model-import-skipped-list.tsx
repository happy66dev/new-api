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

import { Badge } from '@/components/ui/badge'

import {
  describeVirtualImportSkipReason,
  getVirtualCandidateSourceLabel,
} from '../lib/virtual-model-square'
import type { GlobalVirtualModelSquareImportSkippedCandidate } from '../types'

// ----------------------------------------------------------------------------
// 导入全局虚拟模型时被跳过的候选清单：逐条说明序号、来源与原因喵。
// ----------------------------------------------------------------------------

/** 渲染导入时被跳过的候选；没有跳过项时不渲染空壳区块喵。 */
export function VirtualModelImportSkippedList(props: {
  /** 被跳过的候选及原因喵。 */
  skippedCandidates: GlobalVirtualModelSquareImportSkippedCandidate[]
}) {
  const { t } = useTranslation()
  // 喵~防御：清单不是数组时按空列表处理，避免遍历空值喵。
  const skippedCandidates = Array.isArray(props.skippedCandidates)
    ? props.skippedCandidates
    : []
  // 没有跳过项时不渲染空壳区块，避免界面出现无意义留白喵。
  if (skippedCandidates.length === 0) return null

  return (
    <div className='space-y-1'>
      <p className='text-sm font-medium'>{t('Skipped candidates')}</p>
      <ul className='space-y-1'>
        {skippedCandidates.map((skippedCandidate) => (
          <li
            // 候选序号在链上唯一，与原因码组合成稳定的键喵。
            key={`${skippedCandidate.order}-${skippedCandidate.reason}`}
            className='border-border/60 bg-muted/25 rounded-md border p-2 text-xs'
          >
            <div className='flex flex-wrap items-center gap-2'>
              <Badge variant='outline'>
                {t('Candidate {{index}}', { index: skippedCandidate.order })}
              </Badge>
              <span className='text-muted-foreground'>
                {getVirtualCandidateSourceLabel(skippedCandidate.source, t)}
              </span>
            </div>
            <p className='text-muted-foreground mt-1'>
              {describeVirtualImportSkipReason(
                skippedCandidate.reason,
                skippedCandidate.message,
                t
              )}
            </p>
          </li>
        ))}
      </ul>
    </div>
  )
}
