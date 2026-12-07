import { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { Chart } from '../api'
import { callText, fmtUnitValue, unitWord } from '../askFormat'
import { deltaPct, fmtDate, parseDay } from '../format'
import BarChart from './BarChart'
import LineChart, { ChartSeries } from './LineChart'

// An evidence card: one chart a tool drew from its own output, placed in
// an answer where the model wrote its [[rN]] marker. The number on screen
// is the tool's, never the model's. Line charts take the full width; bars,
// tables and figures pair up two to a row (see .ev-group).

const SERIES_COLORS = ['var(--s1)', 'var(--s2)', 'var(--s3)', '#3c9a8c', '#c2577f', '#6b6964']

const DAY = /^\d{4}-\d{2}-\d{2}$/

export function evidenceWidth(chart: Chart): 'full' | 'half' {
  return chart.kind === 'line' ? 'full' : 'half'
}

export default function Evidence({
  chart,
  tool,
  input,
  index,
  total,
  action,
}: {
  chart: Chart
  tool: string
  input: unknown
  // An action in the card's foot: Pin to dashboard, Remove.
  action?: ReactNode
  // 1-based position among the answer's evidence cards, and their count;
  // 0 leaves the count out (a card shown from the tool list).
  index: number
  total: number
}) {
  const link = chart.link && chart.link.startsWith('/') && !chart.link.startsWith('//') ? chart.link : ''
  return (
    <section className={`evidence ${evidenceWidth(chart)}`}>
      <div className="ev-head">
        <div className="ev-title-row">
          <h2>{chart.title || 'Evidence'}</h2>
          {index > 0 && total > 0 && (
            <span className="ev-count">
              Evidence {index} of {total}
            </span>
          )}
        </div>
        <EvidenceSub chart={chart} />
      </div>
      <EvidenceBody chart={chart} />
      <div className="ev-foot">
        <code>{callText(tool, input)}</code>
        {link && (
          <Link className="link" to={link}>
            Open in Mixdive →
          </Link>
        )}
        {action}
      </div>
    </section>
  )
}

function EvidenceSub({ chart }: { chart: Chart }) {
  const labels = chart.labels ?? []
  const word = unitWord(chart.unit)
  const parts: string[] = []
  if (chart.kind === 'line' && labels.length > 1 && DAY.test(labels[0]) && DAY.test(labels[labels.length - 1])) {
    parts.push(`${fmtDate(parseDay(labels[0]))} – ${fmtDate(parseDay(labels[labels.length - 1]))}`)
  }
  if (chart.kind !== 'number' && chart.unit) parts.push(word || unitName(chart.unit))
  if (parts.length === 0) return <div className="ev-sub-gap" />
  return <p className="ev-sub">{parts.join(' · ')}</p>
}

function unitName(unit: string): string {
  if (unit === '%') return 'percent'
  if (unit === 'USD') return 'US dollars'
  if (unit === 's') return 'duration'
  return unit
}

function EvidenceBody({ chart }: { chart: Chart }) {
  const labels = chart.labels ?? []
  const series = (chart.series ?? []).filter((s) => s && Array.isArray(s.values))
  const fmtV = chart.unit === '%' || chart.unit === 'USD' || chart.unit === 's' ? (n: number) => fmtUnitValue(n, chart.unit) : undefined

  if (chart.kind === 'number') return <Figure chart={chart} />

  if (chart.kind === 'line' && series.length > 0 && labels.length > 1 && labels.every((l) => DAY.test(l))) {
    const lines: ChartSeries[] = series.map((s, i) => ({
      label: s.name || `Series ${i + 1}`,
      color: SERIES_COLORS[i % SERIES_COLORS.length],
      points: labels.map((d, j) => ({ date: d, v: Number(s.values[j] ?? 0) || 0 })),
    }))
    return (
      <div className="ev-body ev-line">
        {lines.length === 1 ? (
          <LineChart data={lines[0].points} label={lines[0].label} fmtValue={fmtV} />
        ) : (
          <LineChart series={lines} fmtValue={fmtV} />
        )}
      </div>
    )
  }

  if (chart.kind === 'bar' && series.length > 0 && labels.length > 0) {
    const rows = labels.map((l, i) => ({ label: l || '(empty)', v: Number(series[0].values[i] ?? 0) || 0 }))
    return (
      <div className="ev-body">
        <BarChart rows={rows} unit={unitWord(chart.unit) || 'the total'} fmtValue={fmtV} />
      </div>
    )
  }

  // A table, or a line/bar whose labels cannot be drawn as one: the same
  // numbers as rows.
  let columns = chart.columns ?? []
  let rows = chart.rows ?? []
  if (chart.kind !== 'table') {
    columns = ['', ...series.map((s, i) => s.name || `Series ${i + 1}`)]
    rows = labels.map((l, i) => [l, ...series.map((s) => (s.values[i] === undefined ? '' : fmtUnitValue(s.values[i], chart.unit)))])
  }
  if (rows.length === 0) return <p className="ev-body ev-none">No rows.</p>
  return <EvidenceTable columns={columns} rows={rows} />
}

// A cell reads as a number when it is one, with an optional sign,
// currency, thousands separators, a percent or a K/M suffix.
const NUMERIC = /^[-+−]?[$€£₺]?\s?\d[\d,.\s]*(%|[KMB])?$/

function EvidenceTable({ columns, rows }: { columns: string[]; rows: string[][] }) {
  const width = Math.max(columns.length, ...rows.map((r) => r.length))
  const numeric = Array.from({ length: width }, (_, c) => {
    const cells = rows.map((r) => (r[c] ?? '').trim()).filter(Boolean)
    return cells.length > 0 && cells.every((v) => NUMERIC.test(v))
  })
  return (
    <div className="ev-body ev-table">
      <table>
        {columns.length > 0 && (
          <thead>
            <tr>
              {Array.from({ length: width }, (_, c) => (
                <th key={c} className={numeric[c] ? 'num' : undefined}>
                  {columns[c] ?? ''}
                </th>
              ))}
            </tr>
          </thead>
        )}
        <tbody>
          {rows.map((r, i) => (
            <tr key={i}>
              {Array.from({ length: width }, (_, c) => (
                <td key={c} className={numeric[c] ? 'num' : undefined}>
                  {r[c] ?? ''}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function Figure({ chart }: { chart: Chart }) {
  const v = typeof chart.value === 'number' ? chart.value : null
  const prev = typeof chart.previous === 'number' ? chart.previous : null
  const word = unitWord(chart.unit)
  const pct = v !== null && prev !== null ? deltaPct(v, prev) : null
  return (
    <div className="ev-body ev-figure">
      <div className="value">
        {v === null ? '—' : fmtUnitValue(v, chart.unit)}
        {word && v !== null && <span className="unit">{word}</span>}
      </div>
      {prev !== null &&
        (pct === null ? (
          <div className="delta">previously {fmtUnitValue(prev, chart.unit)}</div>
        ) : (
          <div className={`delta ${pct >= 0 ? 'up' : 'down'}`}>
            {pct >= 0 ? '↑' : '↓'} {Math.abs(pct).toFixed(1)}% vs the previous period ({fmtUnitValue(prev, chart.unit)})
          </div>
        ))}
    </div>
  )
}
