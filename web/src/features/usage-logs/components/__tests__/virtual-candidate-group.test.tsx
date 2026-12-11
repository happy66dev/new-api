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
import { render, screen, within } from '@testing-library/react'
import i18next from 'i18next'
import { afterEach, beforeAll, describe, expect, test } from 'vitest'

import type { UsageLog } from '../../data/schema'
import type { LogOtherData } from '../../types'
import { DetailsDialog } from '../dialogs/details-dialog'

// 测试用到的英文文案键，与语言包里的英文原文保持一致喵。
const i18nKeys = {
  'Log Details': 'Log Details',
  Consume: 'Consume',
  'Candidate Attempts': 'Candidate Attempts',
  Candidate: 'Candidate',
  'Copy to clipboard': 'Copy to clipboard',
}

/** 构造一条虚拟模型消费日志，other 由各用例按需给出喵。 */
function makeLog(other: LogOtherData): UsageLog {
  return {
    id: 1,
    user_id: 1,
    created_at: 1,
    type: 9,
    content: '',
    username: 'user',
    token_name: 'token',
    model_name: 'virtual/demo',
    model_icon: '',
    provider_icon: '',
    quota: 9000,
    prompt_tokens: 300,
    completion_tokens: 60,
    use_time: 2,
    is_stream: true,
    channel: 0,
    channel_name: '',
    token_id: 1,
    group: 'default',
    ip: '',
    other: JSON.stringify(other),
    request_id: 'req-virtual-candidates',
    upstream_request_id: '',
  }
}

/** 渲染指定 other 的日志详情弹窗，并返回可用于清理的 QueryClient 喵。 */
function renderDetails(other: LogOtherData): QueryClient {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const freshAt = Date.now() + 60_000
  // 预置状态与定价缓存，避免详情弹窗发起额外请求喵。
  queryClient.setQueryData(['status'], {}, { updatedAt: freshAt })
  queryClient.setQueryData(
    ['pricing'],
    { data: [], vendors: [] },
    { updatedAt: freshAt }
  )

  render(
    <QueryClientProvider client={queryClient}>
      <DetailsDialog
        log={makeLog(other)}
        isAdmin={false}
        isRoot={false}
        open
        onOpenChange={() => undefined}
      />
    </QueryClientProvider>
  )
  return queryClient
}

describe('virtual model candidate source badge', () => {
  const queryClients: QueryClient[] = []

  beforeAll(() => {
    i18next.addResourceBundle('en', 'translation', i18nKeys)
  })

  afterEach(() => {
    for (const queryClient of queryClients) {
      queryClient.clear()
    }
    queryClients.length = 0
  })

  test('候选带分组名时显示分组徽标且不再显示 internal 来源', () => {
    queryClients.push(
      renderDetails({
        virtual_model: 'virtual/demo',
        final_success: true,
        candidates: [
          {
            seq: 1,
            source: 'internal',
            group_name: 'vip',
            label: 'gpt-4o',
            success: true,
            status_code: 200,
          },
        ],
      })
    )

    // 个人虚拟模型的内部候选改为展示分组名，便于用户对账命中的分组喵。
    expect(screen.getByText('vip')).toBeVisible()
    expect(screen.queryByText('internal')).toBeNull()
    expect(screen.getByText('gpt-4o')).toBeVisible()
  })

  test('候选没有分组名时保留原来的来源徽标', () => {
    queryClients.push(
      renderDetails({
        virtual_model: 'virtual/demo',
        final_success: true,
        candidates: [
          {
            seq: 1,
            source: 'internal',
            label: 'gpt-4o',
            success: true,
            status_code: 200,
          },
          {
            seq: 2,
            source: 'custom',
            label: 'my-upstream',
            success: false,
            error_class: 'timeout',
          },
        ],
      })
    )

    // 全局虚拟模型与旧日志没有分组名，仍按来源展示 internal 与 custom喵。
    expect(screen.getByText('internal')).toBeVisible()
    expect(screen.getByText('custom')).toBeVisible()
  })

  test('分组名为空白时不显示空徽标，回退到来源徽标', () => {
    queryClients.push(
      renderDetails({
        virtual_model: 'virtual/demo',
        final_success: true,
        candidates: [
          {
            seq: 1,
            source: 'internal',
            // 喵~防御：后端万一下发空白分组名，不应渲染出空徽标喵。
            group_name: '   ',
            label: 'gpt-4o',
            success: true,
            status_code: 200,
          },
        ],
      })
    )

    expect(screen.getByText('internal')).toBeVisible()
    expect(screen.queryByText('   ')).toBeNull()
  })

  test('同一候选区块内分组徽标与来源徽标不会同时出现', () => {
    queryClients.push(
      renderDetails({
        virtual_model: 'virtual/demo',
        final_success: true,
        candidates: [
          {
            seq: 1,
            source: 'internal',
            group_name: 'svip',
            label: 'gpt-4o',
            success: true,
            status_code: 200,
          },
        ],
      })
    )

    const attemptsSection = screen.getByText('Candidate Attempts')
    const sectionScope = within(attemptsSection.closest('div') as HTMLElement)
    expect(sectionScope.getByText('svip')).toBeVisible()
    expect(sectionScope.queryByText('internal')).toBeNull()
  })
})
