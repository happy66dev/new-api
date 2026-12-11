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
import type { AxiosAdapter } from 'axios'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { getSystemOptions } from '../api'

// 备份默认适配器，确保每个用例结束后恢复，避免污染其他测试喵。
const originalAdapter = api.defaults.adapter

afterEach(() => {
  // 恢复默认适配器，保证用例之间互不影响喵。
  api.defaults.adapter = originalAdapter
})

it('an options read started after an update returns the updated value while an earlier read is still in flight', async () => {
  // 服务端当前存储的选项值，会在中途被改成更新后的值喵。
  let storedValue = 'before update'
  // 释放挂起响应的回调，初始为空函数，稍后由 Promise 赋值喵。
  let releaseResponses = () => {}
  // 用于挂起响应的 Promise，保证两次请求同时在途喵。
  const responsesReleased = new Promise<void>((resolve) => {
    // 把 resolve 保存下来，供测试在合适的时机释放响应喵。
    releaseResponses = resolve
  })
  // 自定义适配器：请求发出时先记录当前值，等待释放后再返回，模拟慢响应喵。
  const adapter = vi.fn<AxiosAdapter>(async (config) => {
    // 先快照此刻的服务端值，确保返回的是请求发出时的数据喵。
    const value = storedValue
    // 等待测试释放，制造「保存前的读请求仍在途」的场景喵。
    await responsesReleased
    return {
      data: { success: true, data: [{ key: 'option', value }] },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  })
  // 用自定义适配器替换默认适配器喵。
  api.defaults.adapter = adapter

  // 第一次读取：模拟保存前发出的读请求喵。
  const readBeforeUpdate = getSystemOptions()
  // 等待第一次请求真正发出喵。
  await vi.waitFor(() => expect(adapter).toHaveBeenCalledTimes(1))
  // 模拟保存成功后服务端选项已更新喵。
  storedValue = 'after update'
  // 第二次读取：保存后立即回读，不能被去重成第一次的旧请求喵。
  const readAfterUpdate = getSystemOptions()
  // 释放两个挂起的响应喵。
  releaseResponses()

  // 保存前的读请求仍然返回旧值喵。
  expect((await readBeforeUpdate).data).toEqual([
    { key: 'option', value: 'before update' },
  ])
  // 保存后的读请求必须返回新值，这正是 disableDuplicate 要保护的契约喵。
  expect((await readAfterUpdate).data).toEqual([
    { key: 'option', value: 'after update' },
  ])
})
