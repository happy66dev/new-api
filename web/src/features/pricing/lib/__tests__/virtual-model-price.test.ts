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
import { afterEach, beforeEach, describe, expect, it } from 'vitest'

import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import type {
  PricingModel,
  VirtualModelFixedPrices,
  VirtualModelPriceRange,
} from '../../types'
import {
  buildVirtualPriceView,
  formatVirtualUsdAmount,
  type VirtualPriceFormatOptions,
} from '../virtual-model-price'

// makeOptions 构造默认的价格格式化选项，各用例只覆盖自己关心的开关喵。
function makeOptions(
  overrides: Partial<VirtualPriceFormatOptions> = {}
): VirtualPriceFormatOptions {
  return {
    tokenUnit: 'M',
    showRechargePrice: false,
    priceRate: 1,
    usdExchangeRate: 1,
    showCurrencySymbol: true,
    ...overrides,
  }
}

// makeRange 构造按候选价格计费的价格范围喵。
function makeRange(
  overrides: Partial<VirtualModelPriceRange> = {}
): VirtualModelPriceRange {
  return {
    has_per_token: false,
    per_token_min: 0,
    per_token_max: 0,
    has_per_call: false,
    per_call_min: 0,
    per_call_max: 0,
    free_candidate_count: 0,
    ...overrides,
  }
}

// makeModel 构造最小虚拟模型条目喵。
function makeModel(overrides: Partial<PricingModel> = {}): PricingModel {
  return {
    id: 1,
    model_name: 'virtual/demo',
    quota_type: 0,
    model_ratio: 1,
    completion_ratio: 1,
    enable_groups: ['default'],
    owner_by: 'virtual',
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

describe('formatVirtualUsdAmount', () => {
  it('scales token prices by the selected unit and keeps per-call prices', () => {
    expect(formatVirtualUsdAmount(2, 'token', makeOptions())).toBe('$2')
    expect(
      formatVirtualUsdAmount(2, 'token', makeOptions({ tokenUnit: 'K' }))
    ).toBe('$0.002')
    expect(
      formatVirtualUsdAmount(0.5, 'request', makeOptions({ tokenUnit: 'K' }))
    ).toBe('$0.5')
  })

  it('applies the recharge rate and hides the symbol on request', () => {
    // 充值价 = 标价 × priceRate ÷ 汇率 = 2 × 3 ÷ 6 = 1 喵。
    expect(
      formatVirtualUsdAmount(
        2,
        'request',
        makeOptions({
          showRechargePrice: true,
          priceRate: 3,
          usdExchangeRate: 6,
        })
      )
    ).toBe('$1')
    expect(
      formatVirtualUsdAmount(
        2,
        'request',
        makeOptions({ showCurrencySymbol: false })
      )
    ).toBe('2')
  })

  it('guards invalid amounts and invalid rates', () => {
    // 喵~防御：非法金额返回占位符而不是 NaN 喵。
    expect(formatVirtualUsdAmount(Number.NaN, 'token', makeOptions())).toBe('—')
    expect(formatVirtualUsdAmount(-1, 'token', makeOptions())).toBe('—')
    expect(
      formatVirtualUsdAmount(Number.POSITIVE_INFINITY, 'request', makeOptions())
    ).toBe('—')
    // 喵~防御：非法汇率回退为 1，不会出现除零或负价喵。
    expect(
      formatVirtualUsdAmount(
        2,
        'request',
        makeOptions({
          showRechargePrice: true,
          priceRate: 0,
          usdExchangeRate: 0,
        })
      )
    ).toBe('$2')
  })
})

describe('buildVirtualPriceView for candidate pricing', () => {
  it('shows per-token and per-call ranges with the free candidate count', () => {
    const view = buildVirtualPriceView(
      makeModel({
        virtual_pricing_mode: 'candidate',
        virtual_price_range: makeRange({
          has_per_token: true,
          per_token_min: 1,
          per_token_max: 3,
          has_per_call: true,
          per_call_min: 0.01,
          per_call_max: 0.02,
          free_candidate_count: 2,
        }),
      }),
      makeOptions()
    )
    expect(view).not.toBeNull()
    expect(view?.mode).toBe('candidate')
    expect(view?.entries).toEqual([
      { key: 'input', labelKey: 'Input', unit: 'token', value: '$1 – $3' },
      {
        key: 'per-call',
        labelKey: 'Per-request',
        unit: 'request',
        value: '$0.01 – $0.02',
      },
    ])
    expect(view?.hasTokenEntry).toBe(true)
    expect(view?.hasPerCallEntry).toBe(true)
    expect(view?.freeCandidateCount).toBe(2)
    // 按候选价格计费不存在「按次优先」的说法喵。
    expect(view?.perCallTakesPriority).toBe(false)
  })

  it('collapses equal bounds to a single price', () => {
    const view = buildVirtualPriceView(
      makeModel({
        virtual_pricing_mode: 'candidate',
        virtual_price_range: makeRange({
          has_per_token: true,
          per_token_min: 2,
          per_token_max: 2,
        }),
      }),
      makeOptions()
    )
    expect(view?.entries).toEqual([
      { key: 'input', labelKey: 'Input', unit: 'token', value: '$2' },
    ])
  })

  it('reports only free candidates when no billable candidate exists', () => {
    const view = buildVirtualPriceView(
      makeModel({
        virtual_pricing_mode: 'candidate',
        virtual_price_range: makeRange({ free_candidate_count: 3 }),
      }),
      makeOptions()
    )
    expect(view?.entries).toEqual([])
    expect(view?.freeCandidateCount).toBe(3)
    expect(view?.hasTokenEntry).toBe(false)
    expect(view?.hasPerCallEntry).toBe(false)
  })

  it('skips a range whose bounds are invalid', () => {
    const view = buildVirtualPriceView(
      makeModel({
        virtual_pricing_mode: 'candidate',
        virtual_price_range: makeRange({
          has_per_token: true,
          per_token_min: Number.NaN,
          per_token_max: 3,
          has_per_call: true,
          per_call_min: -1,
          per_call_max: 2,
        }),
      }),
      makeOptions()
    )
    // 喵~防御：非法区间整条跳过，不渲染半截价格喵。
    expect(view?.entries).toEqual([])
  })

  it('returns null when the backend did not send a range', () => {
    // 喵~防御：缺少价格字段时回落到既有价格展示喵。
    expect(
      buildVirtualPriceView(
        makeModel({ virtual_pricing_mode: 'candidate' }),
        makeOptions()
      )
    ).toBeNull()
  })
})

describe('buildVirtualPriceView for fixed pricing', () => {
  it('lists every configured amount and flags per-call priority', () => {
    const view = buildVirtualPriceView(
      makeModel({
        virtual_pricing_mode: 'fixed',
        virtual_fixed_prices: {
          input_price: 2,
          output_price: 8,
          cache_read_price: 0.5,
          cache_write_price: 1,
          per_call_price: 0.1,
        },
      }),
      makeOptions()
    )
    expect(view?.mode).toBe('fixed')
    expect(view?.entries).toEqual([
      { key: 'input', labelKey: 'Input', unit: 'token', value: '$2' },
      { key: 'output', labelKey: 'Output', unit: 'token', value: '$8' },
      {
        key: 'cache-read',
        labelKey: 'Cached input',
        unit: 'token',
        value: '$0.5',
      },
      {
        key: 'cache-write',
        labelKey: 'Cache write',
        unit: 'token',
        value: '$1',
      },
      {
        key: 'per-call',
        labelKey: 'Per-request',
        unit: 'request',
        value: '$0.1',
      },
    ])
    // 按次单价与按量价同时存在时按次优先，界面需要提示用户喵。
    expect(view?.perCallTakesPriority).toBe(true)
    expect(view?.freeCandidateCount).toBe(0)
    // 后端没下发实扣价时展示的是原始金额，界面需要提示最终价还要乘分组倍率喵。
    expect(view?.isBilled).toBe(false)
  })

  it('omits unset cache and per-call prices but keeps zero token prices', () => {
    const view = buildVirtualPriceView(
      makeModel({
        virtual_pricing_mode: 'fixed',
        virtual_fixed_prices: {
          input_price: 0,
          output_price: 0,
          cache_read_price: 0,
          cache_write_price: 0,
          per_call_price: 0,
        },
      }),
      makeOptions()
    )
    expect(view?.entries).toEqual([
      { key: 'input', labelKey: 'Input', unit: 'token', value: '$0' },
      { key: 'output', labelKey: 'Output', unit: 'token', value: '$0' },
    ])
    expect(view?.hasPerCallEntry).toBe(false)
    expect(view?.perCallTakesPriority).toBe(false)
  })

  it('scales fixed token prices with the selected unit', () => {
    const view = buildVirtualPriceView(
      makeModel({
        virtual_pricing_mode: 'fixed',
        virtual_fixed_prices: {
          input_price: 2,
          output_price: 4,
          cache_read_price: 0,
          cache_write_price: 0,
          per_call_price: 0,
        },
      }),
      makeOptions({ tokenUnit: 'K' })
    )
    expect(view?.entries.map((entry) => entry.value)).toEqual([
      '$0.002',
      '$0.004',
    ])
  })

  it('returns null when the fixed amounts are missing', () => {
    expect(
      buildVirtualPriceView(
        makeModel({ virtual_pricing_mode: 'fixed' }),
        makeOptions()
      )
    ).toBeNull()
  })

  it('prefers billed amounts that already include the caller group ratio', () => {
    const view = buildVirtualPriceView(
      makeModel({
        virtual_pricing_mode: 'fixed',
        virtual_fixed_prices: {
          input_price: 2,
          output_price: 8,
          cache_read_price: 0.5,
          cache_write_price: 1,
          per_call_price: 0.1,
        },
        // 实扣价 = 管理员填写金额 × 调用者分组倍率 1.5 喵。
        virtual_fixed_prices_billed: {
          input_price: 3,
          output_price: 12,
          cache_read_price: 0.75,
          cache_write_price: 1.5,
          per_call_price: 0.15,
        },
      }),
      makeOptions()
    )
    // 展示的是实际会被扣的价，与候选价格范围口径一致喵。
    expect(view?.isBilled).toBe(true)
    expect(view?.entries.map((entry) => entry.value)).toEqual([
      '$3',
      '$12',
      '$0.75',
      '$1.5',
      '$0.15',
    ])
    expect(view?.perCallTakesPriority).toBe(true)
  })

  it('falls back to listed amounts when billed amounts are null or unusable', () => {
    const fixedPrices: VirtualModelFixedPrices = {
      input_price: 2,
      output_price: 8,
      cache_read_price: 0,
      cache_write_price: 0,
      per_call_price: 0,
    }
    // null 表示调用者分组未配置倍率；空对象与全非法值同样不可用喵。
    const unusableBilledPrices: (VirtualModelFixedPrices | null | undefined)[] =
      [
        null,
        undefined,
        {} as VirtualModelFixedPrices,
        { input_price: Number.NaN } as VirtualModelFixedPrices,
      ]
    for (const billedPrices of unusableBilledPrices) {
      const view = buildVirtualPriceView(
        makeModel({
          virtual_pricing_mode: 'fixed',
          virtual_fixed_prices: fixedPrices,
          virtual_fixed_prices_billed: billedPrices,
        }),
        makeOptions()
      )
      expect(view?.isBilled).toBe(false)
      expect(view?.entries.map((entry) => entry.value)).toEqual(['$2', '$8'])
    }
  })

  it('keeps all-zero billed amounts as the actual charge', () => {
    const view = buildVirtualPriceView(
      makeModel({
        virtual_pricing_mode: 'fixed',
        virtual_fixed_prices: {
          input_price: 2,
          output_price: 8,
          cache_read_price: 0,
          cache_write_price: 0,
          per_call_price: 0,
        },
        // 调用者分组倍率为零时实扣价全为零，这是真实的免费价格而不是缺失值喵。
        virtual_fixed_prices_billed: {
          input_price: 0,
          output_price: 0,
          cache_read_price: 0,
          cache_write_price: 0,
          per_call_price: 0,
        },
      }),
      makeOptions()
    )
    expect(view?.isBilled).toBe(true)
    expect(view?.entries).toEqual([
      { key: 'input', labelKey: 'Input', unit: 'token', value: '$0' },
      { key: 'output', labelKey: 'Output', unit: 'token', value: '$0' },
    ])
  })
})

describe('buildVirtualPriceView fallbacks', () => {
  it('returns null for unknown pricing modes and missing entries', () => {
    // 喵~防御：计费方式未知或条目为空时不展示虚拟模型价格喵。
    expect(buildVirtualPriceView(makeModel(), makeOptions())).toBeNull()
    expect(
      buildVirtualPriceView(
        makeModel({ virtual_pricing_mode: 'unknown' as 'fixed' }),
        makeOptions()
      )
    ).toBeNull()
    expect(
      buildVirtualPriceView(null as unknown as PricingModel, makeOptions())
    ).toBeNull()
  })
})
