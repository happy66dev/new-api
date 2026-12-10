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
import { describe, expect, it } from 'vitest'

import type {
  GlobalVirtualModelSquareCandidate,
  GlobalVirtualModelSquareFailureRule,
  PricingModel,
} from '../../types'
import {
  describeVirtualImportError,
  describeVirtualImportSkipReason,
  formatVirtualFreezeTime,
  getVirtualCandidateCount,
  getVirtualCandidateLabel,
  getVirtualCandidateSourceLabel,
  getVirtualErrorClassLabel,
  getVirtualFailureActionLabel,
  getVirtualFailureStatusText,
  getVirtualImportErrorCode,
  getVirtualImportSkippedCandidates,
  getVirtualRuleFailureCountEntries,
  getVirtualUnhittableReasonLabel,
  isGlobalVirtualModel,
  isVirtualFreezeActive,
  normalizeVirtualImportName,
  partitionVirtualCandidates,
} from '../virtual-model-square'

// identityT 直接返回翻译键，断言「选了哪个文案键」而不是某一种语言的完整文案喵。
const identityT = (key: string): string => key

// makeCandidate 构造最小候选，各用例只覆盖自己关心的字段喵。
function makeCandidate(
  overrides: Partial<GlobalVirtualModelSquareCandidate> = {}
): GlobalVirtualModelSquareCandidate {
  return {
    order: 1,
    candidate_id: 11,
    source_type: 'internal',
    label: 'gpt-4o',
    group_name: 'default',
    enabled: true,
    hittable: true,
    importable: true,
    masked: false,
    ...overrides,
  }
}

// makePricingModel 构造最小模型广场条目喵。
function makePricingModel(overrides: Partial<PricingModel> = {}): PricingModel {
  return {
    id: 1,
    model_name: 'virtual/demo',
    quota_type: 0,
    model_ratio: 1,
    completion_ratio: 1,
    enable_groups: ['default'],
    ...overrides,
  }
}

// makeRule 构造最小失败规则喵。
function makeRule(
  overrides: Partial<GlobalVirtualModelSquareFailureRule> = {}
): GlobalVirtualModelSquareFailureRule {
  return {
    rule_order: 1,
    http_status: 0,
    http_status_max: 0,
    error_class: '',
    action: 'next',
    freeze_seconds: 0,
    consecutive_failure_threshold: 0,
    ...overrides,
  }
}

// makeAxiosError 构造带响应体的 axios 风格错误，axios 自身的 code 故意设置成非业务错误码喵。
function makeAxiosError(
  status: number,
  data: Record<string, unknown>
): Error & { response: { status: number; data: Record<string, unknown> } } {
  const error = new Error('Request failed') as Error & {
    isAxiosError: boolean
    code: string
    response: { status: number; data: Record<string, unknown> }
  }
  error.isAxiosError = true
  error.code = 'ERR_BAD_REQUEST'
  error.response = { status, data }
  return error
}

describe('isGlobalVirtualModel', () => {
  it('recognizes only entries owned by the virtual source', () => {
    // 只有后端标记为 virtual 的条目才是全局虚拟模型喵。
    expect(
      isGlobalVirtualModel(makePricingModel({ owner_by: 'virtual' }))
    ).toBe(true)
    expect(
      isGlobalVirtualModel(makePricingModel({ owner_by: 'user-shared' }))
    ).toBe(false)
    expect(isGlobalVirtualModel(makePricingModel())).toBe(false)
  })

  it('treats a missing entry as a normal model', () => {
    // 喵~防御：空条目不能抛错，按普通模型处理喵。
    expect(isGlobalVirtualModel(null as unknown as PricingModel)).toBe(false)
  })
})

describe('getVirtualCandidateCount', () => {
  it('returns a floored count for finite non-negative numbers', () => {
    expect(
      getVirtualCandidateCount(makePricingModel({ virtual_candidate_count: 3 }))
    ).toBe(3)
    expect(
      getVirtualCandidateCount(
        makePricingModel({ virtual_candidate_count: 2.7 })
      )
    ).toBe(2)
    expect(
      getVirtualCandidateCount(makePricingModel({ virtual_candidate_count: 0 }))
    ).toBe(0)
  })

  it('returns null for missing, negative or non-finite counts', () => {
    // 喵~防御：非法数量不展示，避免渲染出 NaN 喵。
    expect(getVirtualCandidateCount(makePricingModel())).toBeNull()
    expect(
      getVirtualCandidateCount(
        makePricingModel({ virtual_candidate_count: -1 })
      )
    ).toBeNull()
    expect(
      getVirtualCandidateCount(
        makePricingModel({ virtual_candidate_count: Number.NaN })
      )
    ).toBeNull()
  })
})

describe('partitionVirtualCandidates', () => {
  it('splits candidates by hittable while keeping chain order', () => {
    const partition = partitionVirtualCandidates([
      makeCandidate({ candidate_id: 1, order: 1 }),
      makeCandidate({ candidate_id: 2, order: 2, hittable: false }),
      makeCandidate({ candidate_id: 3, order: 3 }),
    ])
    expect(partition.hittable.map((item) => item.order)).toEqual([1, 3])
    expect(partition.unhittable.map((item) => item.order)).toEqual([2])
  })

  it('returns empty groups for missing or non-array input', () => {
    // 喵~防御：空值与畸形输入都得到稳定的空结构喵。
    expect(partitionVirtualCandidates(null)).toEqual({
      hittable: [],
      unhittable: [],
    })
    expect(partitionVirtualCandidates(undefined)).toEqual({
      hittable: [],
      unhittable: [],
    })
    expect(
      partitionVirtualCandidates(
        'oops' as unknown as GlobalVirtualModelSquareCandidate[]
      )
    ).toEqual({ hittable: [], unhittable: [] })
  })

  it('skips empty candidate entries', () => {
    const partition = partitionVirtualCandidates([
      null as unknown as GlobalVirtualModelSquareCandidate,
      makeCandidate({ candidate_id: 5 }),
    ])
    expect(partition.hittable).toHaveLength(1)
    expect(partition.unhittable).toHaveLength(0)
  })
})

describe('candidate and rule labels', () => {
  it('maps every unhittable reason to a neutral label key', () => {
    expect(getVirtualUnhittableReasonLabel('disabled', identityT)).toBe(
      'Disabled'
    )
    expect(getVirtualUnhittableReasonLabel('manual_freeze', identityT)).toBe(
      'Manually frozen'
    )
    expect(getVirtualUnhittableReasonLabel('auto_freeze', identityT)).toBe(
      'Automatically frozen'
    )
    expect(getVirtualUnhittableReasonLabel('no_permission', identityT)).toBe(
      'No group permission'
    )
  })

  it('falls back to a neutral label for unknown or missing reasons', () => {
    // 喵~防御：未知原因码不暴露后端原始值喵。
    expect(getVirtualUnhittableReasonLabel('weird_reason', identityT)).toBe(
      'Currently unavailable'
    )
    expect(getVirtualUnhittableReasonLabel(undefined, identityT)).toBe(
      'Currently unavailable'
    )
  })

  it('translates known sources and keeps unknown sources visible', () => {
    expect(getVirtualCandidateSourceLabel('internal', identityT)).toBe(
      'Internal model'
    )
    expect(getVirtualCandidateSourceLabel('custom', identityT)).toBe(
      'Custom upstream'
    )
    expect(getVirtualCandidateSourceLabel('legacy', identityT)).toBe('legacy')
    // 喵~防御：来源为空时给出中性占位而不是空白喵。
    expect(getVirtualCandidateSourceLabel('', identityT)).toBe('Unknown')
    expect(getVirtualCandidateSourceLabel(undefined, identityT)).toBe('Unknown')
  })

  it('translates known error classes and keeps unknown ones raw', () => {
    expect(getVirtualErrorClassLabel('timeout', identityT)).toBe('Timeout')
    expect(getVirtualErrorClassLabel('stalled_stream', identityT)).toBe(
      'Stalled stream'
    )
    expect(getVirtualErrorClassLabel('stream_cut', identityT)).toBe(
      'Stream cut'
    )
    expect(getVirtualErrorClassLabel('rate_limited', identityT)).toBe(
      'rate_limited'
    )
    // 喵~防御：空分类返回 null，由调用方显示「无」喵。
    expect(getVirtualErrorClassLabel('', identityT)).toBeNull()
    expect(getVirtualErrorClassLabel('   ', identityT)).toBeNull()
    expect(getVirtualErrorClassLabel(undefined, identityT)).toBeNull()
  })

  it('translates failure actions and keeps unknown ones raw', () => {
    expect(getVirtualFailureActionLabel('retry', identityT)).toBe(
      'Retry current candidate'
    )
    expect(getVirtualFailureActionLabel('next', identityT)).toBe(
      'Use next candidate'
    )
    expect(getVirtualFailureActionLabel('freeze', identityT)).toBe(
      'Freeze candidate'
    )
    expect(getVirtualFailureActionLabel('passthrough', identityT)).toBe(
      'Return upstream error'
    )
    expect(getVirtualFailureActionLabel('abort', identityT)).toBe('abort')
    expect(getVirtualFailureActionLabel('', identityT)).toBe('Unknown')
  })

  it('formats status code ranges and reports unrestricted rules as null', () => {
    expect(
      getVirtualFailureStatusText(
        makeRule({ http_status: 500, http_status_max: 524 })
      )
    ).toBe('500–524')
    expect(getVirtualFailureStatusText(makeRule({ http_status: 429 }))).toBe(
      '429'
    )
    expect(getVirtualFailureStatusText(makeRule())).toBeNull()
    // 喵~防御：区间上界小于下界时不显示区间，退回单值喵。
    expect(
      getVirtualFailureStatusText(
        makeRule({ http_status: 500, http_status_max: 400 })
      )
    ).toBe('500')
    expect(
      getVirtualFailureStatusText(
        makeRule({ http_status: Number.NaN, http_status_max: 0 })
      )
    ).toBeNull()
  })

  it('localizes backend placeholder labels and keeps real model names', () => {
    expect(
      getVirtualCandidateLabel(
        makeCandidate({ label: '候选 3', order: 3 }),
        identityT
      )
    ).toBe('Candidate {{index}}')
    expect(
      getVirtualCandidateLabel(makeCandidate({ label: '' }), identityT)
    ).toBe('Candidate {{index}}')
    expect(getVirtualCandidateLabel(makeCandidate(), identityT)).toBe('gpt-4o')
  })
})

describe('freeze helpers', () => {
  it('treats only future timestamps as active freezes', () => {
    expect(isVirtualFreezeActive(200, 100)).toBe(true)
    expect(isVirtualFreezeActive(100, 100)).toBe(false)
    expect(isVirtualFreezeActive(0, 100)).toBe(false)
    // 喵~防御：非有限数与空值一律按未冻结处理喵。
    expect(isVirtualFreezeActive(Number.NaN, 100)).toBe(false)
    expect(isVirtualFreezeActive(undefined, 100)).toBe(false)
  })

  it('formats valid timestamps and guards invalid ones', () => {
    expect(formatVirtualFreezeTime(0)).not.toBe('—')
    expect(formatVirtualFreezeTime(Number.NaN)).toBe('—')
    expect(formatVirtualFreezeTime(Number.POSITIVE_INFINITY)).toBe('—')
  })
})

describe('getVirtualRuleFailureCountEntries', () => {
  it('sorts entries by rule order and drops invalid ones', () => {
    expect(
      getVirtualRuleFailureCountEntries({
        '3': 1,
        '1': 2,
        x: 4,
        '2': Number.NaN,
      })
    ).toEqual([
      { ruleOrder: 1, count: 2 },
      { ruleOrder: 3, count: 1 },
    ])
  })

  it('returns an empty list for missing counts', () => {
    // 喵~防御：空值与畸形输入都得到空数组喵。
    expect(getVirtualRuleFailureCountEntries(null)).toEqual([])
    expect(getVirtualRuleFailureCountEntries(undefined)).toEqual([])
  })
})

describe('normalizeVirtualImportName', () => {
  it('accepts plain names and strips the fixed prefix', () => {
    expect(normalizeVirtualImportName('My-Model_1')).toEqual({
      ok: true,
      name: 'my-model_1',
    })
    expect(normalizeVirtualImportName('  virtual/Copy  ')).toEqual({
      ok: true,
      name: 'copy',
    })
  })

  it('reports empty input separately from invalid input', () => {
    expect(normalizeVirtualImportName('')).toEqual({
      ok: false,
      reason: 'empty',
    })
    expect(normalizeVirtualImportName('   ')).toEqual({
      ok: false,
      reason: 'empty',
    })
    // 喵~防御：非字符串输入按空值处理喵。
    expect(normalizeVirtualImportName(null)).toEqual({
      ok: false,
      reason: 'empty',
    })
    expect(normalizeVirtualImportName(undefined)).toEqual({
      ok: false,
      reason: 'empty',
    })
  })

  it('rejects illegal characters and overlong names', () => {
    expect(normalizeVirtualImportName('has space')).toEqual({
      ok: false,
      reason: 'invalid',
    })
    expect(normalizeVirtualImportName('中文名')).toEqual({
      ok: false,
      reason: 'invalid',
    })
    expect(normalizeVirtualImportName('virtual/')).toEqual({
      ok: false,
      reason: 'invalid',
    })
    expect(normalizeVirtualImportName('a'.repeat(97))).toEqual({
      ok: false,
      reason: 'invalid',
    })
    expect(normalizeVirtualImportName('a'.repeat(96))).toEqual({
      ok: true,
      name: 'a'.repeat(96),
    })
  })
})

describe('describeVirtualImportSkipReason', () => {
  it('maps every stable reason code to a neutral message key', () => {
    const reasonKeys: Record<string, string> = {
      custom_candidate_dropped:
        'Custom upstream candidates are not copied during import',
      candidate_not_importable: 'This candidate does not allow import',
      group_not_configured: 'This candidate has no group configured',
      auto_group_not_supported:
        'This candidate uses the automatic group, which virtual models do not support',
      group_not_accessible: "Your account cannot access this candidate's group",
      model_not_available_in_group:
        "This model has no available channel in the candidate's group",
    }
    for (const [reason, messageKey] of Object.entries(reasonKeys)) {
      expect(
        describeVirtualImportSkipReason(reason, '后端说明', identityT)
      ).toBe(messageKey)
    }
  })

  it('falls back to the backend message and then to a neutral label', () => {
    expect(
      describeVirtualImportSkipReason('future_reason', '后端说明', identityT)
    ).toBe('后端说明')
    // 喵~防御：原因码与说明都为空时不出现空白喵。
    expect(describeVirtualImportSkipReason(undefined, '  ', identityT)).toBe(
      'This candidate was skipped'
    )
  })
})

describe('import error helpers', () => {
  it('reads the business code from the response body instead of the axios code', () => {
    const error = makeAxiosError(403, {
      success: false,
      code: 'virtual_model_import_disabled',
      message: '该虚拟模型不允许导入',
    })
    expect(getVirtualImportErrorCode(error)).toBe(
      'virtual_model_import_disabled'
    )
    // 喵~防御：没有响应体的错误没有业务错误码喵。
    expect(getVirtualImportErrorCode(new Error('boom'))).toBeNull()
    expect(getVirtualImportErrorCode(null)).toBeNull()
  })

  it('reads the business code from a wrapped business failure', () => {
    const error = new Error('wrapped', {
      cause: { success: false, code: 'virtual_model_import_disabled' },
    })
    expect(getVirtualImportErrorCode(error)).toBe(
      'virtual_model_import_disabled'
    )
  })

  it('normalizes skipped candidates and drops malformed entries', () => {
    const error = makeAxiosError(400, {
      success: false,
      code: 'virtual_model_import_nothing_importable',
      skipped_candidates: [
        {
          order: 1,
          source: 'custom',
          reason: 'custom_candidate_dropped',
          message: 'x',
        },
        { order: 'bad', reason: 1 },
        null,
      ],
    })
    expect(getVirtualImportSkippedCandidates(error)).toEqual([
      {
        order: 1,
        source: 'custom',
        reason: 'custom_candidate_dropped',
        message: 'x',
      },
    ])
    // 喵~防御：没有跳过清单或清单不是数组时返回空数组喵。
    expect(getVirtualImportSkippedCandidates(new Error('boom'))).toEqual([])
    expect(
      getVirtualImportSkippedCandidates(
        makeAxiosError(400, {
          success: false,
          code: 'x',
          skipped_candidates: 'no',
        })
      )
    ).toEqual([])
  })

  it('maps import error codes to neutral messages', () => {
    expect(
      describeVirtualImportError(
        makeAxiosError(403, {
          success: false,
          code: 'virtual_model_import_disabled',
          message: '该虚拟模型不允许导入',
        }),
        identityT,
        'fallback'
      )
    ).toBe('This virtual model does not allow import')
    expect(
      describeVirtualImportError(
        makeAxiosError(400, {
          success: false,
          code: 'virtual_model_import_nothing_importable',
          message: '该虚拟模型没有可导入的候选',
        }),
        identityT,
        'fallback'
      )
    ).toBe('This virtual model has no candidates available to your account')
  })

  it('uses the shared registry message for a name conflict', () => {
    expect(
      describeVirtualImportError(
        makeAxiosError(409, {
          success: false,
          code: 'virtual_model_name_conflict',
          message: '该虚拟模型名称已被使用，请更换名称',
        }),
        identityT,
        'fallback'
      )
    ).toBe('That model name is already taken. Please choose another one.')
  })

  it('keeps the server reason for unknown codes and uses the fallback without one', () => {
    expect(
      describeVirtualImportError(
        makeAxiosError(500, {
          success: false,
          code: 'unexpected_code',
          message: '数据库繁忙',
        }),
        identityT,
        'fallback'
      )
    ).toBe('数据库繁忙')
    expect(describeVirtualImportError(null, identityT, 'fallback')).toBe(
      'fallback'
    )
  })
})
