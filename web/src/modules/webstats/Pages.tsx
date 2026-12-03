import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, PagesReportData } from '../../api'
import Delta from '../../components/Delta'
import GettingStarted from '../../components/GettingStarted'
import LineChart from '../../components/LineChart'
import Loading from '../../components/Loading'
import RangeSeg from '../../components/RangeSeg'
import { fmt, fmtDate, fmtRate, parseDay } from '../../format'

// Pages screen: the specialized view over the built-in page_view event —
// per-page views and viewers, with viewers counted as distinct devices
// (an anonymous browser still views pages). The generic event report at
// /events/page_view stays the raw/log view of the same data.
export default function Pages() {
  const [days, setDays] = useState(30)
  const [data, setData] = useState<PagesReportData | null>(null)

  useEffect(() => {
    api.pagesReport(days).then(setData).catch(() => {})
  }, [days])

  if (!data) return <Loading />

  if (!data.has_data) {
    return (
      <section>
        <div className="page-head">
          <div>
            <h1>Pages</h1>
            <div className="page-sub">Views of your pages and screens, from the built-in page_view event</div>
          </div>
        </div>
        {/* Getting started: the hero replaces the whole screen. */}
        <GettingStarted
          title="Waiting for your first page view"
          lead="The web tag sends a page view for every page and every in-app navigation. Nothing to wire up."
          benefits={["Your most viewed pages and how many people view them", "Titles and paths — never query strings", "Views over time, per page"]}
          ways={['web', 'react', 'next', 'http']}
          docs="/console/web-analytics/"
        />
      </section>
    )
  }

  const t = data.tiles
  const peak = data.series.reduce((best, pt) => (pt.v > best.v ? pt : best), { date: '', v: 0 })
  const totalViews = t.views

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>Pages</h1>
          <div className="page-sub">
            Views of your pages and screens · updated a moment ago (new data can take ~1 min)
          </div>
        </div>
      </div>
      <div className="filter-row">
        <RangeSeg days={days} onChange={setDays} />
      </div>

      <div className="tiles">
        <div className="tile">
          <div className="label">Page views</div>
          <div className="value">{fmt(t.views)}</div>
          <Delta cur={t.views} prev={t.views_prev} days={days} />
        </div>
        <div className="tile">
          <div className="label">Avg per day</div>
          <div className="value">{fmtRate(t.views / days)}</div>
          <div className="delta">
            {peak.v > 0 ? `peak ${fmt(peak.v)} on ${fmtDate(parseDay(peak.date))}` : 'no views in this range'}
          </div>
        </div>
        <div className="tile">
          <div className="label">Viewers</div>
          <div className="value">{fmt(t.viewers)}</div>
          <Delta cur={t.viewers} prev={t.viewers_prev} days={days} />
        </div>
        <div className="tile">
          <div className="label">Unique pages</div>
          <div className="value">{fmt(t.unique_pages)}</div>
          <div className="delta">in this range</div>
        </div>
      </div>

      <div className="card">
        <h2>Page views over time</h2>
        <div className="sub">Views per day · last {days} days · all apps</div>
        <LineChart data={data.series} label="Page views" />
      </div>

      <div className="card" style={{ paddingBottom: 8 }}>
        <h2>Top pages</h2>
        <div className="sub">
          By views in the selected range · top {data.pages.length || '—'} ·{' '}
          <Link className="link" to="/events/page_view">raw event report</Link>
        </div>
        <table>
          <thead>
            <tr>
              <th>Page</th>
              <th className="num">Views</th>
              <th className="num">Viewers</th>
              <th className="num">Share</th>
            </tr>
          </thead>
          <tbody>
            {data.pages.length === 0 && (
              <tr>
                <td colSpan={4} className="empty-row">No page views in this range.</td>
              </tr>
            )}
            {data.pages.map((p) => (
              <tr key={p.url}>
                <td>
                  {p.title ? <b>{p.title}</b> : <span className="mono">{p.url}</span>}
                  {p.title && (
                    <>
                      <br />
                      <span className="mono" style={{ fontSize: 11.5, color: 'var(--muted)' }}>{p.url}</span>
                    </>
                  )}
                </td>
                <td className="num">{fmt(p.views)}</td>
                <td className="num">{p.viewers > 0 ? fmt(p.viewers) : '—'}</td>
                <td className="num">{totalViews > 0 ? `${((p.views / totalViews) * 100).toFixed(1)}%` : '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  )
}
