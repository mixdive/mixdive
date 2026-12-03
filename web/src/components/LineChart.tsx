import { useState } from 'react'
import { SeriesPoint } from '../api'
import { fmt, fmtDate, fmtFull, parseDay } from '../format'
import { useTip } from './tip'

const W = 1020
const H = 260
const padL = 46
const padR = 16
const padT = 14
const padB = 30

function niceCeil(max: number): number {
  if (max <= 8) return 10
  const mag = Math.pow(10, Math.floor(Math.log10(max)))
  // candidates divide by 4 into clean gridline steps
  for (const m of [1, 2, 4, 5, 10]) {
    if (max <= m * mag) return m * mag
  }
  return 10 * mag
}

// One line of a multi-series chart. Points must share one day axis.
export interface ChartSeries {
  label: string
  color: string
  points: SeriesPoint[]
}

// Line/area time-series chart with crosshair. An optional multi-series
// mode (`series`) draws one polyline per series, a legend row, no area wash
// (overlapping washes muddy on the warm paper) and no last-value label
// (they collide). `fmtValue` formats axis/tooltip values (a duration series
// wants "4m 32s", not "272").
export default function LineChart({
  data,
  label = 'Events',
  series,
  fmtValue,
}: {
  data?: SeriesPoint[]
  label?: string
  series?: ChartSeries[]
  fmtValue?: (n: number) => string
}) {
  const { tipEl, showTip, hideTip } = useTip()
  const [hover, setHover] = useState<number | null>(null)

  const multi = series !== undefined
  const all: ChartSeries[] = multi ? series : [{ label, color: 'var(--s1)', points: data ?? [] }]
  const axis = all[0]?.points ?? []
  const fmtV = fmtValue ?? fmt
  const fmtVFull = fmtValue ?? fmtFull

  if (axis.length < 2) {
    return <div style={{ color: 'var(--muted)', fontSize: 13, padding: '24px 0' }}>Not enough data yet.</div>
  }

  const max = Math.max(...all.flatMap((s) => s.points.map((d) => d.v)))
  // Round the axis top up to a "nice" value (1/2/2.5/5 × 10^n), so
  // low-volume data is not flattened.
  const yMax = niceCeil(max)
  const iw = W - padL - padR
  const ih = H - padT - padB
  const X = (i: number) => padL + (i / (axis.length - 1)) * iw
  const Y = (v: number) => padT + ih - (v / yMax) * ih

  const grid = []
  for (let g = 0; g <= 4; g++) {
    const v = (yMax * g) / 4
    const y = Y(v)
    grid.push(
      <g key={g}>
        <line x1={padL} y1={y} x2={W - padR} y2={y} stroke={g === 0 ? 'var(--baseline)' : 'var(--grid)'} strokeWidth="1" />
        <text x={padL - 8} y={y + 4} textAnchor="end" fontSize="11" fill="var(--muted)" style={{ fontVariantNumeric: 'tabular-nums' }}>
          {fmtV(v)}
        </text>
      </g>,
    )
  }
  const step = Math.max(1, Math.round(axis.length / 6))
  const xLabels = []
  for (let i = 0; i < axis.length; i += step) {
    xLabels.push(
      <text key={i} x={X(i)} y={H - 8} textAnchor="middle" fontSize="11" fill="var(--muted)">
        {fmtDate(parseDay(axis[i].date))}
      </text>,
    )
  }
  const linePts = (pts: SeriesPoint[]) => pts.map((d, i) => `${X(i).toFixed(1)},${Y(d.v).toFixed(1)}`).join(' ')
  const single = all[0]
  const areaPts = `${padL},${Y(0)} ${linePts(single.points)} ${W - padR},${Y(0)}`
  const last = single.points[single.points.length - 1]

  const onMove = (e: React.MouseEvent<SVGRectElement>) => {
    const rect = (e.currentTarget.ownerSVGElement as SVGSVGElement).getBoundingClientRect()
    const sx = ((e.clientX - rect.left) / rect.width) * W
    const i = Math.round(((sx - padL) / iw) * (axis.length - 1))
    if (i < 0 || i >= axis.length) return
    setHover(i)
    const d = parseDay(axis[i].date)
    showTip(
      <>
        <div className="t-title">{fmtDate(d)}, {d.getFullYear()}</div>
        {all.map((s) => (
          <div className="t-row" key={s.label}>
            <span className="t-swatch" style={{ background: s.color }} />
            {s.label}
            <span className="t-val">{fmtVFull(s.points[i]?.v ?? 0)}</span>
          </div>
        ))}
      </>,
      e.clientX,
      e.clientY,
    )
  }

  return (
    <div className="chart-wrap">
      {multi && (
        <div className="legend">
          {all.map((s) => (
            <span key={s.label}>
              <span className="dot" style={{ background: s.color }} />
              {s.label}
            </span>
          ))}
        </div>
      )}
      <svg viewBox={`0 0 ${W} ${H}`}>
        {grid}
        {xLabels}
        {!multi && <polygon points={areaPts} fill="var(--s1-wash)" />}
        {all.map((s) => (
          <polyline
            key={s.label}
            points={linePts(s.points)}
            fill="none" stroke={s.color} strokeWidth="2" strokeLinejoin="round" strokeLinecap="round"
          />
        ))}
        {hover !== null && (
          <>
            <line x1={X(hover)} y1={padT} x2={X(hover)} y2={padT + ih} stroke="var(--baseline)" strokeWidth="1" />
            {all.map((s) => (
              <circle
                key={s.label}
                cx={X(hover)} cy={Y(s.points[hover]?.v ?? 0)} r="4.5"
                fill={s.color} stroke="var(--surface)" strokeWidth="2"
              />
            ))}
          </>
        )}
        {!multi && (
          <>
            <circle cx={X(axis.length - 1)} cy={Y(last.v)} r="4" fill="var(--s1)" stroke="var(--surface)" strokeWidth="2" />
            <text x={X(axis.length - 1) - 8} y={Y(last.v) - 10} textAnchor="end" fontSize="11.5" fontWeight="600" fill="var(--ink-2)">
              {fmtVFull(last.v)}
            </text>
          </>
        )}
        <rect
          x={padL} y={padT} width={iw} height={ih} fill="transparent"
          onMouseMove={onMove}
          onMouseLeave={() => { setHover(null); hideTip() }}
        />
      </svg>
      {tipEl}
    </div>
  )
}
