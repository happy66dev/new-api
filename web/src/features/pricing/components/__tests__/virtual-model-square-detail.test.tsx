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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { useAuthStore } from '@/stores/auth-store'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import {
  getGlobalVirtualModelSquareDetail,
  importGlobalVirtualModelFromSquare,
} from '../../api'
import type {
  GlobalVirtualModelSquareCandidate,
  GlobalVirtualModelSquareDetail,
  PricingModel,
  VirtualModelFixedPrices,
} from '../../types'
import { GlobalVirtualModelSquareDetail as SquareDetail } from '../virtual-model-square-detail'

// 模拟详情与导入接口，避免真实网络请求，聚焦详情卡片自身的展示与交互喵。
vi.mock('../../api', () => ({
  getGlobalVirtualModelSquareDetail: vi.fn(),
  importGlobalVirtualModelFromSquare: vi.fn(),
}))

const mockedGetDetail = vi.mocked(getGlobalVirtualModelSquareDetail)
const mockedImport = vi.mocked(importGlobalVirtualModelFromSquare)

// 未来一小时的 Unix 秒，用作仍然生效的手动冻结到期时间喵。
const FUTURE_TIMESTAMP = Math.floor(Date.now() / 1000) + 3600

// makeCandidate 构造最小候选，各用例只覆盖自己关心的字段喵。
function makeCandidate(
  overrides: Partial<GlobalVirtualModelSquareCandidate> = {}
): GlobalVirtualModelSquareCandidate {
  return {
    order: 1,
    candidate_id: 11,
    source_type: 'internal',
    label: 'gpt-4o',
    group_name: 'default',
    enabled: true,
    hittable: true,
    importable: true,
    masked: false,
    price: {
      billable: true,
      use_price: false,
      per_token_input_price: 2,
      per_call_price: 0,
    },
    status: {
      availability: 0.95,
      avg_latency_ms: 1200,
      avg_ttft_ms: 300,
      request_count: 1200,
      last_success: true,
      last_error: '',
    },
    freeze: {
      manual_frozen_until: 0,
      auto_frozen_until: 0,
      last_failure_class: '',
    },
    failure_count: { consecutive_fails: 0, rule_failure_counts: {} },
    failure_rules: [],
    ...overrides,
  }
}

// makeDetail 构造最小详情响应喵。
function makeDetail(
  overrides: Partial<GlobalVirtualModelSquareDetail> = {}
): GlobalVirtualModelSquareDetail {
  return {
    virtual_model_id: 7,
    model_name: 'virtual/demo',
    display_name: 'Demo alias',
    description: 'A demo virtual model',
    icon: '',
    pricing_mode: 'candidate',
    importable: true,
    stats_level: 'virtual',
    square_groups: ['default', 'vip'],
    user_rpm_limit: 0,
    model_rpm_limit: 0,
    candidates: [makeCandidate()],
    ...overrides,
  }
}

// makeModel 构造模型广场里的虚拟模型条目喵。
function makeModel(overrides: Partial<PricingModel> = {}): PricingModel {
  return {
    id: 1,
    model_name: 'virtual/demo',
    quota_type: 0,
    model_ratio: 1,
    completion_ratio: 1,
    enable_groups: ['default', 'vip'],
    owner_by: 'virtual',
    virtual_model_id: 7,
    virtual_pricing_mode: 'candidate',
    virtual_price_range: {
      has_per_token: true,
      per_token_min: 1,
      per_token_max: 3,
      has_per_call: false,
      per_call_min: 0,
      per_call_max: 0,
      free_candidate_count: 1,
    },
    ...overrides,
  }
}

// fixedPrices 构造一组独立定价金额，缺省项按零处理喵。
function fixedPrices(
  overrides: Partial<VirtualModelFixedPrices> = {}
): VirtualModelFixedPrices {
  return {
    input_price: 0,
    output_price: 0,
    cache_read_price: 0,
    cache_write_price: 0,
    per_call_price: 0,
    ...overrides,
  }
}

// makeAxiosError 构造带响应体的 axios 风格错误，模拟后端按错误码拒绝导入喵。
function makeAxiosError(
  status: number,
  data: Record<string, unknown>
): Error & { response: { status: number; data: Record<string, unknown> } } {
  const error = new Error('Request failed') as Error & {
    isAxiosError: boolean
    code: string
    response: { status: number; data: Record<string, unknown> }
  }
  error.isAxiosError = true
  error.code = 'ERR_BAD_REQUEST'
  error.response = { status, data }
  return error
}

// renderDetail 用全新 QueryClient 包裹渲染详情，避免跨用例共享查询缓存喵。
function renderDetail(model: PricingModel = makeModel()) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  const wrapper = (props: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{props.children}</QueryClientProvider>
  )
  return render(
    <SquareDetail
      model={model}
      priceRate={1}
      usdExchangeRate={1}
      tokenUnit='M'
      showRechargePrice={false}
    />,
    { wrapper }
  )
}

// blockOf 通过区块标题定位候选卡片里的信息区块，避免同一数值在多个区块出现时断言歧义喵。
function blockOf(article: HTMLElement, title: string) {
  const heading = within(article).getByText(title)
  return within(heading.parentElement as HTMLElement)
}

// openImportDialog 点击导入入口并等待对话框出现喵。
async function openImportDialog(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole('button', { name: 'Import' }))
  return screen.findByRole('dialog')
}

beforeEach(() => {
  mockedGetDetail.mockReset()
  mockedImport.mockReset()
  // 默认以已登录的普通用户查看详情喵。
  useAuthStore.getState().auth.setUser({ id: 1, username: 'viewer', role: 1 })
  // 价格断言固定用美元标价，避免受站点币种配置影响喵。
  useSystemConfigStore.getState().setConfig({
    currency: { ...DEFAULT_CURRENCY_CONFIG, quotaDisplayType: 'USD' },
  })
})

afterEach(() => {
  useAuthStore.getState().auth.reset()
  useSystemConfigStore
    .getState()
    .setConfig({ currency: { ...DEFAULT_CURRENCY_CONFIG } })
})

describe('GlobalVirtualModelSquareDetail candidates', () => {
  it('splits candidates into hittable and unhittable groups with neutral reasons', async () => {
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({
        candidates: [
          makeCandidate(),
          makeCandidate({
            order: 2,
            candidate_id: 12,
            source_type: 'custom',
            label: '候选 2',
            group_name: '',
            hittable: false,
            unhittable_reason: 'manual_freeze',
          }),
        ],
      }),
    })
    renderDetail()

    const hittableArticle = await screen.findByRole('article', {
      name: 'Candidate 1',
    })
    const unhittableArticle = screen.getByRole('article', {
      name: 'Candidate 2',
    })
    // 两类候选分属不同分组并各自带数量喵。
    expect(screen.getByText('Candidates that can be matched')).toBeVisible()
    expect(screen.getByText('Candidates that cannot be matched')).toBeVisible()
    // 可以命中的候选展示真实模型名、来源与分组喵。
    expect(within(hittableArticle).getByText('gpt-4o')).toBeVisible()
    expect(within(hittableArticle).getByText('Internal model')).toBeVisible()
    expect(within(hittableArticle).getByText('default')).toBeVisible()
    expect(within(hittableArticle).getByText('Can be matched')).toBeVisible()
    // 无法命中的候选给出中性原因，后端占位名换成本地化文案喵。
    expect(within(unhittableArticle).getByText('Candidate 2')).toBeVisible()
    expect(within(unhittableArticle).getByText('Custom upstream')).toBeVisible()
    expect(
      within(unhittableArticle).getByText('Cannot be matched')
    ).toBeVisible()
    expect(
      within(unhittableArticle).getByText(
        'Currently unavailable: Manually frozen'
      )
    ).toBeVisible()
  })

  it('shows price, status, freeze, failure counts and failure rules for each candidate', async () => {
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({
        candidates: [
          makeCandidate(),
          makeCandidate({
            order: 2,
            candidate_id: 12,
            source_type: 'custom',
            label: 'claude-custom',
            group_name: '',
            hittable: false,
            unhittable_reason: 'auto_freeze',
            price: {
              billable: false,
              use_price: false,
              per_token_input_price: 0,
              per_call_price: 0,
            },
            status: {
              availability: 0.5,
              avg_latency_ms: 0,
              avg_ttft_ms: 0,
              request_count: 4,
              last_success: false,
              last_error: 'timeout',
            },
            freeze: {
              manual_frozen_until: 0,
              auto_frozen_until: FUTURE_TIMESTAMP,
              last_failure_class: 'timeout',
            },
            failure_count: {
              consecutive_fails: 2,
              rule_failure_counts: { '2': 3, '1': 1 },
            },
            failure_rules: [
              {
                rule_order: 1,
                http_status: 429,
                http_status_max: 0,
                error_class: '',
                action: 'retry',
                freeze_seconds: 0,
                consecutive_failure_threshold: 0,
              },
              {
                rule_order: 2,
                http_status: 500,
                http_status_max: 524,
                error_class: '',
                action: 'freeze',
                freeze_seconds: 60,
                consecutive_failure_threshold: 3,
              },
            ],
          }),
        ],
      }),
    })
    renderDetail()

    const hittableArticle = await screen.findByRole('article', {
      name: 'Candidate 1',
    })
    const unhittableArticle = screen.getByRole('article', {
      name: 'Candidate 2',
    })

    // 候选价格：内部候选展示按量输入价，自定义候选不计费喵。
    expect(within(hittableArticle).getByText('Candidate price')).toBeVisible()
    expect(within(hittableArticle).getByText('$2 / 1M')).toBeVisible()
    expect(within(unhittableArticle).getByText('Not billed')).toBeVisible()

    // 候选实况：成功率、平均延迟、请求数与最近一次结果喵。
    expect(within(hittableArticle).getByText('Success rate')).toBeVisible()
    expect(within(hittableArticle).getByText('95.0%')).toBeVisible()
    expect(within(hittableArticle).getByText('1.20s')).toBeVisible()
    expect(within(hittableArticle).getByText(/1[,.\s]?200/)).toBeVisible()
    expect(within(hittableArticle).getByText('Succeeded')).toBeVisible()
    expect(
      within(unhittableArticle).getByText('Failed · Timeout')
    ).toBeVisible()

    // 候选冻结：未冻结与冻结至某时，最近失败分类按语言展示喵。
    expect(within(hittableArticle).getByText('Manual freeze')).toBeVisible()
    expect(within(hittableArticle).getAllByText('Not frozen')).toHaveLength(2)
    expect(within(hittableArticle).getByText('None')).toBeVisible()
    expect(within(unhittableArticle).getByText(/^Frozen until /)).toBeVisible()
    expect(
      within(unhittableArticle).getByText(
        'Currently unavailable: Automatically frozen'
      )
    ).toBeVisible()

    // 候选失败次数：候选级连续失败次数与各规则的连续失败次数喵。
    const failureCountBlock = blockOf(
      unhittableArticle,
      'Candidate failure count'
    )
    expect(failureCountBlock.getByText('Consecutive failures')).toBeVisible()
    expect(failureCountBlock.getByText('2')).toBeVisible()
    expect(failureCountBlock.getByText('Rule 1')).toBeVisible()
    expect(failureCountBlock.getByText('Rule 2')).toBeVisible()
    expect(failureCountBlock.getByText('1')).toBeVisible()
    expect(failureCountBlock.getByText('3')).toBeVisible()

    // 候选失败规则：状态码区间、动作、冻结秒数与连续失败阈值逐条展示喵。
    expect(within(hittableArticle).getByText('No failure rules')).toBeVisible()
    const rulesTable = within(unhittableArticle).getByRole('table')
    const ruleRows = within(rulesTable).getAllByRole('row')
    expect(within(rulesTable).getByText('Status code')).toBeVisible()
    expect(
      within(rulesTable).getByText('Rule consecutive failure threshold')
    ).toBeVisible()
    expect(within(ruleRows[1]).getByText('429')).toBeVisible()
    expect(
      within(ruleRows[1]).getByText('Retry current candidate')
    ).toBeVisible()
    // 未配置的错误分类、冻结秒数与阈值显示「无」而不是空白喵。
    expect(within(ruleRows[1]).getAllByText('None')).toHaveLength(3)
    // 断言规则 2 的状态码区间喵。
    expect(within(ruleRows[2]).getByText('500–524')).toBeVisible()
    expect(within(ruleRows[2]).getByText('Freeze candidate')).toBeVisible()
    expect(within(ruleRows[2]).getByText('60')).toBeVisible()
    expect(within(ruleRows[2]).getByText('3')).toBeVisible()
  })

  it('shows a neutral hint instead of blank blocks for masked candidates', async () => {
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({
        candidates: [
          makeCandidate({
            order: 3,
            candidate_id: 13,
            label: '候选 3',
            group_name: '',
            masked: true,
            price: null,
            status: null,
            freeze: null,
            failure_count: null,
            failure_rules: null,
          }),
        ],
      }),
    })
    renderDetail()

    const maskedArticle = await screen.findByRole('article', {
      name: 'Candidate 3',
    })
    // 五个信息区块加卡片顶部提示共六处中性提示，没有任何空白区块喵。
    expect(
      within(maskedArticle).getAllByText('Some information is hidden')
    ).toHaveLength(6)
    expect(within(maskedArticle).getByText('Candidate 3')).toBeVisible()
    expect(within(maskedArticle).queryByText('No data')).not.toBeInTheDocument()
  })

  it('shows a neutral placeholder for unavailable elements of unmasked candidates', async () => {
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({
        candidates: [makeCandidate({ status: null, failure_rules: null })],
      }),
    })
    renderDetail()

    const article = await screen.findByRole('article', { name: 'Candidate 1' })
    // 未被脱敏但后端未下发的元素显示暂无数据而不是空白喵。
    expect(within(article).getAllByText('No data')).toHaveLength(2)
    expect(
      within(article).queryByText('Some information is hidden')
    ).not.toBeInTheDocument()
  })

  it('shows the configured reasoning effort of a candidate', async () => {
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({
        candidates: [
          makeCandidate({
            reasoning_effort: 'high',
            reasoning_effort_masked: false,
          }),
        ],
      }),
    })
    renderDetail()

    const article = await screen.findByRole('article', { name: 'Candidate 1' })
    // 已设置推理强度的候选展示等级文案，而不是覆盖提示喵。
    const reasoningBlock = blockOf(article, 'Candidate reasoning effort')
    expect(reasoningBlock.getByText('Reasoning effort')).toBeVisible()
    expect(reasoningBlock.getByText('High')).toBeVisible()
    expect(reasoningBlock.queryByText('Do not override')).toBeNull()
    expect(reasoningBlock.queryByText('Hidden')).toBeNull()
  })

  it('shows that a candidate does not override the reasoning effort', async () => {
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({
        candidates: [
          makeCandidate({
            reasoning_effort: '',
            reasoning_effort_masked: false,
          }),
        ],
      }),
    })
    renderDetail()

    const article = await screen.findByRole('article', { name: 'Candidate 1' })
    // 未设置推理强度时明确提示不覆盖调用方请求喵。
    expect(
      blockOf(article, 'Candidate reasoning effort').getByText('Do not override')
    ).toBeVisible()
  })

  it('hides the reasoning effort of a masked candidate', async () => {
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({
        candidates: [
          makeCandidate({
            // 脱敏时后端下发空串，前端只展示隐藏提示，不暴露等级喵。
            reasoning_effort: '',
            reasoning_effort_masked: true,
          }),
        ],
      }),
    })
    renderDetail()

    const article = await screen.findByRole('article', { name: 'Candidate 1' })
    const reasoningBlock = blockOf(article, 'Candidate reasoning effort')
    expect(reasoningBlock.getByText('Hidden')).toBeVisible()
    expect(reasoningBlock.queryByText('Do not override')).toBeNull()
  })
})

describe('GlobalVirtualModelSquareDetail rate limits', () => {
  it('shows the per-user and model RPM limits', async () => {
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({ user_rpm_limit: 20, model_rpm_limit: 600 }),
    })
    renderDetail()

    await screen.findByRole('article', { name: 'Candidate 1' })
    // 两项上限分别展示，单位统一为每分钟请求数喵。
    expect(screen.getByText('Per-user RPM limit')).toBeVisible()
    expect(screen.getByText('20 requests/min')).toBeVisible()
    expect(screen.getByText('Model RPM limit')).toBeVisible()
    expect(screen.getByText('600 requests/min')).toBeVisible()
    expect(screen.queryByText('Unlimited')).not.toBeInTheDocument()
  })

  it('shows unlimited when both RPM limits are zero', async () => {
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({ user_rpm_limit: 0, model_rpm_limit: 0 }),
    })
    renderDetail()

    await screen.findByRole('article', { name: 'Candidate 1' })
    // 零表示不限，两项都显示不限而不– 0喵。
    expect(screen.getAllByText('Unlimited')).toHaveLength(2)
    expect(screen.queryByText('0 requests/min')).not.toBeInTheDocument()
  })

  it('treats missing RPM limits from an older backend as unlimited', async () => {
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({
        // 喵~防御：后端尚未上线该字段时按不限处理，避免渲染出空白–NaN喵。
        user_rpm_limit: undefined as unknown as number,
        model_rpm_limit: undefined as unknown as number,
      }),
    })
    renderDetail()

    await screen.findByRole('article', { name: 'Candidate 1' })
    expect(screen.getAllByText('Unlimited')).toHaveLength(2)
  })
})

describe('GlobalVirtualModelSquareDetail pricing', () => {
  it('shows the candidate price range, pricing mode and registration groups', async () => {
    mockedGetDetail.mockResolvedValue({ success: true, data: makeDetail() })
    renderDetail()

    await screen.findByRole('article', { name: 'Candidate 1' })
    expect(screen.getByText('Candidate pricing')).toBeVisible()
    expect(screen.getByText('$1 – $3')).toBeVisible()
    expect(screen.getByText('1 candidate(s) not billed')).toBeVisible()
    // 注册地分组单独成块，候选卡片里的分组不会混进来喵。
    const registrationGroups = within(
      screen.getByText('Registration groups').parentElement as HTMLElement
    )
    expect(registrationGroups.getByText('default')).toBeVisible()
    expect(registrationGroups.getByText('vip')).toBeVisible()
  })

  it('shows billed fixed prices from the detail as the actual charge', async () => {
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({
        pricing_mode: 'fixed',
        fixed_prices: fixedPrices({ input_price: 2, output_price: 8 }),
        // 实扣价 = 管理员填写金额× 调用者分组倍率 1.5 喵。
        fixed_prices_billed: fixedPrices({ input_price: 3, output_price: 12 }),
      }),
    })
    renderDetail(
      makeModel({
        virtual_pricing_mode: 'fixed',
        virtual_price_range: undefined,
        virtual_fixed_prices: fixedPrices({ input_price: 2, output_price: 8 }),
      })
    )

    await screen.findByRole('article', { name: 'Candidate 1' })
    expect(screen.getByText('Fixed pricing')).toBeVisible()
    // 展示的是实际会被扣的价，原始金额不再出现，避免用户误以为会被扣原始金额喵。
    expect(screen.getByText('$3')).toBeVisible()
    expect(screen.getByText('$12')).toBeVisible()
    expect(screen.queryByText('$8')).not.toBeInTheDocument()
    expect(screen.getByText('Listed price × your group ratio')).toBeVisible()
    expect(
      screen.queryByText('Final price is multiplied by your group ratio')
    ).not.toBeInTheDocument()
    expect(
      screen.getByText(
        'Requests are billed at the fixed price above, not at the candidate price.'
      )
    ).toBeVisible()
  })

  it('falls back to listed fixed prices with the multiplier note when billed prices are null', async () => {
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({
        pricing_mode: 'fixed',
        fixed_prices: fixedPrices({ input_price: 2, output_price: 8 }),
        // 调用者分组未配置倍率时后端不下发实扣价喵。
        fixed_prices_billed: null,
      }),
    })
    renderDetail(
      makeModel({
        virtual_pricing_mode: 'fixed',
        virtual_price_range: undefined,
        virtual_fixed_prices: fixedPrices({ input_price: 2, output_price: 8 }),
        virtual_fixed_prices_billed: null,
      })
    )

    await screen.findByRole('article', { name: 'Candidate 1' })
    // 回退展示原始金额并保留倍率说明喵。
    expect(screen.getByText('$2')).toBeVisible()
    expect(screen.getByText('$8')).toBeVisible()
    expect(
      screen.getByText('Final price is multiplied by your group ratio')
    ).toBeVisible()
    expect(
      screen.queryByText('Listed price × your group ratio')
    ).not.toBeInTheDocument()
  })

  it('falls back to the list entry billed prices when the detail omits the field', async () => {
    // 详情接口没下发实扣价字段时沿用列表条目自带的实扣价喵。
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({
        pricing_mode: 'fixed',
        fixed_prices: fixedPrices({ input_price: 2, output_price: 8 }),
      }),
    })
    renderDetail(
      makeModel({
        virtual_pricing_mode: 'fixed',
        virtual_price_range: undefined,
        virtual_fixed_prices: fixedPrices({ input_price: 2, output_price: 8 }),
        virtual_fixed_prices_billed: fixedPrices({
          input_price: 3,
          output_price: 12,
        }),
      })
    )

    await screen.findByRole('article', { name: 'Candidate 1' })
    expect(screen.getByText('$3')).toBeVisible()
    expect(screen.getByText('$12')).toBeVisible()
    expect(screen.getByText('Listed price × your group ratio')).toBeVisible()
  })

  it('prefers the detail billed prices over the list entry', async () => {
    // 详情接口的金额比列表缓存更新，冲突时以详情为准喵。
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({
        pricing_mode: 'fixed',
        fixed_prices: fixedPrices({ input_price: 2, output_price: 8 }),
        fixed_prices_billed: fixedPrices({ input_price: 4, output_price: 16 }),
      }),
    })
    renderDetail(
      makeModel({
        virtual_pricing_mode: 'fixed',
        virtual_price_range: undefined,
        virtual_fixed_prices: fixedPrices({ input_price: 2, output_price: 8 }),
        virtual_fixed_prices_billed: fixedPrices({
          input_price: 3,
          output_price: 12,
        }),
      })
    )

    await screen.findByRole('article', { name: 'Candidate 1' })
    expect(screen.getByText('$4')).toBeVisible()
    expect(screen.getByText('$16')).toBeVisible()
    expect(screen.queryByText('$3')).not.toBeInTheDocument()
    expect(screen.queryByText('$12')).not.toBeInTheDocument()
  })

  it('treats a null billed price in the detail as authoritative over the list entry', async () => {
    // 详情明确表示没有实扣价时，即使列表缓存里有实扣价也回退展示原始金额喵。
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({
        pricing_mode: 'fixed',
        fixed_prices: fixedPrices({ input_price: 2, output_price: 8 }),
        fixed_prices_billed: null,
      }),
    })
    renderDetail(
      makeModel({
        virtual_pricing_mode: 'fixed',
        virtual_price_range: undefined,
        virtual_fixed_prices: fixedPrices({ input_price: 2, output_price: 8 }),
        virtual_fixed_prices_billed: fixedPrices({
          input_price: 3,
          output_price: 12,
        }),
      })
    )

    await screen.findByRole('article', { name: 'Candidate 1' })
    expect(screen.getByText('$2')).toBeVisible()
    expect(screen.getByText('$8')).toBeVisible()
    expect(
      screen.getByText('Final price is multiplied by your group ratio')
    ).toBeVisible()
    expect(
      screen.queryByText('Listed price × your group ratio')
    ).not.toBeInTheDocument()
  })
})

describe('GlobalVirtualModelSquareDetail import entry', () => {
  it('hides the import entry when the model does not allow import', async () => {
    mockedGetDetail.mockResolvedValue({
      success: true,
      data: makeDetail({ importable: false }),
    })
    renderDetail()

    await screen.findByRole('article', { name: 'Candidate 1' })
    // 模型级导入开关关闭时不显示导入入口喵。
    expect(
      screen.queryByRole('button', { name: 'Import' })
    ).not.toBeInTheDocument()
  })

  it('imports the model and reports imported and skipped candidates', async () => {
    const user = userEvent.setup()
    mockedGetDetail.mockResolvedValue({ success: true, data: makeDetail() })
    mockedImport.mockResolvedValue({
      success: true,
      data: {
        imported_candidate_count: 2,
        skipped_candidates: [
          {
            order: 3,
            source: 'custom',
            reason: 'custom_candidate_dropped',
            message: '自定义上游候选不随导入复制',
          },
        ],
      },
    })
    renderDetail()

    const dialog = await openImportDialog(user)
    expect(within(dialog).getByText('Import virtual model')).toBeVisible()
    // 显示名默认沿用全局模型的展示名称，用户只需要填写模型标识喵。
    const displayNameInput = within(dialog).getByRole('textbox', {
      name: /^Display name/,
    })
    expect(displayNameInput).toHaveValue('Demo alias')
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Model ID/ }),
      'My-Copy'
    )
    // 最终调用名预览使用规范化后的标识喵。
    expect(within(dialog).getByText(/virtual\/my-copy/)).toBeVisible()
    await user.click(
      within(dialog).getByRole('button', { name: 'Confirm import' })
    )

    // 请求体使用规范化后的标识与去空白后的显示名喵。
    await waitFor(() => {
      expect(mockedImport).toHaveBeenCalledWith(7, {
        normalized_name: 'my-copy',
        display_name: 'Demo alias',
      })
    })
    // 成功后展示导入数量、默认停用说明与被跳过候选及原因喵。
    expect(
      await within(dialog).findByText('Imported 2 candidate(s)')
    ).toBeVisible()
    expect(
      within(dialog).getByText(
        'The imported model is disabled by default. Review and enable it in Virtual Models.'
      )
    ).toBeVisible()
    expect(within(dialog).getByText('Skipped candidates')).toBeVisible()
    expect(within(dialog).getByText('Candidate 3')).toBeVisible()
    expect(
      within(dialog).getByText(
        'Custom upstream candidates are not copied during import'
      )
    ).toBeVisible()
    // 成功后只保留关闭按钮，不再允许重复提交喵。
    expect(
      within(dialog).queryByRole('button', { name: 'Confirm import' })
    ).not.toBeInTheDocument()
  })

  it('rejects an invalid model ID before sending the request', async () => {
    const user = userEvent.setup()
    mockedGetDetail.mockResolvedValue({ success: true, data: makeDetail() })
    renderDetail()

    const dialog = await openImportDialog(user)
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Model ID/ }),
      'bad name'
    )
    // 标识含空格时给出中性提示并禁用提交，不会发出注定失败的请求喵。
    expect(
      within(dialog).getByText(
        'Model ID can only contain ASCII letters, digits, hyphens and underscores (up to 96 characters)'
      )
    ).toBeVisible()
    expect(
      within(dialog).getByRole('button', { name: 'Confirm import' })
    ).toBeDisabled()
    expect(mockedImport).not.toHaveBeenCalled()
  })

  it.each([
    {
      title: 'shows a neutral message when import is disabled',
      status: 403,
      code: 'virtual_model_import_disabled',
      message: '该虚拟模型不允许导入',
      expected: 'This virtual model does not allow import',
      skipped: undefined,
    },
    {
      title: 'explains skipped candidates when nothing is importable',
      status: 400,
      code: 'virtual_model_import_nothing_importable',
      message: '该虚拟模型没有可导入的候选',
      expected:
        'This virtual model has no candidates available to your account',
      skipped: [
        {
          order: 2,
          source: 'internal',
          reason: 'candidate_not_importable',
          message: '该候选不允许导入',
        },
      ],
    },
    {
      title: 'shows a neutral message for a name conflict',
      status: 409,
      code: 'virtual_model_name_conflict',
      message: '该虚拟模型名称已被使用，请更换名称',
      expected: 'That model name is already taken. Please choose another one.',
      skipped: undefined,
    },
  ])('$title', async ({ status, code, message, expected, skipped }) => {
    const user = userEvent.setup()
    mockedGetDetail.mockResolvedValue({ success: true, data: makeDetail() })
    mockedImport.mockRejectedValue(
      makeAxiosError(status, {
        success: false,
        code,
        message,
        ...(skipped ? { skipped_candidates: skipped } : {}),
      })
    )
    renderDetail()

    const dialog = await openImportDialog(user)
    await user.type(
      within(dialog).getByRole('textbox', { name: /^Model ID/ }),
      'my-copy'
    )
    await user.click(
      within(dialog).getByRole('button', { name: 'Confirm import' })
    )

    // 错误码被翻译成中性文案，不会把后端中文提示或 axios 错误码直接抛给用户喵。
    expect(await within(dialog).findByText(expected)).toBeVisible()
    expect(within(dialog).queryByText(message)).not.toBeInTheDocument()
    expect(
      within(dialog).queryByText('Imported 2 candidate(s)')
    ).not.toBeInTheDocument()
    if (skipped) {
      // 没有可导入候选时附带跳过清单，便于用户定位原因喵。
      expect(within(dialog).getByText('Skipped candidates')).toBeVisible()
      expect(
        within(dialog).getByText('This candidate does not allow import')
      ).toBeVisible()
    }
  })
})

describe('GlobalVirtualModelSquareDetail loading states', () => {
  it('asks anonymous viewers to sign in without requesting details', () => {
    useAuthStore.getState().auth.setUser(null)
    renderDetail()

    // 未登录时不发请求，避免匿名访问被重定向到登录页喵。
    expect(screen.getByText('Sign in to view candidate details')).toBeVisible()
    expect(mockedGetDetail).not.toHaveBeenCalled()
  })

  it('does not request details when the entry has no model id', () => {
    renderDetail(makeModel({ virtual_model_id: undefined }))

    // 喵~防御：缺少模型编号时给出中性提示而不是发无效请求喵。
    expect(screen.getByText('This model is no longer available.')).toBeVisible()
    expect(mockedGetDetail).not.toHaveBeenCalled()
  })

  it('shows an error state with retry when loading details fails', async () => {
    const user = userEvent.setup()
    mockedGetDetail.mockRejectedValueOnce(new Error('network down'))
    mockedGetDetail.mockResolvedValueOnce({ success: true, data: makeDetail() })
    renderDetail()

    expect(
      await screen.findByText('Unable to load candidate details.')
    ).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Retry' }))
    // 重试成功后展示候选详情喵。
    expect(
      await screen.findByRole('article', { name: 'Candidate 1' })
    ).toBeVisible()
    expect(mockedGetDetail).toHaveBeenCalledTimes(2)
  })

  it('treats a business failure response as an error state', async () => {
    mockedGetDetail.mockResolvedValue({
      success: false,
      message: '虚拟模型不存在',
      data: null as unknown as GlobalVirtualModelSquareDetail,
    })
    renderDetail()

    expect(
      await screen.findByText('Unable to load candidate details.')
    ).toBeVisible()
  })
})
