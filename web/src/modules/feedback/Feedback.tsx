import { useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useApp } from '../../App'
import Loading from '../../components/Loading'
import { UserAvatar } from '../../components/UserName'
import { docsUrl } from '../../components/GettingStarted'
import { fmt, relTime } from '../../format'
import { FbEntry, FbList, FbOption, FbPerson, feedbackApi } from './api'
import './feedback.css'

// Feedback → Requests: what the project's users asked for on its portal,
// ranked by votes, with who asked. Any member marks where a request stands
// right from the list; the request's own page has its voters.

const FILTERS = [
  { key: 'open', label: 'Open' },
  { key: 'closed', label: 'Closed' },
  { key: 'all', label: 'All' },
]
const SORTS = [
  { key: 'votes', label: 'Most votes' },
  { key: 'new', label: 'Newest' },
  { key: 'updated', label: 'Recently changed' },
]

// StatusSelect marks a request's status in place.
export function StatusSelect({ entry, statuses, onChange }: {
  entry: FbEntry
  statuses: FbOption[]
  onChange: (e: FbEntry) => void
}) {
  const [busy, setBusy] = useState(false)
  return (
    <select
      className={`fb-status-select ${entry.status}`}
      value={entry.status}
      disabled={busy}
      aria-label="Status"
      onClick={(e) => e.stopPropagation()}
      onChange={(e) => {
        setBusy(true)
        feedbackApi
          .update(entry.id, { status: e.target.value })
          .then(onChange)
          .catch(() => {})
          .finally(() => setBusy(false))
      }}
    >
      {statuses.map((s) => (
        <option key={s.key} value={s.key}>
          {s.label}
        </option>
      ))}
    </select>
  )
}

// PersonName is a person with their photo, linked to their user page when
// user analytics knows them.
export function PersonName({ p }: { p: FbPerson | null }) {
  const { featureEnabled } = useApp()
  if (!p) return <span style={{ color: 'var(--muted)' }}>Deleted user</span>
  const name = <b>{p.name}</b>
  return (
    <span className="fb-person">
      <UserAvatar name={p.name} picture={p.photo} />
      {p.profile && featureEnabled('users') ? (
        <Link to={`/users/${encodeURIComponent(p.id)}`} onClick={(e) => e.stopPropagation()}>
          {name}
        </Link>
      ) : (
        name
      )}
    </span>
  )
}

export default function Feedback() {
  const navigate = useNavigate()
  const { isAdmin } = useApp()
  const [status, setStatus] = useState('open')
  const [sort, setSort] = useState('votes')
  const [q, setQ] = useState('')
  const [page, setPage] = useState(1)
  const [data, setData] = useState<FbList | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    const t = setTimeout(() => {
      feedbackApi
        .list({ status, sort, q, page })
        .then((d) => {
          setData(d)
          setError('')
        })
        .catch((e: Error) => setError(e.message))
    }, q ? 250 : 0)
    return () => clearTimeout(t)
  }, [status, sort, q, page])

  if (!data) return error ? <div className="banner warn">⚠ {error}</div> : <Loading />

  const s = data.summary
  const head = (
    <div className="page-head">
      <div>
        <h1>Requests</h1>
        <div className="page-sub">What your users ask for on your feedback portal, ranked by their votes.</div>
      </div>
      {data.portal.on && data.portal.url && (
        <div className="fb-head-actions">
          <a className="btn" href={data.portal.url} target="_blank" rel="noreferrer">
            Open the portal ↗
          </a>
        </div>
      )}
    </div>
  )

  // Nothing posted yet: say how the requests get here.
  if (s.total === 0) {
    return (
      <section>
        {head}
        <div className="getting-started">
          <div className="gs-ic" aria-hidden="true">
            <svg width="22" height="22" viewBox="0 0 22 22" fill="none">
              <path d="M3 4.5A2.5 2.5 0 0 1 5.5 2h11A2.5 2.5 0 0 1 19 4.5v8a2.5 2.5 0 0 1-2.5 2.5H9l-4.6 3.7c-.5.4-1.4 0-1.4-.7V4.5Z" fill="currentColor" opacity="0.85" />
            </svg>
          </div>
          <h2>{data.portal.on ? 'Waiting for the first request' : 'Open your feedback portal'}</h2>
          <div className="gs-lead">
            {data.portal.on
              ? 'Your portal is open. Link to it from your app; the requests your users post, and their votes, show up here.'
              : 'Your users sign in to the portal with their account in your app, post what they need and vote on what others asked for.'}
          </div>
          <div className="gs-cols">
            <div>
              <div className="gs-h">What you'll see here</div>
              <ul className="gs-benefits">
                {[
                  'Every request, ranked by the number of people who want it',
                  "Who asks, with what Mixdive knows about them: how active they are and when they were last seen",
                  'Where each request stands, in a few clear statuses your users see too',
                ].map((b) => (
                  <li key={b}>
                    <span className="gs-check" aria-hidden="true">✓</span>
                    {b}
                  </li>
                ))}
              </ul>
            </div>
            <div>
              <div className="gs-h">{data.portal.on ? 'Your portal' : 'Get it running'}</div>
              <div className="gs-ways">
                {data.portal.on ? (
                  <a className="gs-way" href={data.portal.url} target="_blank" rel="noreferrer">
                    <b>Open the portal ↗</b>
                    <span className="mono">{data.portal.url}</span>
                  </a>
                ) : isAdmin ? (
                  <Link className="gs-way" to="/settings/feedback">
                    <b>Settings → Feedback portal</b>
                    <span>Choose its address and connect your app's sign-in.</span>
                  </Link>
                ) : (
                  <div className="gs-way">
                    <b>Ask an admin</b>
                    <span>The portal is opened under Settings → Feedback portal.</span>
                  </div>
                )}
                <a className="gs-way" href={docsUrl('/console/feedback/')} target="_blank" rel="noreferrer">
                  <b>The guide</b>
                  <span>How the portal signs your users in, step by step.</span>
                </a>
              </div>
            </div>
          </div>
        </div>
      </section>
    )
  }

  const replace = (e: FbEntry) =>
    setData((d) => (d ? { ...d, entries: d.entries.map((x) => (x.id === e.id ? { ...x, ...e } : x)) } : d))
  const from = (data.page - 1) * data.page_size
  const to = from + data.entries.length

  return (
    <section>
      {head}
      <div className="tiles">
        <div className="tile">
          <div className="label">Open requests</div>
          <div className="value">{fmt(s.open)}</div>
          <div className="delta">
            {fmt(s.by_status.done ?? 0)} done · {fmt(s.by_status.cancelled ?? 0)} cancelled
          </div>
        </div>
        <div className="tile">
          <div className="label">Votes on open requests</div>
          <div className="value">{fmt(s.open_votes)}</div>
          <div className="delta">{fmt(s.votes)} votes in all</div>
        </div>
        <div className="tile">
          <div className="label">People</div>
          <div className="value">{fmt(s.people)}</div>
          <div className="delta">
            {s.active_people === null ? 'who posted or voted' : `${fmt(s.active_people)} used your product in the last 30 days`}
          </div>
        </div>
        <div className="tile">
          <div className="label">New in 30 days</div>
          <div className="value">{fmt(s.new_30d)}</div>
          <div className="delta">requests posted</div>
        </div>
      </div>

      <div className="filter-row">
        <div className="seg">
          {FILTERS.map((f) => (
            <button
              key={f.key}
              className={status === f.key ? 'on' : ''}
              onClick={() => {
                setStatus(f.key)
                setPage(1)
              }}
            >
              {f.label}
            </button>
          ))}
        </div>
        <div className="seg">
          {SORTS.map((f) => (
            <button
              key={f.key}
              className={sort === f.key ? 'on' : ''}
              onClick={() => {
                setSort(f.key)
                setPage(1)
              }}
            >
              {f.label}
            </button>
          ))}
        </div>
        <input
          className="search fb-search"
          placeholder="Search titles…"
          value={q}
          onChange={(e) => {
            setQ(e.target.value)
            setPage(1)
          }}
        />
      </div>

      <div className="card" style={{ padding: '8px 20px 6px' }}>
        <table>
          <thead>
            <tr>
              <th className="num" style={{ width: 64 }}>Votes</th>
              <th>Request</th>
              <th>Status</th>
              <th>Asked by</th>
              <th>Posted</th>
            </tr>
          </thead>
          <tbody>
            {data.entries.length === 0 && (
              <tr>
                <td colSpan={5} className="empty-row">
                  {q ? 'No request matches this search.' : 'No requests here.'}
                </td>
              </tr>
            )}
            {data.entries.map((e) => (
              <tr key={e.id} className="rowlink" onClick={() => navigate(`/feedback/${encodeURIComponent(e.id)}`)}>
                <td className="num fb-votes">{fmt(e.votes)}</td>
                <td className="fb-title">
                  <b>{e.title}</b>
                  <span className="fb-type">{data.types.find((t) => t.key === e.type)?.label ?? e.type}</span>
                </td>
                <td>
                  <StatusSelect entry={e} statuses={data.statuses} onChange={replace} />
                </td>
                <td>
                  <PersonName p={e.author} />
                </td>
                <td style={{ color: 'var(--ink-2)', whiteSpace: 'nowrap' }}>{relTime(e.created_at)}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {data.matches > data.page_size && (
          <div className="fb-pager">
            <span>
              {fmt(from + 1)}–{fmt(to)} of {fmt(data.matches)}
            </span>
            <span>
              <button className="btn small" disabled={data.page <= 1} onClick={() => setPage((p) => p - 1)}>
                Previous
              </button>
              <button className="btn small" disabled={to >= data.matches} onClick={() => setPage((p) => p + 1)}>
                Next
              </button>
            </span>
          </div>
        )}
      </div>
    </section>
  )
}
