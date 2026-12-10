/*
  Copyright (C) 2023-2026 QuantumNous

  This program is free software: you can redistribute it and/or modify
  it under the terms of the GNU Affero General Public License as published by
  the Free Software Foundation, either version 3 of the License, or
  (at your option) any later version.
*/
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { VirtualModels } from '../index'

// jsdom 无 canvas 与 vchart 运行时，mock 图表组件与主题钩子避免加载失败喵。
vi.mock('@visactor/react-vchart', () => ({ VChart: () => null }))
vi.mock('@/lib/use-chart-theme', () => ({
  useChartTheme: () => ({ resolvedTheme: 'light', themeReady: true }),
}))

// 列表与状态接口按范围返回固定夹具，测试只关注范围切换与入口显隐喵。
vi.mock('@/features/virtual-models/api', async (importOriginal) => {
  const actual =
    await importOriginal<typeof import('@/features/virtual-models/api')>()
  return {
    ...actual,
    getVirtualModels: vi.fn(async () => ({
      success: true,
      data: [
        {
          id: 7,
          normalized_name: 'research-route',
          display_name: 'Research Route',
          enabled: true,
          loop_enabled: false,
          total_timeout_seconds: 120,
          max_loop_rounds: 1,
          fake_stream_enabled: false,
          stream_cut_action: '',
          stream_cut_retries: 0,
          version: 1,
          candidates: [],
          binding_token_ids: [],
          global_failure_rules: [],
        },
      ],
    })),
    getGlobalVirtualModels: vi.fn(async () => ({
      success: true,
      data: [
        {
          id: 9,
          owner_user_id: 0,
          normalized_name: 'global-route',
          display_name: 'Global Route',
          enabled: true,
          loop_enabled: false,
          total_timeout_seconds: 120,
          max_loop_rounds: 1,
          fake_stream_enabled: false,
          stream_cut_action: '',
          stream_cut_retries: 0,
          version: 2,
          alias: 'Route A',
          description: 'desc',
          icon: 'OpenAI',
          square_visible: true,
          square_groups: '["default","vip"]',
          pricing_mode: 'fixed',
          input_price: 1.5,
          output_price: 2,
          cache_read_price: 0,
          cache_write_price: 0,
          per_call_price: 0,
          importable: false,
          stats_level: 'candidate',
          candidates: [],
          binding_token_ids: [],
          global_failure_rules: [],
        },
      ],
    })),
    getVirtualModelStatus: vi.fn(async () => ({
      success: true,
      data: {
        model: 'virtual/research-route',
        enabled: true,
        candidate_count: 0,
        enabled_candidates: 0,
        availability: 0,
        avg_latency_ms: 0,
        avg_ttft_ms: 0,
        cache_hit_rate: 0,
        total_tokens: 0,
        request_count: 0,
        availability_24h: [],
        series: [],
        last_at: 0,
        last_success: false,
        last_failure_at: 0,
        last_failure_error: '',
        active_requests: [],
        current_requests: 0,
        candidates: [],
      },
    })),
  }
})

// 异常轮询与范围切换无关，测试里直接返回空的未读集合喵。
vi.mock('@/features/virtual-models/hooks/use-virtual-model-anomalies', () => ({
  useVirtualModelAnomalies: () => ({
    unreadByModelId: new Map(),
    unreadByCandidateId: new Map(),
    unreadAnomalies: [],
    hasUnread: false,
    markAllUnreadAsRead: () => undefined,
  }),
}))

// 读取被 mock 的列表函数，便于断言管理员切换范围时确实请求了全局接口喵。
const apiModule = await import('@/features/virtual-models/api')
const mockedGetVirtualModels = vi.mocked(apiModule.getVirtualModels)
const mockedGetGlobalVirtualModels = vi.mocked(apiModule.getGlobalVirtualModels)
const mockedGetVirtualModelStatus = vi.mocked(apiModule.getVirtualModelStatus)

// 页面内子组件的其余读取请求统一返回空成功载荷，避免测试发出真实网络请求喵。
const apiClient = api as unknown as { get: (...args: unknown[]) => Promise<unknown> }
const originalGet = apiClient.get

// signInAs 切换当前登录用户的角色，用于验证管理员与普通用户看到的入口差异喵。
function signInAs(role: number) {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'tester', role })
}

// renderPage 用独立 QueryClient 渲染虚拟模型页面喵。
function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <VirtualModels />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  // 每个用例都从普通用户身份开始，避免上一个用例的管理员状态泄漏喵。
  signInAs(ROLE.USER)
  apiClient.get = vi.fn(async () => ({ data: { success: true, data: [] } }))
})

afterEach(() => {
  // 恢复共享 HTTP 客户端与登录状态喵。
  apiClient.get = originalGet
  useAuthStore.getState().auth.setUser(null)
})

describe('VirtualModels scope switch', () => {
  test('a regular user only sees personal virtual models without the scope switch', async () => {
    renderPage()
    // 模型名同时出现在左侧列表与概览标题，这里按概览标题断言以免匹配到多个元素喵。
    expect(await screen.findByRole('heading', { name: 'Research Route' })).toBeInTheDocument()
    expect(screen.queryByText('Global virtual models')).not.toBeInTheDocument()
    expect(screen.queryByText('Personal virtual models')).not.toBeInTheDocument()
    // 个人专属入口全部保留喵。
    expect(screen.getByRole('button', { name: 'Import plan' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Share plan' })).toBeInTheDocument()
    expect(screen.getByText('API Key Authorization')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Clone' })).not.toBeInTheDocument()
    expect(mockedGetGlobalVirtualModels).not.toHaveBeenCalled()
  })

  test('an administrator can switch to global virtual models', async () => {
    signInAs(ROLE.ADMIN)
    renderPage()
    expect(await screen.findByText('Personal virtual models')).toBeInTheDocument()
    expect(screen.getByText('Global virtual models')).toBeInTheDocument()
    fireEvent.click(screen.getByText('Global virtual models'))
    // 切换后请求管理员列表并展示全局模型及其广场配置摘要喵。
    expect(await screen.findByRole('heading', { name: 'Global Route' })).toBeInTheDocument()
    expect(mockedGetGlobalVirtualModels).toHaveBeenCalled()
    expect(screen.getByText('Route A')).toBeInTheDocument()
    expect(screen.getByText('Registration groups')).toBeInTheDocument()
    expect(screen.getByText('default')).toBeInTheDocument()
    expect(screen.getByText('vip')).toBeInTheDocument()
    expect(screen.getByText('Independent pricing')).toBeInTheDocument()
    expect(screen.getByText('Aggregate by matched candidate')).toBeInTheDocument()
    // 全局范围隐藏个人专属入口，并提供克隆入口喵。
    expect(screen.queryByRole('button', { name: 'Import plan' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Share plan' })).not.toBeInTheDocument()
    expect(screen.queryByText('API Key Authorization')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Clone' })).toBeInTheDocument()
  })

  test('global scope reads runtime status from the admin endpoint scope', async () => {
    signInAs(ROLE.ADMIN)
    renderPage()
    fireEvent.click(await screen.findByText('Global virtual models'))
    await screen.findByRole('heading', { name: 'Global Route' })
    // 状态查询必须带上全局作用域，否则会按个人属主隔离读不到系统级模型喵。
    expect(mockedGetVirtualModelStatus).toHaveBeenCalledWith(9, 'global')
  })

  test('switching back to personal scope restores personal entries', async () => {
    signInAs(ROLE.ADMIN)
    renderPage()
    fireEvent.click(await screen.findByText('Global virtual models'))
    await screen.findByRole('heading', { name: 'Global Route' })
    fireEvent.click(screen.getByText('Personal virtual models'))
    // 切回个人范围后重新读取个人列表，并恢复导入、分享与授权入口喵。
    expect(await screen.findByRole('heading', { name: 'Research Route' })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Global Route' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Import plan' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Share plan' })).toBeInTheDocument()
    expect(screen.getByText('API Key Authorization')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Clone' })).not.toBeInTheDocument()
    expect(mockedGetVirtualModels).toHaveBeenCalledTimes(2)
  })
})
