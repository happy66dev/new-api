/*
 Copyright (C) 2023-2026 QuantumNous

 This program is free software: you can redistribute it and/or modify
 it under the terms of the GNU Affero General Public License as
 published by the Free Software Foundation, either version 3 of the
 License, or (at your option) any later version.
*/
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import type { VirtualModel } from '../api'
import { VirtualModelCandidatesEditor } from '../components/virtual-model-candidates-editor'

// jsdom 无 canvas 与 vchart 运行时，mock 图表组件与主题钩子避免加载失败喵。
vi.mock('@visactor/react-vchart', () => ({ VChart: () => null }))
vi.mock('@/lib/use-chart-theme', () => ({
  useChartTheme: () => ({ resolvedTheme: 'light', themeReady: true }),
}))

// 模拟 api.get 让上游模型列表与候选状态请求在测试里可控喵。
const apiClient = api as unknown as {
  get: (...args: unknown[]) => Promise<unknown>
  put: (url: string, payload: unknown) => Promise<unknown>
}
const originalGet = apiClient.get
const originalPut = apiClient.put

// upstreamModelsFixture 提供引用上游候选展示地址所需的条目数据喵。
const upstreamModelsFixture = [
  {
    id: 5,
    normalized_name: 'shared-upstream',
    real_model_name: 'gpt-4o',
    base_url: 'https://shared.example.com',
  },
]

// candidateStatusFixture 是候选状态接口的最小成功载荷，供候选行健康圆点渲染喵。
const candidateStatusFixture = {
  success: true,
  data: {
    candidate_id: 41,
    label: 'gpt-4o-mini',
    availability: 100,
    avg_latency_ms: 120,
    avg_ttft_ms: 60,
    cache_hit_rate: 0,
    total_tokens: 0,
    request_count: 0,
    series: [],
    last_at: 0,
    last_success: true,
    last_error: '',
    last_failure_at: 0,
    last_failure_error: '',
  },
}

// mockApiGet 按请求路径分发夹具：上游模型列表、分组模型列表、候选状态与其余空成功载荷喵。
function mockApiGet() {
  apiClient.get = vi.fn((...args: unknown[]) => {
    // 喵~防御：请求参数缺失时按空路径处理，避免读取 undefined 报错喵。
    const url = typeof args[0] === 'string' ? args[0] : ''
    if (url === '/api/upstream-models') {
      return Promise.resolve({
        data: { success: true, data: upstreamModelsFixture },
      })
    }
    // 分组可用模型必须包含候选已选的真实模型，否则编辑器会按分组切换规则把模型名清空喵。
    if (url === '/api/user/models') {
      return Promise.resolve({
        data: { success: true, data: ['gpt-4o-mini'] },
      })
    }
    if (url.includes('/candidates/') && url.endsWith('/status')) {
      return Promise.resolve({ data: candidateStatusFixture })
    }
    return Promise.resolve({ data: { success: true, data: [] } })
  })
}

// makeModel 构造调用链编辑器所需的虚拟模型夹具喵。
function makeModel(candidates: VirtualModel['candidates']): VirtualModel {
  return {
    id: 21,
    normalized_name: 'vm-route',
    display_name: 'VM Route',
    enabled: true,
    loop_enabled: false,
    total_timeout_seconds: 120,
    max_loop_rounds: 1,
    fake_stream_enabled: false,
    stream_cut_action: '',
    stream_cut_retries: 0,
    version: 3,
    candidates,
  }
}

// renderEditor 用真实 QueryClient 包装调用链编辑器，避免 useQuery 缺少上下文喵。
function renderEditor(model: VirtualModel, scope: 'personal' | 'global' = 'personal') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <VirtualModelCandidatesEditor model={model} scope={scope} onSaved={() => undefined} />
    </QueryClientProvider>
  )
  return queryClient
}

afterEach(() => {
  // 恢复 api.get 与 api.put 原始实现，避免用例间互相污染喵。
  apiClient.get = originalGet
  apiClient.put = originalPut
})

// makeModelWithIdentity 构造带自定义编号的虚拟模型夹具，供切换模型用例断言请求路径喵。
function makeModelWithIdentity(modelID: number, candidateIDs: number[]): VirtualModel {
  const baseModel = makeModel(
    candidateIDs.map((candidateID, index) => ({
      id: candidateID,
      stable_order: index,
      source_type: 'internal' as const,
      enabled: true,
      max_retries: 0,
      timeout_seconds: 60,
      group_name: 'default',
      real_model_name: `gpt-4o-mini-${candidateID}`,
    }))
  )
  return { ...baseModel, id: modelID }
}

// renderSwitchedEditor 先把模型 A 渲染完成，再用模型 B 重渲染同一个组件实例，
// 还原用户在左侧列表切换虚拟模型时的真实渲染过程喵。
async function renderSwitchedEditor(modelA: VirtualModel, modelB: VirtualModel) {
  // requestedUrls 记录组件实际发出的全部 GET 路径，用于断言没有错配的候选状态请求喵。
  const requestedUrls: string[] = []
  apiClient.get = vi.fn((...args: unknown[]) => {
    const url = typeof args[0] === 'string' ? args[0] : ''
    requestedUrls.push(url)
    return Promise.resolve({ data: { success: true, data: [] } })
  })
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const renderResult = render(
    <QueryClientProvider client={queryClient}>
      <VirtualModelCandidatesEditor model={modelA} onSaved={() => undefined} />
    </QueryClientProvider>
  )
  await screen.findByText('default/gpt-4o-mini-101')
  requestedUrls.length = 0
  renderResult.rerender(
    <QueryClientProvider client={queryClient}>
      <VirtualModelCandidatesEditor model={modelB} onSaved={() => undefined} />
    </QueryClientProvider>
  )
  await screen.findByText('default/gpt-4o-mini-202')
  return requestedUrls
}

describe('VirtualModelCandidatesEditor call chain rows', () => {
  test('shows the upstream URL summary on url+key candidate rows', async () => {
    mockApiGet()
    renderEditor(
      makeModel([
        {
          id: 41,
          stable_order: 0,
          source_type: 'internal',
          enabled: true,
          max_retries: 0,
          timeout_seconds: 60,
          group_name: 'default',
          real_model_name: 'gpt-4o-mini',
        },
        {
          id: 42,
          stable_order: 1,
          source_type: 'custom',
          enabled: true,
          max_retries: 0,
          timeout_seconds: 60,
          real_model_name: 'direct-model',
          base_url: 'https://direct.example.com',
          auth_style: 'bearer',
          upstream_model_id: null,
        },
        {
          id: 43,
          stable_order: 2,
          source_type: 'custom',
          enabled: true,
          max_retries: 0,
          timeout_seconds: 60,
          real_model_name: 'shared-model',
          auth_style: 'bearer',
          upstream_model_id: 5,
        },
      ])
    )
    // 直填 url+key 节点展示服务端返回的脱敏地址摘要喵。
    expect(
      await screen.findByText('https://direct.example.com')
    ).toBeInTheDocument()
    // 引用上游模型节点展示被引用条目的地址喵。
    expect(
      await screen.findByText('https://shared.example.com')
    ).toBeInTheDocument()
  })

  test('does not show an upstream URL on internal candidate rows', async () => {
    mockApiGet()
    renderEditor(
      makeModel([
        {
          id: 41,
          stable_order: 0,
          source_type: 'internal',
          enabled: true,
          max_retries: 0,
          timeout_seconds: 60,
          group_name: 'default',
          real_model_name: 'gpt-4o-mini',
        },
      ])
    )
    // 内部候选复用平台渠道，没有用户上游地址，行内不得出现地址喵。
    const internalRow = await screen.findByRole('button', {
      name: /default\/gpt-4o-mini/,
    })
    expect(internalRow.textContent).not.toContain('https://')
  })

  test('shows the URL typed into a new url+key draft immediately', async () => {
    mockApiGet()
    renderEditor(makeModel([]))
    // 先新建一个空的自定义候选草稿喵。
    fireEvent.click(screen.getByRole('button', { name: 'Add custom candidate' }))
    // 草稿展开后填入上游地址，候选行应立刻显示该地址喵。
    fireEvent.change(screen.getByPlaceholderText('https://api.example.com'), {
      target: { value: 'https://draft.example.com' },
    })
    expect(
      await screen.findByText('https://draft.example.com')
    ).toBeInTheDocument()
  })

  test('switching the selected virtual model never queries a candidate under the wrong model', async () => {
    // 模型 A 的候选编号 101，模型 B 的候选编号 202，两个模型的候选状态接口路径必须各自匹配喵。
    const requestedUrls = await renderSwitchedEditor(
      makeModelWithIdentity(21, [101]),
      makeModelWithIdentity(22, [202])
    )
    // 喵~防御：切换后若沿用旧草稿渲染，会向新模型编号 + 旧候选编号发起请求并收到 404 弹窗喵。
    expect(requestedUrls).not.toContain(
      '/api/virtual-models/22/candidates/101/status'
    )
    expect(requestedUrls).toContain(
      '/api/virtual-models/22/candidates/202/status'
    )
  })
})

// internalCandidate 构造一个可编辑的内部候选夹具，供全局范围用例复用喵。
function internalCandidate(overrides: Partial<NonNullable<VirtualModel['candidates']>[number]> = {}) {
  return {
    id: 41,
    stable_order: 0,
    source_type: 'internal' as const,
    enabled: true,
    max_retries: 0,
    timeout_seconds: 60,
    group_name: 'default',
    real_model_name: 'gpt-4o-mini',
    ...overrides,
  }
}

// expandCandidateRow 展开指定候选行的完整参数编辑区喵。
function expandCandidateRow() {
  fireEvent.click(screen.getByRole('button', { name: /default\/gpt-4o-mini/ }))
}

// mockSaveRequest 替换保存接口并返回请求 mock，便于断言路径与载荷喵。
function mockSaveRequest() {
  // 显式声明请求参数类型，让 mock.calls 的元素可以按下标安全读取喵。
  const saveRequest = vi.fn(async (_url: string, _payload: unknown) => ({
    data: { success: true, data: { id: 21, version: 4 } },
  }))
  apiClient.put = saveRequest
  return saveRequest
}

describe('VirtualModelCandidatesEditor global candidate settings', () => {
  test('personal scope does not show the global candidate settings', async () => {
    mockApiGet()
    renderEditor(makeModel([internalCandidate()]))
    expandCandidateRow()
    expect(await screen.findByText('Timeout seconds')).toBeInTheDocument()
    expect(screen.queryByText('Global candidate settings')).not.toBeInTheDocument()
    expect(screen.queryByRole('switch', { name: 'Allow import' })).not.toBeInTheDocument()
  })

  test('global scope shows cross-group, mask, and import controls for an internal candidate', async () => {
    mockApiGet()
    renderEditor(makeModel([internalCandidate()]), 'global')
    expandCandidateRow()
    expect(await screen.findByText('Global candidate settings')).toBeInTheDocument()
    expect(screen.getByRole('switch', { name: 'Allow cross-group calls' })).toBeInTheDocument()
    expect(screen.getByText('Masked fields')).toBeInTheDocument()
    expect(screen.getByRole('switch', { name: 'Allow import' })).toBeInTheDocument()
    // 脱敏元素共八项，与后端白名单一一对应（含新增的推理强度）喵。
    expect(screen.getAllByRole('checkbox')).toHaveLength(8)
  })

  test('hiding the model name turns off and disables the import switch', async () => {
    mockApiGet()
    renderEditor(makeModel([internalCandidate()]), 'global')
    expandCandidateRow()
    const importSwitch = await screen.findByRole('switch', { name: 'Allow import' })
    expect(importSwitch).toHaveAttribute('aria-checked', 'true')
    fireEvent.click(screen.getByRole('checkbox', { name: 'Model name' }))
    // 联动：隐藏模型名后导入开关立刻关闭且不可再编辑，并给出原因说明喵。
    expect(importSwitch).toHaveAttribute('aria-checked', 'false')
    expect(importSwitch).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByText('Import is turned off while the model name is hidden.')).toBeInTheDocument()
  })

  test('unchecking the model name re-enables the import switch but keeps it off', async () => {
    mockApiGet()
    renderEditor(makeModel([internalCandidate()]), 'global')
    expandCandidateRow()
    const importSwitch = await screen.findByRole('switch', { name: 'Allow import' })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Model name' }))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Model name' }))
    // 取消隐藏后开关恢复可编辑，但不会自动重新打开，避免违背管理员的显式选择喵。
    expect(importSwitch).not.toHaveAttribute('aria-disabled', 'true')
    expect(importSwitch).toHaveAttribute('aria-checked', 'false')
  })

  test('a stored candidate that hides the model name is shown as not importable', async () => {
    mockApiGet()
    renderEditor(
      makeModel([internalCandidate({ mask_fields: ['model_name'], importable: true })]),
      'global'
    )
    expandCandidateRow()
    const importSwitch = await screen.findByRole('switch', { name: 'Allow import' })
    expect(importSwitch).toHaveAttribute('aria-checked', 'false')
    expect(importSwitch).toHaveAttribute('aria-disabled', 'true')
  })

  test('saving a global candidate chain sends candidate-level settings to the admin endpoint', async () => {
    mockApiGet()
    renderEditor(makeModel([internalCandidate()]), 'global')
    const saveRequest = mockSaveRequest()
    expandCandidateRow()
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Model name' }))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Price' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save candidate chain' }))
    await waitFor(() => expect(saveRequest).toHaveBeenCalledTimes(1))
    expect(saveRequest.mock.calls[0][0]).toBe('/api/virtual-models/admin/21/candidates')
    expect(saveRequest.mock.calls[0][1]).toEqual({
      version: 3,
      candidates: [
        {
          id: 41,
          source_type: 'internal',
          enabled: true,
          max_retries: 0,
          timeout_seconds: 60,
          group_name: 'default',
          real_model_name: 'gpt-4o-mini',
          reasoning_effort: '',
          allow_cross_group_call: false,
          mask_fields: ['model_name', 'price'],
          importable: false,
        },
      ],
    })
  })

  test('saving a personal candidate chain omits candidate-level settings', async () => {
    mockApiGet()
    renderEditor(makeModel([internalCandidate()]))
    const saveRequest = mockSaveRequest()
    expandCandidateRow()
    fireEvent.click(await screen.findByRole('button', { name: 'Save candidate chain' }))
    await waitFor(() => expect(saveRequest).toHaveBeenCalledTimes(1))
    expect(saveRequest.mock.calls[0][0]).toBe('/api/virtual-models/21/candidates')
    expect(saveRequest.mock.calls[0][1]).toEqual({
      version: 3,
      candidates: [
        {
          id: 41,
          source_type: 'internal',
          enabled: true,
          max_retries: 0,
          timeout_seconds: 60,
          group_name: 'default',
          real_model_name: 'gpt-4o-mini',
          reasoning_effort: '',
        },
      ],
    })
  })

  test('enabling cross-group calls sends the flag for internal candidates', async () => {
    mockApiGet()
    renderEditor(makeModel([internalCandidate()]), 'global')
    const saveRequest = mockSaveRequest()
    expandCandidateRow()
    fireEvent.click(await screen.findByRole('switch', { name: 'Allow cross-group calls' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save candidate chain' }))
    await waitFor(() => expect(saveRequest).toHaveBeenCalledTimes(1))
    const savedCandidates = (saveRequest.mock.calls[0][1] as { candidates: Record<string, unknown>[] }).candidates
    expect(savedCandidates[0].allow_cross_group_call).toBe(true)
    expect(savedCandidates[0].importable).toBe(true)
  })

  test('global custom candidates only allow direct credentials and never send cross-group calls', async () => {
    mockApiGet()
    renderEditor(
      makeModel([
        {
          id: 42,
          stable_order: 0,
          source_type: 'custom',
          enabled: true,
          max_retries: 0,
          timeout_seconds: 60,
          real_model_name: 'direct-model',
          base_url: 'https://direct.example.com',
          auth_style: 'bearer',
          upstream_model_id: null,
        },
      ]),
      'global'
    )
    const saveRequest = mockSaveRequest()
    // 自定义候选行按真实模型名展示，因此用模型名定位展开按钮喵。
    fireEvent.click(screen.getByRole('button', { name: /direct-model/ }))
    expect(await screen.findByText('Upstream URL')).toBeInTheDocument()
    // 全局模型不允许引用用户上游条目，也不展示只对内部候选有意义的跨权限开关喵。
    expect(screen.queryByText('Use user upstream model (optional)')).not.toBeInTheDocument()
    expect(screen.queryByRole('switch', { name: 'Allow cross-group calls' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Save candidate chain' }))
    await waitFor(() => expect(saveRequest).toHaveBeenCalledTimes(1))
    const savedCandidates = (saveRequest.mock.calls[0][1] as { candidates: Record<string, unknown>[] }).candidates
    expect(savedCandidates[0].allow_cross_group_call).toBe(false)
    expect(savedCandidates[0].upstream_model_id).toBeNull()
  })
})

// findReasoningEffortTrigger 按无障碍名称定位推理强度下拉触发器喵。
// Base UI 的 Select 触发器渲染成 combobox 角色，因此这里按 combobox 查询喵。
async function findReasoningEffortTrigger() {
  return screen.findByRole('combobox', { name: 'Reasoning effort override' })
}

describe('VirtualModelCandidatesEditor reasoning effort', () => {
  test('a new candidate does not override the reasoning effort by default', async () => {
    mockApiGet()
    renderEditor(makeModel([internalCandidate()]))
    const saveRequest = mockSaveRequest()
    expandCandidateRow()
    expect(await findReasoningEffortTrigger()).toHaveTextContent('Do not override')
    fireEvent.click(screen.getByRole('button', { name: 'Save candidate chain' }))
    await waitFor(() => expect(saveRequest).toHaveBeenCalledTimes(1))
    const savedCandidates = (saveRequest.mock.calls[0][1] as { candidates: Record<string, unknown>[] }).candidates
    // 空串表示不覆盖，但字段本身必须始终出现在整体替换的载荷里喵。
    expect(savedCandidates[0].reasoning_effort).toBe('')
  })

  test('a stored reasoning effort is restored into the editor and kept on save', async () => {
    mockApiGet()
    renderEditor(makeModel([internalCandidate({ reasoning_effort: 'xhigh' })]))
    const saveRequest = mockSaveRequest()
    expandCandidateRow()
    expect(await findReasoningEffortTrigger()).toHaveTextContent('Extra high')
    fireEvent.click(screen.getByRole('button', { name: 'Save candidate chain' }))
    await waitFor(() => expect(saveRequest).toHaveBeenCalledTimes(1))
    const savedCandidates = (saveRequest.mock.calls[0][1] as { candidates: Record<string, unknown>[] }).candidates
    expect(savedCandidates[0].reasoning_effort).toBe('xhigh')
  })

  test('a quick preset fills the level and marks itself as selected', async () => {
    mockApiGet()
    renderEditor(makeModel([internalCandidate()]))
    const saveRequest = mockSaveRequest()
    expandCandidateRow()
    const highPreset = await screen.findByRole('button', { name: 'High' })
    expect(highPreset).toHaveAttribute('aria-pressed', 'false')
    fireEvent.click(highPreset)
    // 点击预设后该预设呈选中态，下拉同步显示对应等级喵。
    expect(highPreset).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('combobox', { name: 'Reasoning effort override' })).toHaveTextContent('High')
    fireEvent.click(screen.getByRole('button', { name: 'Save candidate chain' }))
    await waitFor(() => expect(saveRequest).toHaveBeenCalledTimes(1))
    const savedCandidates = (saveRequest.mock.calls[0][1] as { candidates: Record<string, unknown>[] }).candidates
    expect(savedCandidates[0].reasoning_effort).toBe('high')
  })

  test('choosing a level from the select saves that level for a global custom candidate', async () => {
    mockApiGet()
    renderEditor(
      makeModel([
        {
          id: 42,
          stable_order: 0,
          source_type: 'custom',
          enabled: true,
          max_retries: 0,
          timeout_seconds: 60,
          real_model_name: 'direct-model',
          base_url: 'https://direct.example.com',
          auth_style: 'bearer',
          upstream_model_id: null,
        },
      ]),
      'global'
    )
    const saveRequest = mockSaveRequest()
    fireEvent.click(screen.getByRole('button', { name: /direct-model/ }))
    fireEvent.click(await findReasoningEffortTrigger())
    // 下拉里「不覆盖」与六个等级都可用，这里点选最低档 Minimal 喵。
    // 喵~防御：Base UI 的 Select 只接受「从该选项开始的鼠标按压」触发选值，
    // 单独派发 click 会被它当作误触忽略，因此这里补上 pointerDown / mouseUp / click 的完整按压序列喵。
    const trigger = screen.getByRole('combobox', { name: 'Reasoning effort override' })
    const minimalOption = await screen.findByRole('option', { name: 'Minimal' })
    fireEvent.pointerDown(minimalOption, { pointerType: 'mouse', button: 0 })
    fireEvent.mouseUp(minimalOption)
    fireEvent.click(minimalOption)
    // 先断言选择已经反映到触发器上，再保存，确保断言的是用户可见的选择结果而不是时序巧合喵。
    await waitFor(() => expect(trigger).toHaveTextContent('Minimal'))
    fireEvent.click(screen.getByRole('button', { name: 'Save candidate chain' }))
    await waitFor(() => expect(saveRequest).toHaveBeenCalledTimes(1))
    const savedCandidates = (saveRequest.mock.calls[0][1] as { candidates: Record<string, unknown>[] }).candidates
    expect(savedCandidates[0].reasoning_effort).toBe('minimal')
  })
})
