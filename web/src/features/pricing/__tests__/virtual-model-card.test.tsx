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
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { ModelCard } from '../components/model-card'
import type { PricingModel } from '../types'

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
    virtual_candidate_count: 3,
    description: 'Routes to several upstream models',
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

describe('ModelCard for global virtual models', () => {
  it('shows candidate price ranges, the virtual badge and the candidate count', () => {
    render(
      <ModelCard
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
        onClick={vi.fn()}
        tokenUnit='M'
      />
    )
    // 按候选价格计费展示实扣范围，按量与按次同时存在时两种都显示喵。
    expect(screen.getByText('Input')).toHaveTextContent('$1 – $3')
    expect(screen.getByText(/^Per-request/)).toHaveTextContent(
      '$0.01 – $0.02 / request'
    )
    expect(screen.getByText('2 candidate(s) not billed')).toBeVisible()
    // 条目带虚拟模型徽标与候选数量，简介按卡片原有位置展示喵。
    expect(screen.getByText('Virtual model')).toBeVisible()
    expect(screen.getByText('3 candidates')).toBeVisible()
    expect(screen.getByText('Routes to several upstream models')).toBeVisible()
    // 存在按量条目时保留 token 单位角标，虚拟模型不再显示普通计费方式徽标喵。
    expect(screen.getByText('1M')).toBeVisible()
    expect(screen.queryByText('Token-based')).not.toBeInTheDocument()
  })

  it('shows fixed prices with the group ratio note and scales by token unit', () => {
    render(
      <ModelCard
        model={virtualModel({
          virtual_pricing_mode: 'fixed',
          virtual_fixed_prices: {
            input_price: 2,
            output_price: 8,
            cache_read_price: 0.5,
            cache_write_price: 0,
            per_call_price: 0,
          },
        })}
        onClick={vi.fn()}
        tokenUnit='K'
      />
    )
    // 独立定价展示原始金额并按 K 单位缩放，未配置的缓存写入价与按次价不展示喵。
    expect(screen.getByText('Input')).toHaveTextContent('$0.002')
    expect(screen.getByText('Output')).toHaveTextContent('$0.008')
    expect(screen.getByText('Cached input')).toHaveTextContent('$0.0005')
    expect(screen.queryByText('Cache write')).not.toBeInTheDocument()
    expect(screen.queryByText(/^Per-request/)).not.toBeInTheDocument()
    // 最终价还要乘调用者分组倍率喵。
    expect(
      screen.getByText('Final price is multiplied by your group ratio')
    ).toBeVisible()
    expect(screen.getByText('1K')).toBeVisible()
  })

  it('shows billed fixed prices as the actual charge on the card', () => {
    render(
      <ModelCard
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
        onClick={vi.fn()}
        tokenUnit='M'
      />
    )
    // 卡片展示实扣价并注明金额来源，原始金额与倍率提示都不出现喵。
    expect(screen.getByText('Input')).toHaveTextContent('$3')
    expect(screen.getByText('Output')).toHaveTextContent('$12')
    expect(screen.getByText('Listed price × your group ratio')).toBeVisible()
    expect(
      screen.queryByText('Final price is multiplied by your group ratio')
    ).not.toBeInTheDocument()
  })

  it('shows a neutral label and no token unit when every candidate is free', () => {
    render(
      <ModelCard
        model={virtualModel({
          virtual_pricing_mode: 'candidate',
          virtual_candidate_count: undefined,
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
        onClick={vi.fn()}
        tokenUnit='M'
      />
    )
    // 没有任何计费候选时不出现空白价格区，候选数量缺失时不渲染数量喵。
    expect(screen.getByText('Not billed')).toBeVisible()
    expect(screen.getByText('3 candidate(s) not billed')).toBeVisible()
    expect(screen.queryByText('1M')).not.toBeInTheDocument()
    expect(screen.queryByText(/candidates$/)).not.toBeInTheDocument()
  })

  it('keeps regular model cards unchanged', () => {
    render(
      <ModelCard
        model={{
          id: 2,
          model_name: 'gpt-4o',
          quota_type: 0,
          model_ratio: 1,
          completion_ratio: 3,
          enable_groups: ['default'],
        }}
        onClick={vi.fn()}
        tokenUnit='M'
      />
    )
    // 普通模型仍展示计费方式徽标，不出现虚拟模型徽标与分组倍率说明喵。
    expect(screen.getByText('Token-based')).toBeVisible()
    expect(screen.queryByText('Virtual model')).not.toBeInTheDocument()
    expect(
      screen.queryByText('Final price is multiplied by your group ratio')
    ).not.toBeInTheDocument()
  })
})
