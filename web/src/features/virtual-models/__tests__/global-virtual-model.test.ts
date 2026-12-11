/*
  Copyright (C) 2023-2026 QuantumNous

  This program is free software: you can redistribute it and/or modify
  it under the terms of the GNU Affero General Public License as published by
  the Free Software Foundation, either version 3 of the License, or
  (at your option) any later version.
*/
import { describe, expect, test } from 'vitest'

import type { VirtualModel } from '../api'
import {
  MAX_VIRTUAL_MODEL_ALIAS_LENGTH,
  MAX_VIRTUAL_MODEL_DESCRIPTION_LENGTH,
  MAX_VIRTUAL_MODEL_ICON_LENGTH,
  MAX_VIRTUAL_MODEL_PRICE_VALUE,
  MAX_VIRTUAL_MODEL_RPM_LIMIT,
  MAX_VIRTUAL_MODEL_SQUARE_GROUP_COUNT,
  createGlobalVirtualModelDraft,
  isVirtualModelNameConflictError,
  parseVirtualModelMaskFields,
  parseVirtualModelReasoningEffort,
  parseVirtualModelSquareGroups,
  validateGlobalVirtualModelDraft,
  type GlobalVirtualModelDraft,
} from '../lib/global-virtual-model'

// fakeTranslate 返回带插值参数的确定性文案，便于断言错误来自哪一条校验规则喵。
const fakeTranslate = (key: string, options?: Record<string, unknown>) =>
  options ? `${key}:${JSON.stringify(options)}` : key

// makeDraft 构造一份合法的全局草稿，各用例只覆盖自己关心的字段喵。
function makeDraft(overrides: Partial<GlobalVirtualModelDraft> = {}): GlobalVirtualModelDraft {
  return {
    alias: '',
    description: '',
    icon: '',
    squareVisible: false,
    squareGroups: [],
    pricingMode: 'candidate',
    inputPrice: '0',
    outputPrice: '0',
    cacheReadPrice: '0',
    cacheWritePrice: '0',
    perCallPrice: '0',
    importable: true,
    statsLevel: 'virtual',
    // 新建模型默认不限流，与后端「零值即不限」的口径一致喵。
    userRpmLimit: '0',
    modelRpmLimit: '0',
    ...overrides,
  }
}

// makeModel 构造一份只含全局字段的模型响应夹具喵。
function makeModel(overrides: Partial<VirtualModel> = {}): VirtualModel {
  return {
    id: 9,
    normalized_name: 'global-route',
    display_name: 'Global Route',
    enabled: true,
    loop_enabled: false,
    total_timeout_seconds: 120,
    max_loop_rounds: 1,
    fake_stream_enabled: false,
    stream_cut_action: '',
    stream_cut_retries: 0,
    version: 3,
    ...overrides,
  }
}

describe('parseVirtualModelSquareGroups', () => {
  test('parses a JSON array text into the group list in server order', () => {
    expect(parseVirtualModelSquareGroups('["default","vip"]')).toEqual(['default', 'vip'])
  })

  test('returns an empty list for empty, null, and undefined input', () => {
    expect(parseVirtualModelSquareGroups('')).toEqual([])
    expect(parseVirtualModelSquareGroups('   ')).toEqual([])
    expect(parseVirtualModelSquareGroups(null)).toEqual([])
    expect(parseVirtualModelSquareGroups(undefined)).toEqual([])
  })

  test('returns an empty list for malformed JSON or a non-array payload', () => {
    expect(parseVirtualModelSquareGroups('["default"')).toEqual([])
    expect(parseVirtualModelSquareGroups('{"default":true}')).toEqual([])
    expect(parseVirtualModelSquareGroups('"default"')).toEqual([])
  })

  test('drops blank, duplicate, and non-string entries', () => {
    expect(parseVirtualModelSquareGroups('[" default ","default","",7,null,"vip"]')).toEqual([
      'default',
      'vip',
    ])
  })
})

describe('parseVirtualModelMaskFields', () => {
  test('keeps only whitelisted fields in whitelist order', () => {
    expect(parseVirtualModelMaskFields(['price', 'model_name', 'unknown_field'])).toEqual([
      'model_name',
      'price',
    ])
  })

  test('keeps the reasoning effort mask field', () => {
    // 推理强度是新增的脱敏元素，必须能和既有元素一起被保留并排在白名单末尾喵。
    expect(parseVirtualModelMaskFields(['reasoning_effort', 'group'])).toEqual(['group', 'reasoning_effort'])
  })

  test('returns an empty list for non-array input', () => {
    expect(parseVirtualModelMaskFields(null)).toEqual([])
    expect(parseVirtualModelMaskFields('model_name')).toEqual([])
    expect(parseVirtualModelMaskFields(undefined)).toEqual([])
  })
})

describe('parseVirtualModelReasoningEffort', () => {
  test('keeps a whitelisted level', () => {
    expect(parseVirtualModelReasoningEffort('minimal')).toBe('minimal')
    expect(parseVirtualModelReasoningEffort(' xhigh ')).toBe('xhigh')
  })

  test('falls back to no override for empty, unknown, and non-string values', () => {
    // 喵~防御：脏值一律回退成空串，保证提交时不会把非法等级回传给后端喵。
    expect(parseVirtualModelReasoningEffort('')).toBe('')
    expect(parseVirtualModelReasoningEffort('none')).toBe('')
    expect(parseVirtualModelReasoningEffort(undefined)).toBe('')
    expect(parseVirtualModelReasoningEffort(3)).toBe('')
  })
})

describe('isVirtualModelNameConflictError', () => {
  test('detects the stable error code in an HTTP 409 response payload', () => {
    const conflictError = Object.assign(new Error('Request failed with status code 409'), {
      response: {
        status: 409,
        data: { success: false, code: 'virtual_model_name_conflict', message: '该虚拟模型名称已被使用' },
      },
    })
    expect(isVirtualModelNameConflictError(conflictError)).toBe(true)
  })

  test('detects the stable error code on a business failure response or an error cause', () => {
    expect(isVirtualModelNameConflictError({ success: false, code: 'virtual_model_name_conflict' })).toBe(true)
    expect(
      isVirtualModelNameConflictError(
        new Error('wrapped', { cause: { code: 'virtual_model_name_conflict' } })
      )
    ).toBe(true)
  })

  test('returns false for unrelated errors and non-object values', () => {
    expect(isVirtualModelNameConflictError(new Error('network down'))).toBe(false)
    expect(
      isVirtualModelNameConflictError({ response: { status: 409, data: { code: 'virtual_model_version_conflict' } } })
    ).toBe(false)
    expect(isVirtualModelNameConflictError(null)).toBe(false)
    expect(isVirtualModelNameConflictError(undefined)).toBe(false)
  })
})

describe('createGlobalVirtualModelDraft', () => {
  test('uses safe defaults for a new model', () => {
    expect(createGlobalVirtualModelDraft(null)).toEqual(makeDraft())
  })

  test('maps a stored model and falls back for empty enums', () => {
    const draft = createGlobalVirtualModelDraft(
      makeModel({
        alias: 'Route A',
        description: 'desc',
        icon: 'OpenAI',
        square_visible: true,
        square_groups: '["default","vip"]',
        pricing_mode: 'fixed',
        input_price: 1.5,
        output_price: 2,
        cache_read_price: 0.25,
        cache_write_price: 0.5,
        per_call_price: 0,
        importable: false,
        stats_level: 'candidate',
      })
    )
    expect(draft).toEqual(
      makeDraft({
        alias: 'Route A',
        description: 'desc',
        icon: 'OpenAI',
        squareVisible: true,
        squareGroups: ['default', 'vip'],
        pricingMode: 'fixed',
        inputPrice: '1.5',
        outputPrice: '2',
        cacheReadPrice: '0.25',
        cacheWritePrice: '0.5',
        perCallPrice: '0',
        importable: false,
        statsLevel: 'candidate',
      })
    )
  })

  test('falls back to candidate pricing and virtual statistics for empty enums', () => {
    const draft = createGlobalVirtualModelDraft(makeModel({ pricing_mode: '', stats_level: '' }))
    expect(draft.pricingMode).toBe('candidate')
    expect(draft.statsLevel).toBe('virtual')
  })

  test('restores stored RPM limits and defaults them to unlimited', () => {
    // 已保存的限流值必须原样回填成文本草稿，避免抽屉一打开就被清零喵。
    const storedDraft = createGlobalVirtualModelDraft(makeModel({ user_rpm_limit: 60, model_rpm_limit: 600 }))
    expect(storedDraft.userRpmLimit).toBe('60')
    expect(storedDraft.modelRpmLimit).toBe('600')
    // 喵~防御：响应缺省这两项时回填 0，表示不限喵。
    const freshDraft = createGlobalVirtualModelDraft(makeModel())
    expect(freshDraft.userRpmLimit).toBe('0')
    expect(freshDraft.modelRpmLimit).toBe('0')
  })
})

describe('validateGlobalVirtualModelDraft', () => {
  test('trims text fields, deduplicates groups, and parses prices', () => {
    const fields = validateGlobalVirtualModelDraft(
      makeDraft({
        alias: '  Route A  ',
        description: '  desc  ',
        icon: '  OpenAI  ',
        squareGroups: ['default', ' default ', '', 'vip'],
        pricingMode: 'fixed',
        inputPrice: ' 1.5 ',
        outputPrice: '',
        cacheReadPrice: '0.25',
        cacheWritePrice: '0',
        perCallPrice: '0',
        statsLevel: 'candidate',
        importable: false,
      }),
      fakeTranslate
    )
    expect(fields).toEqual({
      alias: 'Route A',
      description: 'desc',
      icon: 'OpenAI',
      square_visible: false,
      square_groups: ['default', 'vip'],
      pricing_mode: 'fixed',
      input_price: 1.5,
      output_price: 0,
      cache_read_price: 0.25,
      cache_write_price: 0,
      per_call_price: 0,
      importable: false,
      stats_level: 'candidate',
      user_rpm_limit: 0,
      model_rpm_limit: 0,
    })
  })

  test('accepts the RPM limits at the boundaries and always submits both fields', () => {
    // 0 表示不限，上限值也应当被接受，两者都要写进提交载荷喵。
    const unlimitedFields = validateGlobalVirtualModelDraft(
      makeDraft({ userRpmLimit: '0', modelRpmLimit: '0' }),
      fakeTranslate
    )
    expect(unlimitedFields.user_rpm_limit).toBe(0)
    expect(unlimitedFields.model_rpm_limit).toBe(0)
    const maxFields = validateGlobalVirtualModelDraft(
      makeDraft({ userRpmLimit: String(MAX_VIRTUAL_MODEL_RPM_LIMIT), modelRpmLimit: '60' }),
      fakeTranslate
    )
    expect(maxFields.user_rpm_limit).toBe(MAX_VIRTUAL_MODEL_RPM_LIMIT)
    expect(maxFields.model_rpm_limit).toBe(60)
  })

  test('treats a blank RPM input as unlimited', () => {
    // 喵~防御：空串按 0（不限）处理，避免未填项被当成非法输入挡住保存喵。
    const fields = validateGlobalVirtualModelDraft(
      makeDraft({ userRpmLimit: '  ', modelRpmLimit: '' }),
      fakeTranslate
    )
    expect(fields.user_rpm_limit).toBe(0)
    expect(fields.model_rpm_limit).toBe(0)
  })

  test('rejects fractional, oversized, negative, and non-numeric RPM values with a field-level error', () => {
    // 每一项非法取值都必须指出具体字段名，方便管理员定位是哪一项填错了喵。
    const invalidUserRpmValues = ['1.5', String(MAX_VIRTUAL_MODEL_RPM_LIMIT + 1), '-1', 'abc']
    for (const invalidRpmLimit of invalidUserRpmValues) {
      expect(() =>
        validateGlobalVirtualModelDraft(makeDraft({ userRpmLimit: invalidRpmLimit }), fakeTranslate)
      ).toThrow(
        `{{field}} must be a whole number between 0 and {{max}}:${JSON.stringify({
          field: 'Per-user RPM limit',
          max: MAX_VIRTUAL_MODEL_RPM_LIMIT,
        })}`
      )
    }
    // 模型整体 RPM 使用同一套校验，但错误文案指向自己的字段名喵。
    expect(() =>
      validateGlobalVirtualModelDraft(makeDraft({ modelRpmLimit: '1e999' }), fakeTranslate)
    ).toThrow(
      `{{field}} must be a whole number between 0 and {{max}}:${JSON.stringify({
        field: 'Model RPM limit',
        max: MAX_VIRTUAL_MODEL_RPM_LIMIT,
      })}`
    )
  })

  test('accepts independent pricing when only the per-call price is set', () => {
    const fields = validateGlobalVirtualModelDraft(
      makeDraft({ pricingMode: 'fixed', perCallPrice: '0.01' }),
      fakeTranslate
    )
    expect(fields.per_call_price).toBe(0.01)
  })

  test('rejects independent pricing without a per-call price or an input price', () => {
    expect(() =>
      validateGlobalVirtualModelDraft(makeDraft({ pricingMode: 'fixed' }), fakeTranslate)
    ).toThrow('Independent pricing requires a per-call price or an input price')
  })

  test('allows zero prices when pricing by candidate', () => {
    const fields = validateGlobalVirtualModelDraft(makeDraft(), fakeTranslate)
    expect(fields.pricing_mode).toBe('candidate')
    expect(fields.input_price).toBe(0)
  })

  test('rejects negative, non-numeric, infinite, and oversized prices', () => {
    for (const invalidPrice of ['-1', 'abc', '1e999', String(MAX_VIRTUAL_MODEL_PRICE_VALUE + 1)]) {
      expect(() =>
        validateGlobalVirtualModelDraft(makeDraft({ inputPrice: invalidPrice }), fakeTranslate)
      ).toThrow(
        `{{field}} must be a number between 0 and {{max}}:${JSON.stringify({ field: 'Input price', max: MAX_VIRTUAL_MODEL_PRICE_VALUE })}`
      )
    }
  })

  test('accepts the maximum price value', () => {
    const fields = validateGlobalVirtualModelDraft(
      makeDraft({ pricingMode: 'fixed', inputPrice: String(MAX_VIRTUAL_MODEL_PRICE_VALUE) }),
      fakeTranslate
    )
    expect(fields.input_price).toBe(MAX_VIRTUAL_MODEL_PRICE_VALUE)
  })

  test('enforces the alias length limit by characters', () => {
    expect(() =>
      validateGlobalVirtualModelDraft(makeDraft({ alias: 'a'.repeat(MAX_VIRTUAL_MODEL_ALIAS_LENGTH + 1) }), fakeTranslate)
    ).toThrow(`Alias must be at most {{count}} characters:${JSON.stringify({ count: MAX_VIRTUAL_MODEL_ALIAS_LENGTH })}`)
    // 64 个表情符号按码点计数仍在上限内，证明长度按字符而不是按 UTF-16 单元计算喵。
    const emojiAlias = '😺'.repeat(MAX_VIRTUAL_MODEL_ALIAS_LENGTH)
    expect(validateGlobalVirtualModelDraft(makeDraft({ alias: emojiAlias }), fakeTranslate).alias).toBe(emojiAlias)
  })

  test('enforces the description and icon length limits', () => {
    expect(() =>
      validateGlobalVirtualModelDraft(
        makeDraft({ description: 'd'.repeat(MAX_VIRTUAL_MODEL_DESCRIPTION_LENGTH + 1) }),
        fakeTranslate
      )
    ).toThrow(`Description must be at most {{count}} characters:${JSON.stringify({ count: MAX_VIRTUAL_MODEL_DESCRIPTION_LENGTH })}`)
    expect(() =>
      validateGlobalVirtualModelDraft(
        makeDraft({ icon: 'i'.repeat(MAX_VIRTUAL_MODEL_ICON_LENGTH + 1) }),
        fakeTranslate
      )
    ).toThrow(`Icon key must be at most {{count}} characters:${JSON.stringify({ count: MAX_VIRTUAL_MODEL_ICON_LENGTH })}`)
  })

  test('rejects more registration groups than the limit after deduplication', () => {
    const tooManyGroups = Array.from(
      { length: MAX_VIRTUAL_MODEL_SQUARE_GROUP_COUNT + 1 },
      (_, index) => `group-${index}`
    )
    expect(() =>
      validateGlobalVirtualModelDraft(makeDraft({ squareGroups: tooManyGroups }), fakeTranslate)
    ).toThrow(`At most {{count}} registration groups can be selected:${JSON.stringify({ count: MAX_VIRTUAL_MODEL_SQUARE_GROUP_COUNT })}`)
    // 重复分组去重后回到上限内时应当放行喵。
    const duplicatedGroups = Array.from({ length: MAX_VIRTUAL_MODEL_SQUARE_GROUP_COUNT + 1 }, () => 'default')
    expect(
      validateGlobalVirtualModelDraft(makeDraft({ squareGroups: duplicatedGroups }), fakeTranslate).square_groups
    ).toEqual(['default'])
  })
})
