import { useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { api, EntityRow, ModelReportData } from '../../api'
import Loading from '../../components/Loading'
import { cellText, fmt, relTime } from '../../format'

// The data fields shown as columns on a model's entity table: the most
// frequently observed keys across the page, capped so a wide record does not
// push the table off screen.
const DATA_COLUMNS = 3

export function observedFields(entities: EntityRow[]): string[] {
  const counts = new Map<string, number>()
  for (const e of entities) {
    for (const k of Object.keys(e.data)) counts.set(k, (counts.get(k) ?? 0) + 1)
  }
  return [...counts.entries()]
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .slice(0, DATA_COLUMNS)
    .map(([k]) => k)
}

// Per-model screen: what this model is, which events touch it, and a
// paginated, searchable list of its entities.
//
// Entity counters are permanent, so this screen is lifetime-scoped and
// deliberately carries no range selector — unlike an event report, whose
// numbers only mean something against a window.
export default function ModelReport() {
  const { modelKey = '' } = useParams()
  const navigate = useNavigate()
  const [tab, setTab] = useState<'overview' | 'records'>('overview')
  const [q, setQ] = useState('')
  const [page, setPage] = useState(1)
  const [data, setData] = useState<ModelReportData | null>(null)
  const [notFound, setNotFound] = useState(false)

  useEffect(() => {
    // A sidebar hop to another model lands on its overview, unsearched.
    setTab('overview')
    setQ('')
    setPage(1)
  }, [modelKey])

  useEffect(() => {
    const t = setTimeout(() => {
      api
        .modelReport(modelKey, q, page)
        .then((d) => {
          setData(d)
          setNotFound(false)
        })
        .catch(() => setNotFound(true))
    }, q ? 250 : 0)
    return () => clearTimeout(t)
  }, [modelKey, q, page])

  if (notFound) {
    return (
      <section>
        <h1>Model not found</h1>
        <div className="page-sub">No record with this model key has been received yet.</div>
      </section>
    )
  }
  if (!data) return <Loading />

  // Columns are the page's most frequently observed fields.
  const fields = observedFields(data.entities)
  const lastPage = data.entities.length < data.page_size && page === 1

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>{data.model.name}</h1>
          <div className="page-sub">
            <span className="mono">{data.model.key}</span>
            {data.model.description ? ` · ${data.model.description}` : ''} · records appear here automatically the
            first time a client sends them
          </div>
        </div>
      </div>

      {/* Tabs: the model's overview leads; the records table gets its own
          view, and the ID search with it. */}
      <div className="filter-row">
        <div className="seg">
          <button className={tab === 'overview' ? 'on' : ''} onClick={() => setTab('overview')}>Overview</button>
          <button className={tab === 'records' ? 'on' : ''} onClick={() => setTab('records')}>
            Records ({fmt(data.tiles.entities)})
          </button>
        </div>
        {tab === 'records' && (
          <input
            className="search"
            style={{ marginLeft: 'auto' }}
            placeholder="Search by record ID…"
            value={q}
            onChange={(e) => {
              setQ(e.target.value)
              setPage(1)
            }}
          />
        )}
      </div>

      {tab === 'overview' && (
      <>
      <div className="tiles" style={{ gridTemplateColumns: 'repeat(3, 1fr)' }}>
        <div className="tile">
          <div className="label">Records</div>
          <div className="value">{fmt(data.tiles.entities)}</div>
          <div className="delta">{q ? 'matching your search' : 'all time'}</div>
        </div>
        <div className="tile">
          <div className="label">Events on these records</div>
          <div className="value">{fmt(data.tiles.occurrences)}</div>
          <div className="delta">all time</div>
        </div>
        <div className="tile">
          <div className="label">Event types</div>
          <div className="value">{fmt(data.tiles.events)}</div>
          <div className="delta">touching this model</div>
        </div>
      </div>

      <div className="row2">
        <div>
          <div className="card" style={{ paddingBottom: 8 }}>
            <h2>Events on this model</h2>
            <div className="sub">Every event that named one of these records</div>
            <table>
              <thead>
                <tr>
                  <th>Event</th>
                  <th className="num">Events</th>
                  <th className="num">Records</th>
                </tr>
              </thead>
              <tbody>
                {data.by_event.length === 0 && (
                  <tr>
                    <td colSpan={3} className="empty-row">No events reference this model yet.</td>
                  </tr>
                )}
                {data.by_event.map((r) => (
                  <tr
                    key={r.event_key}
                    className="rowlink"
                    onClick={() => navigate(`/events/${encodeURIComponent(r.event_key)}`)}
                  >
                    <td>{r.name}</td>
                    <td className="num">{fmt(r.events)}</td>
                    <td className="num">{fmt(r.entities)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
        <div>
          <div className="card">
            <h2>About this model</h2>
            <div className="sub">Auto-registered on first receipt · rename it under Settings → Data models</div>
            <div className="kv">
              <span className="k">key</span>
              <span className="mono">{data.model.key}</span>
              <span className="k">first seen</span>
              <span>{relTime(data.model.first_seen)}</span>
              <span className="k">last seen</span>
              <span>{relTime(data.model.last_seen)}</span>
            </div>
          </div>
        </div>
      </div>

      </>
      )}

      {tab === 'records' && (
      <>
      <div className="card" style={{ padding: '8px 20px 6px' }}>
        <h2 style={{ padding: '12px 0 8px' }}>Records</h2>
        <table>
          <thead>
            <tr>
              <th>ID</th>
              {fields.map((f) => (
                <th key={f}>{f}</th>
              ))}
              <th className="num">Events</th>
              <th>Last seen</th>
            </tr>
          </thead>
          <tbody>
            {data.entities.length === 0 && (
              <tr>
                <td colSpan={fields.length + 3} className="empty-row">
                  {q ? 'No record matches that ID.' : 'Nothing here.'}
                </td>
              </tr>
            )}
            {data.entities.map((e) => (
              <tr
                key={e.id}
                className="rowlink"
                onClick={() =>
                  navigate(`/models/${encodeURIComponent(modelKey)}/entities/${encodeURIComponent(e.id)}`)
                }
              >
                <td className="mono">{e.id}</td>
                {fields.map((f) => (
                  <td key={f} className="props-cell" title={cellText(e.data[f])} style={{ color: 'var(--ink-2)' }}>
                    {cellText(e.data[f])}
                  </td>
                ))}
                <td className="num">{fmt(e.occurrences)}</td>
                <td style={{ color: 'var(--ink-2)' }}>{relTime(e.last_seen)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {!lastPage && (
        <div className="filter-row" style={{ justifyContent: 'flex-end' }}>
          <div className="seg">
            <button disabled={page === 1} onClick={() => setPage((p) => Math.max(1, p - 1))}>
              ← Previous
            </button>
            <button disabled={data.entities.length < data.page_size} onClick={() => setPage((p) => p + 1)}>
              Next →
            </button>
          </div>
          <span className="filter-note">
            Page {page} · {fmt(data.tiles.entities)} records
          </span>
        </div>
      )}
      </>
      )}
    </section>
  )
}
