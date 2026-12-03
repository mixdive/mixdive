import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, UserDetailData } from '../../api'
import Loading from '../../components/Loading'
import { UserAvatar } from '../../components/UserName'
import { fmtDayLong, fmtFull, photoUrl, propsPreview, relTime } from '../../format'
import { useApp } from '../../App'

// User detail with the deliberately tucked-away deletion flow: collapsed
// Advanced area, type-the-id confirmation.
export default function UserDetail() {
  const { userId = '' } = useParams()
  const navigate = useNavigate()
  const { isAdmin } = useApp()
  const [data, setData] = useState<UserDetailData | null>(null)
  const [notFound, setNotFound] = useState(false)
  const [eventFilter, setEventFilter] = useState('')
  const [tab, setTab] = useState<'overview' | 'activity' | 'records'>('overview')
  const [confirm, setConfirm] = useState('')
  const [deleteBusy, setDeleteBusy] = useState(false)

  useEffect(() => {
    api
      .user(userId, eventFilter || undefined)
      .then((d) => {
        setData(d)
        setNotFound(false)
      })
      .catch(() => setNotFound(true))
  }, [userId, eventFilter])

  if (notFound) {
    return (
      <section>
        <div className="crumb">
          <Link to="/users">Users</Link> / <span className="mono">{userId}</span>
        </div>
        <h1>User not found</h1>
        <div className="page-sub">This user does not exist — or has been permanently deleted.</div>
      </section>
    )
  }
  if (!data) return <Loading />

  const u = data.user
  const title = u.name || u.username || u.id
  const customEntries = Object.entries(u.custom)

  const doDelete = () => {
    setDeleteBusy(true)
    api
      .deleteUser(u.id, confirm)
      .then(() => navigate('/users'))
      .catch(() => setDeleteBusy(false))
  }

  return (
    <section>
      <div className="crumb">
        <Link to="/users">Users</Link> / <span className="mono">{u.id}</span>
      </div>
      <div className="page-head">
        <div>
          <h1>
            <UserAvatar name={u.name} username={u.username} picture={u.picture} large />
            {title}
          </h1>
          <div className="page-sub">
            <span className="mono">{u.id}</span> · first seen {fmtDayLong(u.first_seen)} · last seen {relTime(u.last_seen)}
          </div>
        </div>
      </div>

      {/* Tabs: the overview leads with the user's most valuable numbers;
          the raw activity and the related records each get their own view. */}
      <div className="filter-row">
        <div className="seg">
          <button className={tab === 'overview' ? 'on' : ''} onClick={() => setTab('overview')}>
            Overview
          </button>
          <button className={tab === 'activity' ? 'on' : ''} onClick={() => setTab('activity')}>
            Recent activity
          </button>
          <button className={tab === 'records' ? 'on' : ''} onClick={() => setTab('records')}>
            Related records ({fmtFull(data.records_total)})
          </button>
        </div>
      </div>

      {tab === 'overview' && (
      <>
      <div className="row2">
        <div>
          <div className="card">
            <h2>User data</h2>
            <div className="sub">Predefined fields plus custom data sent by your apps</div>
            <div className="kv">
              {u.name && (<><span className="k">name</span><span>{u.name}</span></>)}
              {u.username && (<><span className="k">username</span><span>{u.username}</span></>)}
              {u.email && (<><span className="k">email</span><span>{u.email}</span></>)}
              {/* Extended predefined fields. The picture is drawn
                  beside the name in the header; here it is the URL itself,
                  linked only when it is an http(s) address. */}
              {u.organization && (<><span className="k">organization</span><span>{u.organization}</span></>)}
              {u.phone && (<><span className="k">phone</span><span>{u.phone}</span></>)}
              {u.gender && (<><span className="k">gender</span><span>{u.gender}</span></>)}
              {u.birth_year > 0 && (<><span className="k">birth year</span><span>{u.birth_year}</span></>)}
              {u.picture && (
                <>
                  <span className="k">picture</span>
                  <span>
                    {photoUrl(u.picture) ? (
                      <a className="link" href={photoUrl(u.picture)} target="_blank" rel="noreferrer noopener">{u.picture}</a>
                    ) : (
                      <span className="mono">{u.picture}</span>
                    )}
                  </span>
                </>
              )}
              {customEntries.map(([k, v]) => (
                <span key={`kv-${k}`} style={{ display: 'contents' }}>
                  <span className="k">{k}</span>
                  <span>{typeof v === 'object' && v !== null ? <span className="mono">{JSON.stringify(v)}</span> : String(v)}</span>
                </span>
              ))}
              {!u.name && !u.username && !u.email && !u.organization && !u.phone &&
                !u.gender && !(u.birth_year > 0) && !u.picture && customEntries.length === 0 && (
                <>
                  <span className="k">profile</span>
                  <span style={{ color: 'var(--muted)' }}>no user data sent yet</span>
                </>
              )}
            </div>
            {isAdmin && (
              <details className="advanced">
                <summary>Advanced</summary>
                <div className="adv-body">
                  <div style={{ fontSize: 12.5, color: 'var(--ink-2)', marginBottom: 10 }}>
                    Permanently delete this user: profile, raw events and per-user aggregates. Anonymous totals remain.
                    This cannot be undone.
                  </div>
                  <div className="field" style={{ marginBottom: 10 }}>
                    <label>Type the user ID to confirm</label>
                    <input type="text" className="mono" placeholder={u.id} value={confirm} onChange={(e) => setConfirm(e.target.value)} />
                  </div>
                  <button className="btn danger small" disabled={confirm !== u.id || deleteBusy} onClick={doDelete}>
                    Delete this user and all their data
                  </button>
                </div>
              </details>
            )}
          </div>
        </div>
        <div>
          <div className="card" style={{ paddingBottom: 8 }}>
            <h2>Event usage</h2>
            <div className="sub">
              Lifetime counts for this user — click an event to see their occurrences. The role says why they are
              attached: <b>actor</b> did it, anything else was done to them.
            </div>
            <table>
              <thead>
                <tr>
                  <th>Event</th>
                  <th>Role</th>
                  <th className="num">Events</th>
                  <th>Last used</th>
                </tr>
              </thead>
              <tbody>
                {data.usage.length === 0 && (
                  <tr>
                    <td colSpan={4} className="empty-row">No events from this user yet.</td>
                  </tr>
                )}
                {data.usage.map((r) => (
                  <tr
                    key={`${r.event_key}|${r.role}`}
                    className="rowlink"
                    style={eventFilter === r.event_key ? { background: '#eef4fc' } : undefined}
                    // "Click an event to see their occurrences" — the
                    // occurrences live on the Recent activity tab.
                    onClick={() => {
                      setEventFilter(r.event_key)
                      setTab('activity')
                    }}
                  >
                    <td>{r.name}</td>
                    <td>
                      <span className={`chip mini${r.role === 'actor' ? '' : ' blue'}`}>{r.role}</span>
                    </td>
                    <td className="num">{fmtFull(r.events)}</td>
                    <td>{relTime(r.last_used)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      </div>
      </>
      )}

      {/* The raw activity, on its own tab; clicking an Event-usage row lands
          here filtered to that event. */}
      {tab === 'activity' && (
      <div className="card" style={{ paddingBottom: 8 }}>
        <h2>Recent activity</h2>
        <div className="sub">
          {eventFilter ? (
            <>
              Showing <span className="mono">{eventFilter}</span> only —{' '}
              <a className="link" onClick={() => setEventFilter('')}>show all</a>
            </>
          ) : (
            'Raw events within the retention window'
          )}
        </div>
        <table>
          <thead>
            <tr>
              <th>Event</th>
              <th>App</th>
              <th>Properties</th>
              <th>When</th>
            </tr>
          </thead>
          <tbody>
            {data.activity.length === 0 && (
              <tr>
                <td colSpan={4} className="empty-row">
                  {eventFilter ? 'No raw events for this filter in the retention window.' : 'No raw events in the retention window.'}
                </td>
              </tr>
            )}
            {data.activity.map((a, i) => (
              <tr key={i}>
                <td className="mono">{a.event_key}</td>
                <td style={{ color: 'var(--ink-2)', fontSize: 12.5 }}>{a.app_name}</td>
                <td className="mono props-cell" style={{ color: 'var(--muted)', fontSize: 12 }} title={propsPreview(a.properties)}>
                  {propsPreview(a.properties)}
                </td>
                <td>{relTime(a.timestamp)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      )}

      {/* Records this user is related to — named on the record, or touched
          by the user's own events, one row per record and role. Its own
          tab. */}
      {tab === 'records' && (
        <div className="card" style={{ paddingBottom: 8 }}>
          <h2>Related records</h2>
          <div className="sub">
            Records that name this user, and records their events touched · events are this user's own, in that role,
            within the retention window
            {data.records_total > data.records.length
              ? ` · the ${data.records.length} most active of ${fmtFull(data.records_total)}`
              : ''}
          </div>
          <table>
            <thead>
              <tr>
                <th>Record</th>
                <th>Model</th>
                <th>Role</th>
                <th className="num">Events</th>
                <th>Last seen</th>
              </tr>
            </thead>
            <tbody>
              {data.records.length === 0 && (
                <tr>
                  <td colSpan={5} className="empty-row">No records name this user or appear in their events.</td>
                </tr>
              )}
              {data.records.map((r) => (
                <tr
                  key={`${r.model}|${r.id}|${r.role}`}
                  className="rowlink"
                  onClick={() =>
                    navigate(`/models/${encodeURIComponent(r.model)}/entities/${encodeURIComponent(r.id)}`)
                  }
                >
                  <td>
                    {r.label ? (
                      <>
                        <b>{r.label}</b>{' '}
                        <span className="mono" style={{ color: 'var(--muted)', fontSize: 11.5 }}>{r.id}</span>
                      </>
                    ) : (
                      <span className="mono">{r.id}</span>
                    )}
                  </td>
                  <td>{r.model_name}</td>
                  <td>
                    <span
                      className={`chip mini${r.role === 'actor' ? '' : ' blue'}`}
                      title={r.named ? 'The record names this user' : 'From this user\'s events'}
                    >
                      {r.role}
                    </span>
                  </td>
                  <td className="num">{r.events > 0 ? fmtFull(r.events) : '—'}</td>
                  <td style={{ color: 'var(--ink-2)' }}>{r.last_seen ? relTime(r.last_seen) : '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
