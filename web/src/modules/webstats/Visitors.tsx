import { useEffect, useState } from 'react'
import { api, VisitorsReportData } from '../../api'
import Delta from '../../components/Delta'
import GettingStarted, { docsUrl } from '../../components/GettingStarted'
import LineChart from '../../components/LineChart'
import Loading from '../../components/Loading'
import RangeSeg from '../../components/RangeSeg'
import { fmt, fmtDate, fmtRate, parseDay } from '../../format'

// Visitors screen: total / new / returning devices over the range — the
// device lens. Range totals count distinct devices; per-day rows come from
// the permanent daily accounting, returning always derived, never stored.
export default function Visitors() {
  const [days, setDays] = useState(30)
  const [data, setData] = useState<VisitorsReportData | null>(null)

  useEffect(() => {
    api.visitorsReport(days).then(setData).catch(() => {})
  }, [days])

  if (!data) return <Loading />
  const t = data.tiles
  // The By day table starts at the first day a visitor was ever counted:
  // a range reaching back before the installation would otherwise list
  // days on which no visitor could possibly have been seen.
  const tableDays = data.series.filter((p) => !data.first_day || p.date >= data.first_day).reverse()
  const peak = data.series.reduce((best, pt) => (pt.total > best.total ? pt : best), { date: '', total: 0 })

  // Getting started: no device counted
  // in this range or the one before it — the hero replaces the whole
  // screen instead of heading a zeroed report.
  if (t.total === 0 && t.total_prev === 0) {
    return (
      <section>
        <div className="page-head">
          <div>
            <h1>Visitors</h1>
            <div className="page-sub">Devices seen by your apps</div>
          </div>
        </div>
        <GettingStarted
          title="Waiting for your first visitor"
          lead="Add the web tag to your site — one line — and visitors start counting within a minute. Devices, sessions and page views are handled for you."
          benefits={["Unique visitors per day, new and returning", "How this period compares with the one before", "Counted per device — no cookies required"]}
          ways={['web', 'react', 'next', 'http']}
          docs="/concepts/visitors-sessions/"
        />
      </section>
    )
  }

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>Visitors</h1>
          <div className="page-sub">
            Devices seen by your apps · updated a moment ago (new data can take ~1 min)
          </div>
        </div>
      </div>
      <div className="filter-row">
        <RangeSeg days={days} onChange={setDays} />
      </div>

      <div className="tiles">
        <div className="tile">
          <div className="label">Total visitors</div>
          <div className="value">{fmt(t.total)}</div>
          <Delta cur={t.total} prev={t.total_prev} days={days} />
        </div>
        <div className="tile">
          <div className="label">New visitors</div>
          <div className="value">{fmt(t.new)}</div>
          <Delta cur={t.new} prev={t.new_prev} days={days} />
        </div>
        <div className="tile">
          <div className="label">Returning visitors</div>
          <div className="value">{fmt(t.returning)}</div>
          <Delta cur={t.returning} prev={t.returning_prev} days={days} />
        </div>
        <div className="tile">
          <div className="label">Avg per day</div>
          <div className="value">{fmtRate(data.series.reduce((a, p) => a + p.total, 0) / days)}</div>
          <div className="delta">
            {peak.total > 0 ? `peak ${fmt(peak.total)} on ${fmtDate(parseDay(peak.date))}` : 'no visitors in this range'}
          </div>
        </div>
      </div>

      <div className="card">
        <h2>Visitors over time</h2>
        <div className="sub">Devices per day · last {days} days · all apps</div>
        <LineChart
          series={[
            { label: 'Total', color: 'var(--s1)', points: data.series.map((p) => ({ date: p.date, v: p.total })) },
            { label: 'New', color: 'var(--s2)', points: data.series.map((p) => ({ date: p.date, v: p.new })) },
            { label: 'Returning', color: 'var(--s3)', points: data.series.map((p) => ({ date: p.date, v: p.returning })) },
          ]}
        />
      </div>

      <div className="card" style={{ paddingBottom: 8 }}>
        <h2>By day</h2>
        <div className="sub">
          Newest first · a visitor counts once per day they were seen
          {data.first_day > data.series[0]?.date && <> · since the first visitor on {fmtDate(parseDay(data.first_day))}</>}
        </div>
        <table>
          <thead>
            <tr>
              <th>Day</th>
              <th className="num">Total</th>
              <th className="num">New</th>
              <th className="num">Returning</th>
            </tr>
          </thead>
          <tbody>
            {t.total === 0 && (
              <tr>
                <td colSpan={4} className="empty-row">
                  No visitors yet — visitor analytics arrive when clients send a device id; the{' '}
                  <a className="link" href={docsUrl('/integrations/web-tag/')} target="_blank" rel="noreferrer">web tag</a> does it for you.
                </td>
              </tr>
            )}
            {t.total > 0 &&
              tableDays.map((p) => (
                <tr key={p.date}>
                  <td>{fmtDate(parseDay(p.date))}</td>
                  <td className="num">{fmt(p.total)}</td>
                  <td className="num">{fmt(p.new)}</td>
                  <td className="num">{fmt(p.returning)}</td>
                </tr>
              ))}
          </tbody>
        </table>
      </div>
    </section>
  )
}
