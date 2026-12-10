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
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { VirtualModelDistributionTooltip } from '../virtual-model-distribution-tooltip'

const DISTRIBUTION_URL = '/api/pricing/virtual-model-distribution'
const QUERY_KEY = ['virtual-model-distribution', 'virtual/demo', 24]

let client: QueryClient

// 一份最小且有业务含义的分布：第一个候选有流量，第二个候选被脱敏且窗口内没有请求。
function buildDistribution() {
  return {
    model_name: 'virtual/demo',
    virtual_model_id: 7,
    stats_level: 'virtual',
    hours: 24,
    candidates: [
      {
        order: 1,
        label: 'gpt-4o',
        request_count: 1200,
        success_rate: 0.985,
        avg_latency_ms: 1234,
        masked: false,
      },
      {
        order: 2,
        label: '候选 2',
        request_count: 0,
        success_rate: 0,
        avg_latency_ms: 0,
        masked: true,
      },
    ],
  }
}

// 构造一个形状与 axios 错误一致的拒绝原因，只有状态码与响应体，不带任何凭据。
function buildRequestError(status: number) {
  return Object.assign(new Error(`Request failed with status code ${status}`), {
    isAxiosError: true,
    response: { status, data: { success: false, message: 'not found' } },
  })
}

// 渲染 tooltip 面板；默认悬停的是全局虚拟模型 virtual/demo，窗口 24 小时。
function renderTooltip(modelName = 'virtual/demo', windowHours = 24) {
  return render(
    <QueryClientProvider client={client}>
      <VirtualModelDistributionTooltip
        modelName={modelName}
        windowHours={windowHours}
      />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
})

afterEach(() => {
  client.clear()
})

describe('virtual model distribution tooltip', () => {
  test('lists every candidate with requests, success rate and latency once the distribution loads', async () => {
    const getSpy = vi.spyOn(api, 'get').mockImplementation(async () => ({
      data: { success: true, data: buildDistribution() },
    }))

    renderTooltip()

    expect(await screen.findByRole('table')).toBeInTheDocument()
    expect(
      screen.getByRole('columnheader', { name: 'Matched candidates' })
    ).toBeInTheDocument()
    expect(
      screen.getByRole('columnheader', { name: 'Requests' })
    ).toBeInTheDocument()
    expect(
      screen.getByRole('columnheader', { name: 'Success rate' })
    ).toBeInTheDocument()
    expect(
      screen.getByRole('columnheader', { name: 'Latency' })
    ).toBeInTheDocument()
    // 表头一行加两个候选，共三行。
    expect(screen.getAllByRole('row')).toHaveLength(3)
    expect(screen.getByRole('cell', { name: 'gpt-4o' })).toBeInTheDocument()
    expect(screen.getByRole('cell', { name: '1,200' })).toBeInTheDocument()
    expect(screen.getByRole('cell', { name: '98.5%' })).toBeInTheDocument()
    expect(screen.getByRole('cell', { name: '1,234 ms' })).toBeInTheDocument()
    // 被脱敏的候选直接展示后端下发的占位名。
    expect(screen.getByRole('cell', { name: '候选 2' })).toBeInTheDocument()
    // 窗口内没有请求的候选不显示成功率与延迟，避免把 0% 与 0 毫秒误读成实测值。
    expect(screen.getAllByRole('cell', { name: '-' })).toHaveLength(2)
    expect(getSpy).toHaveBeenCalledWith(
      DISTRIBUTION_URL,
      expect.objectContaining({ params: { model: 'virtual/demo', hours: 24 } })
    )
  })

  test('requests without auth refresh or error toasts so a hover has no session side effects', async () => {
    const getSpy = vi.spyOn(api, 'get').mockImplementation(async () => ({
      data: { success: true, data: buildDistribution() },
    }))

    renderTooltip()
    await screen.findByRole('table')

    expect(getSpy).toHaveBeenCalledWith(
      DISTRIBUTION_URL,
      expect.objectContaining({
        skipAuthRefresh: true,
        skipErrorHandler: true,
      })
    )
  })

  test('renders nothing while the distribution request is still pending', async () => {
    let resolveRequest: ((value: unknown) => void) | undefined
    vi.spyOn(api, 'get').mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveRequest = resolve
        })
    )

    const { container } = renderTooltip()

    await waitFor(() => expect(api.get).toHaveBeenCalledTimes(1))
    expect(container).toBeEmptyDOMElement()

    // 请求返回后候选明细才出现，期间 tooltip 没有任何变化。
    resolveRequest?.({ data: { success: true, data: buildDistribution() } })
    expect(await screen.findByRole('table')).toBeInTheDocument()
  })

  test('renders nothing when the distribution endpoint answers 404', async () => {
    vi.spyOn(api, 'get').mockRejectedValue(buildRequestError(404))

    const { container } = renderTooltip()

    // 查询以「无分布」成功结束，而不是进入错误状态。
    await waitFor(() =>
      expect(client.getQueryState(QUERY_KEY)?.status).toBe('success')
    )
    expect(client.getQueryState(QUERY_KEY)?.data).toBeNull()
    expect(container).toBeEmptyDOMElement()
  })

  test('renders nothing when the distribution request fails with a server error', async () => {
    vi.spyOn(api, 'get').mockRejectedValue(buildRequestError(500))

    const { container } = renderTooltip()

    await waitFor(() =>
      expect(client.getQueryState(QUERY_KEY)?.status).toBe('success')
    )
    expect(container).toBeEmptyDOMElement()
  })

  test('renders nothing when the response reports a business failure without data', async () => {
    vi.spyOn(api, 'get').mockImplementation(async () => ({
      data: { success: false, message: 'not found' },
    }))

    const { container } = renderTooltip()

    await waitFor(() =>
      expect(client.getQueryState(QUERY_KEY)?.status).toBe('success')
    )
    expect(container).toBeEmptyDOMElement()
  })

  test('reuses the cached distribution when the same model is hovered again', async () => {
    const getSpy = vi.spyOn(api, 'get').mockImplementation(async () => ({
      data: { success: true, data: buildDistribution() },
    }))

    const first = renderTooltip()
    await screen.findByRole('table')
    first.unmount()

    renderTooltip()
    expect(await screen.findByRole('table')).toBeInTheDocument()
    // 第二次悬停直接命中缓存，不再发请求。
    expect(getSpy).toHaveBeenCalledTimes(1)
  })

  test('does not request when the hovered row has no model name', async () => {
    const getSpy = vi.spyOn(api, 'get').mockImplementation(async () => ({
      data: { success: true, data: buildDistribution() },
    }))

    const { container } = renderTooltip('   ')

    await waitFor(() => expect(container).toBeEmptyDOMElement())
    expect(getSpy).not.toHaveBeenCalled()
  })

  test('caps the requested window at 720 hours', async () => {
    const getSpy = vi.spyOn(api, 'get').mockImplementation(async () => ({
      data: { success: true, data: buildDistribution() },
    }))

    renderTooltip('virtual/demo', 24 * 365)
    await screen.findByRole('table')

    expect(getSpy).toHaveBeenCalledWith(
      DISTRIBUTION_URL,
      expect.objectContaining({ params: { model: 'virtual/demo', hours: 720 } })
    )
  })

  test('falls back to a placeholder label when the backend omits the candidate label', async () => {
    vi.spyOn(api, 'get').mockImplementation(async () => ({
      data: {
        success: true,
        data: {
          ...buildDistribution(),
          candidates: [
            {
              order: 2,
              label: '',
              request_count: 3,
              success_rate: 0.5,
              avg_latency_ms: 100,
              masked: true,
            },
          ],
        },
      },
    }))

    renderTooltip()

    expect(
      await screen.findByRole('cell', { name: 'Candidates 2' })
    ).toBeInTheDocument()
  })
})
