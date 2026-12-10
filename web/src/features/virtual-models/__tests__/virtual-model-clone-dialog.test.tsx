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
import { VirtualModelCloneDialog } from '../components/virtual-model-clone-dialog'

// 测试环境没有 Toaster 容器，这里直接替换 toast 以断言提示文案喵。
vi.mock('sonner', () => ({
  toast: { error: vi.fn(), success: vi.fn() },
}))

// apiClient 只声明本测试需要替换的 HTTP 方法，避免伪造完整 Axios 实例喵。
const apiClient = api as unknown as {
  post: (url: string, payload: unknown) => Promise<unknown>
}
const originalPost = apiClient.post

// makeModel 构造克隆弹窗所需的源模型夹具喵。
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

// renderCloneDialog 用真实 QueryClient 包装克隆弹窗，并返回开关回调 mock 喵。
function renderCloneDialog(model: VirtualModel | null) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const onOpenChange = vi.fn()
  render(
    <QueryClientProvider client={queryClient}>
      <VirtualModelCloneDialog model={model} open onOpenChange={onOpenChange} />
    </QueryClientProvider>
  )
  return { onOpenChange }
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
  apiClient.post = originalPost
})

describe('VirtualModelCloneDialog', () => {
  test('prefills a suggested name and posts the clone request to the admin endpoint', async () => {
    const { onOpenChange } = renderCloneDialog(makeModel())
    // 显式声明请求参数类型，让 mock.calls 的元素可以按下标安全读取喵。
    const cloneRequest = vi.fn(async (_url: string, _payload: unknown) => ({
      data: { success: true, data: { id: 12, version: 1 } },
    }))
    apiClient.post = cloneRequest
    // 打开弹窗时预填「源名称-copy」，展示名留空由后端沿用源模型喵。
    expect(screen.getByLabelText('Virtual model name')).toHaveValue('global-route-copy')
    expect(screen.getByLabelText('Display name')).toHaveValue('')
    fireEvent.click(screen.getByRole('button', { name: 'Clone' }))
    await waitFor(() => expect(cloneRequest).toHaveBeenCalledTimes(1))
    expect(cloneRequest.mock.calls[0][0]).toBe('/api/virtual-models/admin/7/clone')
    expect(cloneRequest.mock.calls[0][1]).toEqual({ normalized_name: 'global-route-copy' })
    expect(toast.success).toHaveBeenCalledWith('Virtual model cloned')
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })

  test('sends the display name only when it is filled', async () => {
    renderCloneDialog(makeModel())
    const cloneRequest = vi.fn(async (_url: string, _payload: unknown) => ({
      data: { success: true, data: { id: 12, version: 1 } },
    }))
    apiClient.post = cloneRequest
    fireEvent.change(screen.getByLabelText('Display name'), { target: { value: '  Route B  ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Clone' }))
    await waitFor(() => expect(cloneRequest).toHaveBeenCalledTimes(1))
    expect(cloneRequest.mock.calls[0][1]).toEqual({
      normalized_name: 'global-route-copy',
      display_name: 'Route B',
    })
  })

  test('an invalid name is rejected before the request', async () => {
    renderCloneDialog(makeModel())
    const cloneRequest = vi.fn(async () => ({ data: { success: true } }))
    apiClient.post = cloneRequest
    fireEvent.change(screen.getByLabelText('Virtual model name'), { target: { value: 'bad name!' } })
    fireEvent.click(screen.getByRole('button', { name: 'Clone' }))
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        'Virtual model name can only contain letters, numbers, hyphens, and underscores'
      )
    )
    expect(cloneRequest).not.toHaveBeenCalled()
  })

  test('a name conflict shows a neutral hint and keeps the dialog open', async () => {
    const { onOpenChange } = renderCloneDialog(makeModel())
    apiClient.post = vi.fn(async () => {
      throw makeConflictError()
    })
    fireEvent.click(screen.getByRole('button', { name: 'Clone' }))
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        'This virtual model name is already used by a personal or global virtual model. Please choose another name.'
      )
    )
    expect(onOpenChange).not.toHaveBeenCalledWith(false)
  })

  test('a business failure shows the server message and keeps the dialog open', async () => {
    const { onOpenChange } = renderCloneDialog(makeModel())
    apiClient.post = vi.fn(async () => ({
      data: { success: false, message: '虚拟模型名称只允许 ASCII 字母、数字、短横线和下划线' },
    }))
    fireEvent.click(screen.getByRole('button', { name: 'Clone' }))
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith('虚拟模型名称只允许 ASCII 字母、数字、短横线和下划线')
    )
    expect(onOpenChange).not.toHaveBeenCalledWith(false)
  })

  test('truncates the suggested name to the 96-character limit', () => {
    renderCloneDialog(makeModel({ normalized_name: 'a'.repeat(96) }))
    const suggestedName = screen.getByLabelText('Virtual model name') as HTMLInputElement
    expect(suggestedName.value).toHaveLength(96)
  })

  test('disables the clone button when there is no source model', () => {
    renderCloneDialog(null)
    expect(screen.getByRole('button', { name: 'Clone' })).toBeDisabled()
  })
})
