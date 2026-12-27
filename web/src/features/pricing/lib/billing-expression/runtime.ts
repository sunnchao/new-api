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
import holidayCalendar from '../../../../../../pkg/billingexpr/holiday-cn.json'
import { compileBillingExpression } from './parser'
import {
  BillingExpressionError,
  CLOCK_FUNCTIONS,
  expressionFailure,
  type BillingEvaluationResult,
  type BillingRequestRule,
  type BillingSimulationContext,
  type CompiledBillingExpression,
  type ExpressionNode,
  type TimeFunction,
} from './types'

type RuntimeValue = { value: unknown; integer?: boolean }
type BillingTime = Record<TimeFunction | 'year', number>
const chinaHolidays = new Set(Object.values(holidayCalendar.years).flat())
const calendarYears = Object.keys(holidayCalendar.years)
export const chinaHolidayCoverage = {
  start: calendarYears[0],
  end: calendarYears.at(-1),
}

/** The supported, deterministic subset of GJSON paths (not JavaScript property access). */
export function readRequestPath(body: unknown, rawPath: string): unknown {
  const path = rawPath.trim()
  if (!path) return null
  const parts: string[] = []
  let part = ''
  for (let i = 0; i < path.length; i++) {
    const char = path[i]
    if (char === '\\') {
      if (i + 1 >= path.length) {
        throw new BillingExpressionError({ code: 'unsupported', detail: path })
      }
      part += path[++i]
    } else if (char === '.') {
      parts.push(part)
      part = ''
    } else {
      if ('*?[]()|@!'.includes(char)) {
        throw new BillingExpressionError({ code: 'unsupported', detail: path })
      }
      part += char
    }
  }
  parts.push(part)
  let value = body
  for (let i = 0; i < parts.length; i++) {
    const key = parts[i]
    if (Array.isArray(value)) {
      if (key === '#' && i === parts.length - 1) return value.length
      if (key === '#') {
        throw new BillingExpressionError({ code: 'unsupported', detail: path })
      }
      if (!/^\d+$/.test(key)) return null
      const index = Number(key)
      value = Number.isSafeInteger(index) ? value[index] : undefined
    } else if (
      value != null &&
      typeof value === 'object' &&
      Object.hasOwn(value, key)
    ) {
      value = (value as Record<string, unknown>)[key]
    } else {
      return null
    }
  }
  return value ?? null
}

/** Match fmt.Sprint for JSON values passed to the backend's has() helper. */
function billingString(value: unknown, depth = 0): string {
  if (depth > 128) {
    throw new BillingExpressionError({
      code: 'limit',
      detail: 'request value depth',
    })
  }
  if (value == null) return '<nil>'
  if (Array.isArray(value)) {
    return `[${value.map((item) => billingString(item, depth + 1)).join(' ')}]`
  }
  if (typeof value === 'object') {
    return `map[${Object.entries(value)
      .sort(([a], [b]) => (a < b ? -1 : Number(a > b)))
      .map(([key, item]) => `${key}:${billingString(item, depth + 1)}`)
      .join(' ')}]`
  }
  if (typeof value === 'number') {
    if (!Number.isFinite(value)) {
      throw new BillingExpressionError({
        code: 'number',
        detail: 'request number',
      })
    }
    if (Object.is(value, -0)) return '-0'
    const [mantissa, exponent] = value.toExponential().split('e')
    if (Number(exponent) >= 6 || Number(exponent) < -4) {
      return `${mantissa}e${Number(exponent) < 0 ? '-' : '+'}${Math.abs(Number(exponent)).toString().padStart(2, '0')}`
    }
  }
  return String(value)
}

export function timeInBillingZone(now: Date, zone: string): BillingTime {
  if (!Number.isFinite(now.getTime())) {
    throw new BillingExpressionError({
      code: 'type',
      detail: 'simulation time',
    })
  }
  const timezone = zone.trim() || 'UTC'
  // Go's Local refers to the server's process zone, which the browser cannot know.
  if (timezone === 'Local') {
    throw new BillingExpressionError({
      code: 'unsupported',
      detail: 'server Local timezone',
    })
  }
  let formatter: Intl.DateTimeFormat
  try {
    if (!/^[A-Z][A-Za-z0-9_+-]*(?:\/[A-Z][A-Za-z0-9_+-]*)*$/.test(timezone)) {
      throw new RangeError('timezone')
    }
    formatter = new Intl.DateTimeFormat('en-US', {
      timeZone: timezone,
      calendar: 'gregory',
      numberingSystem: 'latn',
      hourCycle: 'h23',
      hour: 'numeric',
      minute: 'numeric',
      weekday: 'short',
      year: 'numeric',
      month: 'numeric',
      day: 'numeric',
    })
    const resolved = formatter.resolvedOptions().timeZone
    if (
      resolved.toLowerCase() === timezone.toLowerCase() &&
      resolved !== timezone
    ) {
      throw new RangeError('timezone')
    }
  } catch {
    return {
      hour: now.getUTCHours(),
      minute: now.getUTCMinutes(),
      weekday: now.getUTCDay(),
      year: now.getUTCFullYear(),
      month: now.getUTCMonth() + 1,
      day: now.getUTCDate(),
    }
  }
  const parts = Object.fromEntries(
    formatter.formatToParts(now).map((part) => [part.type, part.value])
  )
  return {
    hour: Number(parts.hour),
    minute: Number(parts.minute),
    weekday: ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'].indexOf(
      parts.weekday
    ),
    month: Number(parts.month),
    year: Number(parts.year),
    day: Number(parts.day),
  }
}

class BillingRuntime {
  readonly requestRules: BillingRequestRule[]
  matchedTier = ''
  billingUnit: 'token' | 'request' = 'token'
  fixedPrice?: number
  imageCount?: number
  private readonly now: Date
  private readonly timeValues = new Map<string, BillingTime>()
  private readonly headers = new Map<string, string>()
  private depth = 0

  constructor(
    private readonly compiled: CompiledBillingExpression,
    private readonly context: BillingSimulationContext
  ) {
    this.now = context.now ?? new Date()
    this.requestRules = compiled.requestRules.map((rule) => ({
      cond: rule.cond,
      multiplier: rule.multiplier,
      matched: false,
    }))
    for (const [name, rawValue] of Object.entries(
      context.request?.headers ?? {}
    )) {
      if (typeof rawValue !== 'string') {
        throw new BillingExpressionError({
          code: 'type',
          detail: 'request header',
        })
      }
      const key = name.trim().toLowerCase()
      const value = rawValue.trim()
      if (key && value) this.headers.set(key, value)
    }
  }

  evaluate(node: ExpressionNode): RuntimeValue {
    if (++this.depth > 256) {
      throw new BillingExpressionError({
        code: 'limit',
        detail: 'evaluation depth',
      })
    }
    try {
      const value = this.evaluateNode(node)
      if (typeof value.value === 'number') {
        if (!Number.isFinite(value.value)) {
          throw new BillingExpressionError({
            code: 'number',
            detail: 'non-finite result',
            position: node.start,
          })
        }
        if (value.integer && !Number.isSafeInteger(value.value)) {
          throw new BillingExpressionError({
            code: 'unsupported',
            detail: 'integer precision',
            position: node.start,
          })
        }
      }
      return value
    } finally {
      this.depth--
    }
  }

  private evaluateNode(node: ExpressionNode): RuntimeValue {
    if (node.kind === 'literal') {
      return { value: node.value, integer: node.integer }
    }
    if (node.kind === 'variable') {
      if (node.name === 'image_count') {
        const value = this.context.imageCount ?? 1
        if (!Number.isInteger(value) || value < 1 || value > 128) {
          throw new BillingExpressionError({
            code: 'number',
            detail: 'image_count must be between 1 and 128',
            position: node.start,
          })
        }
        return { value }
      }
      const value = this.context.tokens?.[node.name]
      if (value === undefined) {
        throw new BillingExpressionError({
          code: 'missing_context',
          detail: node.name,
          position: node.start,
        })
      }
      if (typeof value !== 'number' || value < 0) {
        throw new BillingExpressionError({
          code: 'number',
          detail: node.name,
          position: node.start,
        })
      }
      return { value }
    }
    if (node.kind === 'conditional') {
      const condition = this.boolean(node.condition)
      const ruleIndex = this.compiled.requestRules.findIndex(
        (rule) => rule.node === node
      )
      if (condition && ruleIndex >= 0) {
        this.requestRules[ruleIndex].matched = true
      }
      return this.evaluate(condition ? node.yes : node.no)
    }
    if (node.kind === 'unary') {
      if (node.operator === '!') return { value: !this.boolean(node.operand) }
      const operand = this.numeric(node.operand)
      return {
        value: node.operator === '-' ? -operand.value : operand.value,
        integer: operand.integer,
      }
    }
    if (node.kind === 'binary') return this.binary(node)
    return this.call(node)
  }

  private boolean(node: ExpressionNode): boolean {
    const result = this.evaluate(node).value
    if (typeof result !== 'boolean') {
      throw new BillingExpressionError({
        code: 'type',
        detail: 'boolean condition',
        position: node.start,
      })
    }
    return result
  }

  private numeric(node: ExpressionNode): { value: number; integer?: boolean } {
    const result = this.evaluate(node)
    if (typeof result.value !== 'number') {
      throw new BillingExpressionError({
        code: 'type',
        detail: 'numeric operand',
        position: node.start,
      })
    }
    return { value: result.value, integer: result.integer }
  }

  private string(node: ExpressionNode): string {
    const result = this.evaluate(node).value
    if (typeof result !== 'string') {
      throw new BillingExpressionError({
        code: 'type',
        detail: 'string argument',
        position: node.start,
      })
    }
    return result
  }

  private binary(
    node: Extract<ExpressionNode, { kind: 'binary' }>
  ): RuntimeValue {
    if (node.operator === '&&') {
      return { value: this.boolean(node.left) && this.boolean(node.right) }
    }
    if (node.operator === '||') {
      return { value: this.boolean(node.left) || this.boolean(node.right) }
    }
    const left = this.evaluate(node.left)
    const right = this.evaluate(node.right)
    const a = left.value
    const b = right.value
    if (node.operator === '==' || node.operator === '!=') {
      if (
        a !== null &&
        b !== null &&
        (typeof a === 'object' || typeof b === 'object')
      ) {
        throw new BillingExpressionError({
          code: 'unsupported',
          detail: 'object comparison',
          position: node.start,
        })
      }
      const equal = a === b
      return { value: node.operator === '==' ? equal : !equal }
    }
    if (
      typeof a === 'string' &&
      typeof b === 'string' &&
      node.operator === '+'
    ) {
      return { value: a + b }
    }
    if (
      (typeof a === 'number' && typeof b === 'number') ||
      (typeof a === 'string' && typeof b === 'string')
    ) {
      switch (node.operator) {
        case '<':
          return { value: a < b }
        case '<=':
          return { value: a <= b }
        case '>':
          return { value: a > b }
        case '>=':
          return { value: a >= b }
      }
    }
    if (typeof a !== 'number' || typeof b !== 'number') {
      throw new BillingExpressionError({
        code: 'type',
        detail: node.operator,
        position: node.start,
      })
    }
    const integer = Boolean(left.integer && right.integer)
    switch (node.operator) {
      case '+':
        return { value: a + b, integer }
      case '-':
        return { value: a - b, integer }
      case '*':
        return { value: a * b, integer }
      case '/':
        return { value: a / b }
      case '%':
        if (!integer) {
          throw new BillingExpressionError({
            code: 'type',
            detail: 'integer modulo',
            position: node.start,
          })
        }
        return { value: a % b, integer: true }
      default:
        throw new BillingExpressionError({
          code: 'unsupported',
          detail: node.operator,
          position: node.start,
        })
    }
  }

  private call(node: Extract<ExpressionNode, { kind: 'call' }>): RuntimeValue {
    const args = node.args
    switch (node.name) {
      case 'fixed': {
        const amount = this.numeric(args[0]).value
        this.billingUnit = 'request'
        this.fixedPrice = amount
        return { value: amount * 1_000_000 }
      }
      case 'tier': {
        const name = this.string(args[0])
        const value = this.numeric(args[1]).value
        this.matchedTier = name
        return { value }
      }
      case 'apply_request_rules': {
        const base = this.numeric(args[0]).value
        const payload = this.string(args[1])
        return { value: this.applyRequestRules(base, payload) }
      }
      case 'param': {
        const path = this.string(args[0])
        if (!this.context.request) {
          throw new BillingExpressionError({
            code: 'missing_context',
            detail: 'request body',
            position: node.start,
          })
        }
        return { value: readRequestPath(this.context.request.body, path) }
      }
      case 'header': {
        const name = this.string(args[0]).trim().toLowerCase()
        if (!this.context.request) {
          throw new BillingExpressionError({
            code: 'missing_context',
            detail: 'request headers',
            position: node.start,
          })
        }
        return { value: this.headers.get(name) ?? '' }
      }
      case 'u': {
        const name = this.string(args[0])
        if (!this.context.usage) {
          throw new BillingExpressionError({
            code: 'missing_context',
            detail: 'task usage',
            position: node.start,
          })
        }
        const value = Object.hasOwn(this.context.usage, name)
          ? this.context.usage[name]
          : null
        return { value }
      }
      case 'group':
        return { value: (this.context.group ?? '').trim() }
      case 'has': {
        const source = this.evaluate(args[0]).value
        const substring = this.string(args[1])
        return {
          value:
            source != null &&
            substring !== '' &&
            billingString(source).includes(substring),
        }
      }
      case 'min':
        return {
          value: Math.min(
            this.numeric(args[0]).value,
            this.numeric(args[1]).value
          ),
        }
      case 'max':
        return {
          value: Math.max(
            this.numeric(args[0]).value,
            this.numeric(args[1]).value
          ),
        }
      case 'abs':
        return { value: Math.abs(this.numeric(args[0]).value) }
      case 'floor':
        return { value: Math.floor(this.numeric(args[0]).value) }
      case 'ceil':
        return { value: Math.ceil(this.numeric(args[0]).value) }
    }
    if (!CLOCK_FUNCTIONS.includes(node.name)) {
      throw new BillingExpressionError({
        code: 'unsupported',
        detail: node.name,
      })
    }
    const zone =
      node.name === 'holiday' ? 'Asia/Shanghai' : this.string(args[0]).trim()
    let values = this.timeValues.get(zone)
    if (!values) {
      values = timeInBillingZone(this.now, zone)
      this.timeValues.set(zone, values)
    }
    if (node.name === 'holiday') {
      const date = `${values.year}-${String(values.month).padStart(2, '0')}-${String(values.day).padStart(2, '0')}`
      return { value: chinaHolidays.has(date) }
    }
    return { value: values[node.name as TimeFunction], integer: true }
  }

  private applyRequestRules(baseCost: number, payload: string): number {
    const trimmed = payload.trim()
    if (!trimmed) return baseCost
    let parsed: {
      groups?: Array<{
        conditions?: Array<{
          source?: string
          path?: string
          mode?: string
          value?: string
          timeFunc?: string
          timezone?: string
          rangeStart?: string
          rangeEnd?: string
        }>
        action_type?: string
        multiplier?: string
        fixed_price?: string
        fixed_price_unit?: string
      }>
    }
    try {
      const binary = atob(trimmed)
      const bytes = Uint8Array.from(binary, (char) => char.charCodeAt(0))
      const decoded = new TextDecoder().decode(bytes)
      parsed = JSON.parse(decoded) as typeof parsed
    } catch {
      throw new BillingExpressionError({
        code: 'syntax',
        detail: 'invalid request pricing rules',
      })
    }
    if (!Array.isArray(parsed.groups) || parsed.groups.length === 0) {
      return baseCost
    }

    let finalCost = baseCost
    let multiplier = 1
    let fixedIndex = -1

    for (const [index, group] of parsed.groups.entries()) {
      const conditions = Array.isArray(group.conditions) ? group.conditions : []
      if (conditions.length === 0) continue

      let matched = true
      const condParts: string[] = []
      for (const cond of conditions) {
        const source = (cond.source ?? '').trim()
        const path = (cond.path ?? '').trim()
        const mode = (cond.mode ?? 'eq').trim()
        const rawVal = (cond.value ?? '').trim()
        condParts.push(formatRequestRuleCond(source, path, mode, rawVal, cond))
        if (!matched) continue
        if (
          !this.matchesRequestRuleCondition(source, path, mode, rawVal, cond)
        ) {
          matched = false
        }
      }

      const actionType = (group.action_type ?? '').trim() || 'multiplier'
      if (actionType === 'fixed') {
        const price = Number((group.fixed_price ?? '').trim())
        if (!Number.isFinite(price) || price < 0) {
          throw new BillingExpressionError({
            code: 'number',
            detail: `invalid fixed price in request rule ${index + 1}`,
          })
        }
        const ruleUnit = (group.fixed_price_unit ?? '').trim()
        if (ruleUnit !== '' && ruleUnit !== 'request' && ruleUnit !== 'image') {
          throw new BillingExpressionError({
            code: 'syntax',
            detail: `unsupported fixed price unit ${ruleUnit}`,
          })
        }
        const displayUnit: 'request' | 'image' =
          ruleUnit === 'image' ? 'image' : 'request'
        this.requestRules.push({
          cond: condParts.join(' && '),
          multiplier: 1,
          matched: matched && fixedIndex < 0,
          fixedPrice: price,
          fixedPriceUnit: displayUnit,
        })
        if (!matched || fixedIndex >= 0) continue
        let priceCount = 1
        if (ruleUnit === 'image') {
          priceCount = this.context.imageCount ?? 1
          if (
            !Number.isInteger(priceCount) ||
            priceCount < 1 ||
            priceCount > 128
          ) {
            throw new BillingExpressionError({
              code: 'number',
              detail: 'image_count must be between 1 and 128',
            })
          }
          this.imageCount = priceCount
        } else if (ruleUnit === 'request') {
          this.imageCount = undefined
        }
        finalCost = price * 1_000_000 * priceCount
        if (!Number.isFinite(finalCost)) {
          throw new BillingExpressionError({
            code: 'number',
            detail: `fixed price in request rule ${index + 1} exceeds the supported range`,
          })
        }
        this.billingUnit = 'request'
        this.fixedPrice = price
        fixedIndex = index
      } else if (actionType === 'multiplier') {
        const rawMult = (group.multiplier ?? '').trim()
        const factor = rawMult === '' ? Number.NaN : Number(rawMult)
        if (!Number.isFinite(factor)) {
          throw new BillingExpressionError({
            code: 'number',
            detail: `invalid multiplier in request rule ${index + 1}`,
          })
        }
        this.requestRules.push({
          cond: condParts.join(' && '),
          multiplier: factor,
          matched,
        })
        if (matched) multiplier *= factor
      } else {
        throw new BillingExpressionError({
          code: 'syntax',
          detail: `unsupported request rule action ${actionType}`,
        })
      }
    }

    finalCost *= multiplier
    if (fixedIndex >= 0) {
      this.matchedTier = `request_fixed_${fixedIndex + 1}`
    }
    return finalCost
  }

  private matchesRequestRuleCondition(
    source: string,
    path: string,
    mode: string,
    rawVal: string,
    cond: {
      timeFunc?: string
      timezone?: string
      rangeStart?: string
      rangeEnd?: string
    }
  ): boolean {
    if (source === 'time') {
      const timeFunc = (cond.timeFunc ?? 'hour').trim() || 'hour'
      const values = timeInBillingZone(this.now, cond.timezone ?? '')
      if (!(timeFunc in values)) {
        throw new BillingExpressionError({
          code: 'unsupported',
          detail: timeFunc,
        })
      }
      const current = values[timeFunc as TimeFunction]
      if (mode === 'range') {
        const start = Number((cond.rangeStart ?? '').trim())
        const end = Number((cond.rangeEnd ?? '').trim())
        if (!Number.isFinite(start) || !Number.isFinite(end)) {
          throw new BillingExpressionError({
            code: 'number',
            detail: `invalid time range for ${timeFunc}`,
          })
        }
        return current >= start || current < end
      }
      const target = Number(rawVal)
      if (!Number.isFinite(target)) {
        throw new BillingExpressionError({
          code: 'number',
          detail: `invalid time condition value for ${timeFunc}`,
        })
      }
      return compareNumericRule(current, target, mode)
    }
    if (source === 'header') {
      if (!this.context.request) {
        throw new BillingExpressionError({
          code: 'missing_context',
          detail: 'request headers',
        })
      }
      return matchStringRule(
        this.headers.get(path.toLowerCase()) ?? '',
        mode,
        rawVal
      )
    }
    if (source === 'token_group') {
      return matchStringRule((this.context.group ?? '').trim(), mode, rawVal)
    }
    if (source === 'tokens') {
      const tokenVal =
        this.context.tokens?.[path as keyof typeof this.context.tokens] ?? 0
      const target = Number(rawVal)
      if (!Number.isFinite(target)) {
        throw new BillingExpressionError({
          code: 'number',
          detail: `invalid token condition value for ${path}`,
        })
      }
      return compareNumericRule(tokenVal, target, mode)
    }
    if (!this.context.request) {
      throw new BillingExpressionError({
        code: 'missing_context',
        detail: 'request body',
      })
    }
    if (!path) return false
    const value = readRequestPath(this.context.request.body, path)
    if (mode === 'exists') return value !== null
    if (mode === 'contains') {
      return value !== null && billingString(value).includes(rawVal)
    }
    if (mode === 'gt' || mode === 'gte' || mode === 'lt' || mode === 'lte') {
      if (value === null) return false
      const target = Number(rawVal)
      if (!Number.isFinite(target)) {
        throw new BillingExpressionError({
          code: 'number',
          detail: `invalid numeric request rule value for ${path}`,
        })
      }
      return compareNumericRule(Number(value), target, mode)
    }
    if (value === null) return false
    const lower = rawVal.toLowerCase()
    if (lower === 'true') return value === true
    if (lower === 'false') return value === false
    if (rawVal !== '' && Number.isFinite(Number(rawVal))) {
      return Number(value) === Number(rawVal)
    }
    return billingString(value) === rawVal
  }
}

function compareNumericRule(
  left: number,
  right: number,
  mode: string
): boolean {
  if (mode === 'gt') return left > right
  if (mode === 'gte') return left >= right
  if (mode === 'lt') return left < right
  if (mode === 'lte') return left <= right
  return left === right
}

function matchStringRule(
  source: string,
  mode: string,
  target: string
): boolean {
  const normalized = source.trim()
  if (mode === 'exists') return normalized !== ''
  if (mode === 'contains') return target !== '' && normalized.includes(target)
  return normalized === target
}

function formatRequestRuleCond(
  source: string,
  path: string,
  mode: string,
  rawVal: string,
  cond: {
    timeFunc?: string
    timezone?: string
    rangeStart?: string
    rangeEnd?: string
  }
): string {
  if (source === 'time') {
    const fn = `${(cond.timeFunc ?? 'hour').trim() || 'hour'}(${JSON.stringify(cond.timezone ?? '')})`
    if (mode === 'range') {
      return `${fn} >= ${cond.rangeStart ?? ''} || ${fn} < ${cond.rangeEnd ?? ''}`
    }
    const opMap: Record<string, string> = {
      eq: '==',
      gte: '>=',
      lt: '<',
      gt: '>',
      lte: '<=',
    }
    return `${fn} ${opMap[mode] ?? '=='} ${rawVal}`
  }
  if (source === 'token_group') {
    if (mode === 'exists') return 'token_group != ""'
    if (mode === 'contains') {
      return `has(token_group, ${JSON.stringify(rawVal)})`
    }
    return `token_group == ${JSON.stringify(rawVal)}`
  }
  if (source === 'tokens') {
    const opMap: Record<string, string> = {
      eq: '==',
      gt: '>',
      gte: '>=',
      lt: '<',
      lte: '<=',
    }
    return `${path} ${opMap[mode] ?? '=='} ${rawVal}`
  }
  const accessor =
    source === 'header'
      ? `header(${JSON.stringify(path)})`
      : `param(${JSON.stringify(path)})`
  if (mode === 'exists') {
    return source === 'header' ? `${accessor} != ""` : `${accessor} != nil`
  }
  if (mode === 'contains') return `has(${accessor}, ${JSON.stringify(rawVal)})`
  const opMap: Record<string, string> = {
    eq: '==',
    gt: '>',
    gte: '>=',
    lt: '<',
    lte: '<=',
  }
  const literal =
    rawVal === 'true' || rawVal === 'false' ? rawVal : JSON.stringify(rawVal)
  return `${accessor} ${opMap[mode] ?? '=='} ${literal}`
}

/** Also used by display adapters to resolve only known, time-dependent conditions. */
export function evaluateBillingCondition(
  compiled: CompiledBillingExpression,
  node: ExpressionNode,
  now: Date
): boolean | null {
  try {
    const result = new BillingRuntime(compiled, { now }).evaluate(node).value
    return typeof result === 'boolean' ? result : null
  } catch {
    return null
  }
}

export function evaluateBillingExpression(
  expression: string | CompiledBillingExpression,
  context: BillingSimulationContext = {}
): BillingEvaluationResult {
  const compiled =
    typeof expression === 'string'
      ? compileBillingExpression(expression)
      : expression
  if (compiled.status !== 'ready') return compiled
  try {
    for (const [name, value] of Object.entries(context.tokens ?? {})) {
      if (typeof value !== 'number' || !Number.isFinite(value) || value < 0) {
        throw new BillingExpressionError({ code: 'number', detail: name })
      }
    }
    const runtime = new BillingRuntime(compiled, context)
    const result = runtime.evaluate(compiled.ast).value
    if (typeof result !== 'number' || !Number.isFinite(result) || result < 0) {
      throw new BillingExpressionError({
        code: 'number',
        detail: 'billing result',
      })
    }
    const hasImageCount =
      compiled.variables.has('image_count') || runtime.imageCount !== undefined
    return {
      status: 'success',
      cost: result,
      billingUnit: runtime.billingUnit,
      ...(hasImageCount
        ? { imageCount: runtime.imageCount ?? context.imageCount ?? 1 }
        : {}),
      ...(runtime.fixedPrice !== undefined
        ? { fixedPrice: runtime.fixedPrice }
        : {}),
      matchedTier: runtime.matchedTier,
      requestRules: runtime.requestRules,
    }
  } catch (error) {
    return expressionFailure(error)
  }
}
