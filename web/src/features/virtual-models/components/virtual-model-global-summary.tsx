/*
  Copyright (C) 2023-2026 QuantumNous

  This program is free software: you can redistribute it and/or modify
  it under the terms of the GNU Affero General Public License as published by
  the Free Software Foundation, either version 3 of the License, or
  (at your option) any later version.
*/
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'

import type { VirtualModel } from '../api'
import {
  parseVirtualModelSquareGroups,
  virtualModelPricingModeLabelKeys,
  virtualModelStatsLevelLabelKeys,
} from '../lib/global-virtual-model'

// VirtualModelGlobalSummary 在概览选项卡展示全局虚拟模型的广场、计费与统计配置摘要喵。
// 它是只读展示组件：所有配置仍在编辑抽屉与候选链编辑器里修改喵。
export function VirtualModelGlobalSummary(props: { model: VirtualModel }) {
  const { t } = useTranslation()
  // 注册地分组在响应里是 JSON 数组文本，解析失败时按未注册展示喵。
  const squareGroups = parseVirtualModelSquareGroups(props.model.square_groups)
  // 喵~防御：计费方式与统计级别为空时按后端归一化口径回退，避免摘要出现空白喵。
  const pricingMode = props.model.pricing_mode === 'fixed' ? 'fixed' : 'candidate'
  const statsLevel = props.model.stats_level === 'candidate' ? 'candidate' : 'virtual'
  // fixedPriceSummary 拼装独立定价的金额摘要，单位与编辑抽屉保持一致喵。
  const fixedPriceSummary = [
    `${t('Input price')} ${props.model.input_price ?? 0}`,
    `${t('Output price')} ${props.model.output_price ?? 0}`,
    `${t('Cache read price')} ${props.model.cache_read_price ?? 0}`,
    `${t('Cache write price')} ${props.model.cache_write_price ?? 0}`,
  ].join(' / ')
  // formatRpmLimit 把 RPM 限制转成摘要文案：零或缺失表示不限，其余带上每分钟请求数单位喵。
  const formatRpmLimit = (rpmLimit: number | undefined) => {
    // 喵~防御：零、负数与缺失一律按不限展示，避免脏数据显示成「每分钟 -1 次」喵。
    if (!rpmLimit || rpmLimit <= 0) {
      return t('Unlimited')
    }
    return `${rpmLimit} ${t('requests / minute')}`
  }

  return (
    <dl className='grid gap-3 border-t pt-3 text-sm sm:grid-cols-2'>
      <div>
        <dt className='text-muted-foreground'>{t('Alias')}</dt>
        {/* 别名留空时回退为对外调用名，与日志与统计里的口径一致喵。 */}
        <dd className='break-all'>{props.model.alias || `virtual/${props.model.normalized_name}`}</dd>
      </div>
      <div>
        <dt className='text-muted-foreground'>{t('Show in model square')}</dt>
        <dd>{props.model.square_visible ? t('Yes') : t('No')}</dd>
      </div>
      <div>
        <dt className='text-muted-foreground'>{t('Registration groups')}</dt>
        <dd className='flex flex-wrap gap-1'>
          {squareGroups.length > 0
            ? squareGroups.map((groupName) => (
                <Badge key={groupName} variant='outline'>{groupName}</Badge>
              ))
            : t('None')}
        </dd>
      </div>
      <div>
        <dt className='text-muted-foreground'>{t('Pricing mode')}</dt>
        <dd>
          {t(virtualModelPricingModeLabelKeys[pricingMode])}
          {pricingMode === 'fixed' && (
            <span className='text-muted-foreground block text-xs'>
              {fixedPriceSummary} {t('USD per 1M tokens')} · {t('Per-call price')} {props.model.per_call_price ?? 0} {t('USD per request')}
            </span>
          )}
        </dd>
      </div>
      <div>
        <dt className='text-muted-foreground'>{t('Statistics level')}</dt>
        <dd>{t(virtualModelStatsLevelLabelKeys[statsLevel])}</dd>
      </div>
      <div>
        <dt className='text-muted-foreground'>{t('Allow import')}</dt>
        {/* 响应缺省 importable 时按允许导入展示，与后端「新建默认允许」的口径一致喵。 */}
        <dd>{props.model.importable === false ? t('No') : t('Yes')}</dd>
      </div>
      <div>
        <dt className='text-muted-foreground'>{t('Per-user RPM limit')}</dt>
        {/* 零表示不限，这里用同一句文案说明，避免摘要出现容易误解的数字 0 喵。 */}
        <dd>{formatRpmLimit(props.model.user_rpm_limit)}</dd>
      </div>
      <div>
        <dt className='text-muted-foreground'>{t('Model RPM limit')}</dt>
        <dd>{formatRpmLimit(props.model.model_rpm_limit)}</dd>
      </div>
    </dl>
  )
}
