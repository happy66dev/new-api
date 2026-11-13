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
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance, type i18n } from 'i18next'
import { useState } from 'react'
import { I18nextProvider } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import type { UpdateOptionRequest } from '../../types'
import { BotProtectionSection } from '../bot-protection-section'

// 机器人防护表单的全部字段默认值：新版表单把 hCaptcha / Cap / 难度等都纳入了 schema，
// 少一个必填字段就会让 props.defaultValues 的类型检查失败，所以这里要补齐成完整对象喵。
const defaults = {
  // 当前生效的验证码提供商，默认使用 Cloudflare Turnstile 喵。
  CaptchaType: 'turnstile' as const,
  // Turnstile 是否启用，默认关闭喵。
  TurnstileCheckEnabled: false,
  // Turnstile 站点公钥，默认为空表示尚未配置喵。
  TurnstileSiteKey: '',
  // Turnstile 私钥，默认为空表示尚未配置喵。
  TurnstileSecretKey: '',
  // hCaptcha 是否启用，默认关闭喵。
  HCaptchaEnabled: false,
  // hCaptcha 站点公钥，默认为空喵。
  HCaptchaSiteKey: '',
  // hCaptcha 私钥，默认为空喵。
  HCaptchaSecretKey: '',
  // Cap 自托管验证是否启用，默认关闭喵。
  CapEnabled: false,
  // Cap 服务端地址，默认为空喵。
  CapServerURL: '',
  // Cap 管理后台 API 密钥，默认为空喵。
  CapAdminAPIKey: '',
  // Cap 前端站点公钥，默认为空喵。
  CapSiteKey: '',
  // Cap 私钥，默认为空喵。
  CapSecretKey: '',
  // 签到场景专用 Cap 站点公钥，默认为空喵。
  CapCheckinSiteKey: '',
  // 签到场景专用 Cap 私钥，默认为空喵。
  CapCheckinSecretKey: '',
  // 登录验证码难度等级，取值 1~8，默认 4 表示中等难度喵。
  LoginCaptchaDifficulty: 4,
  // 签到验证码难度等级，取值 1~8，默认 4 表示中等难度喵。
  CheckinCaptchaDifficulty: 4,
  // 签到是否强制验证码，默认不强制喵。
  ForceCheckinCaptcha: false,
  // 兑换码是否强制验证码，默认不强制喵。
  ForceRedemptionCaptcha: false,
}

let testI18n: i18n

function Fixture() {
  const [container, setContainer] = useState<HTMLDivElement | null>(null)
  const [client] = useState(
    () => new QueryClient({ defaultOptions: { mutations: { retry: false } } })
  )

  return (
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={client}>
        <div ref={setContainer} />
        <SettingsPageProvider actionsContainer={container}>
          <BotProtectionSection defaultValues={defaults} />
        </SettingsPageProvider>
      </QueryClientProvider>
    </I18nextProvider>
  )
}

async function renderSettings() {
  const route = createRootRoute({ component: Fixture })
  const router = createRouter({
    routeTree: route,
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  await router.load()
  render(<RouterProvider router={router} />)
}

beforeEach(async () => {
  testI18n = createInstance()
  await testI18n.init({
    lng: 'en',
    fallbackLng: 'en',
    resources: { en: { translation: {} }, zh },
    interpolation: { escapeValue: false },
  })
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
})

describe('Bot Protection settings saves', () => {
  it('saves both keys before enabling Turnstile in one save', async () => {
    const savedOptions: Record<string, string | number | boolean> = {}
    const put = vi.spyOn(api, 'put').mockImplementation(async (_url, body) => {
      const request = body as UpdateOptionRequest
      savedOptions[request.key] = request.value
      return { data: { success: true, message: '' } } as never
    })
    const user = userEvent.setup()
    await renderSettings()
    // 表单同时存在 Turnstile / hCaptcha / Cap 三组同名标签，必须用占位符精确定位到 Turnstile 那两个输入框喵。
    await user.type(
      screen.getByPlaceholderText('Your Turnstile site key'),
      'site-key'
    )
    await user.type(
      screen.getByPlaceholderText('Your Turnstile secret key'),
      'secret-key'
    )
    await user.click(screen.getByRole('switch', { name: 'Enable Turnstile' }))
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))

    await waitFor(() => expect(put).toHaveBeenCalledTimes(3))
    expect(
      put.mock.calls.map(([, body]) => (body as UpdateOptionRequest).key)
    ).toEqual([
      'TurnstileSiteKey',
      'TurnstileSecretKey',
      'TurnstileCheckEnabled',
    ])
    expect(savedOptions).toEqual({
      TurnstileSiteKey: 'site-key',
      TurnstileSecretKey: 'secret-key',
      TurnstileCheckEnabled: true,
    })
  })
})
