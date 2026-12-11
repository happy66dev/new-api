/*
  Copyright (C) 2023-2026 QuantumNous

  This program is free software: you can redistribute it and/or modify
  it under the terms of the GNU Affero General Public License as published by
  the Free Software Foundation, either version 3 of the License, or
  (at your option) any later version.
*/
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { toast } from 'sonner'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import type { VirtualModel } from '../api'
import { VirtualModelDrawer } from '../components/virtual-model-drawer'

// 测试环境没有 Toaster 容器，这里直接替换 toast 以断言提示文案喵。
vi.mock('sonner', () => ({
  toast: { error: vi.fn(), success: vi.fn() },
}))

// apiClient 只声明本测试需要替换的 HTTP 方法，避免伪造完整 Axios 实例喵。
const apiClient = api as unknown as {
  get: (...args: unknown[]) => Promise<unknown>
  post: (url: string, payload: unknown) => Promise<unknown>
  put: (url: string, payload: unknown) => Promise<unknown>
}
const originalGet = apiClient.get
const originalPost = apiClient.post
const originalPut = apiClient.put

// makeModel 构造抽屉编辑模式所需的最小模型夹具喵。
function makeModel(overrides: Partial<VirtualModel> = {}): VirtualModel {
  return {
    id: 7,
    normalized_name: 'global-route',
    display_name: 'Global Route',
    enabled: true,
    loop_enabled: false,
    total_timeout_seconds: 120,
    max_loop_rounds: 1,
    fake_stream_enabled: false,
    stream_cut_action: '',
    stream_cut_retries: 0,
    version: 3,
    ...overrides,
  }
}

// renderDrawer 用真实 QueryClient 包装抽屉，并让分组列表请求返回固定分组喵。
function renderDrawer(options: { model?: VirtualModel | null; scope?: 'personal' | 'global' } = {}) {
  // 分组列表接口返回两个真实分组，供注册地分组多选使用喵。
  apiClient.get = vi.fn(async () => ({ data: { success: true, data: ['default', 'vip'] } }))
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const onOpenChange = vi.fn()
  const renderResult = render(
    <QueryClientProvider client={queryClient}>
      <VirtualModelDrawer
        open
        onOpenChange={onOpenChange}
        model={options.model ?? null}
        scope={options.scope ?? 'personal'}
      />
    </QueryClientProvider>
  )
  // 同时返回 unmount，便于同一个用例里先后渲染两种范围做对比喵。
  return { onOpenChange, unmount: renderResult.unmount }
}

// makeConflictError 构造后端重名冲突（HTTP 409 + 稳定错误码）的异常对象喵。
function makeConflictError() {
  return Object.assign(new Error('Request failed with status code 409'), {
    response: {
      status: 409,
      data: {
        success: false,
        code: 'virtual_model_name_conflict',
        message: '该虚拟模型名称已被使用，请更换名称',
      },
    },
  })
}

afterEach(() => {
  // 恢复共享 HTTP 客户端，避免 mock 泄漏到其他用例喵。
  apiClient.get = originalGet
  apiClient.post = originalPost
  apiClient.put = originalPut
})

describe('VirtualModelDrawer', () => {
  test('basic tab shows only name fields and the enabled switch', () => {
    renderDrawer()
    // 基本信息选项卡只保留名称信息与是否启用喵。
    expect(screen.getByText('Virtual model name')).toBeInTheDocument()
    expect(screen.getByText('Display name')).toBeInTheDocument()
    expect(screen.getByText('Enabled')).toBeInTheDocument()
    // 目标模式字段不出现在基本信息选项卡中喵。
    expect(screen.queryByText('Total timeout seconds')).not.toBeInTheDocument()
    expect(screen.queryByText('Maximum loop rounds')).not.toBeInTheDocument()
  })

  test('switching to the target tab reveals candidate loop config', () => {
    renderDrawer()
    // 切换到目标模式选项卡喵。
    fireEvent.click(screen.getByText('Target Mode'))
    expect(screen.getByText('Enable candidate loop')).toBeInTheDocument()
    expect(screen.getByText('Total timeout seconds')).toBeInTheDocument()
    expect(screen.getByText('Maximum loop rounds')).toBeInTheDocument()
  })

  test('personal scope does not offer the model square tab', () => {
    renderDrawer()
    expect(screen.queryByText('Model Square')).not.toBeInTheDocument()
  })

  test('global scope adds the model square tab with square, pricing, and statistics fields', () => {
    renderDrawer({ scope: 'global' })
    fireEvent.click(screen.getByText('Model Square'))
    // 广场展示配置喵。
    expect(screen.getByText('Show in model square')).toBeInTheDocument()
    expect(screen.getByText('Registration groups')).toBeInTheDocument()
    expect(screen.getByText('Alias')).toBeInTheDocument()
    expect(screen.getByText('Description')).toBeInTheDocument()
    expect(screen.getByText('Icon')).toBeInTheDocument()
    // 计费方式、统计级别与导入开关喵。
    expect(screen.getByText('Pricing mode')).toBeInTheDocument()
    expect(screen.getByText('Charge by candidate price')).toBeInTheDocument()
    expect(screen.getByText('Independent pricing')).toBeInTheDocument()
    expect(screen.getByText('Statistics level')).toBeInTheDocument()
    expect(screen.getByText('Aggregate by virtual model')).toBeInTheDocument()
    expect(screen.getByText('Aggregate by matched candidate')).toBeInTheDocument()
    expect(screen.getByText('Allow import')).toBeInTheDocument()
  })

  test('independent pricing reveals the five amount inputs in USD', () => {
    renderDrawer({ scope: 'global' })
    fireEvent.click(screen.getByText('Model Square'))
    // 按候选价格时金额输入不展示喵。
    expect(screen.queryByText('Per-call price')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('radio', { name: 'Independent pricing' }))
    expect(screen.getByText('Input price')).toBeInTheDocument()
    expect(screen.getByText('Output price')).toBeInTheDocument()
    expect(screen.getByText('Cache read price')).toBeInTheDocument()
    expect(screen.getByText('Cache write price')).toBeInTheDocument()
    expect(screen.getByText('Per-call price')).toBeInTheDocument()
    expect(screen.getAllByText('USD per 1M tokens')).toHaveLength(4)
    expect(screen.getByText('USD per request')).toBeInTheDocument()
  })

  test('creating a global virtual model posts the global fields to the admin endpoint', async () => {
    const { onOpenChange } = renderDrawer({ scope: 'global' })
    // 显式声明请求参数类型，让 mock.calls 的元素可以按下标安全读取喵。
    const createRequest = vi.fn(async (_url: string, _payload: unknown) => ({
      data: { success: true, data: { id: 11, version: 1 } },
    }))
    apiClient.post = createRequest
    // 填写资源名与显示名，并选择独立定价后填入输入价喵。
    // 喵~防御：名称标签里嵌着帮助按钮，label.control 会指向按钮，因此按占位符与选择器定位输入框喵。
    fireEvent.change(screen.getByPlaceholderText('research-route'), { target: { value: 'global-route' } })
    fireEvent.change(screen.getByLabelText('Display name', { selector: 'input' }), { target: { value: 'Global Route' } })
    fireEvent.click(screen.getByText('Model Square'))
    fireEvent.click(screen.getByRole('radio', { name: 'Independent pricing' }))
    fireEvent.change(screen.getByLabelText('Input price USD per 1M tokens'), { target: { value: '2.5' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create virtual model' }))
    await waitFor(() => expect(createRequest).toHaveBeenCalledTimes(1))
    expect(createRequest.mock.calls[0][0]).toBe('/api/virtual-models/admin')
    expect(createRequest.mock.calls[0][1]).toEqual({
      normalized_name: 'global-route',
      display_name: 'Global Route',
      enabled: true,
      loop_enabled: false,
      total_timeout_seconds: 120,
      max_loop_rounds: 1,
      fake_stream_enabled: false,
      stream_cut_action: '',
      stream_cut_retries: 0,
      alias: '',
      description: '',
      icon: '',
      square_visible: false,
      square_groups: [],
      pricing_mode: 'fixed',
      input_price: 2.5,
      output_price: 0,
      cache_read_price: 0,
      cache_write_price: 0,
      per_call_price: 0,
      importable: true,
      stats_level: 'virtual',
      user_rpm_limit: 0,
      model_rpm_limit: 0,
    })
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })

  test('the rate limit fields live in the model square tab and only for global models', () => {
    const { unmount } = renderDrawer({ scope: 'global' })
    fireEvent.click(screen.getByText('Model Square'))
    // 限流字段与广场、定价字段在同一选项卡，标签后带每分钟请求数单位喵。
    expect(screen.getByText('Rate limits')).toBeInTheDocument()
    expect(screen.getByLabelText('Per-user RPM limit requests / minute')).toBeInTheDocument()
    expect(screen.getByLabelText('Model RPM limit requests / minute')).toBeInTheDocument()
    unmount()
    renderDrawer()
    // 个人虚拟模型没有限流配置，选项卡里也不应出现该区块喵。
    expect(screen.queryByText('Rate limits')).not.toBeInTheDocument()
  })

  test('editing a global model restores the stored RPM limits into the request', async () => {
    renderDrawer({
      model: makeModel({ user_rpm_limit: 60, model_rpm_limit: 600 }),
      scope: 'global',
    })
    const updateRequest = vi.fn(async (_url: string, _payload: unknown) => ({
      data: { success: true, data: { id: 7, version: 4 } },
    }))
    apiClient.put = updateRequest
    fireEvent.click(screen.getByText('Model Square'))
    // 已保存的限流值必须回填到输入框，避免改别的东西时把 RPM 清零喵。
    expect(screen.getByLabelText('Per-user RPM limit requests / minute')).toHaveValue('60')
    expect(screen.getByLabelText('Model RPM limit requests / minute')).toHaveValue('600')
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() => expect(updateRequest).toHaveBeenCalledTimes(1))
    expect(updateRequest.mock.calls[0][1]).toMatchObject({
      user_rpm_limit: 60,
      model_rpm_limit: 600,
    })
  })

  test('an invalid RPM limit is rejected before the request', async () => {
    renderDrawer({ model: makeModel(), scope: 'global' })
    const updateRequest = vi.fn(async () => ({ data: { success: true } }))
    apiClient.put = updateRequest
    fireEvent.click(screen.getByText('Model Square'))
    // 小数不是合法的每分钟请求数，保存前应给出指向具体字段的提示喵。
    fireEvent.change(screen.getByLabelText('Model RPM limit requests / minute'), { target: { value: '1.5' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        `Model RPM limit must be a whole number between 0 and 1000000`
      )
    )
    expect(updateRequest).not.toHaveBeenCalled()
  })

  test('independent pricing without any price is rejected before the request', async () => {
    renderDrawer({ scope: 'global' })
    const createRequest = vi.fn(async () => ({ data: { success: true } }))
    apiClient.post = createRequest
    fireEvent.change(screen.getByPlaceholderText('research-route'), { target: { value: 'global-route' } })
    fireEvent.change(screen.getByLabelText('Display name', { selector: 'input' }), { target: { value: 'Global Route' } })
    fireEvent.click(screen.getByText('Model Square'))
    fireEvent.click(screen.getByRole('radio', { name: 'Independent pricing' }))
    fireEvent.click(screen.getByRole('button', { name: 'Create virtual model' }))
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith('Independent pricing requires a per-call price or an input price')
    )
    expect(createRequest).not.toHaveBeenCalled()
  })

  test('a name conflict shows a neutral hint and keeps the drawer open', async () => {
    const { onOpenChange } = renderDrawer({ scope: 'global' })
    apiClient.post = vi.fn(async () => {
      throw makeConflictError()
    })
    fireEvent.change(screen.getByPlaceholderText('research-route'), { target: { value: 'taken-name' } })
    fireEvent.change(screen.getByLabelText('Display name', { selector: 'input' }), { target: { value: 'Taken Name' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create virtual model' }))
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        'This virtual model name is already used by a personal or global virtual model. Please choose another name.'
      )
    )
    // 冲突时抽屉保持打开，管理员可以直接改名重试喵。
    expect(onOpenChange).not.toHaveBeenCalledWith(false)
  })

  test('editing a global model allows renaming while a personal model keeps the name read-only', () => {
    const { unmount } = renderDrawer({ model: makeModel(), scope: 'global' })
    expect(screen.getByPlaceholderText('research-route')).toBeEnabled()
    unmount()
    renderDrawer({ model: makeModel(), scope: 'personal' })
    expect(screen.getByPlaceholderText('research-route')).toBeDisabled()
  })

  test('editing a global model keeps the stored stream cut settings', async () => {
    renderDrawer({
      model: makeModel({ stream_cut_action: 'freeze', stream_cut_retries: 3 }),
      scope: 'global',
    })
    const updateRequest = vi.fn(async (_url: string, _payload: unknown) => ({
      data: { success: true, data: { id: 7, version: 4 } },
    }))
    apiClient.put = updateRequest
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() => expect(updateRequest).toHaveBeenCalledTimes(1))
    // 抽屉没有断流处理措施的输入，保存时必须原样回传已存值，避免被后端整体覆盖成空喵。
    expect(updateRequest.mock.calls[0][0]).toBe('/api/virtual-models/admin/7')
    expect(updateRequest.mock.calls[0][1]).toMatchObject({
      normalized_name: 'global-route',
      version: 3,
      stream_cut_action: 'freeze',
      stream_cut_retries: 3,
    })
  })

  test('renaming a global model to a taken name shows the neutral hint', async () => {
    const { onOpenChange } = renderDrawer({ model: makeModel(), scope: 'global' })
    apiClient.put = vi.fn(async () => {
      throw makeConflictError()
    })
    fireEvent.change(screen.getByPlaceholderText('research-route'), { target: { value: 'taken-name' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        'This virtual model name is already used by a personal or global virtual model. Please choose another name.'
      )
    )
    expect(onOpenChange).not.toHaveBeenCalledWith(false)
  })

  test('saving a personal model keeps using the personal endpoint without global fields', async () => {
    renderDrawer()
    const createRequest = vi.fn(async (_url: string, _payload: unknown) => ({
      data: { success: true, data: { id: 12, version: 1 } },
    }))
    apiClient.post = createRequest
    fireEvent.change(screen.getByPlaceholderText('research-route'), { target: { value: 'personal-route' } })
    fireEvent.change(screen.getByLabelText('Display name', { selector: 'input' }), { target: { value: 'Personal Route' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create virtual model' }))
    await waitFor(() => expect(createRequest).toHaveBeenCalledTimes(1))
    expect(createRequest.mock.calls[0][0]).toBe('/api/virtual-models')
    expect(createRequest.mock.calls[0][1]).toEqual({
      normalized_name: 'personal-route',
      display_name: 'Personal Route',
      enabled: true,
      loop_enabled: false,
      total_timeout_seconds: 120,
      max_loop_rounds: 1,
      fake_stream_enabled: false,
    })
  })
})
