import { useLayoutEffect, useRef, useState } from 'react'
import { fmt, fmtFull } from '../format'
import { useTip } from './tip'

export interface BarRow {
  label: string
  v: number
}

const barH = 22
const gap = 14
const padR = 64
const padT = 6
// Average glyph width of the 12.5px label font — the label budget.
const glyph = 6.4

// Horizontal single-series bar chart (rounded right edge, value labels,
// share-of-total tooltip). `unit` names what the share tooltip counts —
// the Technology screen measures sessions or events. `fmtValue` formats the
// value labels and the tooltip value (an answer's evidence may be in %, $
// or seconds); without it they are plain counts.
//
// The drawing width follows the container (measured, re-measured on
// resize), so the chart renders 1:1 in a card of any width instead of
// scaling a fixed viewBox up to it, which would draw bars and labels at 2×.
// The label column grows with the width and long labels ellipsize into it
// (full text in the tooltip and a <title>), instead of running off the
// left edge.
export default function BarChart({
  rows,
  unit = 'events',
  fmtValue,
}: {
  rows: BarRow[]
  unit?: string
  fmtValue?: (n: number) => string
}) {
  const { tipEl, showTip, hideTip } = useTip()
  const wrap = useRef<HTMLDivElement>(null)
  const [W, setW] = useState(480)
  useLayoutEffect(() => {
    const el = wrap.current
    if (!el) return
    const measure = () => setW(Math.max(320, Math.round(el.clientWidth)))
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  const padL = Math.min(240, Math.max(110, Math.round(W * 0.24)))
  const maxChars = Math.floor((padL - 12) / glyph)
  const clip = (s: string) => (s.length > maxChars ? s.slice(0, Math.max(1, maxChars - 1)) + '…' : s)
  const H = padT + rows.length * (barH + gap)
  const max = Math.max(0, ...rows.map((r) => r.v))
  const total = rows.reduce((a, r) => a + r.v, 0)
  return (
    <div className="chart-wrap" ref={wrap}>
      {rows.length === 0 ? (
        <div style={{ color: 'var(--muted)', fontSize: 13, padding: '24px 0' }}>No data yet.</div>
      ) : (
        <svg viewBox={`0 0 ${W} ${H}`} width={W} height={H}>
          {rows.map((r, i) => {
            const y = padT + i * (barH + gap)
            const w = Math.max(3, max > 0 ? (r.v / max) * (W - padL - padR) : 0)
            const tip = (
              <>
                <div className="t-row">
                  <span className="t-swatch" style={{ background: '#2a78d6' }} />
                  {r.label}
                  <span className="t-val">{fmtValue ? fmtValue(r.v) : fmtFull(r.v)}</span>
                </div>
                <div className="t-title">{total > 0 ? ((r.v / total) * 100).toFixed(1) : '0.0'}% of {unit}</div>
              </>
            )
            return (
              <g key={`${i}:${r.label}`}>
                <text
                  x={padL - 10} y={y + barH / 2 + 4} textAnchor="end" fontSize="12.5" fill="var(--ink-2)"
                  onMouseMove={(e) => showTip(tip, e.clientX, e.clientY)} onMouseLeave={hideTip}
                >
                  <title>{r.label}</title>
                  {clip(r.label)}
                </text>
                <path
                  d={`M ${padL} ${y} H ${padL + w - 4} Q ${padL + w} ${y} ${padL + w} ${y + 4} V ${y + barH - 4} Q ${padL + w} ${y + barH} ${padL + w - 4} ${y + barH} H ${padL} Z`}
                  fill="var(--s1)"
                  onMouseMove={(e) => showTip(tip, e.clientX, e.clientY)}
                  onMouseLeave={hideTip}
                />
                <text
                  x={padL + w + 8} y={y + barH / 2 + 4} fontSize="12" fontWeight="600"
                  fill="var(--ink-2)" style={{ fontVariantNumeric: 'tabular-nums' }}
                >
                  {fmtValue ? fmtValue(r.v) : fmt(r.v)}
                </text>
              </g>
            )
          })}
        </svg>
      )}
      {tipEl}
    </div>
  )
}
