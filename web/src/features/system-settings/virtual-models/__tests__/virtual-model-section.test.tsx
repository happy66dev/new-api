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
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, test, vi } from 'vitest'

import { updateSystemOption } from '../../api'
import { VirtualModelSection } from '../virtual-model-section'

// 直接拦截设置写接口，断言保存时提交的键名与取值都符合后端校验口径喵。
vi.mock('../../api', () => ({
  updateSystemOption: vi.fn(),
}))

// 保存按钮在生产环境通过 portal 渲染到页面头部，测试里换成一个同名的普通按钮，
// 这样既能点击保存，又不会引入真实 portal 容器依赖喵。
vi.mock('../../components/settings-page-context', () => ({
  useSuppressSettingsSectionHeader: () => false,
  SettingsPageFormActions: (props: {
    onSave: () => void
    isSaving?: boolean
  }) => (
    <button type='button' onClick={props.onSave} disabled={props.isSaving}>
      Save Changes
    </button>
  ),
}))

describe('virtual model retry settings', () => {
  test('saves the configured minimum retry interval', async () => {
    const user = userEvent.setup()
    const queryClient = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    })
    vi.mocked(updateSystemOption).mockResolvedValue({
      success: true,
      message: '',
    })

    render(
      <QueryClientProvider client={queryClient}>
        <VirtualModelSection
          defaultValues={{ VirtualModelRetryMinIntervalSeconds: 1 }}
        />
      </QueryClientProvider>
    )

    const intervalInput = screen.getByLabelText(
      'Minimum retry interval (seconds)'
    )
    // 数字输入框的 clear 会先产生 NaN 被安全适配器忽略，因此直接整值改写，避免拼出 15 这类脏值喵。
    fireEvent.change(intervalInput, { target: { value: '5' } })
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))

    await waitFor(() =>
      expect(updateSystemOption).toHaveBeenCalledWith({
        key: 'VirtualModelRetryMinIntervalSeconds',
        value: 5,
      })
    )
    queryClient.clear()
  })

  test('rejects values outside the allowed one to thirty second range', async () => {
    const user = userEvent.setup()
    const queryClient = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    })
    vi.mocked(updateSystemOption).mockClear()

    render(
      <QueryClientProvider client={queryClient}>
        <VirtualModelSection
          defaultValues={{ VirtualModelRetryMinIntervalSeconds: 1 }}
        />
      </QueryClientProvider>
    )

    const intervalInput = screen.getByLabelText(
      'Minimum retry interval (seconds)'
    )
    // 同上一用例：数字输入框直接整值改写，避免 clear 产生的 NaN 中间态影响断言喵。
    fireEvent.change(intervalInput, { target: { value: '31' } })
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))

    // 越界值必须被前端 zod 校验拦下，绝不发给后端喵。
    expect(
      await screen.findByText(
        'Minimum retry interval must be between 1 and 30 seconds'
      )
    ).toBeInTheDocument()
    expect(updateSystemOption).not.toHaveBeenCalled()
    queryClient.clear()
  })
})
