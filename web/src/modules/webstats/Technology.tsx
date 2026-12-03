import { ReactNode, useEffect, useState } from 'react'
import { api, TechnologyReportData } from '../../api'
import BarChart, { BarRow } from '../../components/BarChart'
import GettingStarted, { docsUrl } from '../../components/GettingStarted'
import Loading from '../../components/Loading'
import RangeSeg from '../../components/RangeSeg'
import { fmt, fmtRate } from '../../format'

// Technology screen, one page like its Visitors and Pages siblings. Device
// types, browsers, operating systems and screen sizes come from the
// per-dimension session buckets and count sessions; Platforms and App
// versions cover every app, mobile apps that send no device id included,
// and count events. Every card names its measure.
export default function Technology() {
  const [days, setDays] = useState(30)
  const [data, setData] = useState<TechnologyReportData | null>(null)

  useEffect(() => {
    api.technologyReport(days).then(setData).catch(() => {})
  }, [days])

  if (!data) return <Loading />

  // Getting started: nothing this screen draws has ever
  // arrived — no session dimension, no app version, no event from a web or
  // mobile app. The hero replaces the whole screen.
  if (!data.has_data) {
    return (
      <section>
        <div className="page-head">
          <div>
            <h1>Technology</h1>
            <div className="page-sub">The browsers, devices and apps your visitors use</div>
          </div>
        </div>
        <GettingStarted
          title="Waiting for visitor and app traffic"
          lead="Browsers, devices and screen sizes are read from the visits the web tag records, and your mobile apps' platforms and versions from the events they send. Nothing extra to set up."
          benefits={[
            'Browsers and operating systems, with their versions',
            'Desktop, mobile and tablet share, and screen sizes',
            'Your website and mobile apps side by side, with app versions',
          ]}
          ways={['web', 'react', 'next', 'http']}
          docs="/console/web-analytics/"
        />
      </section>
    )
  }

  const deviceTotal = data.device_types.reduce((a, r) => a + r.sessions, 0)
  const deviceShare = (type: string) => {
    const n = data.device_types.find((r) => r.value === type)?.sessions ?? 0
    return { pct: n > 0 && deviceTotal > 0 ? `${Math.round((n / deviceTotal) * 100)}%` : '—', n }
  }
  const sessionRows = (rows: { value: string; sessions: number }[], label = (v: string) => v): BarRow[] =>
    rows.map((r) => ({ label: label(r.value), v: r.sessions }))
  const eventRows = (rows: { value: string; events: number }[], label = (v: string) => v): BarRow[] =>
    rows.map((r) => ({ label: label(r.value), v: r.events }))

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>Technology</h1>
          <div className="page-sub">
            The browsers, devices and apps your visitors use · updated a moment ago (new data can take ~1 min)
          </div>
        </div>
      </div>
      <div className="filter-row">
        <RangeSeg days={days} onChange={setDays} />
      </div>

      <div className="tiles">
        <div className="tile">
          <div className="label">Sessions</div>
          <div className="value">{fmt(data.sessions)}</div>
          <div className="delta">
            {data.sessions > 0 ? `≈ ${fmtRate(data.sessions / days)} per day` : 'none in this range'}
          </div>
        </div>
        {(['desktop', 'mobile', 'tablet'] as const).map((type) => {
          const s = deviceShare(type)
          return (
            <div className="tile" key={type}>
              <div className="label">{deviceLabel(type)}</div>
              <div className="value">{s.pct}</div>
              <div className="delta">{s.n > 0 ? `${fmt(s.n)} sessions` : 'none in this range'}</div>
            </div>
          )
        })}
      </div>

      <div className="row2">
        <DistCard
          title="Platforms"
          sub="Events received, by the platform of the app that sent them · website and mobile apps alike"
          rows={eventRows(data.platforms, platformLabel)}
          unit="events"
          hint="No events in this range."
        />
        <DistCard
          title="Device types"
          sub="By sessions · bots are recorded, not filtered"
          rows={sessionRows(data.device_types, deviceLabel)}
          unit="sessions"
          hint="No sessions in this range. Device types are read from each session the web tag starts, and from mobile apps that send session ids."
        />
      </div>

      <div className="row2">
        <DistCard
          title="Browsers"
          sub="By sessions"
          rows={sessionRows(data.browsers)}
          unit="sessions"
          hint="No browser sessions in this range. Browsers are read from the visits the web tag records; mobile apps have none."
        />
        <DistCard
          title="Browser versions"
          sub="Major versions, by sessions"
          rows={sessionRows(data.browser_versions)}
          unit="sessions"
          hint="No browser versions in this range."
        />
      </div>

      <div className="row2">
        <DistCard
          title="Operating systems"
          sub="By sessions"
          rows={sessionRows(data.os)}
          unit="sessions"
          hint="No sessions in this range. The operating system is read from each visitor's browser, or from the app's platform for mobile apps that send session ids."
        />
        <DistCard
          title="Operating system versions"
          sub="By sessions"
          rows={sessionRows(data.os_versions)}
          unit="sessions"
          hint="No operating system versions in this range."
        />
      </div>

      <div className="row2">
        <DistCard
          title="Screen resolutions"
          sub="Screen sizes reported by the web tag, by sessions"
          rows={sessionRows(data.resolutions)}
          unit="sessions"
          hint="No screen sizes in this range. The web tag reports one for every session it starts."
        />
        <DistCard
          title="App versions"
          sub="Events received with an app version · every platform"
          rows={eventRows(data.app_versions)}
          unit="events"
          hint={
            <>
              No versioned events in this range. The SDKs send your app's version by themselves, and the web tag does once
              you give it one (
              <a className="link" href={docsUrl('/integrations/web-tag/')} target="_blank" rel="noreferrer">web tag guide</a>).
            </>
          }
        />
      </div>
    </section>
  )
}

// One distribution card — the screen's shared shape.
function DistCard({ title, sub, rows, unit, hint }: {
  title: string
  sub: string
  rows: BarRow[]
  unit: string
  hint: ReactNode
}) {
  return (
    <div className="card">
      <h2>{title}</h2>
      <div className="sub">{sub}</div>
      {rows.length === 0 ? (
        <div style={{ color: 'var(--muted)', fontSize: 13, padding: '24px 0' }}>{hint}</div>
      ) : (
        <BarChart rows={rows} unit={unit} />
      )}
    </div>
  )
}

const PLATFORM_LABELS: Record<string, string> = {
  web: 'Web',
  ios: 'iOS',
  android: 'Android',
  backend: 'Backend',
  other: 'Other',
}

function platformLabel(p: string): string {
  return PLATFORM_LABELS[p] ?? p
}

function deviceLabel(t: string): string {
  return t ? t[0].toUpperCase() + t.slice(1) : t
}
