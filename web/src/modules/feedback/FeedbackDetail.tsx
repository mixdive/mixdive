import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { useApp } from '../../App'
import Loading from '../../components/Loading'
import { fmt, fmtDayLong, relTime } from '../../format'
import { FbDetail, feedbackApi } from './api'
import { PersonName } from './Feedback'
import './feedback.css'

// SHOWN_VOTERS is how many voters the page lists before "Show all".
const SHOWN_VOTERS = 20

// One request: what its author wrote, where it stands, and who voted for
// it — each voter with when they were last seen in the product, so the
// team can tell a request the active users want from one nobody uses.
export default function FeedbackDetail() {
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const { isAdmin } = useApp()
  const [data, setData] = useState<FbDetail | null>(null)
  const [notFound, setNotFound] = useState(false)
  const [busy, setBusy] = useState(false)
  const [confirm, setConfirm] = useState(false)
  const [error, setError] = useState('')
  const [allVoters, setAllVoters] = useState(false)

  useEffect(() => {
    feedbackApi
      .get(id)
      .then(setData)
      .catch(() => setNotFound(true))
  }, [id])

  if (notFound) {
    return (
      <section>
        <div className="crumb">
          <Link to="/feedback">Requests</Link>
        </div>
        <h1>Request not found</h1>
        <div className="page-sub">This request does not exist, or it was deleted.</div>
      </section>
    )
  }
  if (!data) return <Loading />

  const change = (body: { status?: string; type?: string }) => {
    setBusy(true)
    setError('')
    feedbackApi
      .update(data.id, body)
      .then((e) => setData((d) => (d ? { ...d, ...e } : d)))
      .catch((e: Error) => setError(e.message))
      .finally(() => setBusy(false))
  }
  const remove = () => {
    setBusy(true)
    feedbackApi
      .remove(data.id)
      .then(() => navigate('/feedback'))
      .catch((e: Error) => {
        setError(e.message)
        setBusy(false)
      })
  }
  const status = data.statuses.find((s) => s.key === data.status)

  return (
    <section>
      <div className="crumb">
        <Link to="/feedback">Requests</Link> / <span>{data.title}</span>
      </div>
      <div className="page-head">
        <div>
          <h1>{data.title}</h1>
          <div className="page-sub">
            {data.types.find((t) => t.key === data.type)?.label ?? data.type} · posted {fmtDayLong(data.created_at.slice(0, 10))}
            {data.imported && ' · brought over from the earlier feedback platform'}
          </div>
        </div>
        {data.portal_url && (
          <a className="btn" href={`${data.portal_url}/requests/${encodeURIComponent(data.id)}`} target="_blank" rel="noreferrer">
            Open on the portal ↗
          </a>
        )}
      </div>
      {error && <div className="banner warn">⚠ {error}</div>}

      <div className="fb-detail">
        <div>
          <div className="card">
            <h2>Asked by</h2>
            <div style={{ marginBottom: 14 }}>
              <PersonName p={data.author} />
              {data.author?.last_seen && (
                <span style={{ color: 'var(--muted)', fontSize: 12.5, marginLeft: 10 }}>
                  last seen in your product {relTime(data.author.last_seen)}
                </span>
              )}
            </div>
            {data.body ? <p className="fb-body">{data.body}</p> : <p className="muted">No details were given.</p>}
          </div>

          <div className="card">
            <h2>Voters</h2>
            <div className="sub">
              {data.votes === 0
                ? 'Nobody has voted yet.'
                : data.voters_with_profile > 0
                  ? `${fmt(data.active_voters)} of the ${fmt(data.voters_with_profile)} voters Mixdive knows used your product in the last ${data.active_days} days.`
                  : 'None of the voters has a user profile in this project yet.'}
            </div>
            {data.voters.length > 0 && (
              <table>
                <thead>
                  <tr>
                    <th>Person</th>
                    <th>Voted</th>
                    <th>Last seen in your product</th>
                  </tr>
                </thead>
                <tbody>
                  {(allVoters ? data.voters : data.voters.slice(0, SHOWN_VOTERS)).map((v) => (
                    <tr key={v.person.id}>
                      <td>
                        <PersonName p={v.person} />
                      </td>
                      <td style={{ color: 'var(--ink-2)' }}>{relTime(v.voted_at)}</td>
                      <td style={{ color: 'var(--ink-2)' }}>{v.person.last_seen ? relTime(v.person.last_seen) : '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
            {!allVoters && data.voters.length > SHOWN_VOTERS && (
              <button className="linkbtn" style={{ marginTop: 8 }} onClick={() => setAllVoters(true)}>
                Show all {fmt(data.voters.length)} voters
              </button>
            )}
            {allVoters && data.votes > data.voters_shown && (
              <div className="hint" style={{ marginTop: 8 }}>
                The {fmt(data.voters_shown)} most recent of {fmt(data.votes)} voters.
              </div>
            )}
          </div>
        </div>

        <div className="card fb-side">
          <div className="label" style={{ fontSize: 12.5, color: 'var(--ink-2)' }}>Votes</div>
          <div className="fb-count">{fmt(data.votes)}</div>
          <div className="field" style={{ marginTop: 14 }}>
            <label htmlFor="fb-status">Status</label>
            <select id="fb-status" value={data.status} disabled={busy} onChange={(e) => change({ status: e.target.value })}>
              {data.statuses.map((s) => (
                <option key={s.key} value={s.key}>
                  {s.label}
                </option>
              ))}
            </select>
            <div className="hint">
              {status?.open === false ? 'Closed. ' : ''}Your users see the status on the portal.
              {data.status_at ? ` Changed ${relTime(data.status_at)}.` : ''}
            </div>
          </div>
          <div className="field">
            <label htmlFor="fb-type">Kind</label>
            <select id="fb-type" value={data.type} disabled={busy} onChange={(e) => change({ type: e.target.value })}>
              {data.types.map((t) => (
                <option key={t.key} value={t.key}>
                  {t.label}
                </option>
              ))}
            </select>
          </div>
          {isAdmin && (
            <div style={{ borderTop: '1px solid var(--border)', paddingTop: 12, marginTop: 4 }}>
              {confirm ? (
                <>
                  <div className="hint" style={{ marginBottom: 8 }}>
                    Delete this request and its {fmt(data.votes)} votes? This cannot be undone. To keep it on the board, mark it Cancelled instead.
                  </div>
                  <button className="btn danger small" disabled={busy} onClick={remove}>
                    Delete for good
                  </button>{' '}
                  <button className="btn small" onClick={() => setConfirm(false)}>
                    Keep it
                  </button>
                </>
              ) : (
                <button className="linkbtn danger-text" onClick={() => setConfirm(true)}>
                  Delete request…
                </button>
              )}
            </div>
          )}
        </div>
      </div>
    </section>
  )
}
