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
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { GroupRatioVisualEditor } from '../group-ratio-visual-editor'

// 每个用例都用同一份最小夹具：两个分组、一个已存在的分类喵。
const baseProps = {
  groupRatio: '{"default":1,"vip":0.8}',
  topupGroupRatio: '{}',
  userUsableGroups: '{}',
  modelSquareVisibleGroups: '[]',
  groupGroupRatio: '{}',
  autoGroups: '[]',
  maxTokenAutoGroupsField: null,
  groupSpecialUsableGroup: '{}',
  groupRetryTimes: '{}',
}

// categoryCard 定位「Model plaza categories」卡片，避免与定价表里的同名按钮混淆喵。
function categoryCard(): HTMLElement {
  return screen
    .getByText('Model plaza categories')
    .closest('[data-slot="card"]') as HTMLElement
}

// categoryNameInput 取出第 index 个分类名输入框，默认第一行喵。
function categoryNameInput(index = 0): HTMLInputElement {
  // 按 placeholder 定位输入框，避免 Base UI 给输入框生成的随机 id 干扰可访问名称匹配喵。
  return within(categoryCard()).getAllByPlaceholderText(
    'Category name'
  )[index] as HTMLInputElement
}

describe('model plaza category card', () => {
  it('shows a field error when a category name is cleared while it still contains groups', async () => {
    // 初始配置里分类「Basic」包含 default 分组喵。
    render(
      <GroupRatioVisualEditor
        {...baseProps}
        modelSquareGroupCategories='{"default":"Basic"}'
        onChange={vi.fn()}
      />
    )
    // 清空分类名，模拟管理员把名称删掉但分组仍在的情况喵。
    const user = userEvent.setup()
    await user.clear(categoryNameInput())

    // 输入框应标记为非法喵。
    expect(categoryNameInput()).toHaveAttribute('aria-invalid', 'true')
    // 字段下方展示必填提示喵。
    expect(
      within(categoryCard()).getByText('Category name is required')
    ).toBeVisible()
  })

  it('marks duplicate category names on both rows', async () => {
    // 先渲染一个正常分类，再通过改名制造重名，验证逐行提示喵。
    render(
      <GroupRatioVisualEditor
        {...baseProps}
        modelSquareGroupCategories='{"default":"Basic","vip":"Premium"}'
        onChange={vi.fn()}
      />
    )
    // 两个分类各占一行喵。
    const nameInputs = within(categoryCard()).getAllByRole('textbox', {
      name: 'Category name',
    })
    expect(nameInputs).toHaveLength(2)
    // 把第二行的「Premium」改成「Basic」，制造重名喵。
    const user = userEvent.setup()
    await user.clear(nameInputs[1])
    await user.type(nameInputs[1], 'Basic')

    // 两行都标记为非法喵。
    expect(nameInputs[0]).toHaveAttribute('aria-invalid', 'true')
    expect(nameInputs[1]).toHaveAttribute('aria-invalid', 'true')
    // 两行都提示同一个重名分类名喵。
    expect(
      within(categoryCard()).getAllByText('Duplicate category names: Basic')
    ).toHaveLength(2)
  })

  it('warns about a group that is not in the pricing table', () => {
    // removed-group 不在分组倍率里，属于失效分组喵。
    render(
      <GroupRatioVisualEditor
        {...baseProps}
        modelSquareGroupCategories='{"removed-group":"Legacy"}'
        onChange={vi.fn()}
      />
    )

    // 提示里应列出该失效分组名喵。
    expect(
      within(categoryCard()).getByText(
        'Not in pricing table: removed-group'
      )
    ).toBeVisible()
  })

  it('saves category keys in the order the backend stores them', async () => {
    // 记录表单字段变更喵。
    const onChange = vi.fn()
    // 输入值故意用逆序键，验证序列化后会按字节序排序喵。
    render(
      <GroupRatioVisualEditor
        {...baseProps}
        modelSquareGroupCategories='{"vip":"Premium","default":"Basic"}'
        onChange={onChange}
      />
    )

    // 新增一个空分类行：空行不参与保存，因此不应产生字段变更喵。
    const user = userEvent.setup()
    await user.click(
      within(categoryCard()).getByRole('button', { name: 'Add category' })
    )
    // 新增空行不会写入字段喵。
    expect(onChange).not.toHaveBeenCalled()
    // 取新增行里的删除按钮（最后一行）喵。
    const deleteButtons = within(categoryCard()).getAllByRole('button', {
      name: 'Delete',
    })
    // 删除空行会触发一次序列化回写，但回写内容必须与已保存内容完全一致喵。
    await user.click(deleteButtons.at(-1) as HTMLElement)
    // 取出删除后的最后一次回写喵。
    const afterDeleteCall = onChange.mock.calls.at(-1) as [string, string]
    // 回写值与原始映射相同（键顺序也被规范化），因此保存时会判定为「无变化」喵。
    expect(JSON.parse(afterDeleteCall[1])).toEqual({
      default: 'Basic',
      vip: 'Premium',
    })
    // 序列化结果里键按字节序排列，保证与后端存储顺序一致喵。
    expect(afterDeleteCall[1]).toBe(
      JSON.stringify({ default: 'Basic', vip: 'Premium' }, null, 2)
    )

    // 真正修改分类名时才回写，且键顺序按字节序排列喵。
    await user.clear(categoryNameInput())
    await user.type(categoryNameInput(), 'Renamed')
    // 取出最后一次字段变更调用喵。
    const lastCall = onChange.mock.calls.at(-1) as [string, string]
    // 回写的字段名必须是分类映射字段喵。
    expect(lastCall[0]).toBe('ModelSquareGroupCategories')
    // 键按字节序输出：default 在 vip 之前喵。
    expect(JSON.parse(lastCall[1])).toEqual({
      default: 'Renamed',
      vip: 'Premium',
    })
  })
})
