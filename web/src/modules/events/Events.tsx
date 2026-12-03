import { useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api, EventLogRow, EventRow, EventsTiles } from '../../api'
import Delta from '../../components/Delta'
import GettingStarted from '../../components/GettingStarted'
import RangeSeg from '../../components/RangeSeg'
import UserName from '../../components/UserName'
import { fmt, fmtDateTime, fmtRate, platformName, propsPreview, relTime } from '../../format'

// Events list: an overview tile row over the current filter + range, then
// the auto-registered events with All / Hidden filters. A second tab shows
// the raw log — the latest occurrences
// across every event.
export default function Events() {
  const navigate = useNavigate()
  const [tab, setTab] = useState<'events' | 'log'>('events')
  const [kind, setKind] = useState<'all' | 'hidden'>('all')
  const [days, setDays] = useState(30)
  // Null while the first fetch is in flight — a loading list must never
  // render as "no data".
  const [events, setEvents] = useState<EventRow[] | null>(null)
  const [tiles, setTiles] = useState<EventsTiles | null>(null)
  const [log, setLog] = useState<EventLogRow[] | null>(null)

  useEffect(() => {
    api
      .events(days, kind)
      .then((r) => {
        setEvents(r.events)
        setTiles(r.tiles)
      })
      .catch(() => {})
  }, [days, kind])
  // Refetched on every switch to the tab, so it's always the current tail.
  useEffect(() => {
    if (tab !== 'log') return
    api.eventsLog().then((r) => setLog(r.log)).catch(() => {})
  }, [tab])

  // Getting started: while no event —
  // the seeded built-ins included — has ever been received (platforms only
  // accrue on occurrences), the hero replaces the whole screen: no tabs,
  // filters, tiles or table faking an empty report.
  if (events !== null && kind === 'all' && events.every((e) => e.platforms.length === 0)) {
    return (
      <section>
        <div className="page-head">
          <div>
            <h1>Events</h1>
            <div className="page-sub">
              Events appear here automatically the first time a client sends them.
            </div>
          </div>
        </div>
        <GettingStarted
          title="Waiting for your first event"
          lead="Send one event from your app and its report appears right here — nothing to define first, no schema to keep in sync."
          benefits={["A report for every event: totals, daily trend and your top users", "Breakdowns by any property you send, added with one click", "Sums, durations and counts whenever your events carry them"]}
          docs="/concepts/events/"
        />
      </section>
    )
  }

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>Events</h1>
          <div className="page-sub">
            Events appear here automatically the first time a client sends them. Edit one to name and describe it.
          </div>
        </div>
      </div>
      {/* Tabs: the registered-events list and the raw log. Their own row
          above everything else, like the user and model screens; the
          filters follow on the Events tab only. */}
      <div className="filter-row">
        <div className="seg">
          <button className={tab === 'events' ? 'on' : ''} onClick={() => setTab('events')}>Events</button>
          <button className={tab === 'log' ? 'on' : ''} onClick={() => setTab('log')}>Log</button>
        </div>
      </div>
      {tab === 'events' && (
        <div className="filter-row">
          <div className="seg">
            {(['all', 'hidden'] as const).map((k) => (
              <button key={k} className={kind === k ? 'on' : ''} onClick={() => setKind(k)}>
                {k === 'all' ? 'All' : 'Hidden'}
              </button>
            ))}
          </div>
          <RangeSeg days={days} onChange={setDays} />
        </div>
      )}

      {tab === 'log' && <EventsLogCard log={log} />}

      {/* Overview over the current filter + range. */}
      {tab === 'events' && tiles && (
        <div className="tiles">
          <div className="tile">
            <div className="label">Total events</div>
            <div className="value">{fmt(tiles.events)}</div>
            <Delta cur={tiles.events} prev={tiles.events_prev} days={days} />
          </div>
          <div className="tile">
            <div className="label">Active users</div>
            <div className="value">{fmt(tiles.active_users)}</div>
            <Delta cur={tiles.active_users} prev={tiles.active_users_prev} days={days} />
          </div>
          <div className="tile">
            <div className="label">Events per user</div>
            <div className="value">
              {tiles.active_users > 0 ? (tiles.events / tiles.active_users).toFixed(1) : '—'}
            </div>
            <div className="delta">across this filter</div>
          </div>
          <div className="tile">
            <div className="label">Event types</div>
            <div className="value">{fmt(tiles.tracked)}</div>
            <div className="delta">{kind === 'all' ? 'auto-registered' : `under the ${kind} filter`}</div>
          </div>
        </div>
      )}

      {tab === 'events' && (
      <div className="card" style={{ padding: '8px 20px 6px' }}>
        <table>
          <thead>
            <tr>
              <th>Name</th>
              <th>Platforms</th>
              <th className="num">Events</th>
              <th className="num">Avg/day</th>
              <th className="num">Unique users</th>
              <th>Last event</th>
            </tr>
          </thead>
          <tbody>
            {events === null && (
              <tr>
                <td colSpan={6} className="empty-row loading">Loading events…</td>
              </tr>
            )}
            {events?.length === 0 && (
              <tr>
                <td colSpan={6} className="empty-row">Nothing here.</td>
              </tr>
            )}
            {(events ?? []).map((e) => (
              <tr key={e.key} className="rowlink" onClick={() => navigate(`/events/${encodeURIComponent(e.key)}`)}>
                {/* Two-line cell: display name on top, the wire key as
                    subtext. */}
                <td>
                  <b>{e.name}</b>
                  {e.builtin && <> <span className="chip mini">built-in</span></>}
                  <div className="mono" style={{ fontSize: 11.5, color: 'var(--muted)', marginTop: 2 }}>{e.key}</div>
                </td>
                <td>
                  {e.platforms.map((p) => (
                    <span key={p}>
                      <span className="chip mini">{platformName(p)}</span>{' '}
                    </span>
                  ))}
                </td>
                <td className="num">{fmt(e.events)}</td>
                {/* Daily average over the selected range — same number
                    the report's Avg-per-day tile shows for this range. */}
                <td className="num">{fmtRate(e.events / days)}</td>
                <td className="num">{fmt(e.unique_users)}</td>
                <td style={{ color: 'var(--ink-2)' }}>{relTime(e.last_seen)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      )}
    </section>
  )
}

// The Log tab: the latest raw occurrences across every event, newest
// first — what is arriving right now, without picking an event first.
function EventsLogCard({ log }: { log: EventLogRow[] | null }) {
  return (
    <div className="card" style={{ paddingBottom: 8 }}>
      <h2>Latest events</h2>
      <div className="sub">
        The last {log?.length || 50} raw events across all apps · retention window applies · new data can take ~1 min
      </div>
      <table>
        <thead>
          <tr>
            <th>When</th>
            <th>Event</th>
            <th>User</th>
            <th>App</th>
            <th>Properties</th>
          </tr>
        </thead>
        <tbody>
          {log === null && (
            <tr>
              <td colSpan={5} className="empty-row loading">Loading events…</td>
            </tr>
          )}
          {log?.length === 0 && (
            <tr>
              <td colSpan={5} className="empty-row">No raw events in the retention window.</td>
            </tr>
          )}
          {(log ?? []).map((r, i) => (
            <tr key={i}>
              <td style={{ whiteSpace: 'nowrap' }}>{fmtDateTime(r.timestamp)}</td>
              <td className="mono">{r.event_key}</td>
              <td>
                {r.user_id ? (
                  <Link className="link" to={`/users/${encodeURIComponent(r.user_id)}`}>
                    <UserName id={r.user_id} name={r.user_name} username={r.user_username} picture={r.user_picture} bold={false} />
                  </Link>
                ) : (
                  <span style={{ color: 'var(--muted)' }}>—</span>
                )}
              </td>
              <td style={{ color: 'var(--ink-2)', fontSize: 12.5 }}>
                {r.app_name} <span className="chip mini">{platformName(r.platform)}</span>
              </td>
              <td className="mono props-cell" style={{ color: 'var(--muted)', fontSize: 12 }} title={propsPreview(r.properties)}>
                {propsPreview(r.properties)}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
