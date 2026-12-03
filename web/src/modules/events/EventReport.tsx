import { FormEvent, useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, ModelRow, PropertyRow, ReportData, ReportLogRow } from '../../api'
import BarChart from '../../components/BarChart'
import GettingStarted from '../../components/GettingStarted'
import LineChart from '../../components/LineChart'
import Loading from '../../components/Loading'
import Modal from '../../components/Modal'
import RangeSeg from '../../components/RangeSeg'
import UserName from '../../components/UserName'
import { cellText, deltaPct, fmt, fmtDate, fmtDateTime, fmtDuration, fmtRate, fmtSum, parseDay, platformName, propsPreview } from '../../format'
import { useApp } from '../../App'

// A per-event duration average. fmtDuration's "—" guard below 1 s is
// for averages of nothing; a quick event's real average still
// deserves a number — and must never read as zero (the fmtRate rule).
function fmtAvgDuration(secs: number): string {
  if (secs >= 1) return fmtDuration(secs)
  return secs < 0.05 ? '<0.1s' : `${secs.toFixed(1)}s`
}

// Auto-generated event report at a stable URL, with the admin edit modal.
// A second tab shows this event's own raw log — the newest 100
// occurrences.
export default function EventReport() {
  const { eventKey = '' } = useParams()
  const navigate = useNavigate()
  const { isAdmin, refreshFavorites, featureEnabled } = useApp()
  // With user analytics disabled nothing tracks
  // individuals, so every user-derived widget — unique users, the used-by
  // share, per-user rates, top users — leaves the report instead of
  // rendering misleading zeros.
  const usersOn = featureEnabled('users')
  const [tab, setTab] = useState<'overview' | 'log'>('overview')
  const [days, setDays] = useState(30)
  const [data, setData] = useState<ReportData | null>(null)
  const [log, setLog] = useState<ReportLogRow[] | null>(null)
  const [notFound, setNotFound] = useState(false)
  const [editing, setEditing] = useState(false)

  const load = () => {
    api
      .report(eventKey, days)
      .then((d) => {
        setData(d)
        setNotFound(false)
      })
      .catch(() => setNotFound(true))
  }
  useEffect(load, [eventKey, days])
  // Landing is always the overview; a sidebar hop to another event must not
  // keep showing the previous event's log.
  useEffect(() => {
    setTab('overview')
    setLog(null)
  }, [eventKey])
  // Refetched on every switch to the tab, so it's always the current tail.
  useEffect(() => {
    if (tab !== 'log') return
    api.eventLog(eventKey).then((r) => setLog(r.log)).catch(() => {})
  }, [tab, eventKey])

  if (notFound) {
    return (
      <section>
        <div className="crumb">
          <Link to="/events">Events</Link> / {eventKey}
        </div>
        <h1>Event not found</h1>
        <div className="page-sub">No event with this key has been received yet.</div>
      </section>
    )
  }
  if (!data) return <Loading />

  // Getting started: registered — a
  // seeded built-in, or hidden/renamed after cleanup — but no occurrence
  // has ever arrived (platforms only accrue on occurrences). The hero
  // replaces the report body; the head keeps its favorite/edit buttons so
  // the event can still be named before its first occurrence.
  if (data.event.platforms.length === 0) {
    return (
      <section>
        <div className="crumb">
          <Link to="/events">Events</Link> / <span>{data.event.key}</span>
        </div>
        <div className="page-head">
          <div>
            <h1>
              {data.event.name} {data.event.hidden && <span className="chip">hidden</span>}
            </h1>
            <div className="page-sub">Auto-generated report · waiting for its first occurrence</div>
          </div>
          {isAdmin && (
            <button className="btn" onClick={() => setEditing(true)}>
              ✎ Edit event
            </button>
          )}
        </div>
        <GettingStarted
          title="This event hasn't arrived yet"
          lead="It's registered and waiting. Send its first occurrence and the full report lights up here."
          benefits={["Totals, daily trend and your top users for this event", "Breakdowns by any property you send, added with one click", "Sums, durations and counts whenever the event carries them"]}
          docs="/concepts/events/"
        />
        {editing && <EditEventModal data={data} onClose={() => setEditing(false)} onSaved={load} />}
      </section>
    )
  }

  const t = data.tiles
  const topRecords = featureEnabled('entities') ? data.top_records : []
  const pct = deltaPct(t.events, t.events_prev)
  const upct = deltaPct(t.unique_users, t.unique_users_prev)
  // Daily average over the selected range, zero days included — on the
  // built-in sign_up report this tile is the average daily sign-ups, with the
  // range's peak day for context.
  const peak = data.series.reduce((best, pt) => (pt.v > best.v ? pt : best), { date: '', v: 0 })
  const perUser = t.unique_users > 0 ? (t.events / t.unique_users).toFixed(1) : '—'
  // Used-by share: this event's users over everyone active in the range.
  // One decimal below 10% so small shares don't round to a misleading 0%.
  const share = t.all_active_users > 0 ? (t.unique_users / t.all_active_users) * 100 : null
  const shareTxt = share === null ? '—' : share >= 10 ? `${Math.round(share)}%` : `${share.toFixed(1)}%`

  return (
    <section>
      <div className="crumb">
        <Link to="/events">Events</Link> / <span>{data.event.key}</span>
      </div>
      <div className="page-head">
        <div>
          <h1>
            {data.event.name} {data.event.hidden && <span className="chip">hidden</span>}
          </h1>
          <div className="page-sub">Auto-generated report · updated a moment ago (new data can take ~1 min)</div>
        </div>
        <div style={{ display: 'flex', gap: 8 }}>
          <button
            className="btn"
            title={data.event.favorite ? 'Remove from the sidebar' : 'Pin this report to the sidebar'}
            onClick={() =>
              api.favoriteEvent(eventKey, !data.event.favorite).then(() => {
                load()
                refreshFavorites()
              })
            }
          >
            {data.event.favorite ? '★ Favorited' : '☆ Favorite'}
          </button>
          {isAdmin && (
            <button className="btn" onClick={() => setEditing(true)}>
              ✎ Edit event
            </button>
          )}
        </div>
      </div>
      {/* Tabs: the report and this event's own raw log. Their own row
          above everything else, like the user and model screens; the range
          row follows on Overview only — the range does not apply to the
          log, it is the unfiltered tail. */}
      <div className="filter-row">
        <div className="seg">
          <button className={tab === 'overview' ? 'on' : ''} onClick={() => setTab('overview')}>Overview</button>
          <button className={tab === 'log' ? 'on' : ''} onClick={() => setTab('log')}>Log</button>
        </div>
      </div>

      {tab === 'log' && <EventLogCard log={log} />}

      {tab === 'overview' && (
      <>
      <div className="filter-row">
        <RangeSeg days={days} onChange={setDays} />
      </div>
      <div className="tiles" style={{ gridTemplateColumns: 'repeat(5, 1fr)' }}>
        <div className="tile">
          <div className="label">Total events</div>
          <div className="value">{fmt(t.events)}</div>
          {pct === null ? (
            <div className="delta">— vs previous {days} days</div>
          ) : (
            <div className={`delta ${pct >= 0 ? 'up' : 'down'}`}>
              {pct >= 0 ? '↑' : '↓'} {Math.abs(pct).toFixed(1)}% vs previous {days} days
            </div>
          )}
        </div>
        <div className="tile">
          <div className="label">Avg per day</div>
          <div className="value">{fmtRate(t.events / days)}</div>
          <div className="delta">
            {peak.v > 0 ? `peak ${fmt(peak.v)} on ${fmtDate(parseDay(peak.date))}` : 'no events in this range'}
          </div>
        </div>
        {usersOn && (
        <>
        <div className="tile">
          <div className="label">Unique users</div>
          <div className="value">{fmt(t.unique_users)}</div>
          {upct === null ? (
            <div className="delta">— vs previous</div>
          ) : (
            <div className={`delta ${upct >= 0 ? 'up' : 'down'}`}>
              {upct >= 0 ? '↑' : '↓'} {Math.abs(upct).toFixed(1)}% vs previous
            </div>
          )}
        </div>
        <div className="tile">
          <div className="label">Used by</div>
          <div className="value">{shareTxt}</div>
          <div className="delta">
            {share === null
              ? 'no active users in this range'
              : `${fmt(t.unique_users)} of ${fmt(t.all_active_users)} active users`}
          </div>
        </div>
        <div className="tile">
          <div className="label">Events per user</div>
          <div className="value">{perUser}</div>
          <div className="delta">
            {t.median > 0 ? `median ${Math.round(t.median)} · p90 ${Math.round(t.p90)}` : ' '}
          </div>
        </div>
        </>
        )}
      </div>

      {/* Measure tiles: a second row, same tile width as the first,
          rendered only when the range actually carried a sum or duration —
          absence renders nothing, never zeros. */}
      {(t.sum !== 0 || t.duration > 0) && (
        <div className="tiles" style={{ gridTemplateColumns: 'repeat(5, 1fr)' }}>
          {t.sum !== 0 && (
            <div className="tile">
              <div className="label">Total sum</div>
              <div className="value">{fmtSum(t.sum)}</div>
              <div className="delta">{t.events > 0 ? `≈ ${fmtSum(t.sum / t.events)} per event` : ' '}</div>
            </div>
          )}
          {t.duration > 0 && (
            <div className="tile">
              <div className="label">Total duration</div>
              <div className="value">{fmtDuration(t.duration)}</div>
              <div className="delta">{t.events > 0 ? `≈ ${fmtAvgDuration(t.duration / t.events)} per event` : ' '}</div>
            </div>
          )}
        </div>
      )}

      <div className="card">
        <h2>Usage over time</h2>
        <div className="sub">Events per day · last {days} days · all apps</div>
        <LineChart data={data.series} />
      </div>

      {/* Top users is a user-analytics surface. */}
      {usersOn && <TopUsersCard data={data} navigate={navigate} />}

      {/* Top records — one card per data model the range's events
          referenced, a data-models surface gone while that module is off —
          then one card per property flagged "report" in the edit modal
          (value breakdowns). One grid, two cards per row, so
          a lone card never leaves half a row empty. */}
      {(topRecords.length > 0 || data.breakdowns.length > 0) && (
        <div className="row2">
          {topRecords.map((m) => (
            <TopRecordsCard key={`top-${m.model}`} card={m} navigate={navigate} />
          ))}
          {data.breakdowns.map((b) => (
            <div className="card" key={b.key}>
              <h2>By {b.key}</h2>
              <div className="sub">Value breakdown over the range's events · top {b.values.length || '—'} values</div>
              {b.values.length === 0 ? (
                <div className="sub" style={{ paddingBottom: 8 }}>No occurrence carried this property in the range.</div>
              ) : (
                <BarChart rows={b.values.map((v) => ({ label: cellText(v.value), v: v.count }))} />
              )}
            </div>
          ))}
        </div>
      )}
      </>
      )}

      {editing && <EditEventModal data={data} onClose={() => setEditing(false)} onSaved={load} />}
    </section>
  )
}

// One "Top <model>" card: the records this event named most in the
// range, count-weighted, each linking to its record screen.
function TopRecordsCard({ card, navigate }: { card: ReportData['top_records'][number]; navigate: (to: string) => void }) {
  return (
    <div className="card" style={{ paddingBottom: 8 }}>
      <h2>Top {card.name}</h2>
      <div className="sub">
        Most named by this event in the range · {fmt(card.records)} record{card.records === 1 ? '' : 's'} in{' '}
        {fmt(card.events)} events
      </div>
      <table>
        <thead>
          <tr>
            <th>Record</th>
            <th className="num">Events</th>
          </tr>
        </thead>
        <tbody>
          {card.top.map((r) => (
            <tr
              key={r.id}
              className="rowlink"
              onClick={() => navigate(`/models/${encodeURIComponent(card.model)}/entities/${encodeURIComponent(r.id)}`)}
            >
              <td>
                {r.label ? (
                  <>
                    <b>{r.label}</b> <span className="mono" style={{ color: 'var(--muted)', fontSize: 11.5 }}>{r.id}</span>
                  </>
                ) : (
                  <span className="mono">{r.id}</span>
                )}
              </td>
              <td className="num">{fmt(r.events)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

// The Log tab: this event's newest raw occurrences — the per-event
// slice of the events screen's firehose, so no event column.
function EventLogCard({ log }: { log: ReportLogRow[] | null }) {
  return (
    <div className="card" style={{ paddingBottom: 8 }}>
      <h2>Latest events</h2>
      <div className="sub">
        The last {log?.length || 100} raw events with this key · retention window applies · new data can take ~1 min
      </div>
      <table>
        <thead>
          <tr>
            <th>When</th>
            <th>User</th>
            <th>App</th>
            <th>Properties</th>
          </tr>
        </thead>
        <tbody>
          {log === null && (
            <tr>
              <td colSpan={4} className="empty-row loading">Loading events…</td>
            </tr>
          )}
          {log?.length === 0 && (
            <tr>
              <td colSpan={4} className="empty-row">No raw events in the retention window.</td>
            </tr>
          )}
          {(log ?? []).map((r, i) => (
            <tr key={i}>
              <td style={{ whiteSpace: 'nowrap' }}>{fmtDateTime(r.timestamp)}</td>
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

// Top-users table, full width.
function TopUsersCard({ data, navigate }: { data: ReportData; navigate: (to: string) => void }) {
  return (
    <div className="card" style={{ paddingBottom: 8 }}>
      <h2>Top users</h2>
      <div className="sub">Most events in the selected range</div>
      <table>
        <thead>
          <tr>
            <th>User</th>
            <th className="num">Events</th>
          </tr>
        </thead>
        <tbody>
          {data.top_users.length === 0 && (
            <tr>
              <td colSpan={2} className="empty-row">No identified users in this range.</td>
            </tr>
          )}
          {data.top_users.map((u) => (
            <tr key={u.user_id} className="rowlink" onClick={() => navigate(`/users/${encodeURIComponent(u.user_id)}`)}>
              <td>
                <UserName id={u.user_id} name={u.name} username={u.username} picture={u.picture} />
              </td>
              <td className="num">{fmt(u.events)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

// Edit-event modal.
function EditEventModal({ data, onClose, onSaved }: { data: ReportData; onClose: () => void; onSaved: () => void }) {
  const [name, setName] = useState(data.event.name)
  const [description, setDescription] = useState(data.event.description)
  const [hidden, setHidden] = useState(data.event.hidden)
  const [busy, setBusy] = useState(false)

  const save = (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    api
      .updateEvent(data.event.key, {
        display_name: name,
        description,
        hidden,
      })
      .then(() => {
        onSaved()
        onClose()
      })
      .finally(() => setBusy(false))
  }

  return (
    <Modal
      title="Edit event"
      sub="Events are created automatically when clients send them. Here you give them meaning."
      onClose={onClose}
      foot={
        <>
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn primary" onClick={save} disabled={busy}>Save</button>
        </>
      }
    >
      <div className="field">
        <label>
          Key <span style={{ fontWeight: 400, color: 'var(--muted)' }}>(unique, immutable — as sent by clients)</span>
        </label>
        <input type="text" className="mono" value={data.event.key} disabled style={{ background: 'var(--page)', color: 'var(--muted)' }} />
      </div>
      <div className="field">
        <label>Display name</label>
        <input type="text" value={name} onChange={(e) => setName(e.target.value)} />
      </div>
      <div className="field">
        <label>Description</label>
        <textarea rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
      </div>
      <div className="field">
        <label className="check">
          <input type="checkbox" checked={hidden} onChange={(e) => setHidden(e.target.checked)} style={{ marginTop: 3 }} />
          <span>
            <b>Hidden</b>
            <br />
            <span style={{ fontSize: 12, color: 'var(--muted)' }}>
              Hide from default lists (for junk or typo'd keys). Data is kept.
            </span>
          </span>
        </label>
      </div>
      <PropertiesField
        scopeKey={data.event.key}
        note="Every property this event's occurrences ever carried. Report gives a value-breakdown card on this report."
      />
    </Modal>
  )
}

// PropertiesField lists the collected property keys of one event inside its
// edit modal, with an instant-saving Report toggle and, while data models
// is on, a "links to" model picker: the property's value becomes a record
// id of that model, and new events relate to the record. A key that reads
// like a model's id gets that model offered — one click, never applied by
// itself. Both controls PATCH immediately —
// they are per-key settings, not part of the modal's Save.
export function PropertiesField({ scopeKey, note }: { scopeKey: string; note: string }) {
  const { featureEnabled } = useApp()
  const linksOn = featureEnabled('entities')
  const [props, setProps] = useState<PropertyRow[] | null>(null)
  const [models, setModels] = useState<ModelRow[]>([])
  const [error, setError] = useState('')
  const reload = () =>
    api
      .eventProperties(scopeKey)
      .then((r) => setProps(r.properties))
      .catch(() => setProps([]))
  useEffect(() => {
    reload()
  }, [scopeKey])
  useEffect(() => {
    if (!linksOn) return
    api
      .models()
      .then((r) => setModels(r.models.filter((m) => !m.builtin)))
      .catch(() => setModels([]))
  }, [linksOn])

  const save = (key: string, body: { report?: boolean; ref_model?: string }) => {
    // Optimistic: apply locally, PATCH behind it; reload on failure.
    setError('')
    setProps((cur) =>
      (cur ?? []).map((p) => (p.key === key ? { ...p, ...body, suggested_model: body.ref_model ? '' : p.suggested_model } : p)),
    )
    api.updateEventProperty(scopeKey, key, body).catch((e: Error) => {
      setError(e.message)
      reload()
    })
  }
  const modelName = (key: string) => models.find((m) => m.key === key)?.name || key

  if (props === null) return null
  return (
    <div className="field">
      <label>Collected properties</label>
      <div style={{ fontSize: 12, color: 'var(--muted)', marginBottom: 6 }}>
        {note}
        {linksOn &&
          ' Links to makes the value a record ID of that data model: new events relate to that record within a minute (earlier events stay as they are).'}
      </div>
      {props.length === 0 && (
        <div style={{ fontSize: 13, color: 'var(--muted)' }}>Nothing collected yet.</div>
      )}
      {props.map((p) => (
        <div key={p.key} style={{ padding: '4px 0' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 14 }}>
            <span className="mono" style={{ flex: 1, fontSize: 13 }}>{p.key}</span>
            {linksOn && (
              <select
                className="prop-link"
                value={p.ref_model}
                title="Treat this property's value as the ID of a record"
                onChange={(e) => save(p.key, { ref_model: e.target.value })}
              >
                <option value="">Links to nothing</option>
                {p.ref_model && !models.some((m) => m.key === p.ref_model) && (
                  <option value={p.ref_model}>Links to {p.ref_model}</option>
                )}
                {models.map((m) => (
                  <option key={m.key} value={m.key}>
                    Links to {m.name}
                  </option>
                ))}
              </select>
            )}
            <label className="check" style={{ display: 'flex', alignItems: 'center', gap: 5, fontSize: 12.5 }}>
              <input type="checkbox" checked={p.report} onChange={(e) => save(p.key, { report: e.target.checked })} />
              <span>Report</span>
            </label>
          </div>
          {linksOn && !p.ref_model && p.suggested_model && (
            <div className="prop-suggest">
              Looks like the ID of a {modelName(p.suggested_model)} record.{' '}
              <a className="link" onClick={() => save(p.key, { ref_model: p.suggested_model })}>
                Link it
              </a>
            </div>
          )}
        </div>
      ))}
      {error && <div className="hint" style={{ color: 'var(--critical)' }}>{error}</div>}
    </div>
  )
}
