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
import { describe, expect, test } from 'vitest'

import {
  normalizeVirtualModelDistributionRows,
  readVirtualModelTooltipModelName,
  resolveVirtualModelDistributionWindowHours,
} from '../virtual-model-distribution'

describe('resolveVirtualModelDistributionWindowHours', () => {
  test('falls back to 24 hours when the window is missing or not a finite number', () => {
    // 缺省、null、NaN、Infinity 与字符串都不是合法窗口，全部回退到 24 小时。
    expect(resolveVirtualModelDistributionWindowHours(undefined)).toBe(24)
    expect(resolveVirtualModelDistributionWindowHours(null)).toBe(24)
    expect(resolveVirtualModelDistributionWindowHours(Number.NaN)).toBe(24)
    expect(
      resolveVirtualModelDistributionWindowHours(Number.POSITIVE_INFINITY)
    ).toBe(24)
    expect(resolveVirtualModelDistributionWindowHours('24')).toBe(24)
  })

  test('rounds a valid window to the nearest whole hour', () => {
    expect(resolveVirtualModelDistributionWindowHours(24)).toBe(24)
    expect(resolveVirtualModelDistributionWindowHours(1.4)).toBe(1)
    expect(resolveVirtualModelDistributionWindowHours(1.6)).toBe(2)
  })

  test('raises a window below one hour to one hour', () => {
    expect(resolveVirtualModelDistributionWindowHours(0)).toBe(1)
    expect(resolveVirtualModelDistributionWindowHours(-5)).toBe(1)
  })

  test('caps a window beyond 720 hours at 720 hours', () => {
    expect(resolveVirtualModelDistributionWindowHours(721)).toBe(720)
    expect(resolveVirtualModelDistributionWindowHours(24 * 365)).toBe(720)
  })
})

describe('readVirtualModelTooltipModelName', () => {
  test('returns the trimmed model name from the requested field', () => {
    expect(
      readVirtualModelTooltipModelName({ model: '  virtual/demo ' }, 'model')
    ).toBe('virtual/demo')
    expect(readVirtualModelTooltipModelName({ Model: 'gpt-4o' }, 'Model')).toBe(
      'gpt-4o'
    )
  })

  test('returns an empty string when the datum is missing or not an object', () => {
    expect(readVirtualModelTooltipModelName(undefined, 'model')).toBe('')
    expect(readVirtualModelTooltipModelName(null, 'model')).toBe('')
    expect(readVirtualModelTooltipModelName('gpt-4o', 'model')).toBe('')
    expect(readVirtualModelTooltipModelName(42, 'model')).toBe('')
    expect(readVirtualModelTooltipModelName([], 'model')).toBe('')
  })

  test('returns an empty string when the field is missing, blank or not a string', () => {
    expect(readVirtualModelTooltipModelName({}, 'model')).toBe('')
    expect(readVirtualModelTooltipModelName({ model: '   ' }, 'model')).toBe('')
    expect(readVirtualModelTooltipModelName({ model: 42 }, 'model')).toBe('')
    expect(readVirtualModelTooltipModelName({ model: null }, 'model')).toBe('')
  })
})

describe('normalizeVirtualModelDistributionRows', () => {
  test('maps candidates to rows in chain order with sanitized numbers', () => {
    const rows = normalizeVirtualModelDistributionRows([
      {
        order: 1,
        label: ' gpt-4o ',
        request_count: 1200.9,
        success_rate: 0.985,
        avg_latency_ms: 1234.7,
        masked: false,
      },
      {
        order: 2,
        label: '候选 2',
        request_count: 12,
        success_rate: 1,
        avg_latency_ms: 0,
        masked: true,
      },
    ])

    expect(rows).toEqual([
      {
        key: '1-gpt-4o-0',
        order: 1,
        label: 'gpt-4o',
        requestCount: 1200,
        successRate: 0.985,
        avgLatencyMs: 1234,
      },
      {
        key: '2-候选 2-1',
        order: 2,
        label: '候选 2',
        requestCount: 12,
        successRate: 1,
        avgLatencyMs: 0,
      },
    ])
  })

  test('returns an empty list when candidates are missing or not an array', () => {
    expect(normalizeVirtualModelDistributionRows(undefined)).toEqual([])
    expect(normalizeVirtualModelDistributionRows(null)).toEqual([])
    expect(normalizeVirtualModelDistributionRows({})).toEqual([])
    expect(normalizeVirtualModelDistributionRows('candidates')).toEqual([])
  })

  test('skips null and primitive candidates', () => {
    const rows = normalizeVirtualModelDistributionRows([
      null,
      undefined,
      'gpt-4o',
      7,
      { order: 3, label: 'claude', request_count: 1 },
    ])

    expect(rows).toHaveLength(1)
    expect(rows[0]).toMatchObject({
      order: 3,
      label: 'claude',
      requestCount: 1,
    })
  })

  test('falls back to the position when the order is missing and keeps a blank label', () => {
    const rows = normalizeVirtualModelDistributionRows([
      { label: '', request_count: 0 },
      { order: 'first', label: 42 },
    ])

    expect(rows[0]).toMatchObject({ order: 1, label: '' })
    expect(rows[1]).toMatchObject({ order: 2, label: '' })
  })

  test('clamps an out-of-range success rate and zeroes invalid counts', () => {
    const rows = normalizeVirtualModelDistributionRows([
      {
        order: 1,
        label: 'a',
        request_count: -3,
        success_rate: 7,
        avg_latency_ms: Number.NaN,
      },
      {
        order: 2,
        label: 'b',
        request_count: Number.POSITIVE_INFINITY,
        success_rate: -1,
        avg_latency_ms: -20,
      },
    ])

    expect(rows[0]).toMatchObject({
      requestCount: 0,
      successRate: 1,
      avgLatencyMs: 0,
    })
    expect(rows[1]).toMatchObject({
      requestCount: 0,
      successRate: 0,
      avgLatencyMs: 0,
    })
  })
})
