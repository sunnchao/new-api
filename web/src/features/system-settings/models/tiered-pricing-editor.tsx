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
import { ChevronDown, ChevronUp, Copy, Plus, Trash2 } from 'lucide-react'
import {
  memo,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Combobox } from '@/components/ui/combobox'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import {
  formatPricingAmount,
  USD_PRICING_CURRENCY,
  type PricingCurrency,
} from '@/features/model-pricing/currency'
import { useBillingTime } from '@/features/pricing/hooks/use-billing-time'
import {
  BILLING_EXTRA_VARS,
  MATCH_CONTAINS,
  MATCH_EQ,
  MATCH_EXISTS,
  MATCH_GT,
  MATCH_GTE,
  MATCH_LT,
  MATCH_LTE,
  MATCH_RANGE,
  REQUEST_PRICE_UNIT_IMAGE,
  REQUEST_PRICE_UNIT_REQUEST,
  REQUEST_RULE_ACTION_FIXED,
  REQUEST_RULE_ACTION_MULTIPLIER,
  SOURCE_HEADER,
  SOURCE_PARAM,
  SOURCE_TIME,
  SOURCE_TOKEN_GROUP,
  SOURCE_TOKENS,
  buildRequestRuleExpr,
  combineBillingExpr,
  createEmptyCondition,
  createEmptyRuleGroup,
  createEmptyTimeCondition,
  getRequestRuleMatchOptions,
  splitBillingExprAndRequestRules,
  tryParseRequestRuleExpr,
  type ParamHeaderCondition,
  type RequestCondition,
  type RequestPriceUnit,
  type RequestRuleGroup,
  type TimeCondition,
  type TimeFunc,
} from '@/features/pricing/lib/billing-expr'
import { compileBillingExpression } from '@/features/pricing/lib/billing-expression/parser'
import {
  parseVisualBillingDocument,
  serializeVisualBillingDocument,
  type VisualBillingDocument,
} from '@/features/pricing/lib/billing-expression/visual'
import {
  CACHE_PRICING_MODES,
  getCachePriceLabels,
  getCachePricingMode,
} from '@/features/pricing/lib/cache-pricing'
import {
  type ExtraTokenValues,
  createDefaultVisualConfig,
  evalExprLocally,
  buildEstimatorTokens,
  generateExprFromVisualConfig,
} from '@/features/pricing/lib/tier-expr'
import { cn } from '@/lib/utils'

import {
  BillingTimeProbeFields,
  BillingTimeRangeFields,
} from './billing-time-fields'
import { DraftNumberInput } from './draft-number-input'
import { RequestSimulation } from './request-simulation'
import { VisualBillingDocumentEditor } from './visual-billing-document-editor'

type Preset = {
  key: string
  label: string
  expr: string
  requestRules?: RequestRuleGroup[]
}

type PresetGroup = {
  group: string
  presets: Preset[]
}

const PRESET_GROUPS: PresetGroup[] = [
  {
    group: 'Flat token',
    presets: [
      { key: 'flat', label: 'Flat', expr: 'tier("base", p * 2 + c * 4)' },
      {
        key: 'claude-opus',
        label: 'Claude Opus 4.6',
        expr: 'tier("base", p * 5 + c * 25 + cr * 0.5 + cc * 6.25 + cc1h * 10)',
      },
      {
        key: 'gpt-5.4',
        label: 'GPT-5.4',
        expr: 'len <= 272000 ? tier("standard", p * 2.5 + c * 15 + cr * 0.25) : tier("long_context", p * 5 + c * 22.5 + cr * 0.5)',
      },
    ],
  },
  {
    group: 'Tiered',
    presets: [
      {
        key: 'claude-sonnet',
        label: 'Claude Sonnet 4.5',
        expr: 'len <= 200000 ? tier("standard", p * 3 + c * 15 + cr * 0.3 + cc * 3.75 + cc1h * 6) : tier("long_context", p * 6 + c * 22.5 + cr * 0.6 + cc * 7.5 + cc1h * 12)',
      },
      {
        key: 'qwen3-max',
        label: 'Qwen3 Max',
        expr: 'len <= 32000 ? tier("short", p * 1.2 + c * 6 + cr * 0.24 + cc * 1.5) : len <= 128000 ? tier("mid", p * 2.4 + c * 12 + cr * 0.48 + cc * 3) : tier("long", p * 3 + c * 15 + cr * 0.6 + cc * 3.75)',
      },
      {
        key: 'glm-4.5-air',
        label: 'GLM-4.5 Air',
        expr: 'len < 32000 && c < 200 ? tier("short_output", p * 0.8 + c * 2 + cr * 0.16) : len < 32000 && c >= 200 ? tier("long_output", p * 0.8 + c * 6 + cr * 0.16) : tier("mid_context", p * 1.2 + c * 8 + cr * 0.24)',
      },
      {
        key: 'doubao-seed-1.8',
        label: 'Doubao Seed 1.8',
        expr: 'len <= 32000 && c <= 200 ? tier("discount", p * 0.8 + c * 2 + cr * 0.16 + cc * 0.17) : len <= 32000 ? tier("short", p * 0.8 + c * 8 + cr * 0.16 + cc * 0.17) : len <= 128000 ? tier("mid", p * 1.2 + c * 16 + cr * 0.16 + cc * 0.17) : tier("long", p * 2.4 + c * 24 + cr * 0.16 + cc * 0.17)',
      },
    ],
  },
  {
    group: 'Multimodal',
    presets: [
      {
        key: 'gpt-image-1-mini',
        label: 'GPT Image 1 Mini',
        expr: 'tier("base", p * 2 + c * 8 + img * 2.5)',
      },
      {
        key: 'gemini-2.5-flash',
        label: 'Gemini 2.5 Flash',
        expr: 'tier("base", p * 0.3 + c * 2.5 + cr * 0.03 + ai * 1.0)',
      },
      {
        key: 'gemini-3-pro-image',
        label: 'Gemini 3 Pro Image',
        expr: 'tier("base", p * 2 + c * 12 + img_o * 120)',
      },
      {
        key: 'gemini-image-per-image',
        label: 'Gemini Image (per image)',
        expr: 'tier("image", fixed(0.067)) * image_count',
      },
      {
        key: 'gemini-image-resolution',
        label: 'Gemini Image (512px/1K/2K/4K/8K)',
        expr: 'tier("base", p * 1.5 + c * 7.5 + img * 1.5 + img_o * 30)',
        requestRules: [
          {
            conditions: [
              {
                source: SOURCE_PARAM,
                path: 'generationConfig.imageConfig.imageSize',
                mode: MATCH_EQ,
                value: '512px',
              },
            ],
            actionType: REQUEST_RULE_ACTION_FIXED,
            multiplier: '',
            fixedPrice: '0.045',
            fixedPriceUnit: REQUEST_PRICE_UNIT_IMAGE,
          },
          {
            conditions: [
              {
                source: SOURCE_PARAM,
                path: 'generationConfig.imageConfig.imageSize',
                mode: MATCH_EQ,
                value: '1K',
              },
            ],
            actionType: REQUEST_RULE_ACTION_FIXED,
            multiplier: '',
            fixedPrice: '0.067',
            fixedPriceUnit: REQUEST_PRICE_UNIT_IMAGE,
          },
          {
            conditions: [
              {
                source: SOURCE_PARAM,
                path: 'generationConfig.imageConfig.imageSize',
                mode: MATCH_EQ,
                value: '2K',
              },
            ],
            actionType: REQUEST_RULE_ACTION_FIXED,
            multiplier: '',
            fixedPrice: '0.101',
            fixedPriceUnit: REQUEST_PRICE_UNIT_IMAGE,
          },
          {
            conditions: [
              {
                source: SOURCE_PARAM,
                path: 'generationConfig.imageConfig.imageSize',
                mode: MATCH_EQ,
                value: '4K',
              },
            ],
            actionType: REQUEST_RULE_ACTION_FIXED,
            multiplier: '',
            fixedPrice: '0.151',
            fixedPriceUnit: REQUEST_PRICE_UNIT_IMAGE,
          },
          {
            conditions: [
              {
                source: SOURCE_PARAM,
                path: 'generationConfig.imageConfig.imageSize',
                mode: MATCH_EQ,
                value: '8K',
              },
            ],
            actionType: REQUEST_RULE_ACTION_FIXED,
            multiplier: '',
            fixedPrice: '0.226',
            fixedPriceUnit: REQUEST_PRICE_UNIT_IMAGE,
          },
        ],
      },
      {
        key: 'openai-image-resolution',
        label: 'OpenAI Image (resolution)',
        expr: 'tier("image", fixed(0.04)) * image_count',
        requestRules: [
          {
            conditions: [
              {
                source: SOURCE_PARAM,
                path: 'resolution',
                mode: MATCH_EQ,
                value: '512px',
              },
            ],
            actionType: REQUEST_RULE_ACTION_FIXED,
            multiplier: '',
            fixedPrice: '0.02',
            fixedPriceUnit: REQUEST_PRICE_UNIT_IMAGE,
          },
          {
            conditions: [
              {
                source: SOURCE_PARAM,
                path: 'resolution',
                mode: MATCH_EQ,
                value: '1K',
              },
            ],
            actionType: REQUEST_RULE_ACTION_FIXED,
            multiplier: '',
            fixedPrice: '0.04',
            fixedPriceUnit: REQUEST_PRICE_UNIT_IMAGE,
          },
          {
            conditions: [
              {
                source: SOURCE_PARAM,
                path: 'resolution',
                mode: MATCH_EQ,
                value: '2K',
              },
            ],
            actionType: REQUEST_RULE_ACTION_FIXED,
            multiplier: '',
            fixedPrice: '0.07',
            fixedPriceUnit: REQUEST_PRICE_UNIT_IMAGE,
          },
          {
            conditions: [
              {
                source: SOURCE_PARAM,
                path: 'resolution',
                mode: MATCH_EQ,
                value: '4K',
              },
            ],
            actionType: REQUEST_RULE_ACTION_FIXED,
            multiplier: '',
            fixedPrice: '0.12',
            fixedPriceUnit: REQUEST_PRICE_UNIT_IMAGE,
          },
          {
            conditions: [
              {
                source: SOURCE_PARAM,
                path: 'resolution',
                mode: MATCH_EQ,
                value: '8K',
              },
            ],
            actionType: REQUEST_RULE_ACTION_FIXED,
            multiplier: '',
            fixedPrice: '0.20',
            fixedPriceUnit: REQUEST_PRICE_UNIT_IMAGE,
          },
        ],
      },
      {
        key: 'qwen3-omni-flash',
        label: 'Qwen3 Omni Flash',
        expr: 'tier("base", p * 0.43 + c * 3.06 + img * 0.78 + ai * 3.81 + ao * 15.11)',
      },
    ],
  },
  {
    group: 'Request rule',
    presets: [
      {
        key: 'claude-opus-fast',
        label: 'Claude Opus 4.6 Fast',
        expr: 'tier("base", p * 5 + c * 25 + cr * 0.5 + cc * 6.25 + cc1h * 10)',
        requestRules: [
          {
            conditions: [
              {
                source: SOURCE_HEADER as 'header',
                path: 'anthropic-beta',
                mode: MATCH_CONTAINS,
                value: 'fast-mode-2026-02-01',
              },
            ],
            multiplier: '6',
          },
        ],
      },
      {
        key: 'gpt-5.4-tiers',
        label: 'GPT-5.4 Priority/Flex',
        expr: 'len <= 272000 ? tier("standard", p * 2.5 + c * 15 + cr * 0.25) : tier("long_context", p * 5 + c * 22.5 + cr * 0.5)',
        requestRules: [
          {
            conditions: [
              {
                source: SOURCE_PARAM as 'param',
                path: 'service_tier',
                mode: MATCH_EQ,
                value: 'priority',
              },
            ],
            multiplier: '2',
          },
          {
            conditions: [
              {
                source: SOURCE_PARAM as 'param',
                path: 'service_tier',
                mode: MATCH_EQ,
                value: 'flex',
              },
            ],
            multiplier: '0.5',
          },
        ],
      },
    ],
  },
  {
    group: 'Time-based',
    presets: [
      {
        key: 'night-discount',
        label: 'Night discount (50%)',
        expr: 'tier("base", p * 3 + c * 15)',
        requestRules: [
          {
            conditions: [
              {
                source: SOURCE_TIME as 'time',
                timeFunc: 'hour',
                timezone: 'Asia/Shanghai',
                mode: MATCH_RANGE,
                value: '',
                rangeStart: '21',
                rangeEnd: '6',
              },
            ],
            multiplier: '0.5',
          },
        ],
      },
      {
        key: 'weekend-discount',
        label: 'Weekend discount (80%)',
        expr: 'tier("base", p * 3 + c * 15)',
        requestRules: [
          {
            conditions: [
              {
                source: SOURCE_TIME as 'time',
                timeFunc: 'weekday',
                timezone: 'Asia/Shanghai',
                mode: MATCH_EQ,
                value: '0',
                rangeStart: '',
                rangeEnd: '',
              },
            ],
            multiplier: '0.8',
          },
          {
            conditions: [
              {
                source: SOURCE_TIME as 'time',
                timeFunc: 'weekday',
                timezone: 'Asia/Shanghai',
                mode: MATCH_EQ,
                value: '6',
                rangeStart: '',
                rangeEnd: '',
              },
            ],
            multiplier: '0.8',
          },
        ],
      },
    ],
  },
]

// Raw expression editor
// ---------------------------------------------------------------------------

type RawExprEditorProps = {
  exprString: string
  onChange: (value: string) => void
}

function RawExprEditor({ exprString, onChange }: RawExprEditorProps) {
  const { t } = useTranslation()
  return (
    <div className='space-y-3'>
      <Alert>
        <AlertDescription className='space-y-1 text-xs'>
          <div>
            {t('Variables')}: <code>len</code>, <code>p</code>, <code>c</code>,{' '}
            <code>cr</code>, <code>cc</code>, <code>cc1h</code>,{' '}
            <code>cc12h</code>, <code>img</code>, <code>img_cr</code>,{' '}
            <code>img_o</code>, <code>ai</code>, <code>ao</code>
          </div>
          <div>
            {t('Functions')}: <code>tier(name, value)</code>,{' '}
            <code>fixed(amount)</code>, <code>max</code>, <code>min</code>,{' '}
            <code>ceil</code>, <code>floor</code>, <code>abs</code>,{' '}
            <code>header(name)</code>, <code>param(path)</code>,{' '}
            <code>has(source, text)</code>
          </div>
          <div>
            {t(
              'Use tier(name, fixed(amount)) for a USD price per request. Group and request multipliers still apply.'
            )}
          </div>
        </AlertDescription>
      </Alert>
      <Textarea
        aria-label={t('Billing expression')}
        value={exprString}
        onChange={(event) => onChange(event.target.value)}
        placeholder='tier("base", p * 3 + c * 15)'
        rows={6}
        className='font-mono text-xs'
        spellCheck={false}
      />
    </div>
  )
}

// ---------------------------------------------------------------------------
// Request rule condition row
// ---------------------------------------------------------------------------

const PARAM_PATH_SUGGESTIONS: ReadonlyArray<{
  value: string
  label: string
}> = [
  {
    value: 'generationConfig.imageConfig.imageSize',
    label: 'generationConfig.imageConfig.imageSize',
  },
  {
    value: 'generationConfig.imageConfig.aspectRatio',
    label: 'generationConfig.imageConfig.aspectRatio',
  },
  { value: 'resolution', label: 'resolution' },
  { value: 'size', label: 'size' },
  { value: 'quality', label: 'quality' },
  { value: 'service_tier', label: 'service_tier' },
]

const HEADER_PATH_SUGGESTIONS: ReadonlyArray<{
  value: string
  label: string
}> = [{ value: 'anthropic-beta', label: 'anthropic-beta' }]

const PARAM_VALUE_SUGGESTIONS: Readonly<Record<string, readonly string[]>> = {
  'generationConfig.imageConfig.imageSize': ['512px', '1K', '2K', '4K', '8K'],
  'generationConfig.imageConfig.aspectRatio': [
    '1:1',
    '16:9',
    '9:16',
    '4:3',
    '3:4',
  ],
  resolution: ['512px', '1K', '2K', '4K', '8K'],
  size: [
    '1024x1024',
    '1024x1536',
    '1536x1024',
    '2048x2048',
    '4096x4096',
    '7680x4320',
    '8192x8192',
  ],
  quality: ['low', 'medium', 'high', 'auto'],
  service_tier: ['priority', 'flex', 'fast'],
}

const HEADER_VALUE_SUGGESTIONS: Readonly<Record<string, readonly string[]>> = {
  'anthropic-beta': ['fast-mode-2026-02-01'],
}

const TOKEN_CONDITION_FIELDS = [
  'len',
  'p',
  'c',
  'cr',
  'cc',
  'cc1h',
  'img',
  'img_o',
  'ai',
  'ao',
] as const

type RuleConditionRowProps = {
  condition: RequestCondition
  tokenGroups: string[]
  onChange: (next: RequestCondition) => void
  onRemove: () => void
}

function RuleConditionRow({
  condition,
  tokenGroups,
  onChange,
  onRemove,
}: RuleConditionRowProps) {
  const { t } = useTranslation()
  const matchOptions = getRequestRuleMatchOptions(condition.source)
  const getMatchLabel = (mode: string) => {
    switch (mode) {
      case MATCH_EQ:
        return t('Equals')
      case MATCH_CONTAINS:
        return t('Contains')
      case MATCH_EXISTS:
        return t('Exists')
      case MATCH_GT:
        return t('Greater than')
      case MATCH_GTE:
        return t('Greater than or equal')
      case MATCH_LT:
        return t('Less than')
      case MATCH_LTE:
        return t('Less than or equal')
      case MATCH_RANGE:
        return t('Time range')
      default:
        return mode
    }
  }
  let sourceLabel = t('Time')
  if (condition.source === SOURCE_PARAM) sourceLabel = t('Body param')
  else if (condition.source === SOURCE_HEADER) sourceLabel = t('Header')
  else if (condition.source === SOURCE_TOKEN_GROUP)
    sourceLabel = t('Token group')
  else if (condition.source === SOURCE_TOKENS) sourceLabel = t('Tokens')

  const handleSourceChange = (source: string) => {
    if (source === SOURCE_TIME) {
      onChange(createEmptyTimeCondition())
    } else if (
      source === SOURCE_HEADER ||
      source === SOURCE_PARAM ||
      source === SOURCE_TOKEN_GROUP ||
      source === SOURCE_TOKENS
    ) {
      onChange({
        ...createEmptyCondition(),
        source,
        path: source === SOURCE_TOKENS ? 'len' : '',
        mode: source === SOURCE_TOKENS ? MATCH_GTE : MATCH_EQ,
      })
    }
  }

  const handleModeChange = (mode: string) => {
    onChange({ ...condition, mode } as RequestCondition)
  }

  const renderTimeCondition = (timeCond: TimeCondition) => (
    <>
      <BillingTimeProbeFields
        probe={timeCond.timeFunc}
        timezone={timeCond.timezone}
        onChange={(timeFunc, timezone) =>
          onChange({ ...timeCond, timeFunc: timeFunc as TimeFunc, timezone })
        }
      />
      <Select
        items={matchOptions.map((option) => ({
          value: option.value,
          label: getMatchLabel(option.value),
        }))}
        value={timeCond.mode}
        onValueChange={(v) => v !== null && handleModeChange(v)}
      >
        <SelectTrigger className='w-32' size='sm'>
          <SelectValue>{getMatchLabel(timeCond.mode)}</SelectValue>
        </SelectTrigger>
        <SelectContent alignItemWithTrigger={false}>
          <SelectGroup>
            {matchOptions.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                {getMatchLabel(option.value)}
              </SelectItem>
            ))}
          </SelectGroup>
        </SelectContent>
      </Select>
      {timeCond.mode === MATCH_RANGE ? (
        <BillingTimeRangeFields
          normalizeNumberDrafts
          start={timeCond.rangeStart}
          end={timeCond.rangeEnd}
          onChange={(rangeStart, rangeEnd) =>
            onChange({ ...timeCond, rangeStart, rangeEnd })
          }
        />
      ) : (
        <DraftNumberInput
          value={timeCond.value}
          onValueChange={(value) =>
            onChange({ ...timeCond, value: String(value) })
          }
          placeholder={t('Value')}
          className='w-24'
        />
      )}
    </>
  )

  const renderParamHeaderCondition = (phCond: ParamHeaderCondition) => {
    const tokenGroupOptions =
      phCond.source === SOURCE_TOKEN_GROUP &&
      phCond.value &&
      !tokenGroups.includes(phCond.value)
        ? [phCond.value, ...tokenGroups]
        : tokenGroups
    const pathOptions =
      phCond.source === SOURCE_HEADER
        ? HEADER_PATH_SUGGESTIONS
        : PARAM_PATH_SUGGESTIONS
    const valueSuggestions =
      phCond.source === SOURCE_HEADER
        ? (HEADER_VALUE_SUGGESTIONS[phCond.path.trim().toLowerCase()] ?? [])
        : (PARAM_VALUE_SUGGESTIONS[phCond.path.trim()] ?? [])

    let targetControl: ReactNode
    if (phCond.source === SOURCE_TOKEN_GROUP) {
      targetControl = (
        <div className='text-muted-foreground min-w-44 flex-1 text-xs'>
          {t('Matches the final token group used by the request')}
        </div>
      )
    } else if (phCond.source === SOURCE_TOKENS) {
      targetControl = (
        <Select
          items={TOKEN_CONDITION_FIELDS.map((field) => ({
            value: field,
            label: field,
          }))}
          value={phCond.path || 'len'}
          onValueChange={(value) =>
            value !== null && onChange({ ...phCond, path: value })
          }
        >
          <SelectTrigger
            aria-label={t('Token field')}
            className='w-28'
            size='sm'
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent alignItemWithTrigger={false}>
            <SelectGroup>
              {TOKEN_CONDITION_FIELDS.map((field) => (
                <SelectItem key={field} value={field}>
                  {field}
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
      )
    } else {
      targetControl = (
        <div className='min-w-64 flex-1'>
          <Combobox
            aria-label={
              phCond.source === SOURCE_HEADER
                ? t('Header name')
                : t('Parameter path')
            }
            options={pathOptions}
            value={phCond.path}
            allowCustomValue
            openOnFocus={false}
            onValueChange={(value) =>
              value !== null && onChange({ ...phCond, path: value })
            }
            placeholder={
              phCond.source === SOURCE_HEADER
                ? 'X-Header-Name'
                : 'generationConfig.imageConfig.imageSize'
            }
            className='w-full'
          />
        </div>
      )
    }

    let valueControl: ReactNode = null
    if (phCond.source === SOURCE_TOKEN_GROUP && phCond.mode !== MATCH_EXISTS) {
      valueControl = (
        <Select
          items={tokenGroupOptions.map((group) => ({
            value: group,
            label: group,
          }))}
          value={phCond.value || undefined}
          onValueChange={(value) =>
            value !== null && onChange({ ...phCond, value })
          }
        >
          <SelectTrigger className='w-44' size='sm'>
            <SelectValue placeholder={t('Select group')} />
          </SelectTrigger>
          <SelectContent>
            {tokenGroupOptions.map((group) => (
              <SelectItem key={group} value={group}>
                {group}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )
    } else if (phCond.source === SOURCE_TOKENS) {
      valueControl = (
        <DraftNumberInput
          min={0}
          value={phCond.value}
          onValueChange={(value) =>
            onChange({ ...phCond, value: String(value) })
          }
          placeholder='200000'
          className='w-32'
        />
      )
    } else if (phCond.mode !== MATCH_EXISTS) {
      if (valueSuggestions.length > 0 && phCond.mode === MATCH_EQ) {
        valueControl = (
          <Combobox
            aria-label={t('Value')}
            options={valueSuggestions.map((val) => ({
              value: val,
              label: val,
            }))}
            value={phCond.value}
            allowCustomValue
            onValueChange={(value) =>
              value !== null && onChange({ ...phCond, value })
            }
            placeholder={t('Value')}
            className='w-36'
          />
        )
      } else {
        valueControl = (
          <Input
            aria-label={t('Value')}
            value={phCond.value}
            onChange={(event) =>
              onChange({ ...phCond, value: event.target.value })
            }
            placeholder={t('Value')}
            className='w-44'
          />
        )
      }
    }

    return (
      <>
        {targetControl}
        <Select
          items={matchOptions.map((option) => ({
            value: option.value,
            label: getMatchLabel(option.value),
          }))}
          value={phCond.mode}
          onValueChange={(v) => v !== null && handleModeChange(v)}
        >
          <SelectTrigger className='w-32' size='sm'>
            <SelectValue>{getMatchLabel(phCond.mode)}</SelectValue>
          </SelectTrigger>
          <SelectContent alignItemWithTrigger={false}>
            <SelectGroup>
              {matchOptions.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {getMatchLabel(option.value)}
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
        {valueControl}
      </>
    )
  }

  return (
    <div className='flex flex-wrap items-center gap-2'>
      <Select
        items={[
          { value: SOURCE_PARAM, label: t('Body param') },
          { value: SOURCE_HEADER, label: t('Header') },
          { value: SOURCE_TIME, label: t('Time') },
          { value: SOURCE_TOKEN_GROUP, label: t('Token group') },
          { value: SOURCE_TOKENS, label: t('Tokens') },
        ]}
        value={condition.source}
        onValueChange={(v) => v !== null && handleSourceChange(v)}
      >
        <SelectTrigger
          aria-label={t('Condition source')}
          className='w-28'
          size='sm'
        >
          <SelectValue>{sourceLabel}</SelectValue>
        </SelectTrigger>
        <SelectContent alignItemWithTrigger={false}>
          <SelectGroup>
            <SelectItem value={SOURCE_PARAM}>{t('Body param')}</SelectItem>
            <SelectItem value={SOURCE_HEADER}>{t('Header')}</SelectItem>
            <SelectItem value={SOURCE_TIME}>{t('Time')}</SelectItem>
            <SelectItem value={SOURCE_TOKEN_GROUP}>
              {t('Token group')}
            </SelectItem>
            <SelectItem value={SOURCE_TOKENS}>{t('Tokens')}</SelectItem>
          </SelectGroup>
        </SelectContent>
      </Select>
      {condition.source === SOURCE_TIME
        ? renderTimeCondition(condition as TimeCondition)
        : renderParamHeaderCondition(condition as ParamHeaderCondition)}
      <Button
        variant='ghost'
        size='icon'
        onClick={onRemove}
        aria-label={t('Remove condition')}
        className='ml-auto'
      >
        <Trash2 className='text-destructive h-4 w-4' />
      </Button>
      {condition.source === SOURCE_TIME && condition.mode === MATCH_RANGE && (
        <p className='text-muted-foreground w-full text-xs'>
          {t('Start ≤ end: within the day; start > end: across midnight')}
        </p>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// Request rule group card
// ---------------------------------------------------------------------------

type RuleGroupCardProps = {
  group: RequestRuleGroup
  index: number
  total: number
  currency: PricingCurrency
  tokenGroups: string[]
  onChange: (next: RequestRuleGroup) => void
  onMove?: (direction: -1 | 1) => void
  onRemove: () => void
}

function RuleGroupCard({
  group,
  index,
  total,
  currency,
  tokenGroups,
  onChange,
  onMove,
  onRemove,
}: RuleGroupCardProps) {
  const { t } = useTranslation()
  const actionType = group.actionType || REQUEST_RULE_ACTION_MULTIPLIER
  const fixedPriceUnit: RequestPriceUnit =
    group.fixedPriceUnit === REQUEST_PRICE_UNIT_IMAGE
      ? REQUEST_PRICE_UNIT_IMAGE
      : REQUEST_PRICE_UNIT_REQUEST
  const actionItems = [
    { value: REQUEST_RULE_ACTION_MULTIPLIER, label: t('Multiplier') },
    { value: REQUEST_RULE_ACTION_FIXED, label: t('Fixed price') },
  ]
  const unitItems = [
    { value: REQUEST_PRICE_UNIT_REQUEST, label: t('Per request') },
    { value: REQUEST_PRICE_UNIT_IMAGE, label: t('Per image (* image_count)') },
  ]
  let summaryText = ''
  if (actionType === REQUEST_RULE_ACTION_FIXED && group.fixedPrice?.trim()) {
    const unitLabel =
      fixedPriceUnit === REQUEST_PRICE_UNIT_IMAGE ? t('image') : t('request')
    summaryText = `${formatPricingAmount(group.fixedPrice, currency)}/${unitLabel}`
  } else if (
    actionType === REQUEST_RULE_ACTION_MULTIPLIER &&
    group.multiplier?.trim()
  ) {
    summaryText = `× ${group.multiplier}`
  }

  const handleConditionChange = (
    conditionIndex: number,
    next: RequestCondition
  ) => {
    const conditions = [...group.conditions]
    conditions[conditionIndex] = next
    onChange({ ...group, conditions })
  }

  const handleAddCondition = (timeMode: boolean) => {
    onChange({
      ...group,
      conditions: [
        ...group.conditions,
        timeMode ? createEmptyTimeCondition() : createEmptyCondition(),
      ],
    })
  }

  const handleActionTypeChange = (value: string | null) => {
    if (!value) return
    const nextActionType =
      value === REQUEST_RULE_ACTION_FIXED
        ? REQUEST_RULE_ACTION_FIXED
        : REQUEST_RULE_ACTION_MULTIPLIER
    onChange({
      ...group,
      actionType: nextActionType,
      multiplier:
        nextActionType === REQUEST_RULE_ACTION_MULTIPLIER
          ? group.multiplier || ''
          : '',
      fixedPrice:
        nextActionType === REQUEST_RULE_ACTION_FIXED
          ? group.fixedPrice || ''
          : '',
      fixedPriceUnit:
        nextActionType === REQUEST_RULE_ACTION_FIXED
          ? group.fixedPriceUnit
          : undefined,
    })
  }

  return (
    <div className='bg-muted/30 space-y-3 rounded-md border p-3'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex flex-wrap items-center gap-2'>
          <Badge variant='outline'>
            {t('Rule group')} #{index + 1}
          </Badge>
          {summaryText && (
            <Badge variant='secondary' className='font-mono text-xs'>
              {summaryText}
            </Badge>
          )}
        </div>
        <div className='flex items-center gap-1'>
          {total > 1 && onMove && (
            <>
              <Button
                variant='ghost'
                size='icon'
                disabled={index === 0}
                onClick={() => onMove(-1)}
                aria-label={t('Move rule up')}
              >
                <ChevronUp className='h-4 w-4' />
              </Button>
              <Button
                variant='ghost'
                size='icon'
                disabled={index === total - 1}
                onClick={() => onMove(1)}
                aria-label={t('Move rule down')}
              >
                <ChevronDown className='h-4 w-4' />
              </Button>
            </>
          )}
          <Button
            variant='ghost'
            size='icon'
            onClick={onRemove}
            aria-label={t('Remove rule group')}
          >
            <Trash2 className='text-destructive h-4 w-4' />
          </Button>
        </div>
      </div>

      <div className='space-y-2'>
        {group.conditions.map((condition, conditionIndex) => (
          <RuleConditionRow
            // eslint-disable-next-line react/no-array-index-key -- Parsed editor rows have no IDs; preserve input identity while their editable labels and values change.
            key={conditionIndex}
            condition={condition}
            tokenGroups={tokenGroups}
            onChange={(next) => handleConditionChange(conditionIndex, next)}
            onRemove={() =>
              onChange({
                ...group,
                conditions: group.conditions.filter(
                  (_, i) => i !== conditionIndex
                ),
              })
            }
          />
        ))}
        <div className='flex flex-wrap gap-2'>
          <Button
            variant='ghost'
            size='sm'
            onClick={() => handleAddCondition(false)}
          >
            <Plus className='mr-1 h-3 w-3' />
            {t('Add param/header')}
          </Button>
          <Button
            variant='ghost'
            size='sm'
            onClick={() => handleAddCondition(true)}
          >
            <Plus className='mr-1 h-3 w-3' />
            {t('Add time condition')}
          </Button>
        </div>
      </div>

      <div className='flex flex-wrap items-center gap-2'>
        <Label className='text-xs'>{t('Action')}</Label>
        <Select
          items={actionItems}
          value={actionType}
          onValueChange={handleActionTypeChange}
        >
          <SelectTrigger aria-label={t('Action')} className='w-36' size='sm'>
            <SelectValue />
          </SelectTrigger>
          <SelectContent alignItemWithTrigger={false}>
            <SelectGroup>
              {actionItems.map((item) => (
                <SelectItem key={item.value} value={item.value}>
                  {item.label}
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
        {actionType === REQUEST_RULE_ACTION_FIXED ? (
          <>
            <Input
              aria-label={t('Fixed price')}
              type='number'
              min={0}
              step={0.000001}
              value={group.fixedPrice || ''}
              onChange={(event) =>
                onChange({ ...group, fixedPrice: event.target.value })
              }
              className='w-28'
              placeholder='0.067'
            />
            <Select
              items={unitItems}
              value={fixedPriceUnit}
              onValueChange={(value) => {
                if (
                  value === REQUEST_PRICE_UNIT_IMAGE ||
                  value === REQUEST_PRICE_UNIT_REQUEST
                ) {
                  onChange({ ...group, fixedPriceUnit: value })
                }
              }}
            >
              <SelectTrigger
                aria-label={t('Charge unit')}
                className='w-48'
                size='sm'
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent alignItemWithTrigger={false}>
                <SelectGroup>
                  {unitItems.map((item) => (
                    <SelectItem key={item.value} value={item.value}>
                      {item.label}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
            <span className='text-muted-foreground w-full text-xs'>
              {fixedPriceUnit === REQUEST_PRICE_UNIT_IMAGE
                ? t(
                    'Final cost = fixed price (USD) × image count when conditions match (for endpoints returning image count, such as Gemini native).'
                  )
                : t(
                    'Final cost = fixed price (USD) per request when conditions match'
                  )}
            </span>
          </>
        ) : (
          <>
            <DraftNumberInput
              min={0}
              value={group.multiplier}
              onValueChange={(value) =>
                onChange({ ...group, multiplier: String(value) })
              }
              className='w-32'
              placeholder='1.0'
            />
            <span className='text-muted-foreground text-xs'>
              {t('Final cost = base × multiplier when conditions match')}
            </span>
          </>
        )}
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Preset section
// ---------------------------------------------------------------------------

type PresetSectionProps = {
  applyPreset: (preset: Preset) => void
}

function PresetSection({ applyPreset }: PresetSectionProps) {
  const { t } = useTranslation()
  const [expanded, setExpanded] = useState(false)
  const visible = expanded ? PRESET_GROUPS : PRESET_GROUPS.slice(0, 3)
  const hasMore = PRESET_GROUPS.length > 3

  return (
    <div className='space-y-2'>
      <div className='flex items-center gap-2'>
        <span className='text-sm font-medium'>{t('Preset templates')}</span>
        {hasMore && (
          <Button
            variant='ghost'
            size='sm'
            className='h-6 px-2 text-xs'
            onClick={() => setExpanded((prev) => !prev)}
          >
            {expanded ? t('Collapse') : t('More templates...')}
          </Button>
        )}
      </div>
      <div className='space-y-1'>
        {visible.map((presetGroup) => (
          <div
            key={presetGroup.group}
            className='flex flex-wrap items-center gap-2'
          >
            <Badge variant='secondary' className='min-w-[60px] justify-center'>
              {t(presetGroup.group)}
            </Badge>
            {presetGroup.presets.map((preset) => (
              <Button
                key={preset.key}
                variant='outline'
                size='sm'
                className='h-7 text-xs'
                onClick={() => applyPreset(preset)}
              >
                {t(preset.label)}
              </Button>
            ))}
          </div>
        ))}
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Cost estimator
// ---------------------------------------------------------------------------

type EstimatorProps = {
  modelName?: string
  currency: PricingCurrency
  effectiveExpr: string
  fullExpr: string
  availableGroups?: string[]
}

function CostEstimator({
  modelName,
  effectiveExpr,
  fullExpr,
  currency,
  availableGroups,
}: EstimatorProps) {
  const { t } = useTranslation()
  const inputId = useId()
  const outputId = useId()
  const lengthId = useId()
  const [lengthOverride, setLengthOverride] = useState('')
  const billingTime = useBillingTime(effectiveExpr)
  const [promptTokens, setPromptTokens] = useState(0)
  const [completionTokens, setCompletionTokens] = useState(0)
  const [extras, setExtras] = useState<ExtraTokenValues>({
    cacheReadTokens: 0,
    cacheCreateTokens: 0,
    cacheCreate1hTokens: 0,
    cacheCreate12hTokens: 0,
    imageTokens: 0,
    imageCacheTokens: 0,
    imageOutputTokens: 0,
    audioInputTokens: 0,
    audioOutputTokens: 0,
  })

  const compiled = useMemo(
    () => compileBillingExpression(effectiveExpr),
    [effectiveExpr]
  )
  const usedVariables: ReadonlySet<string> =
    compiled.status === 'ready' ? compiled.variables : new Set()
  const usesExtras = BILLING_EXTRA_VARS.some((variable) =>
    usedVariables.has(variable.key)
  )
  const cacheMode = getCachePricingMode(usedVariables, modelName)
  const activeExtras = useMemo(() => {
    const values = { ...extras }
    for (const variable of BILLING_EXTRA_VARS) {
      if (
        variable.field &&
        (!usesExtras ||
          (CACHE_PRICING_MODES.custom.variables.includes(variable.key) &&
            !CACHE_PRICING_MODES[cacheMode].variables.includes(variable.key)))
      ) {
        values[
          variable.field.replace('Price', 'Tokens') as keyof ExtraTokenValues
        ] = 0
      }
    }
    return values
  }, [extras, cacheMode, usesExtras])

  const tokens = useMemo(() => {
    const values = buildEstimatorTokens(
      promptTokens,
      completionTokens,
      activeExtras,
      effectiveExpr
    )
    if (lengthOverride.trim()) values.len = Number(lengthOverride)
    return values
  }, [
    promptTokens,
    completionTokens,
    activeExtras,
    lengthOverride,
    effectiveExpr,
  ])

  const result = useMemo(
    () =>
      evalExprLocally(
        effectiveExpr,
        promptTokens,
        completionTokens,
        activeExtras,
        {
          tokens,
          now: billingTime === undefined ? undefined : new Date(billingTime),
        }
      ),
    [
      effectiveExpr,
      promptTokens,
      completionTokens,
      activeExtras,
      tokens,
      billingTime,
    ]
  )

  if (result.error === 'task usage') {
    return (
      <Alert>
        <AlertDescription>
          {t(
            "Task usage data is required to estimate this expression. Check the model's task plugin configuration."
          )}
        </AlertDescription>
      </Alert>
    )
  }

  return (
    <div
      role='group'
      aria-label={t('Token estimator')}
      className='bg-muted/30 space-y-3 rounded-md border p-3'
    >
      <div className='space-y-1'>
        <h4 className='text-sm font-medium'>{t('Token estimator')}</h4>
        <p className='text-muted-foreground text-xs'>
          {t(
            'Enter token counts to preview the estimated cost (excluding group multipliers).'
          )}
        </p>
      </div>
      <div className='grid grid-cols-2 gap-3'>
        <div className='space-y-1'>
          <Label htmlFor={inputId} className='text-xs'>
            {t('Input tokens')}
          </Label>
          <DraftNumberInput
            id={inputId}
            min={0}
            value={promptTokens}
            onValueChange={setPromptTokens}
          />
        </div>
        <div className='space-y-1'>
          <Label htmlFor={outputId} className='text-xs'>
            {t('Output tokens')}
          </Label>
          <DraftNumberInput
            id={outputId}
            min={0}
            value={completionTokens}
            onValueChange={setCompletionTokens}
          />
        </div>
      </div>
      <Field>
        <FieldLabel htmlFor={lengthId}>
          {t('Full input length override')}
        </FieldLabel>
        <Input
          id={lengthId}
          type='number'
          min={0}
          value={lengthOverride}
          onChange={(event) => setLengthOverride(event.target.value)}
          placeholder={t('Use the existing token total')}
        />
      </Field>
      {usesExtras && (
        <div className='grid grid-cols-2 gap-3'>
          {BILLING_EXTRA_VARS.map((variable) => {
            // BILLING_EXTRA_VARS only contains pricing variables; they are
            // guaranteed to have a non-null `field` (the `len` condition-only
            // variable is filtered out). Narrow the type here for safety.
            if (!variable.field) return null
            if (
              CACHE_PRICING_MODES.custom.variables.includes(variable.key) &&
              !CACHE_PRICING_MODES[cacheMode].variables.includes(variable.key)
            ) {
              return null
            }
            if (
              variable.group === 'media' &&
              !usedVariables.has(variable.key)
            ) {
              return null
            }
            if (variable.key === 'img_cr' && !usedVariables.has('img_cr')) {
              return null
            }
            const stateKey = variable.field.replace(
              'Price',
              'Tokens'
            ) as keyof ExtraTokenValues
            return (
              <div key={variable.key} className='space-y-1'>
                <Label
                  htmlFor={`${inputId}-${variable.key}`}
                  className='text-xs'
                >
                  {t(getCachePriceLabels(variable, cacheMode).shortLabel)}
                </Label>
                <DraftNumberInput
                  id={`${inputId}-${variable.key}`}
                  min={0}
                  value={extras[stateKey]}
                  onValueChange={(value) =>
                    setExtras((prev) => ({
                      ...prev,
                      [stateKey]: value,
                    }))
                  }
                />
              </div>
            )
          })}
        </div>
      )}
      <div
        className={cn(
          'rounded-md border p-3 text-sm',
          result.error
            ? 'border-destructive/50 bg-destructive/10 text-destructive'
            : 'border-primary/50 bg-primary/10'
        )}
      >
        {result.error ? (
          <span>
            {t('Expression error')}: {result.error}
          </span>
        ) : (
          <div className='flex items-center gap-2'>
            <span className='font-medium'>
              {t('Estimated cost')}:{' '}
              {formatPricingAmount(result.cost / 1_000_000, currency)}
              {result.billingUnit === 'request' && `/${t('request')}`}
            </span>
            {result.matchedTier && (
              <Badge variant='outline' className='text-xs'>
                {t('Hit tier')}: {result.matchedTier}
              </Badge>
            )}
          </div>
        )}
      </div>
      <RequestSimulation
        expression={fullExpr}
        tokens={tokens}
        currency={currency}
        availableGroups={availableGroups}
        mode='token'
      />
    </div>
  )
}

// ---------------------------------------------------------------------------
// LLM prompt helper
// ---------------------------------------------------------------------------

const LLM_PROMPT_TEMPLATE = `You are an AI API billing expression design assistant. The user needs help designing a billing expression for an AI API gateway.

## Expression Language

Expressions are based on standard arithmetic with ternary operators.

### Token Variables

Input side:
- p — input token count (for pricing). Automatically excludes sub-categories priced separately (e.g., if cr is used, cache tokens are deducted from p)
- len — total input context length (for condition checks). Not affected by auto-exclusion; always reflects the full input length. Use in tier conditions
- cr — cache-hit (read) token count
- cc — cache-create token count (Claude 5-min TTL, OpenAI 30-min TTL)
- cc1h — cache-create token count (1-hour TTL, Claude-specific)
- cc12h — cache-create token count (12-hour TTL, OpenAI-specific)
- img — image input token count
- ai — audio input token count

Output side:
- c — output token count. Also auto-excludes sub-categories priced separately
- img_o — image output token count
- img_cr — image cache input tokens; deducted from img and cr only when the upstream reports a valid image cache breakdown
- ao — audio output token count

### p/c Auto-exclusion

p and c are fallback variables representing all tokens not separately priced in the expression. If the expression uses a sub-category variable (e.g., cr), those tokens are deducted from p to avoid double-billing. Unused sub-category tokens remain in p/c at base price.

Important: len is NOT affected by auto-exclusion. Tier conditions should use len instead of p to prevent cache hits from lowering p and misidentifying the tier.

### Built-in Functions

- tier(name, value) — labels the billing tier; must wrap the cost expression
- fixed(amount) — a finite non-negative USD price per request, used only as tier("name", fixed(0.01)); replaces token charges in that leaf. Other leaves may still use token prices. Group/request multipliers and existing tool surcharges still apply. Unsupported for task usage expressions and Realtime.
- max(a, b), min(a, b) — maximum/minimum
- ceil(x), floor(x), abs(x) — ceiling, floor, absolute value
- header(name) — reads a request header
- param(path) — reads a request body JSON path (gjson syntax)
- has(source, substr) — substring check
- hour(tz), minute(tz), weekday(tz), month(tz), day(tz) — time functions, tz is a timezone like "Asia/Shanghai"
- holiday("CN") — true on published days off in Beijing time, false on makeup workdays, ordinary weekends and dates outside the bundled calendar. Use a separate weekday check for weekends.

### Price Coefficients

Numbers in the expression are $/1M tokens prices. For example, p * 2.5 means input $2.50/1M tokens.

## Expression Examples

Simple pricing:
tier("base", p * 2.5 + c * 15)

With cache:
tier("base", p * 2.5 + c * 15 + cr * 0.25)

Multi-tier (use len for conditions):
len <= 200000
  ? tier("standard", p * 3 + c * 15 + cr * 0.3 + cc * 3.75 + cc1h * 6)
  : tier("long_context", p * 6 + c * 22.5 + cr * 0.6 + cc * 7.5 + cc1h * 12)

Image model:
tier("base", p * 2 + c * 8 + img * 2.5)

Multimodal with audio:
tier("base", p * 0.43 + c * 3.06 + img * 0.78 + ai * 3.81 + ao * 15.11)

Three-tier example:
len <= 128000
  ? tier("standard", p * 1.1 + c * 4.4)
  : (len <= 1000000
    ? tier("medium", p * 2.2 + c * 8.8)
    : tier("long", p * 4.4 + c * 17.6))

## Rules

1. Every leaf branch must be wrapped in tier("name", cost_expr)
2. Use English tier names, e.g. "base", "standard", "long_context"
3. Use len for tier conditions (not p), supports <, <=, >, >=
4. Multi-tier uses nested ternary: cond1 ? tier(...) : (cond2 ? tier(...) : tier(...))
5. Price coefficients are the provider's official $/1M tokens prices
6. If cache/image/audio don't need separate pricing, omit those variables; their tokens are included in p/c automatically

Please generate a billing expression based on the model information and pricing requirements provided.`

type LlmPromptHelperProps = {
  modelName?: string
}

function LlmPromptHelper({ modelName }: LlmPromptHelperProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)

  const prompt = useMemo(() => {
    if (modelName) {
      return `${LLM_PROMPT_TEMPLATE}\n\nCurrent model: ${modelName}`
    }
    return LLM_PROMPT_TEMPLATE
  }, [modelName])

  const handleCopy = useCallback(async () => {
    try {
      await navigator.clipboard.writeText(prompt)
      toast.success(t('Copied to clipboard'))
    } catch {
      toast.error(t('Failed to copy'))
    }
  }, [prompt, t])

  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <CollapsibleTrigger
        render={
          <Button variant='ghost' size='sm' className='h-7 px-2 text-xs' />
        }
      >
        <Copy className='mr-1.5 h-3 w-3' />
        {t('LLM prompt helper')}
      </CollapsibleTrigger>
      <CollapsibleContent className='mt-2'>
        <div className='bg-muted/30 rounded-md border p-3'>
          <div className='mb-2 flex items-center justify-between'>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Copy this prompt and send it to an LLM (e.g. ChatGPT / Claude) to help design your billing expression.'
              )}
            </p>
            <Button
              variant='outline'
              size='sm'
              className='ml-3 shrink-0'
              onClick={handleCopy}
            >
              <Copy className='mr-1.5 h-3 w-3' />
              {t('Copy prompt')}
            </Button>
          </div>
          <Textarea
            value={prompt}
            readOnly
            rows={8}
            className='font-mono text-xs'
            spellCheck={false}
          />
        </div>
      </CollapsibleContent>
    </Collapsible>
  )
}

// ---------------------------------------------------------------------------
// Main editor
// ---------------------------------------------------------------------------

export type TieredPricingEditorProps = {
  currency?: PricingCurrency
  modelName?: string
  supportsImages?: boolean
  availableGroups?: string[]
  billingExpr: string
  requestRuleExpr: string
  onBillingExprChange: (next: string) => void
  onRequestRuleExprChange: (next: string) => void
}

type EditorMode = 'visual' | 'raw'

function parseTierEditorDocument(source: string): VisualBillingDocument | null {
  return parseVisualBillingDocument(
    source || generateExprFromVisualConfig(createDefaultVisualConfig())
  )
}

export const TieredPricingEditor = memo(function TieredPricingEditor({
  currency = USD_PRICING_CURRENCY,
  modelName,
  supportsImages,
  availableGroups = [],
  billingExpr: currentExpr,
  requestRuleExpr: currentRequestRuleExpr,
  onBillingExprChange,
  onRequestRuleExprChange,
}: TieredPricingEditorProps) {
  const { t } = useTranslation()
  const [visualDocument, setVisualDocument] =
    useState<VisualBillingDocument | null>(() =>
      parseTierEditorDocument(currentExpr)
    )
  const [editorMode, setEditorMode] = useState<EditorMode>(() =>
    visualDocument ? 'visual' : 'raw'
  )
  const [baseExpr, setBaseExpr] = useState(currentExpr)
  const [ruleExpr, setRuleExpr] = useState(currentRequestRuleExpr)
  const [rawExpr, setRawExpr] = useState(() =>
    combineBillingExpr(currentExpr, currentRequestRuleExpr)
  )
  const [requestRuleGroups, setRequestRuleGroups] = useState<
    RequestRuleGroup[]
  >(() => tryParseRequestRuleExpr(currentRequestRuleExpr) || [])
  const loadedModel = useRef(modelName)
  const tokenGroups = availableGroups
  useEffect(() => {
    if (loadedModel.current === modelName) return
    loadedModel.current = modelName
    const document = parseTierEditorDocument(currentExpr)
    setVisualDocument(document)
    setEditorMode(document ? 'visual' : 'raw')
    setBaseExpr(currentExpr)
    setRuleExpr(currentRequestRuleExpr)
    setRawExpr(combineBillingExpr(currentExpr, currentRequestRuleExpr))
    setRequestRuleGroups(tryParseRequestRuleExpr(currentRequestRuleExpr) || [])
  }, [modelName, currentExpr, currentRequestRuleExpr])

  const serialized = useMemo(
    () =>
      visualDocument ? serializeVisualBillingDocument(visualDocument) : null,
    [visualDocument]
  )
  const invalidDraft = editorMode === 'visual' && serialized?.ok === false
  const canUseVisualRules =
    !ruleExpr || tryParseRequestRuleExpr(ruleExpr) !== null
  const effectiveExpr = baseExpr
  const imagePricing =
    supportsImages && serialized?.ok
      ? compileBillingExpression(serialized.source)
      : null

  const handleDocumentChange = useCallback(
    (next: VisualBillingDocument) => {
      setVisualDocument(next)
      const result = serializeVisualBillingDocument(next)
      if (result.ok) {
        setBaseExpr(result.source)
        onBillingExprChange(result.source)
      }
    },
    [onBillingExprChange]
  )

  const handleRawChange = useCallback(
    (value: string) => {
      setRawExpr(value)
      const split = splitBillingExprAndRequestRules(value)
      setBaseExpr(split.billingExpr)
      setRuleExpr(split.requestRuleExpr)
      onBillingExprChange(split.billingExpr)
      onRequestRuleExprChange(split.requestRuleExpr)
    },
    [onBillingExprChange, onRequestRuleExprChange]
  )

  const handleModeChange = useCallback(
    (next: EditorMode) => {
      if (next === editorMode) return
      if (invalidDraft) return
      if (next === 'visual') {
        const document = parseTierEditorDocument(baseExpr)
        if (!document) {
          toast.error(
            t(
              'This expression cannot be edited visually without losing information.'
            )
          )
          return
        }
        setVisualDocument(document)
        setRequestRuleGroups(tryParseRequestRuleExpr(ruleExpr) || [])
      } else {
        setRawExpr(combineBillingExpr(baseExpr, ruleExpr))
      }
      setEditorMode(next)
    },
    [editorMode, invalidDraft, baseExpr, ruleExpr, t]
  )

  const applyPreset = useCallback(
    (preset: Preset) => {
      const groups = preset.requestRules || []
      const rules = buildRequestRuleExpr(groups)
      const document = parseTierEditorDocument(preset.expr)
      setRawExpr(combineBillingExpr(preset.expr, rules))
      setBaseExpr(preset.expr)
      setRuleExpr(rules)
      setVisualDocument(document)
      setEditorMode(document ? 'visual' : 'raw')
      setRequestRuleGroups(groups)
      onBillingExprChange(preset.expr)
      onRequestRuleExprChange(rules)
    },
    [onBillingExprChange, onRequestRuleExprChange]
  )

  const handleRuleGroupsChange = useCallback(
    (next: RequestRuleGroup[]) => {
      setRequestRuleGroups(next)
      const rules = buildRequestRuleExpr(next)
      setRuleExpr(rules)
      onRequestRuleExprChange(rules)
    },
    [onRequestRuleExprChange]
  )

  return (
    <div className='space-y-5' data-billing-invalid={invalidDraft || undefined}>
      <div className='grid gap-3 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-end'>
        <Field className='gap-2'>
          <FieldLabel>{t('Editor mode')}</FieldLabel>
          <Select
            items={[
              { value: 'visual', label: t('Visual editor') },
              { value: 'raw', label: t('Expression editor') },
            ]}
            value={editorMode}
            onValueChange={(value) => handleModeChange(value as EditorMode)}
          >
            <SelectTrigger
              aria-label={t('Editor mode')}
              className='w-full sm:w-56'
              size='sm'
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                <SelectItem value='visual'>{t('Visual editor')}</SelectItem>
                <SelectItem value='raw' disabled={invalidDraft}>
                  {t('Expression editor')}
                </SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
        </Field>
        {editorMode === 'raw' && (
          <div className='sm:pb-0.5'>
            <LlmPromptHelper modelName={modelName} />
          </div>
        )}
      </div>

      <p className='text-muted-foreground text-xs'>
        {t(
          'Raw expressions and presets use USD. Currency selection only converts visual price inputs and monetary previews.'
        )}
      </p>
      <PresetSection applyPreset={applyPreset} />

      <div className='bg-muted/30 space-y-3 rounded-md border p-3'>
        {editorMode === 'visual' && visualDocument && (
          <VisualBillingDocumentEditor
            key={`${modelName ?? ''}:${visualDocument.source}`}
            modelName={modelName}
            document={visualDocument}
            showImageRequestHint={
              imagePricing?.status === 'ready' &&
              !imagePricing.variables.has('image_count')
            }
            currency={currency}
            issues={serialized && !serialized.ok ? serialized.issues : []}
            onChange={handleDocumentChange}
          />
        )}
        {editorMode === 'raw' && (
          <RawExprEditor exprString={rawExpr} onChange={handleRawChange} />
        )}
        {invalidDraft && (
          <p role='alert' className='text-destructive text-sm'>
            {t(
              'Complete the invalid fields before saving or switching modes. The last valid expression is preserved.'
            )}
          </p>
        )}

        {editorMode === 'visual' && (
          <div className='space-y-3 border-t pt-3'>
            <div className='space-y-1'>
              <h4 className='text-sm font-medium'>
                {t('Request rule pricing')}
              </h4>
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Rules are evaluated top to bottom. The first matching fixed-price rule replaces the base price; unmatched requests fall back to the base price; matching multipliers multiply together.'
                )}
              </p>
            </div>

            {ruleExpr && !canUseVisualRules ? (
              <Alert>
                <AlertDescription className='text-xs'>
                  {t(
                    'This expression is too complex for the visual editor. Please switch to expression mode to edit.'
                  )}
                </AlertDescription>
              </Alert>
            ) : (
              <>
                {requestRuleGroups.map((group, groupIndex) => (
                  <RuleGroupCard
                    // eslint-disable-next-line react/no-array-index-key -- Parsed editor rows have no IDs; preserve input identity while their editable labels and values change.
                    key={groupIndex}
                    group={group}
                    index={groupIndex}
                    total={requestRuleGroups.length}
                    currency={currency}
                    tokenGroups={tokenGroups}
                    onChange={(next) => {
                      const updated = [...requestRuleGroups]
                      updated[groupIndex] = next
                      handleRuleGroupsChange(updated)
                    }}
                    onMove={(direction) => {
                      const targetIndex = groupIndex + direction
                      if (
                        targetIndex < 0 ||
                        targetIndex >= requestRuleGroups.length
                      ) {
                        return
                      }
                      const updated = [...requestRuleGroups]
                      const [moved] = updated.splice(groupIndex, 1)
                      updated.splice(targetIndex, 0, moved)
                      handleRuleGroupsChange(updated)
                    }}
                    onRemove={() =>
                      handleRuleGroupsChange(
                        requestRuleGroups.filter((_, i) => i !== groupIndex)
                      )
                    }
                  />
                ))}
                <Button
                  variant='outline'
                  size='sm'
                  className='h-9 w-36 justify-center'
                  onClick={() =>
                    handleRuleGroupsChange([
                      ...requestRuleGroups,
                      createEmptyRuleGroup(),
                    ])
                  }
                >
                  <Plus className='mr-2 h-4 w-4' />
                  {t('Add rule group')}
                </Button>
              </>
            )}
          </div>
        )}
      </div>

      <CostEstimator
        modelName={modelName}
        effectiveExpr={effectiveExpr}
        fullExpr={
          editorMode === 'raw'
            ? rawExpr
            : combineBillingExpr(
                effectiveExpr,
                canUseVisualRules && requestRuleGroups.length > 0
                  ? buildRequestRuleExpr(requestRuleGroups)
                  : ruleExpr
              )
        }
        currency={currency}
        availableGroups={tokenGroups}
      />
    </div>
  )
})
