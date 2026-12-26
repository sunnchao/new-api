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

import { toIntlLocale } from '@/i18n/languages'

import {
  formatLogCacheHitRate,
  getLogCacheHitRate,
  getLogCacheWriteTokens,
} from '../format'

describe('getLogCacheWriteTokens', () => {
  test('prefers normalized cache_write_tokens when positive', () => {
    expect(
      getLogCacheWriteTokens({
        cache_write_tokens: 900,
        cache_creation_tokens: 1500,
        cache_creation_tokens_5m: 300,
        cache_creation_tokens_1h: 200,
      })
    ).toBe(900)
  })

  test('sums 5m and 1h splits without double counting when cache_creation_tokens matches', () => {
    expect(
      getLogCacheWriteTokens({
        cache_creation_tokens: 500,
        cache_creation_tokens_5m: 300,
        cache_creation_tokens_1h: 200,
      })
    ).toBe(500)
  })

  test('keeps unlabelled remainder when cache_creation_tokens exceeds 5m plus 1h', () => {
    expect(
      getLogCacheWriteTokens({
        cache_creation_tokens: 750,
        cache_creation_tokens_5m: 300,
        cache_creation_tokens_1h: 200,
      })
    ).toBe(750)
  })

  test('counts OpenAI 12h writes once from cache_creation_tokens', () => {
    expect(
      getLogCacheWriteTokens({
        cache_creation_tokens: 1500,
        cache_creation_tokens_12h: 1000,
      })
    ).toBe(1500)
  })

  test('returns zero for missing, negative, or non-finite values', () => {
    expect(getLogCacheWriteTokens(null)).toBe(0)
    expect(getLogCacheWriteTokens(undefined)).toBe(0)
    expect(
      getLogCacheWriteTokens({
        cache_write_tokens: Number.NaN,
        cache_creation_tokens: -10,
        cache_creation_tokens_5m: Number.POSITIVE_INFINITY,
      })
    ).toBe(0)
  })
})

describe('getLogCacheHitRate', () => {
  test('computes OpenAI and Gemini rates from prompt_tokens', () => {
    expect(
      getLogCacheHitRate({ prompt_tokens: 1000 }, { cache_tokens: 250 })
    ).toBe(0.25)
    expect(
      getLogCacheHitRate({ prompt_tokens: 1000 }, { cache_tokens: 0 })
    ).toBe(0)
    expect(getLogCacheHitRate({ prompt_tokens: 1000 }, null)).toBe(0)
  })

  test.each([
    { label: 'usage_semantic', flag: { usage_semantic: 'anthropic' } },
    { label: 'legacy claude flag', flag: { claude: true } },
  ])(
    'includes cache read and write in the denominator for Anthropic ($label)',
    ({ flag }) => {
      expect(
        getLogCacheHitRate(
          { prompt_tokens: 200 },
          {
            ...flag,
            cache_tokens: 600,
            cache_creation_tokens_5m: 150,
            cache_creation_tokens_1h: 50,
          }
        )
      ).toBe(0.6)
      expect(
        getLogCacheHitRate({ prompt_tokens: 0 }, { ...flag, cache_tokens: 500 })
      ).toBe(1)
      expect(
        getLogCacheHitRate(
          { prompt_tokens: 0 },
          { ...flag, cache_tokens: 0, cache_write_tokens: 400 }
        )
      ).toBe(0)
    }
  )

  test('prefers billing_tokens.len without double counting image_cache_tokens', () => {
    expect(
      getLogCacheHitRate(
        { prompt_tokens: 100 },
        {
          claude: true,
          cache_tokens: 300,
          image_cache_tokens: 200,
          billing_tokens: { len: 1000 },
        }
      )
    ).toBe(0.3)
  })

  test('prefers input_tokens_total over prompt_tokens when available', () => {
    expect(
      getLogCacheHitRate(
        { prompt_tokens: 500 },
        { input_tokens_total: 2000, cache_tokens: 500 }
      )
    ).toBe(0.25)
  })

  test('clamps anomalous upstream counts exceeding total input to 1', () => {
    expect(
      getLogCacheHitRate({ prompt_tokens: 500 }, { cache_tokens: 800 })
    ).toBe(1)
  })

  test('returns null when total input tokens are zero', () => {
    expect(
      getLogCacheHitRate({ prompt_tokens: 0 }, { cache_tokens: 0 })
    ).toBeNull()
    expect(
      getLogCacheHitRate({ prompt_tokens: 0 }, { usage_semantic: 'anthropic' })
    ).toBeNull()
  })
})

describe('formatLogCacheHitRate', () => {
  test.each([
    'zhCN',
    'zhTW',
    'en',
    'fr',
    'ja',
    'ru',
    'vi',
    'invalid_locale_tag',
  ])('formats percentages for locale %s via toIntlLocale', (language) => {
    const locale = toIntlLocale(language)
    const expectedZero = new Intl.NumberFormat(locale, {
      style: 'percent',
      maximumFractionDigits: 2,
    }).format(0)
    const expectedHit = new Intl.NumberFormat(locale, {
      style: 'percent',
      maximumFractionDigits: 2,
    }).format(0.8523)

    expect(formatLogCacheHitRate(0, locale)).toBe(expectedZero)
    expect(formatLogCacheHitRate(0.8523, locale)).toBe(expectedHit)
  })
})
