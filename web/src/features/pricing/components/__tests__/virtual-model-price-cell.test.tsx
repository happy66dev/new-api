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
import { render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'

import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import type { PricingModel } from '../../types'
import { CachedPriceCell } from '../cached-price-cell'
import { ModelPriceCell } from '../model-price-cell'

// virtualModel 构造最小全局虚拟模型条目，各用例只覆盖自己关心的字段喵。
function virtualModel(overrides: Partial<PricingModel> = {}): PricingModel {
  return {
    id: 1,
    model_name: 'virtual/demo',
    quota_type: 0,
    model_ratio: 1,
    completion_ratio: 1,
    enable_groups: ['default'],
    owner_by: 'virtual',
    virtual_model_id: 7,
    ...overrides,
  }
}

beforeEach(() => {
  // 价格断言固定用美元标价，避免受站点币种配置影响喵。
  useSystemConfigStore.getState().setConfig({
    currency: { ...DEFAULT_CURRENCY_CONFIG, quotaDisplayType: 'USD' },
  })
})

afterEach(() => {
  useSystemConfigStore
    .getState()
    .setConfig({ currency: { ...DEFAULT_CURRENCY_CONFIG } })
})

describe('ModelPriceCell for global virtual models', () => {
  it('shows candidate price ranges with the free candidate note', () => {
    render(
      <ModelPriceCell
        model={virtualModel({
          virtual_pricing_mode: 'candidate',
          virtual_price_range: {
            has_per_token: true,
            per_token_min: 1,
            per_token_max: 3,
            has_per_call: true,
            per_call_min: 0.01,
            per_call_max: 0.02,
            free_candidate_count: 2,
          },
        })}
        options={{ tokenUnit: 'M' }}
      />
    )
    // 按候选价格计费展示实扣范围，按量与按次同时存在时两种都显示喵。
    expect(screen.getByText('Input')).toBeVisible()
    expect(screen.getByText('1 – 3')).toBeVisible()
    expect(screen.getByText('Per-request')).toBeVisible()
    expect(screen.getByText('0.01 – 0.02')).toBeVisible()
    expect(screen.getByText('USD / 1M tokens · USD / request')).toBeVisible()
    expect(screen.getByText('2 candidate(s) not billed')).toBeVisible()
    // 按候选价格计费与分组倍率说明无关喵。
    expect(
      screen.queryByText('Final price is multiplied by your group ratio')
    ).not.toBeInTheDocument()
  })

  it('shows fixed prices with the group ratio and per-call priority notes', () => {
    render(
      <ModelPriceCell
        model={virtualModel({
          virtual_pricing_mode: 'fixed',
          virtual_fixed_prices: {
            input_price: 2,
            output_price: 8,
            cache_read_price: 0.5,
            cache_write_price: 1,
            per_call_price: 0.1,
          },
        })}
        options={{ tokenUnit: 'M' }}
      />
    )
    // 独立定价展示管理员填写的原始金额，五项都配置时全部展示；表格单元格的金额不带货币符号，币种写在单位说明里喵。
    expect(screen.getByText('Input')).toBeVisible()
    expect(screen.getByText('2')).toBeVisible()
    expect(screen.getByText('Output')).toBeVisible()
    expect(screen.getByText('8')).toBeVisible()
    expect(screen.getByText('Cached input')).toBeVisible()
    expect(screen.getByText('0.5')).toBeVisible()
    expect(screen.getByText('Cache write')).toBeVisible()
    expect(screen.getByText('1')).toBeVisible()
    expect(screen.getByText('Per-request')).toBeVisible()
    expect(screen.getByText('0.1')).toBeVisible()
    // 最终价还要乘调用者分组倍率，按次与按量同时存在时按次优先喵。
    expect(
      screen.getByText('Final price is multiplied by your group ratio')
    ).toBeVisible()
    expect(screen.getByText('Per-call pricing takes priority')).toBeVisible()
  })

  it('shows billed fixed prices as the actual charge without the multiplier note', () => {
    render(
      <ModelPriceCell
        model={virtualModel({
          virtual_pricing_mode: 'fixed',
          virtual_fixed_prices: {
            input_price: 2,
            output_price: 8,
            cache_read_price: 0,
            cache_write_price: 0,
            per_call_price: 0,
          },
          // 实扣价 = 管理员填写金额 × 调用者分组倍率 1.5 喵。
          virtual_fixed_prices_billed: {
            input_price: 3,
            output_price: 12,
            cache_read_price: 0,
            cache_write_price: 0,
            per_call_price: 0,
          },
        })}
        options={{ tokenUnit: 'M' }}
      />
    )
    // 展示的是实际会被扣的价，原始金额不再出现，避免用户误以为会被扣原始金额喵。
    expect(screen.getByText('3')).toBeVisible()
    expect(screen.getByText('12')).toBeVisible()
    expect(screen.queryByText('2')).not.toBeInTheDocument()
    expect(screen.queryByText('8')).not.toBeInTheDocument()
    // 只注明金额来源，不再提示还要乘倍率喵。
    expect(screen.getByText('Listed price × your group ratio')).toBeVisible()
    expect(
      screen.queryByText('Final price is multiplied by your group ratio')
    ).not.toBeInTheDocument()
  })

  it('falls back to listed fixed prices with the multiplier note when billed prices are null', () => {
    render(
      <ModelPriceCell
        model={virtualModel({
          virtual_pricing_mode: 'fixed',
          virtual_fixed_prices: {
            input_price: 2,
            output_price: 8,
            cache_read_price: 0,
            cache_write_price: 0,
            per_call_price: 0,
          },
          // 调用者分组未配置倍率时后端不下发实扣价喵。
          virtual_fixed_prices_billed: null,
        })}
        options={{ tokenUnit: 'M' }}
      />
    )
    expect(screen.getByText('2')).toBeVisible()
    expect(screen.getByText('8')).toBeVisible()
    expect(
      screen.getByText('Final price is multiplied by your group ratio')
    ).toBeVisible()
    expect(
      screen.queryByText('Listed price × your group ratio')
    ).not.toBeInTheDocument()
  })

  it('scales fixed token prices with the selected unit and recharge rate', () => {
    const model = virtualModel({
      virtual_pricing_mode: 'fixed',
      virtual_fixed_prices: {
        input_price: 2,
        output_price: 4,
        cache_read_price: 0,
        cache_write_price: 0,
        per_call_price: 0,
      },
    })
    const { rerender } = render(
      <ModelPriceCell model={model} options={{ tokenUnit: 'K' }} />
    )
    expect(screen.getByText('0.002')).toBeVisible()
    expect(screen.getByText('0.004')).toBeVisible()
    expect(screen.getByText('USD / 1K tokens')).toBeVisible()
    // 未配置的缓存价与按次价不展示对应行喵。
    expect(screen.queryByText('Cached input')).not.toBeInTheDocument()
    expect(screen.queryByText('Per-request')).not.toBeInTheDocument()
    expect(
      screen.queryByText('Per-call pricing takes priority')
    ).not.toBeInTheDocument()

    // 充值价 = 标价 × priceRate ÷ 汇率 = 2 × 3 ÷ 6 = 1，再按 K 单位缩放为 0.001 喵。
    rerender(
      <ModelPriceCell
        model={model}
        options={{
          tokenUnit: 'K',
          showRechargePrice: true,
          priceRate: 3,
          usdExchangeRate: 6,
        }}
      />
    )
    expect(screen.getByText('0.001')).toBeVisible()
    expect(screen.getByText('0.002')).toBeVisible()
  })

  it('shows a neutral label when every candidate is free', () => {
    render(
      <ModelPriceCell
        model={virtualModel({
          virtual_pricing_mode: 'candidate',
          virtual_price_range: {
            has_per_token: false,
            per_token_min: 0,
            per_token_max: 0,
            has_per_call: false,
            per_call_min: 0,
            per_call_max: 0,
            free_candidate_count: 3,
          },
        })}
        options={{ tokenUnit: 'M' }}
      />
    )
    // 没有任何计费候选时不出现空白价格区喵。
    expect(screen.getByText('Not billed')).toBeVisible()
    expect(screen.getByText('3 candidate(s) not billed')).toBeVisible()
    expect(screen.queryByText('Input')).not.toBeInTheDocument()
  })

  it('falls back to the regular price display when virtual prices are missing', () => {
    render(
      <ModelPriceCell
        model={virtualModel({ virtual_pricing_mode: 'candidate' })}
        options={{ tokenUnit: 'M' }}
      />
    )
    // 喵~防御：后端没下发虚拟模型价格字段时回落到既有展示，不出现空白喵。
    expect(screen.getByText('Input')).toBeVisible()
    expect(screen.getByText('Output')).toBeVisible()
    // 输入价与输出价都是 2（倍率 1、输出倍率 1），回落路径给出两个金额而不是虚拟模型的价格范围喵。
    expect(screen.getAllByText('2')).toHaveLength(2)
    expect(screen.getByText('USD / 1M tokens')).toBeVisible()
    expect(screen.queryByText('Not billed')).not.toBeInTheDocument()
  })

  it('keeps regular models on the existing price display', () => {
    render(
      <ModelPriceCell
        model={{
          id: 2,
          model_name: 'gpt-4o',
          quota_type: 0,
          model_ratio: 1,
          completion_ratio: 3,
          enable_groups: ['default'],
        }}
        options={{ tokenUnit: 'M' }}
      />
    )
    expect(screen.getByText('2')).toBeVisible()
    expect(screen.getByText('6')).toBeVisible()
    expect(
      screen.queryByText('Final price is multiplied by your group ratio')
    ).not.toBeInTheDocument()
  })
})

describe('CachedPriceCell for global virtual models', () => {
  it('leaves the cached column empty for virtual models', () => {
    render(
      <CachedPriceCell
        model={virtualModel({
          virtual_pricing_mode: 'fixed',
          virtual_fixed_prices: {
            input_price: 2,
            output_price: 8,
            cache_read_price: 0.5,
            cache_write_price: 1,
            per_call_price: 0,
          },
        })}
        options={{ tokenUnit: 'M' }}
      />
    )
    // 缓存读取价已在价格列展示，这里不再重复喵。
    expect(screen.getByText('—')).toBeVisible()
    expect(screen.queryByText('$0.5')).not.toBeInTheDocument()
  })

  it('keeps showing the cached price for regular models', () => {
    render(
      <CachedPriceCell
        model={{
          id: 2,
          model_name: 'gpt-4o',
          quota_type: 0,
          model_ratio: 1,
          completion_ratio: 3,
          cache_ratio: 0.25,
          enable_groups: ['default'],
        }}
        options={{ tokenUnit: 'M' }}
      />
    )
    expect(screen.getByText('$0.5')).toBeVisible()
  })
})
