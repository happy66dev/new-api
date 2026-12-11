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

import {
  PricingSidebar,
  type PricingSidebarProps,
} from '../components/pricing-sidebar'
import {
  PricingToolbar,
  type PricingToolbarProps,
} from '../components/pricing-toolbar'

function toolbarProps(): PricingToolbarProps {
  return {
    filteredCount: 2,
    totalCount: 2,
    sortBy: 'name',
    tokenUnit: 'M',
    showRechargePrice: false,
    viewMode: 'card',
    quotaTypeFilter: 'all',
    endpointTypeFilter: 'all',
    vendorFilter: 'all',
    groupFilter: 'all',
    tagFilter: 'all',
    onSortChange: vi.fn(),
    onTokenUnitChange: vi.fn(),
    onRechargePriceChange: vi.fn(),
    onViewModeChange: vi.fn(),
    onQuotaTypeChange: vi.fn(),
    onEndpointTypeChange: vi.fn(),
    onVendorChange: vi.fn(),
    onGroupChange: vi.fn(),
    onTagChange: vi.fn(),
    vendors: [],
    groups: ['default', 'premium'],
    groupRatios: { default: 1, premium: 3 },
    tags: [],
    models: [],
    hasActiveFilters: false,
    activeFilterCount: 0,
    onClearFilters: vi.fn(),
  }
}

describe('pricing controls', () => {
  it('lists categorized groups under collapsible headings after the uncategorized ones', async () => {
    // 用工具栏 props 的公共字段构造侧栏 props，避免重复维护两份夹具喵。
    const toolbarPropsFixture = toolbarProps()
    // 侧栏专属的筛选回调与交互字段喵。
    const sidebarProps: PricingSidebarProps = {
      quotaTypeFilter: toolbarPropsFixture.quotaTypeFilter,
      endpointTypeFilter: toolbarPropsFixture.endpointTypeFilter,
      vendorFilter: toolbarPropsFixture.vendorFilter,
      groupFilter: toolbarPropsFixture.groupFilter,
      tagFilter: toolbarPropsFixture.tagFilter,
      onQuotaTypeChange: toolbarPropsFixture.onQuotaTypeChange,
      onEndpointTypeChange: toolbarPropsFixture.onEndpointTypeChange,
      onVendorChange: toolbarPropsFixture.onVendorChange,
      onGroupChange: toolbarPropsFixture.onGroupChange,
      onTagChange: toolbarPropsFixture.onTagChange,
      vendors: toolbarPropsFixture.vendors,
      groups: ['default', 'claude-max', 'claude-pro', 'gpt-plus'],
      groupRatios: {
        default: 1,
        'claude-max': 1.4,
        'claude-pro': 0.47,
        'gpt-plus': 0.13,
      },
      // 两个 Claude 分组归入同一分类，gpt-plus 单独一个分类，default 保持未分类喵。
      groupCategories: {
        'claude-max': 'Claude',
        'claude-pro': 'Claude',
        'gpt-plus': 'GPT',
      },
      tags: toolbarPropsFixture.tags,
      models: toolbarPropsFixture.models,
      hasActiveFilters: toolbarPropsFixture.hasActiveFilters,
      onClearFilters: toolbarPropsFixture.onClearFilters,
    }
    // 创建用户交互模拟器，用于点击分类标题与分组标签喵。
    const user = userEvent.setup()
    // 渲染侧栏喵。
    render(<PricingSidebar {...sidebarProps} />)

    // 未分类分组的按钮，名称为「default x1」喵。
    const uncategorized = screen.getByRole('button', { name: /^default\s*x1$/ })
    // 分类标题按钮，名称为分类名本身喵。
    const claude = screen.getByRole('button', { name: 'Claude' })
    // 分类默认展开，因此 aria-expanded 应为 true喵。
    expect(claude).toHaveAttribute('aria-expanded', 'true')
    // 断言未分类分组排在分类标题之前喵。
    expect(
      uncategorized.compareDocumentPosition(claude) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()
    // 分类内的分组标签可见喵。
    expect(
      screen.getByRole('button', { name: /^claude-max\s*x1\.4$/ })
    ).toBeVisible()
    // 另一个分类里的分组标签同样可见喵。
    expect(
      screen.getByRole('button', { name: /^gpt-plus\s*x0\.13$/ })
    ).toBeVisible()

    // 点击分类内的分组标签应回调分组筛选喵。
    await user.click(screen.getByRole('button', { name: /^claude-pro/ }))
    expect(sidebarProps.onGroupChange).toHaveBeenCalledWith('claude-pro')

    // 折叠 Claude 分类后，其下分组应隐藏，其他分类不受影响喵。
    await user.click(claude)
    expect(screen.queryByRole('button', { name: /^claude-max/ })).toBeNull()
    expect(screen.getByRole('button', { name: /^gpt-plus/ })).toBeVisible()
  })

  it('changes the token unit and keeps the selected unit pressed when clicked again', async () => {
    const props = toolbarProps()
    const user = userEvent.setup()
    const { rerender } = render(<PricingToolbar {...props} />)
    await user.click(screen.getByRole('button', { name: '/1K' }))
    expect(props.onTokenUnitChange).toHaveBeenCalledWith('K')
    rerender(<PricingToolbar {...props} tokenUnit='K' />)
    const selected = screen.getByRole('button', { name: '/1K' })
    expect(selected).toHaveAttribute('aria-pressed', 'true')
    await user.click(selected)
    expect(selected).toHaveAttribute('aria-pressed', 'true')
    expect(props.onTokenUnitChange).toHaveBeenCalledTimes(1)
  })

  it('changes the recharge display mode with an accessible selected state', async () => {
    const props = toolbarProps()
    const user = userEvent.setup()
    const { rerender } = render(<PricingToolbar {...props} />)
    await user.click(screen.getByRole('button', { name: 'Recharge' }))
    expect(props.onRechargePriceChange).toHaveBeenCalledWith(true)
    rerender(<PricingToolbar {...props} showRechargePrice />)
    expect(screen.getByRole('button', { name: 'Recharge' })).toHaveAttribute(
      'aria-pressed',
      'true'
    )
    expect(screen.getByRole('button', { name: 'Standard' })).toHaveAttribute(
      'aria-pressed',
      'false'
    )
  })

  it('switches to table view with the keyboard and exposes the selected view', async () => {
    const props = toolbarProps()
    const user = userEvent.setup()
    const { rerender } = render(<PricingToolbar {...props} />)
    const tableButton = screen.getByRole('button', { name: 'Table view' })
    tableButton.focus()
    await user.keyboard('{Enter}')
    expect(props.onViewModeChange).toHaveBeenCalledWith('table')
    rerender(<PricingToolbar {...props} viewMode='table' />)
    expect(tableButton).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: 'Card view' })).toHaveAttribute(
      'aria-pressed',
      'false'
    )
  })

  it('selects price sorting from the shared dropdown', async () => {
    const props = toolbarProps()
    const user = userEvent.setup()
    render(<PricingToolbar {...props} />)
    await user.click(screen.getByRole('button', { name: 'Name' }))
    await user.click(
      screen.getByRole('menuitem', { name: 'Price: Low to High' })
    )
    expect(props.onSortChange).toHaveBeenCalledWith('price-low')
  })

  it('opens mobile filters from the left, selects a group, and restores focus on close', async () => {
    const props = toolbarProps()
    const user = userEvent.setup()
    const { rerender } = render(<PricingToolbar {...props} />)
    await user.click(screen.getByRole('button', { name: 'Filter' }))
    const dialog = await screen.findByRole('dialog', { name: 'Filter' })
    expect(dialog).toHaveAttribute('data-side', 'left')
    expect(within(dialog).getByRole('button', { name: 'Reset' })).toBeDisabled()
    await user.click(within(dialog).getByRole('button', { name: /premium/ }))
    expect(props.onGroupChange).toHaveBeenCalledWith('premium')
    rerender(
      <PricingToolbar
        {...props}
        groupFilter='premium'
        hasActiveFilters
        activeFilterCount={1}
      />
    )
    expect(
      within(dialog).getByRole('button', { name: /premium/ })
    ).toHaveAttribute('aria-pressed', 'true')
    await user.click(within(dialog).getByRole('button', { name: 'Reset' }))
    expect(props.onClearFilters).toHaveBeenCalledOnce()
    await user.keyboard('{Escape}')
    expect(await screen.findByRole('button', { name: /Filter/ })).toHaveFocus()
  })
})
