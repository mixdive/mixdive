import { Fragment, useEffect, useState } from 'react'
import { api, QueueLogRow } from '../../api'
import { fmtBytes, fmtDateTimeSec, platformName } from '../../format'

// Which endpoint each queue kind came through — the log speaks the wire
// contract's vocabulary, not the queue's.
const KINDS: Record<string, { label: string; via: string }> = {
  event: { label: 'event', via: 'POST /ingest/event — or one event of a batch envelope' },
  user: { label: 'profile', via: 'POST /ingest/user' },
  entity: { label: 'record', via: 'POST /ingest/entity' },
  track: { label: 'track', via: 'POST /ingest/track — an envelope of related items' },
  item: { label: 'batch item', via: 'POST /ingest/batch — one item of the envelope' },
}

// Settings → Logs: the last 100 requests this server received, newest
// first, whatever became of them — the place to check what an app actually
// sent when a report looks wrong. Polls every 5 seconds like the Storage panel; a row expands to the full
// payload and the item's bookkeeping, and stays expanded across refreshes
// because rows are keyed by the queue item's id.
export default function Logs() {
  // Null while the first fetch is in flight — an empty log is a claim, not
  // a placeholder.
  const [log, setLog] = useState<QueueLogRow[] | null>(null)
  const [limit, setLimit] = useState(100)
  const [open, setOpen] = useState<Record<string, boolean>>({})

  useEffect(() => {
    let live = true
    const load = () =>
      api
        .queueLog()
        .then((r) => {
          if (!live) return
          setLog(r.log)
          setLimit(r.limit)
        })
        .catch(() => {})
    load()
    const t = setInterval(load, 5000)
    return () => {
      live = false
      clearInterval(t)
    }
  }, [])

  const toggle = (id: string) => setOpen((o) => ({ ...o, [id]: !o[id] }))

  return (
    <div className="card" style={{ padding: '8px 20px 6px' }}>
      <h2 style={{ padding: '12px 0 2px' }}>Received log</h2>
      <div className="sub">
        The last {limit} requests this server received, newest first — every item, whatever happened to it next.
        Click a row for the full payload. Processed items are kept for about a day and failed ones for a week, so
        the log reaches back at most that far. Refreshes every 5 seconds.
      </div>
      <table>
        <thead>
          <tr>
            <th>Received</th>
            <th>App</th>
            <th>Kind</th>
            <th>Status</th>
            <th className="num">Size</th>
            <th>Payload</th>
          </tr>
        </thead>
        <tbody>
          {log === null && (
            <tr>
              <td colSpan={6} className="empty-row loading">Loading…</td>
            </tr>
          )}
          {log?.length === 0 && (
            <tr>
              <td colSpan={6} className="empty-row">
                Nothing received yet — the first item one of your apps sends appears here within seconds.
              </td>
            </tr>
          )}
          {(log ?? []).map((r) => (
            <Fragment key={r.id}>
              <tr className="rowlink" onClick={() => toggle(r.id)}>
                <td style={{ whiteSpace: 'nowrap' }}>{fmtDateTimeSec(r.received_at)}</td>
                <td style={{ color: 'var(--ink-2)', fontSize: 12.5, whiteSpace: 'nowrap' }}>
                  {r.app_name} <span className="chip mini">{platformName(r.platform)}</span>
                </td>
                <td style={{ whiteSpace: 'nowrap' }}>
                  <span className="chip mini" title={KINDS[r.kind]?.via ?? r.kind}>{KINDS[r.kind]?.label ?? r.kind}</span>
                </td>
                <td style={{ whiteSpace: 'nowrap' }}><Status row={r} /></td>
                <td className="num" style={{ whiteSpace: 'nowrap' }}>{fmtBytes(r.size)}</td>
                <td className="mono props-cell" style={{ color: 'var(--muted)', fontSize: 12, maxWidth: 320 }} title={r.body}>
                  {r.body}
                </td>
              </tr>
              {open[r.id] && (
                <tr className="log-detail">
                  <td colSpan={6}>
                    <pre className="snippet wrap">
                      {pretty(r.body)}
                      {r.truncated ? `\n… shown up to ${fmtBytes(r.body.length)} of ${fmtBytes(r.size)}` : ''}
                    </pre>
                    <div className="log-meta">
                      <span>id <b className="mono">{r.id}</b></span>
                      <span>via <b className="mono">{KINDS[r.kind]?.via.split(' — ')[0] ?? r.kind}</b></span>
                      {r.app_version && <span>app version <b className="mono">{r.app_version}</b></span>}
                      {r.device_id && <span>device <b className="mono">{r.device_id}</b></span>}
                      {r.session_id && <span>session <b className="mono">{r.session_id}</b></span>}
                      <span>attempts <b>{r.attempts}</b></span>
                      {r.processed_at && (
                        <span>{r.status === 'failed' ? 'failed' : 'processed'} <b>{fmtDateTimeSec(r.processed_at)}</b></span>
                      )}
                      {r.fail_reason && <span>reason <b>{r.fail_reason}</b></span>}
                      {r.last_error && <span>last error <b>{r.last_error}</b></span>}
                    </div>
                    {r.context && (
                      <div className="log-meta">
                        <span>context <b className="mono">{r.context}</b></span>
                      </div>
                    )}
                  </td>
                </tr>
              )}
            </Fragment>
          ))}
        </tbody>
      </table>
    </div>
  )
}

// The item's outcome so far. "Waiting" covers a claimed item in flight too —
// a lease is not a status — so an item that has been attempted reads as
// processing, and one released for retry says so with its count.
function Status({ row }: { row: QueueLogRow }) {
  if (row.status === 'processed') {
    return <span className="status good"><span className="ic">●</span> processed</span>
  }
  if (row.status === 'failed') {
    return <span className="status crit" title={row.fail_reason}><span className="ic">●</span> failed</span>
  }
  const text = row.last_error ? `retrying · attempt ${row.attempts}` : row.attempts > 0 ? 'processing' : 'waiting'
  return <span className="status warn" title={row.last_error || undefined}><span className="ic">●</span> {text}</span>
}

// Pretty-print a JSON payload; anything that does not parse (a malformed
// body, a cut one) shows as received.
function pretty(body: string): string {
  try {
    return JSON.stringify(JSON.parse(body), null, 2)
  } catch {
    return body
  }
}
