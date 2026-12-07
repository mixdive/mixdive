// Formatting for the Ask screens: tool calls, timings, costs, chart units
// and the times questions were asked.

import { fmt, fmtDate, fmtDuration, fmtSum } from './format'

const PROVIDERS: Record<string, string> = {
  anthropic: 'Anthropic',
  openai: 'OpenAI',
  gemini: 'Google Gemini',
  openai_compatible: 'an OpenAI-compatible endpoint',
}

// The provider's name for a sentence ("on your Anthropic account").
export function providerName(key: string, label?: string): string {
  return PROVIDERS[key] ?? label ?? key
}

// "query_events" → "Query events".
export function toolTitle(name: string): string {
  const s = name.replace(/_/g, ' ').trim()
  return s ? s[0].toUpperCase() + s.slice(1) : 'Tool'
}

function valueText(v: unknown): string {
  if (v === null || v === undefined) return ''
  if (typeof v === 'string') return v
  if (typeof v === 'number' || typeof v === 'boolean') return String(v)
  if (Array.isArray(v)) return v.map(valueText).filter(Boolean).join(', ')
  return JSON.stringify(v)
}

// A short reading of a tool's input for the live list: its first few
// values ("sign_up · 30 days · day").
export function inputSummary(input: unknown): string {
  if (input === null || typeof input !== 'object' || Array.isArray(input)) return valueText(input)
  const parts: string[] = []
  for (const [k, v] of Object.entries(input as Record<string, unknown>)) {
    if (v === null || v === undefined || v === '' || (typeof v === 'object' && !Array.isArray(v))) continue
    const t = valueText(v)
    if (!t) continue
    parts.push(k === 'days' && typeof v === 'number' ? `${v} days` : t)
    if (parts.length === 3) break
  }
  const s = parts.join(' · ')
  return s.length > 90 ? s.slice(0, 89) + '…' : s
}

// The input as compact JSON, exactly as the model sent it.
export function inputJson(input: unknown): string {
  if (typeof input === 'string') return input
  try {
    return JSON.stringify(input ?? {})
  } catch {
    return ''
  }
}

// The call as one line, for an evidence card's footer:
// query_events(event: sign_up, days: 30).
export function callText(name: string, input: unknown): string {
  let args = ''
  if (input !== null && typeof input === 'object' && !Array.isArray(input)) {
    args = Object.entries(input as Record<string, unknown>)
      .filter(([, v]) => v !== null && v !== undefined && v !== '')
      .map(([k, v]) => `${k}: ${valueText(v)}`)
      .join(', ')
  } else {
    args = valueText(input)
  }
  const s = `${name}(${args})`
  return s.length > 160 ? s.slice(0, 159) + '…)' : s
}

export function fmtMs(ms: number): string {
  if (!isFinite(ms) || ms < 0) return '—'
  if (ms < 1000) return `${Math.round(ms)} ms`
  if (ms < 10000) return `${(ms / 1000).toFixed(1)} s`
  if (ms < 60000) return `${Math.round(ms / 1000)} s`
  return fmtDuration(ms / 1000)
}

// "900", "12.9K", "38K", "1.2M".
export function fmtTokens(n: number): string {
  if (n < 1000) return String(Math.max(0, Math.round(n)))
  if (n >= 1e6) return fmt(n)
  return `${(n / 1000).toFixed(n < 10000 ? 1 : 0).replace(/\.0$/, '')}K`
}

export function fmtUsd(v: number): string {
  return `$${v.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}

// An answer's cost: "about $0.07", or "price unknown" when the model's
// price is not known (local models, unknown ids).
export function fmtCost(c: number | null): string {
  if (c === null || !isFinite(c)) return 'price unknown'
  if (c < 0.01) return 'under $0.01'
  return `about ${fmtUsd(c)}`
}

const pad = (n: number) => String(n).padStart(2, '0')

function dayDiff(d: Date): number {
  const a = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
  const now = new Date()
  const b = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
  return Math.round((b - a) / 86400000)
}

// When a question was asked, for a list: "09:14", "yesterday", "Nov 23".
export function whenShort(iso: string): string {
  const d = new Date(iso)
  if (isNaN(d.getTime())) return ''
  const diff = dayDiff(d)
  if (diff === 0) return `${pad(d.getHours())}:${pad(d.getMinutes())}`
  if (diff === 1) return 'yesterday'
  if (d.getFullYear() === new Date().getFullYear()) return fmtDate(d)
  return `${fmtDate(d)}, ${d.getFullYear()}`
}

// When a question was asked, for its page: "today 09:14".
export function whenLong(iso: string): string {
  const d = new Date(iso)
  if (isNaN(d.getTime())) return ''
  const t = `${pad(d.getHours())}:${pad(d.getMinutes())}`
  const diff = dayDiff(d)
  if (diff === 0) return `today ${t}`
  if (diff === 1) return `yesterday ${t}`
  const day = d.getFullYear() === new Date().getFullYear() ? fmtDate(d) : `${fmtDate(d)}, ${d.getFullYear()}`
  return `${day}, ${t}`
}

export function firstName(name: string): string {
  return name.trim().split(/\s+/)[0] ?? ''
}

// A value in a chart's unit, for figures and axes: "48%", "$1,299.50",
// "4m 32s", otherwise the plain number.
export function fmtUnitValue(v: number, unit?: string): string {
  if (!isFinite(v)) return '—'
  switch (unit) {
    case '%':
      return `${Math.abs(v) >= 10 ? Math.round(v) : Number(v.toFixed(1))}%`
    case 'USD':
      return v < 0 ? `−$${fmtSum(-v)}` : `$${fmtSum(v)}`
    case 's':
      return fmtDuration(v)
    default:
      return fmtSum(v)
  }
}

// Whether a unit is a word printed after the number ("58 events") rather
// than a symbol fmtUnitValue already wrote into it.
export function unitWord(unit?: string): string {
  return unit && unit !== '%' && unit !== 'USD' && unit !== 's' ? unit : ''
}

// While an answer streams, its last characters may be half a marker
// ("[[r"); it is held back until the rest arrives.
export function holdPartialMarker(text: string): string {
  return text.replace(/\[\[?[a-zA-Z]?\d*\]?$/, '')
}
