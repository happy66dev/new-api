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
import assert from 'node:assert/strict'

import { describe, test } from 'vitest'

import type { VirtualModelSettings } from '../types'
import {
  VIRTUAL_MODEL_DEFAULT_SECTION,
  VIRTUAL_MODEL_SECTION_IDS,
  getVirtualModelSectionContent,
  getVirtualModelSectionMeta,
  getVirtualModelSectionNavItems,
} from '../virtual-models/section-registry'

const settings: VirtualModelSettings = {
  // 用户虚拟模型功能开关默认开启，与后端默认值保持一致喵。
  UserVirtualModelEnabled: true,
  // 失败重试最低间隔，单位：秒，与后端默认值 1 秒保持一致喵。
  VirtualModelRetryMinIntervalSeconds: 1,
  // 单请求上游尝试上限，单位：次，与后端默认值 32 次保持一致喵。
  VirtualModelUpstreamAttemptLimit: 32,
}

describe('virtual model settings section', () => {
  test('exposes exactly one execution-limits section as the default', () => {
    assert.deepEqual([...VIRTUAL_MODEL_SECTION_IDS], ['execution-limits'])
    assert.equal(VIRTUAL_MODEL_DEFAULT_SECTION, 'execution-limits')
  })

  test('builds nav items pointing at the virtual-models settings path', () => {
    const t = (key: string) => key
    const navItems = getVirtualModelSectionNavItems(t as never)
    assert.equal(navItems.length, 1)
    assert.equal(
      navItems[0]?.url,
      '/system-settings/virtual-models/execution-limits'
    )
  })

  test('exposes section metadata for the execution-limits section', () => {
    const meta = getVirtualModelSectionMeta('execution-limits')
    assert.ok(meta)
  })

  test('renders the section content with the configured attempt limit', () => {
    const content = getVirtualModelSectionContent('execution-limits', settings)
    assert.ok(content)
  })
})
