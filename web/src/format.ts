// Number and date formatting for the console's copy
// ("2 min ago", "yesterday", "Jul 2 – Jul 31, 2026", "1.2M", "38.7 GB").

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

export function fmt(n: number): string {
  if (n >= 1e6) return (n / 1e6).toFixed(1) + 'M'
  if (n >= 10000) return (n / 1000).toFixed(1) + 'K'
  return n.toLocaleString('en-US')
}

export function fmtFull(n: number): string {
  return n.toLocaleString('en-US')
}

export function fmtDate(d: Date): string {
  return `${MONTHS[d.getMonth()]} ${d.getDate()}`
}

// Parse a backend day key ("2026-07-31") as a local date — new Date(iso)
// would treat it as UTC midnight and shift the label in western timezones.
export function parseDay(s: string): Date {
  const [y, m, d] = s.split('-').map(Number)
  return new Date(y, m - 1, d)
}

export function fmtDayLong(iso: string): string {
  const d = new Date(iso)
  return `${MONTHS[d.getMonth()]} ${d.getDate()}, ${d.getFullYear()}`
}

export function rangeNote(days: number): string {
  const end = new Date()
  const start = new Date(end)
  start.setDate(start.getDate() - days + 1)
  return `${fmtDate(start)} – ${fmtDate(end)}, ${end.getFullYear()}`
}

// Zero time from the backend (missing first/last seen) renders as "—".
function isZeroTime(d: Date): boolean {
  return d.getFullYear() < 1971
}

export function relTime(iso: string | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (isNaN(d.getTime()) || isZeroTime(d)) return '—'
  const secs = Math.floor((Date.now() - d.getTime()) / 1000)
  if (secs < 60) return 'just now'
  if (secs < 3600) return `${Math.floor(secs / 60)} min ago`
  if (secs < 2 * 3600) return '1 hour ago'
  if (secs < 24 * 3600) return `${Math.floor(secs / 3600)} hours ago`
  if (secs < 48 * 3600) return 'yesterday'
  if (d.getFullYear() === new Date().getFullYear()) return fmtDate(d)
  return fmtDayLong(iso)
}

export function fmtDateTime(iso: string): string {
  const d = new Date(iso)
  const hh = String(d.getHours()).padStart(2, '0')
  const mm = String(d.getMinutes()).padStart(2, '0')
  return `${fmtDate(d)}, ${hh}:${mm}`
}

// fmtDateTime with seconds — a received log wants the second.
export function fmtDateTimeSec(iso: string): string {
  const d = new Date(iso)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${fmtDate(d)}, ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

export function fmtBytes(b: number): string {
  if (b >= 1e9) return (b / 1e9).toFixed(1) + ' GB'
  if (b >= 1e6) return (b / 1e6).toFixed(1) + ' MB'
  if (b >= 1e3) return (b / 1e3).toFixed(0) + ' KB'
  return `${b} B`
}

// A per-day rate: whole numbers once large, one decimal while small,
// and "<0.1" for anything real but too quiet for one decimal — a live event
// must never read as zero. Shared by the report's Avg-per-day tile, the
// events list column and the web analytics tiles.
export function fmtRate(v: number): string {
  if (v >= 10) return fmt(Math.round(v))
  if (v > 0 && v < 0.05) return '<0.1'
  return v.toFixed(1)
}

// "↑ 8.4% vs previous 30 days" delta helpers.
export function deltaPct(cur: number, prev: number): number | null {
  if (prev <= 0) return null
  return ((cur - prev) / prev) * 100
}

export const PLATFORM_NAMES: Record<string, string> = {
  web: 'web',
  ios: 'iOS',
  android: 'Android',
  backend: 'backend',
  other: 'other',
}

export function platformName(p: string): string {
  return PLATFORM_NAMES[p] ?? p
}

// One-line preview of an occurrence's properties for activity/log tables,
// ellipsized — the full object stays in the cell's title attribute.
export function propsPreview(props: Record<string, unknown>): string {
  const entries = Object.entries(props)
  if (entries.length === 0) return ''
  const body = entries
    .map(([k, v]) => `${k}: ${typeof v === 'string' ? `"${v}"` : JSON.stringify(v)}`)
    .join(', ')
  const s = `{ ${body} }`
  return s.length > 64 ? s.slice(0, 64) + '…' : s
}

// A measure sum total: grouped, keeping up to 2 decimals so money-like
// values keep their cents; large sums reuse fmt's K/M scaling.
export function fmtSum(v: number): string {
  if (Math.abs(v) >= 10000) return fmt(Math.round(v))
  return v.toLocaleString('en-US', { maximumFractionDigits: 2 })
}

// A duration ("38s", "4m 32s", "1h 12m"). Zero or invalid input
// renders "—" — an average of nothing must never read "0s".
export function fmtDuration(secs: number): string {
  if (!isFinite(secs) || secs < 1) return '—'
  const s = Math.round(secs)
  if (s < 60) return `${s}s`
  if (s < 3600) return `${Math.floor(s / 60)}m ${s % 60}s`
  return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`
}

// photoUrl is a profile photo the console may load: an absolute http(s)
// URL, else "". The server stores and returns only those already
// (models.PictureURL); this keeps a javascript: or data: value from ever
// reaching an href or an img, whatever the response held.
export function photoUrl(s: string | undefined): string {
  if (!s) return ''
  try {
    const u = new URL(s)
    return u.protocol === 'https:' || u.protocol === 'http:' ? u.href : ''
  } catch {
    return ''
  }
}

export function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  if (parts.length === 0) return '?'
  const first = [...parts[0]][0] ?? '?'
  const second = parts.length > 1 ? ([...parts[parts.length - 1]][0] ?? '') : ''
  return (first + second).toUpperCase()
}

// cellText renders any raw value for a table cell or tooltip — objects as
// compact JSON, everything else stringified. Shared by the entity tables
// and the event report's breakdown labels (a cross-module render shape).
export function cellText(v: unknown): string {
  if (v === null || v === undefined) return ''
  return typeof v === 'object' ? JSON.stringify(v) : String(v)
}
