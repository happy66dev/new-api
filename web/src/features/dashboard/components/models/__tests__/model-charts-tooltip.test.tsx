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
import { render, screen, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import type { ModelAnalyticsChartTab, QuotaDataItem } from '../../../types'
import { ModelCharts } from '../model-charts'

const DISTRIBUTION_URL = '/api/pricing/virtual-model-distribution'

// 被测组件传给图表的 tooltip 配置形状；图表库本身无法在 jsdom 里渲染，这里只读取这一小部分。
type MockChartSpec = {
  data?: Array<{ values?: Array<Record<string, unknown>> }>
  tooltip?: {
    reserveDefaultTooltip?: boolean
    tooltipRender?: (
      tooltipElement: HTMLElement,
      actualTooltip: unknown,
      params: { datum?: unknown }
    ) => ReactNode
  }
}

// 记录图表最后一次收到的配置，用来断言原生 tooltip 是否被保留。
let capturedSpec: MockChartSpec | undefined

// 图表库依赖 canvas，无法在 jsdom 里渲染：这里只保留「悬停第一条数据时渲染 tooltip 追加内容」这一件事。
vi.mock('@visactor/react-vchart', () => ({
  VChart: (props: { spec: MockChartSpec }) => {
    capturedSpec = props.spec
    const hoveredDatum = props.spec.data?.[0]?.values?.[0]
    const tooltipRender = props.spec.tooltip?.tooltipRender
    // 图表没有数据或没有追加渲染函数时不渲染任何内容。
    if (!tooltipRender || !hoveredDatum) return null
    return (
      <div data-testid='chart-tooltip'>
        {tooltipRender(
          document.createElement('div'),
          {},
          { datum: hoveredDatum }
        )}
      </div>
    )
  },
}))

// 主题管理器只负责切换图表主题，测试里不需要真实实现。
vi.mock('@visactor/vchart', () => ({
  ThemeManager: { setCurrentTheme: () => undefined },
}))

let client: QueryClient

// 折线图数据：单个全局虚拟模型在当前小时的一次调用。
const quotaData: QuotaDataItem[] = [
  {
    model_name: 'virtual/demo',
    created_at: Math.floor(Date.now() / 1000),
    count: 5,
    quota: 100,
    token_used: 10,
  },
]

// 悬停时接口返回的候选分布。
function buildDistribution() {
  return {
    model_name: 'virtual/demo',
    virtual_model_id: 7,
    stats_level: 'virtual',
    hours: 72,
    candidates: [
      {
        order: 1,
        label: 'gpt-4o',
        request_count: 1200,
        success_rate: 0.985,
        avg_latency_ms: 1234,
        masked: false,
      },
    ],
  }
}

function renderCharts(defaultChartTab: ModelAnalyticsChartTab = 'trend') {
  return render(
    <QueryClientProvider client={client}>
      <ModelCharts
        data={quotaData}
        defaultChartTab={defaultChartTab}
        windowHours={72}
      />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  capturedSpec = undefined
  client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
})

afterEach(() => {
  client.clear()
})

describe('model charts tooltip', () => {
  test('appends the candidate distribution for the hovered model on the call trend chart', async () => {
    const getSpy = vi.spyOn(api, 'get').mockImplementation(async () => ({
      data: { success: true, data: buildDistribution() },
    }))

    renderCharts()

    expect(await screen.findByRole('table')).toBeInTheDocument()
    expect(screen.getByRole('cell', { name: 'gpt-4o' })).toBeInTheDocument()
    // 请求使用图表行上的模型名与看板当前的时间窗口。
    expect(getSpy).toHaveBeenCalledWith(
      DISTRIBUTION_URL,
      expect.objectContaining({
        params: { model: 'virtual/demo', hours: 72 },
      })
    )
    // 原生 tooltip 的标题与各行必须保留，候选分布只是追加内容。
    expect(capturedSpec?.tooltip?.reserveDefaultTooltip).toBe(true)
  })

  test('keeps the tooltip unchanged when the distribution endpoint answers 404', async () => {
    vi.spyOn(api, 'get').mockRejectedValue(
      Object.assign(new Error('Request failed with status code 404'), {
        isAxiosError: true,
        response: { status: 404, data: { success: false } },
      })
    )

    renderCharts()

    // 查询以「无分布」成功结束，tooltip 里没有任何追加内容。
    await waitFor(() =>
      expect(
        client.getQueryState(['virtual-model-distribution', 'virtual/demo', 72])
          ?.status
      ).toBe('success')
    )
    expect(screen.getByTestId('chart-tooltip')).toBeEmptyDOMElement()
  })

  test('does not request a distribution on the call count ranking chart', async () => {
    const getSpy = vi.spyOn(api, 'get').mockImplementation(async () => ({
      data: { success: true, data: buildDistribution() },
    }))

    renderCharts('top')

    await waitFor(() => expect(capturedSpec).toBeDefined())
    expect(capturedSpec?.tooltip?.tooltipRender).toBeUndefined()
    expect(getSpy).not.toHaveBeenCalled()
  })
})
