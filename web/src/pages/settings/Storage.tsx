import { FormEvent, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, FailedRow, QueueStatsData, StorageData } from '../../api'
import { useApp } from '../../App'
import Loading from '../../components/Loading'
import Modal from '../../components/Modal'
import { fmt, fmtBytes, fmtDateTime, fmtFull } from '../../format'

// Settings → Storage: this project's data and its estimated size, its
// retention window, live queue observability (5-second poll) with the
// pipeline flow, failed items, and — last, framed red — the
// delete-all-collected-data action. Everything here is this project's
// only; the database as a whole is under Settings → Server.
export default function Storage() {
  const { projectName, refreshFavorites, refreshModels } = useApp()
  const [data, setData] = useState<StorageData | null>(null)
  const [stats, setStats] = useState<QueueStatsData | null>(null)
  // Null while the first fetch is in flight — "no failures" is a claim,
  // not a placeholder.
  const [failed, setFailed] = useState<FailedRow[] | null>(null)
  const [retention, setRetention] = useState(90)
  const [retBusy, setRetBusy] = useState(false)
  const [retSaved, setRetSaved] = useState(false)
  const [retError, setRetError] = useState<string | null>(null)
  // The delete-all confirmation (type the project name) and its outcome.
  const [wipeOpen, setWipeOpen] = useState(false)
  const [wipeConfirm, setWipeConfirm] = useState('')
  const [wipeBusy, setWipeBusy] = useState(false)
  const [wipeError, setWipeError] = useState<string | null>(null)
  const [wipeDone, setWipeDone] = useState(false)

  const loadStorage = () =>
    api.storage().then((d) => {
      setData(d)
      setRetention(d.retention_days)
    }).catch(() => {})
  const loadQueue = () => {
    api.queueStats().then(setStats).catch(() => {})
    api.queueFailed().then((r) => setFailed(r.failed)).catch(() => {})
  }

  useEffect(() => {
    loadStorage()
  }, [])
  useEffect(() => {
    let live = true
    const load = () => {
      api.queueStats().then((s) => live && setStats(s)).catch(() => {})
      api.queueFailed().then((r) => live && setFailed(r.failed)).catch(() => {})
    }
    load()
    const t = setInterval(load, 5000)
    return () => {
      live = false
      clearInterval(t)
    }
  }, [])

  const openWipe = () => {
    setWipeConfirm('')
    setWipeError(null)
    setWipeDone(false)
    setWipeOpen(true)
  }
  const deleteAll = () => {
    setWipeBusy(true)
    setWipeError(null)
    api
      .deleteAllData(wipeConfirm)
      .then(() => {
        setWipeOpen(false)
        setWipeDone(true)
        // Every figure on this panel and the sidebar's data-derived entries
        // (favorited events, model links) are gone with the data.
        loadStorage()
        loadQueue()
        refreshFavorites()
        refreshModels()
      })
      .catch((err) => setWipeError(err.message))
      .finally(() => setWipeBusy(false))
  }

  const saveRetention = (e: FormEvent) => {
    e.preventDefault()
    setRetBusy(true)
    setRetSaved(false)
    setRetError(null)
    api
      .saveGeneral({ retention_days: retention })
      .then((g) => {
        setRetSaved(true)
        setData((d) => (d ? { ...d, retention_days: g.retention_days } : d))
      })
      .catch((err) => setRetError(err.message))
      .finally(() => setRetBusy(false))
  }

  if (!data) return <Loading />

  const draining = stats !== null && stats.rate_per_min > 0 && stats.waiting > 0
  const etaMin = stats !== null && draining ? Math.max(1, Math.round(stats.waiting / stats.rate_per_min)) : 0

  return (
    <>
      <div className="card">
        <h2>Storage</h2>
        <div className="sub">This project's data. Sizes are estimates from the project's share of each collection.</div>
        <div className="kv">
          <span className="k">Raw events</span>
          <span><b>{data.retention_days} days</b> · {fmtBytes(data.raw.bytes)} ({fmtFull(data.raw.count)} events)</span>
          <span className="k">Aggregates</span>
          <span>Permanent · {fmtBytes(data.aggregates.bytes)}</span>
          <span className="k">Records</span>
          <span>Permanent · {fmtBytes(data.entities.bytes)} ({fmtFull(data.entities.count)} records)</span>
          <span className="k">Visitor sessions</span>
          <span><b>{data.retention_days} days</b> · {fmtBytes(data.sessions.bytes)} ({fmtFull(data.sessions.count)} sessions)</span>
          <span className="k">Devices</span>
          <span>Permanent · {fmtBytes(data.devices.bytes)} ({fmtFull(data.devices.count)} devices)</span>
          <span className="k">Queue</span>
          <span>{fmtFull(data.queue.waiting)} waiting · {fmtBytes(data.queue.bytes)}</span>
        </div>
      </div>

      {/* Raw-event retention — beside the storage it governs. */}
      <form className="card" onSubmit={saveRetention}>
        <h2>Raw event retention</h2>
        <div className="sub">
          Raw events and visitor sessions older than this are removed once an hour. Report
          aggregates, user profiles and records are kept forever — only the per-event detail ages out.
        </div>
        {retError && <div className="banner warn">⚠ {retError}</div>}
        <div style={{ display: 'flex', alignItems: 'flex-end', gap: 10 }}>
          <div className="field" style={{ marginBottom: 0 }}>
            <label>Days</label>
            <input
              type="number" min={1} max={3650} value={retention} style={{ width: 120 }}
              onChange={(e) => setRetention(Number(e.target.value))} required
            />
          </div>
          <button className="btn primary" disabled={retBusy}>Save</button>
          {retSaved && <span style={{ fontSize: 12.5, color: 'var(--good-text)', paddingBottom: 7 }}>Saved.</span>}
        </div>
      </form>

      {/* Ingestion: queue observability, refreshing without a page
          reload. */}
      {stats !== null && (
        <>
          <div className="tiles">
            <div className="tile">
              <div className="label">Waiting in queue</div>
              <div className="value">{fmtFull(stats.waiting)}</div>
              <div className="delta">
                {stats.oldest_age_seconds >= 0 ? `oldest item ${stats.oldest_age_seconds} s ago` : 'queue is empty'}
              </div>
            </div>
            <div className="tile">
              <div className="label">Processing rate</div>
              <div className="value">
                {fmtFull(stats.rate_per_min)}
                <span style={{ fontSize: 15, color: 'var(--ink-2)' }}>/min</span>
              </div>
              <div className={`delta${draining ? ' up' : ''}`}>
                {draining ? `↑ draining · est. ${etaMin} min to empty` : stats.waiting > 0 ? 'waiting for the next minute' : 'idle'}
              </div>
            </div>
            <div className="tile">
              <div className="label">Processed (24 h)</div>
              <div className="value">{fmt(stats.processed_24h)}</div>
              <div className="delta">events + user data combined</div>
            </div>
            <div className="tile">
              <div className="label">Failed (24 h)</div>
              <div className="value">{fmtFull(stats.failed_24h)}</div>
              <div className="delta">malformed payloads, or retries used up</div>
            </div>
          </div>

          <div className="card">
            <h2>Pipeline</h2>
            <div className="sub">
              Every request is saved to the queue and acknowledged (202) at once, then processed by the minute tick —
              exactly once, within about a minute. Nothing acknowledged is ever lost.
            </div>
            <Pipeline stats={stats} draining={draining} />
          </div>
        </>
      )}

      <div className="card" style={{ padding: '8px 20px 6px' }}>
        <h2 style={{ padding: '12px 0 2px' }}>Failed items</h2>
        <div className="sub">
          Grouped by app and reason over the last 24 hours. Every request received, with its payload and outcome, is
          listed under <Link className="link" to="/settings/logs">Logs</Link>.
        </div>
        <table>
          <thead>
            <tr>
              <th>App</th>
              <th>Reason</th>
              <th>Sample</th>
              <th className="num">Count (24h)</th>
              <th>Last seen</th>
            </tr>
          </thead>
          <tbody>
            {failed === null && (
              <tr>
                <td colSpan={5} className="empty-row loading">Loading…</td>
              </tr>
            )}
            {failed?.length === 0 && (
              <tr>
                <td colSpan={5} className="empty-row">No failures in the last 24 hours.</td>
              </tr>
            )}
            {(failed ?? []).map((f, i) => (
              <tr key={i}>
                <td>{f.app_name}</td>
                <td>
                  <span className="status warn"><span className="ic">⚠</span> {f.reason}</span>
                </td>
                <td className="mono" style={{ color: 'var(--muted)', fontSize: 12 }}>{f.sample}</td>
                <td className="num"><b>{fmtFull(f.count_24h)}</b></td>
                <td>{fmtDateTime(f.last_seen)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {/* Danger zone: delete every piece of collected data, keep the
          configuration. Last on the page, framed red, and behind a
          type-the-project-name confirmation that the server enforces as
          well. */}
      <div className="card danger">
        <h2>Delete all collected data</h2>
        <div className="sub">
          Removes everything your apps have sent so far and starts every report from zero — for clearing test
          data before going live, or starting over after changing your instrumentation. Your configuration
          stays, so your apps keep sending and the reports fill again from the next item.
        </div>
        <WipeLists />
        {wipeDone && (
          <div className="banner info">
            ✓ Deleting this project's collected data — it takes a moment for a large project. Reports fill again as
            new data arrives.
          </div>
        )}
        <button className="btn danger" onClick={openWipe}>Delete all collected data…</button>
      </div>

      {wipeOpen && (
        <Modal
          title="Delete all collected data?"
          sub="This cannot be undone."
          onClose={() => !wipeBusy && setWipeOpen(false)}
          foot={
            <>
              <button className="btn" onClick={() => setWipeOpen(false)} disabled={wipeBusy}>Cancel</button>
              <button
                className="btn danger"
                disabled={wipeConfirm.trim() !== projectName || wipeBusy}
                onClick={deleteAll}
              >
                {wipeBusy ? 'Deleting…' : 'Delete all collected data'}
              </button>
            </>
          }
        >
          <div className="banner warn">
            ⚠ Every event, user, record, visitor session, device and aggregate this project collected so far will
            be deleted permanently — including auto-registered event and model names. The project, its settings,
            modules, apps and API keys stay; no other project is touched.
          </div>
          <WipeLists />
          {wipeError && <div className="banner warn">⚠ {wipeError}</div>}
          <div className="field">
            <label>Type the project name to confirm</label>
            <input
              type="text" value={wipeConfirm} placeholder={projectName} autoFocus
              onChange={(e) => setWipeConfirm(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && wipeConfirm.trim() === projectName && !wipeBusy && deleteAll()}
            />
            <div className="hint">Project name: <b>{projectName}</b></div>
          </div>
        </Modal>
      )}
    </>
  )
}

// What the delete-all action removes and what it leaves — shown on the card
// and again in the confirmation, so nobody has to remember the first list
// while typing.
function WipeLists() {
  const { featureEnabled } = useApp()
  return (
    <div className="danger-cols">
      <div>
        <b>Deleted</b>
        <ul>
          <li>Events and their reports, including event names and favorites</li>
          <li>Users, profiles and per-user activity</li>
          <li>Data models, records and counters</li>
          <li>Visitor sessions, devices and web analytics</li>
          <li>The ingestion queue and its history</li>
        </ul>
      </div>
      <div>
        <b>Kept</b>
        <ul>
          <li>The project, its name and retention</li>
          <li>Module selection</li>
          <li>The organization and its members</li>
          <li>Apps and API keys — nothing to change in your apps</li>
          <li>Built-in events, re-created empty</li>
          {featureEnabled('feedback') && <li>Feedback requests, their votes and the portal</li>}
        </ul>
      </div>
    </div>
  )
}

// The pipeline flow: received → waiting, then the fork into processed and
// failed — each stage a box with its lifetime count, the links animated
// while a backlog is being worked off, and a proportional bar of where everything
// received ended up.
function Pipeline({ stats, draining }: { stats: QueueStatsData; draining: boolean }) {
  const total = Math.max(stats.received_total, 1)
  const pct = (n: number) => `${Math.max(0, Math.min(100, (n / total) * 100))}%`
  const share = (n: number) => (stats.received_total > 0 ? ` · ${((n / stats.received_total) * 100).toFixed(1)}%` : '')
  return (
    <div className="pipe">
      <div className="pipe-stage tall">
        <div className="label">Received</div>
        <div className="value">{fmtFull(stats.received_total)}</div>
        <div className="delta">acknowledged with 202</div>
      </div>
      <div className={`pipe-link${draining ? ' flow' : ''}`} aria-hidden="true">
        <svg viewBox="0 0 52 100" preserveAspectRatio="none">
          <path className="pipe-path-lead" d="M 0 50 H 52" />
        </svg>
        <span className="pipe-arrow pipe-arrow-lead" style={{ top: '50%' }} />
      </div>
      <div className={`pipe-stage tall${stats.waiting > 0 ? ' busy' : ''}`}>
        <div className="label">
          Waiting
          {draining && <span className="pipe-dot" />}
        </div>
        <div className="value">{fmtFull(stats.waiting)}</div>
        <div className="delta">{stats.waiting > 0 ? `oldest ${stats.oldest_age_seconds} s ago` : 'queue is empty'}</div>
      </div>
      <div className={`pipe-link${draining ? ' flow' : ''}`} aria-hidden="true">
        <svg viewBox="0 0 52 100" preserveAspectRatio="none">
          <path className="pipe-path-lead" d="M 0 50 C 26 50 26 25 52 25" />
          <path className="pipe-path-side" d="M 0 50 C 26 50 26 75 52 75" />
        </svg>
        <span className="pipe-arrow pipe-arrow-lead" style={{ top: '25%' }} />
        <span className="pipe-arrow pipe-arrow-side" style={{ top: '75%' }} />
      </div>
      <div className="pipe-stage good top">
        <div className="label">Processed</div>
        <div className="value">{fmtFull(stats.processed_total)}</div>
        <div className="delta">oldest-first, exactly once</div>
      </div>
      <div className={`pipe-stage bottom${stats.failed_total > 0 ? ' bad' : ''}`}>
        <div className="label">Failed</div>
        <div className="value">{fmtFull(stats.failed_total)}</div>
        <div className="delta">malformed payloads, or retries used up</div>
      </div>
      <div className="pipe-bar-wrap">
        <div className="pipe-bar" title="Where everything received ended up">
          <span className="ok" style={{ width: pct(stats.processed_total) }} />
          <span className="bad" style={{ width: pct(stats.failed_total) }} />
          <span className="wait" style={{ width: pct(stats.waiting) }} />
        </div>
        <div className="pipe-legend">
          <span><i className="ok" />{fmtFull(stats.processed_total)} processed{share(stats.processed_total)}</span>
          <span><i className="bad" />{fmtFull(stats.failed_total)} failed{share(stats.failed_total)}</span>
          <span><i className="wait" />{fmtFull(stats.waiting)} waiting{share(stats.waiting)}</span>
        </div>
      </div>
    </div>
  )
}
