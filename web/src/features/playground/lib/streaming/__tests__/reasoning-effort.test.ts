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
import { beforeEach, describe, expect, test } from 'vitest'

import { useAuthStore } from '@/stores/auth-store'

import {
  DEFAULT_CONFIG,
  DEFAULT_PARAMETER_ENABLED,
  STORAGE_KEYS,
} from '../../../constants'
import { getInitialPlaygroundConfig } from '../../state/playground-state-utils'
import { saveConfig } from '../../storage/storage'
import { buildChatCompletionPayload } from '../payload-builder'

// 当前登录用户的 ID，本地存储已按用户隔离，读写都必须带同一个用户喵。
const CURRENT_TEST_USER_ID = 1

// 存储版本号，需要与 storage-schema 里的 STORAGE_VERSION 保持一致喵。
const STORAGE_ENVELOPE_VERSION = 1

describe('reasoning effort configuration and requests', () => {
  beforeEach(() => {
    localStorage.clear()
    // 喵~防御：Playground 存储已按用户隔离，没有登录用户时读写都会被丢弃，所以先造一个登录态喵。
    useAuthStore.getState().auth.reset()
    useAuthStore.getState().auth.setUser({
      id: CURRENT_TEST_USER_ID,
      username: 'effort-tester',
      role: 1,
    })
  })

  test.each(['none', 'low', 'medium', 'high', 'xhigh', 'max'] as const)(
    'persists %s and sends it explicitly for streaming and non-streaming requests',
    (effort) => {
      saveConfig({ ...DEFAULT_CONFIG, reasoning_effort: effort })
      const config = getInitialPlaygroundConfig()
      expect(config.reasoning_effort).toBe(effort)
      for (const stream of [true, false]) {
        const payload = buildChatCompletionPayload(
          [],
          { ...config, stream },
          DEFAULT_PARAMETER_ENABLED
        )
        expect(payload.reasoning_effort).toBe(effort)
        expect(payload.stream).toBe(stream)
      }
    }
  )

  test.each([undefined, null, 'unsupported', 3, {}])(
    'falls back for old or invalid saved effort %j without losing the model',
    (effort) => {
      // 直接写原始存档时必须带上用户后缀，否则会被当成 legacy 共享数据清掉喵。
      localStorage.setItem(
        `${STORAGE_KEYS.CONFIG}:${CURRENT_TEST_USER_ID}`,
        JSON.stringify({
          version: STORAGE_ENVELOPE_VERSION,
          data: { model: 'saved-model', reasoning_effort: effort },
        })
      )
      const config = getInitialPlaygroundConfig()
      expect(config.model).toBe('saved-model')
      expect(config.reasoning_effort).toBe('default')
      expect(
        buildChatCompletionPayload([], config, DEFAULT_PARAMETER_ENABLED)
      ).not.toHaveProperty('reasoning_effort')
    }
  )

  test('returning to default removes an explicit effort from subsequent requests', () => {
    saveConfig({ ...DEFAULT_CONFIG, reasoning_effort: 'max' })
    saveConfig({ ...getInitialPlaygroundConfig(), reasoning_effort: 'default' })
    expect(
      buildChatCompletionPayload(
        [],
        getInitialPlaygroundConfig(),
        DEFAULT_PARAMETER_ENABLED
      )
    ).not.toHaveProperty('reasoning_effort')
  })
})
