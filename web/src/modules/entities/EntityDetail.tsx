import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, EntityDetailData } from '../../api'
import Loading from '../../components/Loading'
import UserName from '../../components/UserName'
import { cellText, fmt, fmtDayLong, fmtFull, relTime } from '../../format'

function propsPreview(props: Record<string, unknown>): string {
  const entries = Object.entries(props)
  if (entries.length === 0) return ''
  const body = entries
    .map(([k, v]) => `${k}: ${typeof v === 'string' ? `"${v}"` : JSON.stringify(v)}`)
    .join(', ')
  const s = `{ ${body} }`
  return s.length > 64 ? s.slice(0, 64) + '…' : s
}

// Per-entity screen: the merged record, what happened to it, who is
// related to it and how, and the raw occurrences behind the numbers.
export default function EntityDetail() {
  const { modelKey = '', entityId = '' } = useParams()
  const navigate = useNavigate()
  const [data, setData] = useState<EntityDetailData | null>(null)
  const [notFound, setNotFound] = useState(false)

  useEffect(() => {
    api
      .entity(modelKey, entityId)
      .then((d) => {
        setData(d)
        setNotFound(false)
      })
      .catch(() => setNotFound(true))
  }, [modelKey, entityId])

  if (notFound) {
    return (
      <section>
        <div className="crumb">
          <Link to={`/models/${encodeURIComponent(modelKey)}`}>{modelKey}</Link> /{' '}
          <span className="mono">{entityId}</span>
        </div>
        <h1>Record not found</h1>
        <div className="page-sub">Nothing with this ID has been received for this model.</div>
      </section>
    )
  }
  if (!data) return <Loading />

  const e = data.entity
  const dataEntries = Object.entries(e.data)
  const totalEvents = data.by_event.reduce((n, r) => n + r.events, 0)
  // The related-users card already resolved every id on this page.
  const names: Record<string, string> = {}
  for (const u of data.users) names[u.user_id] = u.name || u.username || ''

  return (
    <section>
      <div className="crumb">
        <Link to={`/models/${encodeURIComponent(modelKey)}`}>{data.model.name}</Link> /{' '}
        <span className="mono">{e.id}</span>
      </div>
      <div className="page-head">
        <div>
          <h1 className="mono" style={{ fontSize: 19 }}>{e.id}</h1>
          <div className="page-sub">
            {data.model.name} · first seen {fmtDayLong(e.first_seen)} · last seen {relTime(e.last_seen)}
          </div>
        </div>
      </div>

      <div className="tiles">
        <div className="tile">
          <div className="label">Events on this record</div>
          <div className="value">{fmt(totalEvents)}</div>
          <div className="delta">{data.by_event.length} event type{data.by_event.length === 1 ? '' : 's'}</div>
        </div>
        <div className="tile">
          {/* Distinct people, not rows: one user related in two roles is
              two rows in the table below but still one person. */}
          <div className="label">Related users</div>
          <div className="value">{fmt(new Set(data.users.map((u) => u.user_id)).size)}</div>
          <div className="delta">
            {[...new Set(data.users.map((u) => u.role))].join(' · ') || 'none yet'}
          </div>
        </div>
        {/* Related records: every record linked either way or named by
            the same events, its own widget — the largest models below. */}
        <div className="tile">
          <div className="label">Related records</div>
          <div className="value">{fmt(data.related_total)}</div>
          <div className="delta">
            {data.related_models.length === 0
              ? 'none yet'
              : data.related_models
                  .slice(0, 3)
                  // Name first: display names are usually plural ("Orders").
                  .map((m) => `${m.name} ${fmt(m.records)}`)
                  .join(' · ')}
          </div>
        </div>
        <div className="tile">
          <div className="label">Last activity</div>
          <div className="value" style={{ fontSize: 20 }}>{relTime(e.last_seen)}</div>
          <div className="delta">first seen {fmtDayLong(e.first_seen)}</div>
        </div>
      </div>

      <div className="row2">
        <div>
          <div className="card">
            <h2>Record data</h2>
            <div className="sub">Merged from every source that sent this ID — last write wins per field</div>
            <div className="kv">
              {dataEntries.map(([k, v]) => (
                <span key={`kv-${k}`} style={{ display: 'contents' }}>
                  <span className="k">{k}</span>
                  <span>
                    {typeof v === 'object' && v !== null ? <span className="mono">{cellText(v)}</span> : String(v)}
                  </span>
                </span>
              ))}
              {dataEntries.length === 0 && (
                <>
                  <span className="k">data</span>
                  <span style={{ color: 'var(--muted)' }}>
                    no data sent yet — this record exists because an event referenced it
                  </span>
                </>
              )}
            </div>
          </div>
        </div>
        <div>
          <div className="card" style={{ paddingBottom: 8 }}>
            <h2>What happened</h2>
            <div className="sub">Every event that named this record, including through a reference</div>
            <table>
              <thead>
                <tr>
                  <th>Event</th>
                  <th className="num">Count</th>
                  <th>Last</th>
                </tr>
              </thead>
              <tbody>
                {data.by_event.length === 0 && (
                  <tr>
                    <td colSpan={3} className="empty-row">No events reference this record yet.</td>
                  </tr>
                )}
                {data.by_event.map((r) => (
                  <tr
                    key={r.event_key}
                    className="rowlink"
                    onClick={() => navigate(`/events/${encodeURIComponent(r.event_key)}`)}
                  >
                    <td>{r.name}</td>
                    <td className="num">{fmtFull(r.events)}</td>
                    <td>{relTime(r.last_seen)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="card" style={{ paddingBottom: 8 }}>
            <h2>Related users</h2>
            <div className="sub">The role says why — who acted, and who owns the record</div>
            <table>
              <thead>
                <tr>
                  <th>User</th>
                  <th>Role</th>
                  <th className="num">Events</th>
                </tr>
              </thead>
              <tbody>
                {data.users.length === 0 && (
                  <tr>
                    <td colSpan={3} className="empty-row">No users are related to this record.</td>
                  </tr>
                )}
                {data.users.map((u) => (
                  <tr
                    key={`${u.role}|${u.user_id}`}
                    className="rowlink"
                    onClick={() => navigate(`/users/${encodeURIComponent(u.user_id)}`)}
                  >
                    <td>
                      <UserName id={u.user_id} name={u.name} username={u.username} picture={u.picture} />
                    </td>
                    <td>
                      <span className={`chip mini${u.role === 'actor' ? '' : ' blue'}`}>{u.role}</span>
                    </td>
                    <td className="num">{fmtFull(u.events)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <RelatedRecordsCard data={data} navigate={navigate} />

      <div className="card" style={{ paddingBottom: 8 }}>
        <h2>Recent activity</h2>
        <div className="sub">Raw events referencing this record, within the retention window</div>
        <table>
          <thead>
            <tr>
              <th>Event</th>
              <th>Users</th>
              <th>App</th>
              <th>Properties</th>
              <th>When</th>
            </tr>
          </thead>
          <tbody>
            {data.activity.length === 0 && (
              <tr>
                <td colSpan={5} className="empty-row">No raw events in the retention window.</td>
              </tr>
            )}
            {data.activity.map((a, i) => (
              <tr key={i}>
                <td className="mono">{a.event_key}</td>
                <td style={{ fontSize: 12.5 }}>
                  {a.users.length === 0 ? (
                    <span style={{ color: 'var(--muted)' }}>anonymous</span>
                  ) : (
                    // Who, then why — the role alone would identify nobody.
                    a.users.map((u) => (
                      <span key={`${u.role}|${u.id}`} style={{ whiteSpace: 'nowrap' }}>
                        <a className="link" onClick={() => navigate(`/users/${encodeURIComponent(u.id)}`)}>
                          {names[u.id] || u.id}
                        </a>{' '}
                        <span className="chip mini">{u.role}</span>{' '}
                      </span>
                    ))
                  )}
                </td>
                <td style={{ color: 'var(--ink-2)', fontSize: 12.5 }}>{a.app_name}</td>
                <td
                  className="mono props-cell"
                  style={{ color: 'var(--muted)', fontSize: 12 }}
                  title={propsPreview(a.properties)}
                >
                  {propsPreview(a.properties)}
                </td>
                <td>{relTime(a.timestamp)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  )
}

// Related records: this record's own links, the records linking to it,
// and the records named by the same events — an order's products, a
// product's orders. Links out lead, since they say what the record belongs
// to; then shared events, counted within the retention window.
function RelatedRecordsCard({ data, navigate }: { data: EntityDetailData; navigate: (to: string) => void }) {
  const rows = data.related
  return (
    <div className="card" style={{ paddingBottom: 8 }}>
      <h2>Related records</h2>
      <div className="sub">
        Records this one links to or is linked from, and records named by the same events
        {data.related_total > rows.length
          ? ` · the ${rows.length} most related of ${fmtFull(data.related_total)}`
          : ''}
      </div>
      <table>
        <thead>
          <tr>
            <th>Record</th>
            <th>Model</th>
            <th>Relation</th>
            <th className="num">Shared events</th>
            <th>Last seen</th>
          </tr>
        </thead>
        <tbody>
          {rows.length === 0 && (
            <tr>
              <td colSpan={5} className="empty-row">
                No related records yet. Records relate when one event names both, or when a record names another in
                its models list.
              </td>
            </tr>
          )}
          {rows.map((r) => (
            <tr
              key={`${r.model}|${r.id}`}
              className="rowlink"
              onClick={() => navigate(`/models/${encodeURIComponent(r.model)}/entities/${encodeURIComponent(r.id)}`)}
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
              <td>{r.model_name}</td>
              <td style={{ whiteSpace: 'nowrap' }}>
                {r.links_to && <span className="chip mini blue">links to</span>}{' '}
                {r.linked_from && <span className="chip mini blue">linked from</span>}{' '}
                {r.events > 0 && <span className="chip mini">shared events</span>}
              </td>
              <td className="num">{r.events > 0 ? fmtFull(r.events) : '—'}</td>
              <td style={{ color: 'var(--ink-2)' }}>{r.last_seen ? relTime(r.last_seen) : '—'}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
