import { FormEvent, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, KnowledgeEntry } from '../api'
import { useApp } from '../App'
import Loading from '../components/Loading'
import Modal from '../components/Modal'
import Sparkle from '../components/Sparkle'
import { fmtDate, parseDay } from '../format'
import { whenShort } from '../askFormat'

// Knowledge: what the team has defined, decided and learned. Every answer
// reads the confirmed entries. The AI may propose one (from Ask, from an
// assistant over MCP, or a finding saved from an answer); only a member
// confirms it, so a confident mistake never becomes memory.

const KINDS: { key: string; label: string; plural: string }[] = [
  { key: 'definition', label: 'Definition', plural: 'Definitions' },
  { key: 'goal', label: 'Goal', plural: 'Goals' },
  { key: 'decision', label: 'Decision', plural: 'Decisions' },
  { key: 'finding', label: 'Finding', plural: 'Findings' },
  { key: 'fact', label: 'Fact', plural: 'Facts' },
  { key: 'preference', label: 'Preference', plural: 'Preferences' },
]

const SOURCES: Record<string, string> = {
  manual: 'Typed here',
  ask: 'From Ask',
  mcp: 'From an assistant over MCP',
  ai: 'Proposed by the AI',
}

function kindLabel(k: string) {
  return KINDS.find((x) => x.key === k)?.label ?? k
}

export default function Knowledge() {
  const { refreshPending } = useApp()
  const [data, setData] = useState<{ entries: KnowledgeEntry[]; proposals: KnowledgeEntry[]; counts: Record<string, number> } | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [filter, setFilter] = useState('all')
  const [editing, setEditing] = useState<KnowledgeEntry | 'new' | null>(null)

  const load = () => {
    api
      .knowledge()
      .then((d) => {
        setData(d)
        setError(null)
      })
      .catch((e: Error) => setError(e.message))
  }
  useEffect(load, [])
  const changed = () => {
    load()
    refreshPending()
  }

  if (!data) return error ? <div className="banner warn">⚠ {error}</div> : <Loading />
  const shown = data.entries.filter((e) => filter === 'all' || e.kind === filter)
  const total = Object.values(data.counts).reduce((a, b) => a + b, 0)

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>Knowledge</h1>
          <div className="page-sub">What your team has defined, decided and learned. Every answer uses the confirmed entries.</div>
        </div>
        <div className="head-actions">
          <button className="btn primary" onClick={() => setEditing('new')}>
            Add entry
          </button>
        </div>
      </div>

      {data.proposals.length > 0 && (
        <div className="card kn-proposals">
          <h2>
            Waiting for a person to confirm{' '}
            <span className="muted">
              {data.proposals.length === 1 ? '· one proposal' : `· ${data.proposals.length} proposals`}
            </span>
          </h2>
          {data.proposals.map((p) => (
            <Proposal key={p.id} entry={p} onDone={changed} onEdit={() => setEditing(p)} />
          ))}
        </div>
      )}

      <div className="filter-row">
        <div className="seg">
          <button className={filter === 'all' ? 'on' : ''} onClick={() => setFilter('all')}>
            All {total}
          </button>
          {KINDS.map((k) => (
            <button key={k.key} className={filter === k.key ? 'on' : ''} onClick={() => setFilter(k.key)}>
              {k.plural} {data.counts[k.key] ?? 0}
            </button>
          ))}
        </div>
      </div>

      <div className="kn-layout">
        <div className="kn-list">
          {shown.length === 0 ? (
            <div className="card">
              <p className="muted">
                {filter === 'all'
                  ? 'Nothing written down yet. Start with what a word like "active" means for your team: answers apply it from then on.'
                  : 'No entry of this kind yet.'}
              </p>
            </div>
          ) : (
            shown.map((e) => (
              <div key={e.id} className={`card kn-entry${e.retired ? ' retired' : ''}`}>
                <div className="kn-meta">
                  <span className={`kn-kind k-${e.kind}`}>{kindLabel(e.kind)}</span>
                  {e.retired && <span className="chip mini">retired {e.valid_until && fmtDate(parseDay(e.valid_until))}</span>}
                  {!e.retired && e.valid_until && <span className="muted">until {fmtDate(parseDay(e.valid_until))}</span>}
                </div>
                <h3>{e.title}</h3>
                <p className="kn-body">{e.body}</p>
                <div className="kn-foot">
                  <span className="muted">
                    {SOURCES[e.source] ?? e.source}
                    {e.confirmed_by_name ? ` · confirmed by ${e.confirmed_by_name}` : e.author_name ? ` · ${e.author_name}` : ''}
                    {e.confirmed_at ? ` · ${whenShort(e.confirmed_at)}` : ''}
                  </span>
                  {e.question_id && (
                    <Link className="link" to={`/ask/${encodeURIComponent(e.question_id)}`}>
                      Its evidence
                    </Link>
                  )}
                  <span className="kn-actions">
                    <button className="linkbtn" onClick={() => setEditing(e)}>
                      Edit
                    </button>
                    <RemoveEntry entry={e} onDone={changed} />
                  </span>
                </div>
              </div>
            ))
          )}
        </div>
        <aside className="card kn-how">
          <h2>How this works</h2>
          <p>The AI may propose an entry. Only a member confirms it, so a confident mistake never becomes memory.</p>
          <p>Definitions shape answers: write how your team counts something, and every answer counts it that way and says so.</p>
          <p>An entry with an end date retires on its own and stops shaping answers.</p>
          <h3>Where entries come from</h3>
          <ul>
            <li>Typed here</li>
            <li>"Remember that…" in <Link to="/ask">Ask</Link></li>
            <li>A finding saved from an answer</li>
            <li>
              Claude or Cursor over <Link to="/connect-ai">MCP</Link>
            </li>
          </ul>
          <p className="muted">Assistants connected over MCP can read every confirmed entry.</p>
        </aside>
      </div>

      {editing && (
        <EntryForm
          entry={editing === 'new' ? null : editing}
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

function Proposal({ entry, onDone, onEdit }: { entry: KnowledgeEntry; onDone: () => void; onEdit: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const act = (p: Promise<unknown>) => {
    setBusy(true)
    setError(null)
    p.then(onDone)
      .catch((e: Error) => setError(e.message))
      .finally(() => setBusy(false))
  }
  return (
    <div className="kn-proposal">
      <div className="kn-meta">
        <span className={`kn-kind k-${entry.kind}`}>{kindLabel(entry.kind)}</span>
        <span className="ai-chip">
          <Sparkle size={11} />
          AI
        </span>
        <span className="muted">
          {entry.author_name || 'Proposed'} · {whenShort(entry.created_at)}
        </span>
      </div>
      <h3>{entry.title}</h3>
      <p className="kn-body">{entry.body}</p>
      {entry.question_id && (
        <Link className="link" to={`/ask/${encodeURIComponent(entry.question_id)}`}>
          The answer it comes from
        </Link>
      )}
      {error && <div className="banner warn">⚠ {error}</div>}
      <div className="kn-proposal-actions">
        <button className="btn primary sm" disabled={busy} onClick={() => act(api.updateKnowledge(entry.id, { confirm: true }))}>
          Confirm
        </button>
        <button className="btn sm" disabled={busy} onClick={onEdit}>
          Edit
        </button>
        <button className="btn sm" disabled={busy} onClick={() => act(api.deleteKnowledge(entry.id))}>
          Dismiss
        </button>
      </div>
    </div>
  )
}

function RemoveEntry({ entry, onDone }: { entry: KnowledgeEntry; onDone: () => void }) {
  const [confirm, setConfirm] = useState(false)
  if (!confirm) {
    return (
      <button className="linkbtn danger-text" onClick={() => setConfirm(true)}>
        Remove
      </button>
    )
  }
  return (
    <span>
      Remove it?{' '}
      <button className="linkbtn danger-text" onClick={() => api.deleteKnowledge(entry.id).then(onDone).catch(() => setConfirm(false))}>
        Yes
      </button>{' '}
      <button className="linkbtn" onClick={() => setConfirm(false)}>
        No
      </button>
    </span>
  )
}

function EntryForm({ entry, onClose, onSaved }: { entry: KnowledgeEntry | null; onClose: () => void; onSaved: () => void }) {
  const [kind, setKind] = useState(entry?.kind ?? 'definition')
  const [title, setTitle] = useState(entry?.title ?? '')
  const [body, setBody] = useState(entry?.body ?? '')
  const [until, setUntil] = useState(entry?.valid_until ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const proposal = entry?.status === 'proposed'
  const submit = (ev: FormEvent) => {
    ev.preventDefault()
    setBusy(true)
    setError(null)
    const fields = { kind, title, body, valid_until: until }
    const p = entry ? api.updateKnowledge(entry.id, { ...fields, confirm: proposal }) : api.addKnowledge(fields)
    p.then(onSaved)
      .catch((e: Error) => setError(e.message))
      .finally(() => setBusy(false))
  }
  return (
    <Modal
      title={entry ? (proposal ? 'Edit the proposal' : 'Edit the entry') : 'New entry'}
      sub={proposal ? 'Saving confirms it: from then on every answer uses it.' : undefined}
      onClose={onClose}
      foot={
        <>
          <button className="btn" onClick={onClose}>
            Cancel
          </button>
          <button className="btn primary" form="kn-form" disabled={busy || !title.trim() || !body.trim()}>
            {proposal ? 'Save and confirm' : 'Save entry'}
          </button>
        </>
      }
    >
      <form id="kn-form" onSubmit={submit}>
        {error && <div className="banner warn">⚠ {error}</div>}
        <div className="field">
          <label htmlFor="kn-kind">Kind</label>
          <select id="kn-kind" value={kind} onChange={(e) => setKind(e.target.value)}>
            {KINDS.map((k) => (
              <option key={k.key} value={k.key}>
                {k.label}
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label htmlFor="kn-title">Title</label>
          <input id="kn-title" type="text" value={title} maxLength={140} onChange={(e) => setTitle(e.target.value)} placeholder="Active customer" autoFocus />
        </div>
        <div className="field">
          <label htmlFor="kn-body">What it says</label>
          <textarea id="kn-body" rows={4} value={body} maxLength={2000} onChange={(e) => setBody(e.target.value)} placeholder="A customer who completed at least one order in the last 90 days." />
          <div className="hint">Write it the way you would explain it to a new teammate. Answers read it word for word.</div>
        </div>
        <div className="field">
          <label htmlFor="kn-until">Ends on (optional)</label>
          <input id="kn-until" type="date" value={until} onChange={(e) => setUntil(e.target.value)} />
          <div className="hint">After this day the entry retires on its own.</div>
        </div>
      </form>
    </Modal>
  )
}
