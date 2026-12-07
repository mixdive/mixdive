import { FormEvent, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, TimelineData, TimelineEntry, TimelineInput } from '../api'
import { useApp } from '../App'
import Loading from '../components/Loading'
import Modal from '../components/Modal'
import RangeSeg from '../components/RangeSeg'
import { fmtDate, fmtFull, parseDay } from '../format'

// Timeline: what the team shipped, launched and changed, drawn as markers
// over the project's daily line. Answers cite the entries that explain a
// change. Entries are typed here, sent by a deploy script, read from
// GitHub releases, or detected when an app version is first seen — a
// detected version waits here for someone to say what changed. The AI only
// proposes; a member confirms.

export const TIMELINE_KINDS: { key: string; label: string }[] = [
  { key: 'release', label: 'Release' },
  { key: 'campaign', label: 'Campaign' },
  { key: 'pricing', label: 'Pricing change' },
  { key: 'incident', label: 'Incident' },
  { key: 'experiment', label: 'Experiment' },
  { key: 'announcement', label: 'Announcement' },
  { key: 'other', label: 'Other' },
]

const KIND_COLORS: Record<string, string> = {
  release: 'var(--s1)',
  pricing: 'var(--s1)',
  campaign: 'var(--s2)',
  incident: 'var(--critical)',
  experiment: 'var(--s3)',
  announcement: '#3c9a8c',
  other: '#6b6964',
}

const SOURCE_NAMES: Record<string, string> = {
  manual: 'Typed here',
  api: 'From your deploy script',
  github: 'GitHub release',
  detected: 'Detected from app versions',
  ask: 'Proposed by Ask',
  mcp: 'Proposed over MCP',
}

function kindLabel(k: string): string {
  return TIMELINE_KINDS.find((x) => x.key === k)?.label ?? k
}

export default function Timeline() {
  const { isAdmin, refreshPending } = useApp()
  const [days, setDays] = useState(30)
  const [data, setData] = useState<TimelineData | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [editing, setEditing] = useState<TimelineEntry | 'new' | null>(null)

  const load = () => {
    api
      .timeline({ days })
      .then((d) => {
        setData(d)
        setError(null)
      })
      .catch((e: Error) => setError(e.message))
  }
  useEffect(load, [days])
  const changed = () => {
    load()
    refreshPending()
  }

  if (!data) return error ? <div className="banner warn">⚠ {error}</div> : <Loading />
  const appName = (id: string) => data.apps.find((a) => a.id === id)?.name ?? 'an app'
  // Markers number the entries in the range, oldest first, so the list and
  // the chart agree.
  const ordered = [...data.entries].sort((a, b) => a.at.localeCompare(b.at))
  const numberOf = new Map(ordered.map((e, i) => [e.id, i + 1]))

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>Timeline</h1>
          <div className="page-sub">
            What your team shipped, launched and changed. Every entry is a marker on this chart, and answers cite the
            ones that explain a change.
          </div>
        </div>
        <div className="head-actions">
          <Link className="btn" to="/ask">
            Ask about this
          </Link>
          <button className="btn primary" onClick={() => setEditing('new')}>
            Add entry
          </button>
        </div>
      </div>
      <div className="filter-row">
        <RangeSeg days={days} onChange={setDays} />
      </div>

      <div className="card">
        <div className="card-title-row">
          <h2>
            {data.metric === 'sign_up' ? 'Sign-ups' : 'Events'} per day with your timeline, {fmtDate(parseDay(data.from))} –{' '}
            {fmtDate(parseDay(data.to))}
          </h2>
        </div>
        <TimelineChart data={data} numberOf={numberOf} />
        <div className="tl-legend">
          {TIMELINE_KINDS.filter((k) => k.key !== 'other').map((k) => (
            <span key={k.key}>
              <i style={{ background: KIND_COLORS[k.key] }} />
              {k.label}
            </span>
          ))}
          <span>
            <i className="hollow" />
            Detected version
          </span>
        </div>
      </div>

      {data.waiting.length > 0 && (
        <div className="card tl-waiting">
          <h2>Waiting for your team</h2>
          {data.waiting.map((e) => (
            <WaitingEntry key={e.id} entry={e} appName={appName} onDone={changed} />
          ))}
        </div>
      )}

      <div className="card tl-list">
        {ordered.length === 0 ? (
          <p className="muted">Nothing on the timeline in this range. Add what your team shipped or launched.</p>
        ) : (
          [...ordered].reverse().map((e) => (
            <div key={e.id} className="tl-row">
              <span className="tl-n" style={{ background: e.status === 'needs_description' ? 'transparent' : KIND_COLORS[e.kind], borderColor: KIND_COLORS[e.kind] }}>
                {numberOf.get(e.id)}
              </span>
              <div className="tl-body">
                <div className="tl-meta">
                  <span className="tl-kind">{e.status === 'needs_description' ? 'Detected version' : kindLabel(e.kind)}</span>
                  <span>
                    {fmtDate(parseDay(e.day))}
                    {e.until && e.until !== e.day ? ` – ${fmtDate(parseDay(e.until))}` : ''}
                  </span>
                  {e.apps.length > 0 && <span>{e.apps.map(appName).join(', ')}</span>}
                  {e.app_version && <span className="mono">{e.app_version}</span>}
                </div>
                <div className="tl-title">
                  {e.link ? (
                    <a href={e.link} target="_blank" rel="noreferrer noopener">
                      {e.title}
                    </a>
                  ) : (
                    e.title
                  )}
                </div>
                {e.changed ? (
                  <div className="tl-changed">What changed: {e.changed}</div>
                ) : (
                  <div className="tl-changed muted">Nobody has said what changed yet.</div>
                )}
                <div className="tl-source">
                  {SOURCE_NAMES[e.source] ?? e.source}
                  {e.author_name && !['GitHub', 'API', 'Mixdive'].includes(e.author_name) ? ` · ${e.author_name}` : ''}
                </div>
              </div>
              <div className="tl-actions">
                <button className="linkbtn" onClick={() => setEditing(e)}>
                  Edit
                </button>
                <DeleteEntry entry={e} onDone={changed} />
              </div>
            </div>
          ))
        )}
        <p className="muted tl-foot">Older entries stay on the charts of any range that includes them.</p>
      </div>

      <div className="card tl-sources">
        <h2>Where entries come from</h2>
        <div className="tl-source-row">
          <b>GitHub releases</b>
          <span>Each release of a repository you map becomes an entry, its notes what changed.</span>
          {isAdmin && <Link to="/settings/sources">Settings → Sources</Link>}
        </div>
        <div className="tl-source-row">
          <b>Your CI over the API</b>
          <span>One call marks a deploy, an incident or an experiment.</span>
          {isAdmin && <Link to="/settings/sources">How</Link>}
        </div>
        <div className="tl-source-row">
          <b>Detected app versions</b>
          <span>A version seen for the first time gets a marker and waits for a description.</span>
        </div>
        <div className="tl-source-row">
          <b>Claude, ChatGPT or Cursor over MCP</b>
          <span>"Remember…" becomes a proposal a member confirms.</span>
          <Link to="/connect-ai">Connect</Link>
        </div>
        <div className="tl-source-row">
          <b>Ask</b>
          <span>Start a question with "Remember that…".</span>
          <Link to="/ask">Ask</Link>
        </div>
      </div>

      {editing && (
        <EntryForm
          entry={editing === 'new' ? null : editing}
          apps={data.apps}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null)
            changed()
          }}
        />
      )}
    </section>
  )
}

// TimelineChart draws the daily line and a numbered marker on each entry's
// day; an entry with an end date shades its range.
function TimelineChart({ data, numberOf }: { data: TimelineData; numberOf: Map<string, number> }) {
  const W = 1000
  const H = 220
  const pad = { l: 40, r: 12, t: 40, b: 26 }
  const days = data.series.map((p) => p.day)
  const max = Math.max(1, ...data.series.map((p) => p.count))
  const x = (i: number) => pad.l + (days.length <= 1 ? 0 : (i / (days.length - 1)) * (W - pad.l - pad.r))
  const y = (v: number) => pad.t + (1 - v / max) * (H - pad.t - pad.b)
  const idx = (day: string) => {
    const i = days.indexOf(day)
    if (i >= 0) return i
    return day < days[0] ? 0 : days.length - 1
  }
  const line = data.series.map((p, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)},${y(p.count).toFixed(1)}`).join(' ')
  const ticks = [0, Math.round(max / 2), max]
  return (
    <svg className="tl-chart" viewBox={`0 0 ${W} ${H}`} role="img" aria-label="Daily counts with timeline markers">
      {ticks.map((t) => (
        <g key={t}>
          <line x1={pad.l} x2={W - pad.r} y1={y(t)} y2={y(t)} stroke="var(--grid)" strokeWidth="1" />
          <text x={pad.l - 6} y={y(t) + 4} textAnchor="end" className="tl-axis">
            {fmtFull(t)}
          </text>
        </g>
      ))}
      {data.entries
        .filter((e) => e.until && e.until !== e.day)
        .map((e) => {
          const a = idx(e.day)
          const b = idx(e.until!)
          return <rect key={'r' + e.id} x={x(a)} y={pad.t} width={Math.max(2, x(b) - x(a))} height={H - pad.t - pad.b} fill={KIND_COLORS[e.kind]} opacity="0.08" />
        })}
      <path d={line} fill="none" stroke="var(--s1)" strokeWidth="2" />
      {data.entries.map((e) => {
        const i = idx(e.day)
        const n = numberOf.get(e.id)
        const hollow = e.status === 'needs_description'
        return (
          <g key={e.id}>
            <line x1={x(i)} x2={x(i)} y1={24} y2={H - pad.b} stroke={KIND_COLORS[e.kind]} strokeDasharray="3 3" opacity="0.6" />
            <circle cx={x(i)} cy={14} r="9" fill={hollow ? '#fff' : KIND_COLORS[e.kind]} stroke={KIND_COLORS[e.kind]} strokeWidth="1.5" />
            <text x={x(i)} y={18} textAnchor="middle" className="tl-mark" fill={hollow ? KIND_COLORS[e.kind] : '#fff'}>
              {n}
            </text>
            <title>{`${e.day} · ${e.title}`}</title>
          </g>
        )
      })}
      {[0, Math.floor((days.length - 1) / 2), days.length - 1].map((i) =>
        days[i] ? (
          <text key={i} x={x(i)} y={H - 6} textAnchor={i === 0 ? 'start' : i === days.length - 1 ? 'end' : 'middle'} className="tl-axis">
            {fmtDate(parseDay(days[i]))}
          </text>
        ) : null,
      )}
    </svg>
  )
}

// WaitingEntry is a detected version to describe, or an AI proposal to
// confirm or dismiss.
function WaitingEntry({ entry, appName, onDone }: { entry: TimelineEntry; appName: (id: string) => string; onDone: () => void }) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const run = (body: TimelineInput) => {
    setBusy(true)
    setError(null)
    api
      .updateTimeline(entry.id, body)
      .then(onDone)
      .catch((e: Error) => setError(e.message))
      .finally(() => setBusy(false))
  }
  const detected = entry.status === 'needs_description'
  return (
    <div className="tl-wait">
      <div className="tl-meta">
        <span className="tl-kind">{detected ? 'Needs a description' : 'Proposed by the AI'}</span>
        <span>{fmtDate(parseDay(entry.day))}</span>
        {entry.apps.length > 0 && <span>{entry.apps.map(appName).join(', ')}</span>}
        {!detected && entry.author_name && <span>{entry.author_name}</span>}
      </div>
      <div className="tl-title">{entry.title}</div>
      {detected ? (
        <>
          <p className="muted">Once it says what changed, answers can use it to explain the numbers around it.</p>
          <label className="sr-only" htmlFor={'chg-' + entry.id}>
            What changed in this version?
          </label>
          <textarea id={'chg-' + entry.id} rows={2} placeholder="What changed in this version?" value={text} maxLength={2000} onChange={(e) => setText(e.target.value)} />
          <div className="tl-wait-actions">
            <button className="btn primary sm" disabled={busy || !text.trim()} onClick={() => run({ changed: text.trim(), status: 'confirmed' })}>
              Save as release
            </button>
            <button className="btn sm" disabled={busy} onClick={() => run({ status: 'dismissed' })}>
              Not a release
            </button>
          </div>
        </>
      ) : (
        <>
          {entry.changed && <div className="tl-changed">{entry.changed}</div>}
          <div className="tl-wait-actions">
            <button className="btn primary sm" disabled={busy} onClick={() => run({ status: 'confirmed' })}>
              Confirm
            </button>
            <button className="btn sm" disabled={busy} onClick={() => run({ status: 'dismissed' })}>
              Dismiss
            </button>
          </div>
        </>
      )}
      {error && <div className="banner warn">⚠ {error}</div>}
    </div>
  )
}

function DeleteEntry({ entry, onDone }: { entry: TimelineEntry; onDone: () => void }) {
  const [confirm, setConfirm] = useState(false)
  if (!confirm) {
    return (
      <button className="linkbtn danger-text" onClick={() => setConfirm(true)}>
        Remove
      </button>
    )
  }
  return (
    <span className="tl-confirm">
      Remove it?{' '}
      <button className="linkbtn danger-text" onClick={() => api.deleteTimeline(entry.id).then(onDone).catch(() => setConfirm(false))}>
        Yes
      </button>{' '}
      <button className="linkbtn" onClick={() => setConfirm(false)}>
        No
      </button>
    </span>
  )
}

// EntryForm adds an entry, or edits one.
function EntryForm({
  entry,
  apps,
  onClose,
  onSaved,
}: {
  entry: TimelineEntry | null
  apps: TimelineData['apps']
  onClose: () => void
  onSaved: () => void
}) {
  const today = new Date().toISOString().slice(0, 10)
  const [kind, setKind] = useState(entry?.kind ?? 'release')
  const [title, setTitle] = useState(entry?.title ?? '')
  const [changed, setChanged] = useState(entry?.changed ?? '')
  const [day, setDay] = useState(entry?.day ?? today)
  const [until, setUntil] = useState(entry?.until ?? '')
  const [picked, setPicked] = useState<string[]>(entry?.apps ?? [])
  const [version, setVersion] = useState(entry?.app_version ?? '')
  const [link, setLink] = useState(entry?.link ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const submit = (ev: FormEvent) => {
    ev.preventDefault()
    setBusy(true)
    setError(null)
    const body: TimelineInput = { kind, title, changed, day, until, apps: picked, app_version: version, link }
    const p = entry ? api.updateTimeline(entry.id, body) : api.addTimeline(body)
    p.then(onSaved)
      .catch((e: Error) => setError(e.message))
      .finally(() => setBusy(false))
  }
  return (
    <Modal
      title={entry ? 'Edit the entry' : 'Add an entry'}
      sub="It shows on every chart from the day it happened."
      onClose={onClose}
      foot={
        <>
          <button className="btn" onClick={onClose}>
            Cancel
          </button>
          <button className="btn primary" form="tl-form" disabled={busy || !title.trim()}>
            {entry ? 'Save' : 'Add entry'}
          </button>
        </>
      }
    >
      <form id="tl-form" onSubmit={submit}>
        {error && <div className="banner warn">⚠ {error}</div>}
        <div className="field">
          <label htmlFor="tl-kind">Kind</label>
          <select id="tl-kind" value={kind} onChange={(e) => setKind(e.target.value)}>
            {TIMELINE_KINDS.map((k) => (
              <option key={k.key} value={k.key}>
                {k.label}
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label htmlFor="tl-title">What happened</label>
          <input id="tl-title" type="text" value={title} maxLength={140} onChange={(e) => setTitle(e.target.value)} placeholder="Web app 2.3.0: new onboarding" autoFocus />
        </div>
        <div className="field">
          <label htmlFor="tl-changed">What changed</label>
          <textarea id="tl-changed" rows={3} value={changed} maxLength={2000} onChange={(e) => setChanged(e.target.value)} />
          <div className="hint">Answers quote this when they cite the entry.</div>
        </div>
        <div className="field-row">
          <div className="field">
            <label htmlFor="tl-day">On</label>
            <input id="tl-day" type="date" value={day} onChange={(e) => setDay(e.target.value)} />
          </div>
          <div className="field">
            <label htmlFor="tl-until">Until (optional)</label>
            <input id="tl-until" type="date" value={until} onChange={(e) => setUntil(e.target.value)} />
          </div>
        </div>
        {apps.length > 0 && (
          <fieldset className="field">
            <legend>Apps it touched</legend>
            <div className="tl-apps">
              {apps.map((a) => (
                <label key={a.id} className="check">
                  <input
                    type="checkbox"
                    checked={picked.includes(a.id)}
                    onChange={(e) => setPicked((p) => (e.target.checked ? [...p, a.id] : p.filter((x) => x !== a.id)))}
                  />
                  {a.name}
                </label>
              ))}
            </div>
            <div className="hint">None checked: every app.</div>
          </fieldset>
        )}
        <div className="field-row">
          <div className="field">
            <label htmlFor="tl-version">App version</label>
            <input id="tl-version" type="text" value={version} maxLength={64} onChange={(e) => setVersion(e.target.value)} placeholder="2.3.0" />
            <div className="hint">Links the entry to the version Mixdive sees in your events.</div>
          </div>
          <div className="field">
            <label htmlFor="tl-link">Link</label>
            <input id="tl-link" type="url" value={link} maxLength={512} onChange={(e) => setLink(e.target.value)} placeholder="https://" />
          </div>
        </div>
      </form>
    </Modal>
  )
}
