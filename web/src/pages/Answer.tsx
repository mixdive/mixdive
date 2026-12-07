import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, ApiError, AskError, Chart, Question, QuestionStatus, TimelineEntry } from '../api'
import { useApp } from '../App'
import { fmtCost, fmtMs, fmtTokens, inputJson, inputSummary, providerName, toolTitle, whenLong, holdPartialMarker } from '../askFormat'
import { LiveAnswer, peekLive, startAsk, useLiveAnswer } from '../askStore'
import AnswerBody, { AnswerResult, referencedIds } from '../components/AnswerBody'
import AskBox from '../components/AskBox'
import Evidence from '../components/Evidence'
import Loading from '../components/Loading'
import Sparkle from '../components/Sparkle'
import { initials } from '../format'

// One question and its answer. An answer asked in this tab streams in from
// the ask store (the stream outlives the home screen that started it); any
// other, or this one after a reload, is read from the server, and polled
// every 2 s while it is still being answered somewhere else.

interface Call {
  id: string
  tool: string
  input: unknown
  chart: Chart | null
  error: string
  ms: number
  done: boolean
}

interface View {
  question: string
  account: string
  createdAt: string
  followUpOf: string
  provider: string
  model: string
  text: string
  status: QuestionStatus
  error: AskError | null
  calls: Call[]
  // Known once the answer is finished.
  usage: { input_tokens: number; output_tokens: number } | null
  cost: number | null
  durationMs: number
  steps: number
}

function fromQuestion(q: Question): View {
  return {
    question: q.question,
    account: q.account_name,
    createdAt: q.created_at,
    followUpOf: q.follow_up_of,
    provider: q.provider,
    model: q.model,
    text: q.answer,
    status: q.status,
    error: q.status === 'error' ? { code: '', message: q.error } : null,
    calls: q.results.map((r) => ({ ...r, done: true })),
    usage: q.status === 'running' ? null : q.usage,
    cost: q.cost_usd,
    durationMs: q.duration_ms,
    steps: q.steps,
  }
}

function fromLive(a: LiveAnswer, account: string): View {
  if (a.final) return fromQuestion(a.final)
  return {
    question: a.question,
    account,
    createdAt: new Date(a.startedAt).toISOString(),
    followUpOf: a.followUpOf,
    provider: a.provider,
    model: a.model,
    text: a.text,
    status: a.status,
    error: a.error,
    calls: a.tools.map((t) => ({ id: t.id, tool: t.name, input: t.input, chart: t.chart, error: t.error, ms: t.ms, done: t.done })),
    usage: null,
    cost: null,
    durationMs: 0,
    steps: 0,
  }
}

const ERROR_TITLES: Record<string, string> = {
  not_configured: 'Ask needs an AI provider',
  limit_reached: 'This month’s AI spending limit is reached',
  busy: 'Mixdive is busy answering other questions',
  provider_error: 'The AI provider returned an error',
  timeout: 'The answer took too long',
  network: 'The connection dropped',
}

const ERROR_HINTS: Record<string, string> = {
  not_configured: 'An admin can connect one under Settings → AI.',
  limit_reached: 'Asking resumes next month, or an admin can raise the limit under Settings → AI.',
  busy: 'Try again in a moment.',
  timeout: 'Try again, or ask a narrower question.',
  network: 'The server may have finished the answer anyway: check again to see.',
}

export default function Answer() {
  const { id = '' } = useParams()
  // A new id is a new page: its stream, its polling and its follow-up box
  // start fresh.
  return <AnswerPage key={id} id={id} />
}

function AnswerPage({ id }: { id: string }) {
  const { user, ai, demo, isAdmin, refreshPending } = useApp()
  const navigate = useNavigate()
  const live = useLiveAnswer(id)
  const [q, setQ] = useState<Question | null>(null)
  const [missing, setMissing] = useState(false)
  const [loadErr, setLoadErr] = useState<string | null>(null)
  const [reload, setReload] = useState(0)
  // Read from the server even though this tab streamed the answer: after
  // the stream dropped, the server may still have finished it.
  const [fromServer, setFromServer] = useState(false)
  const [howOpen, setHowOpen] = useState(true)
  const [shownCharts, setShownCharts] = useState<Set<string>>(new Set())
  const [followUp, setFollowUp] = useState('')
  const [asking, setAsking] = useState(false)
  const [askErr, setAskErr] = useState<string | null>(null)
  const [pinned, setPinned] = useState<Record<string, 'busy' | 'done' | string>>({})
  const [around, setAround] = useState<TimelineEntry[] | null>(null)

  useEffect(() => {
    if (peekLive(id) && !fromServer) return
    let stopped = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const load = (first: boolean) => {
      api
        .question(id)
        .then((r) => {
          if (stopped) return
          setQ(r)
          setLoadErr(null)
          if (r.status === 'running') timer = setTimeout(() => load(false), 2000)
        })
        .catch((err: Error) => {
          if (stopped) return
          if (err instanceof ApiError && err.status === 404) setMissing(true)
          else if (first) setLoadErr(err.message)
          else timer = setTimeout(() => load(false), 2000)
        })
    }
    load(true)
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }, [id, reload, fromServer])

  const view: View | null = live && !fromServer ? fromLive(live, user.name) : q ? fromQuestion(q) : null

  // What happened around then: the timeline of the two weeks before the
  // question was asked.
  const askedDay = view ? view.createdAt.slice(0, 10) : ''
  useEffect(() => {
    if (!askedDay) return
    const to = new Date(askedDay + 'T00:00:00Z')
    const from = new Date(to.getTime() - 13 * 86400000)
    api
      .timeline({ from: from.toISOString().slice(0, 10), to: askedDay })
      .then((r) => setAround(r.entries))
      .catch(() => setAround([]))
  }, [askedDay])

  if (missing) {
    return (
      <section className="answer-wrap">
        <div className="crumb">
          <Link to="/ask">Ask</Link>
        </div>
        <div className="card">
          <h2>This question could not be found</h2>
          <p className="sub" style={{ marginBottom: 12 }}>
            It may have been removed together with the rest of the collected data.
          </p>
          <Link className="btn" to="/ask">
            Back to Ask
          </Link>
        </div>
      </section>
    )
  }
  if (!view) {
    if (!loadErr) return <Loading />
    return (
      <section className="answer-wrap">
        <div className="crumb">
          <Link to="/ask">Ask</Link>
        </div>
        <div className="card" role="alert">
          <h2>This answer could not be loaded</h2>
          <p className="sub" style={{ marginBottom: 12 }}>{loadErr}</p>
          <button type="button" className="btn" onClick={() => setReload((n) => n + 1)}>
            Try again
          </button>
        </div>
      </section>
    )
  }

  const running = view.status === 'running'
  const isDemo = demo
  const configured = ai ? ai.configured : true

  const results = new Map<string, AnswerResult>(view.calls.map((c) => [c.id, { tool: c.tool, input: c.input, chart: c.chart }]))
  const text = running ? holdPartialMarker(view.text) : view.text
  const referenced = new Set(referencedIds(text))
  const current = [...view.calls].reverse().find((c) => !c.done)
  const doing = current
    ? `Looking at ${toolTitle(current.tool)}${inputSummary(current.input) ? ` · ${inputSummary(current.input)}` : ''}…`
    : null

  // While the answer streams, one line says what is happening: before any
  // text, it stands in for the answer; after, it closes the last card.
  const tail = running ? (
    <div className={text.trim() ? 'answer-live' : 'answer-wait'} aria-live="polite">
      <span className="spin" aria-hidden="true" />
      <span className="answer-doing">
        {doing ?? (text.trim() ? 'Writing…' : view.calls.length ? 'Reading what the tools found…' : 'Mixdive is looking into it…')}
      </span>
    </div>
  ) : undefined

  const ask = (question: string, followUpOf: string, done: () => void) => {
    setAsking(true)
    setAskErr(null)
    startAsk(question, followUpOf)
      .then((newId) => navigate(`/ask/${encodeURIComponent(newId)}`))
      .catch((err: Error) => setAskErr(err.message))
      .finally(done)
  }
  const retry = () => ask(view.question, view.followUpOf, () => setAsking(false))
  const sendFollowUp = () => {
    const t = followUp.trim()
    if (t) ask(t, id, () => setAsking(false))
  }

  const pin = (resultId: string) => {
    setPinned((p) => ({ ...p, [resultId]: 'busy' }))
    api
      .pin(id, resultId)
      .then(() => setPinned((p) => ({ ...p, [resultId]: 'done' })))
      .catch((err: Error) => setPinned((p) => ({ ...p, [resultId]: err.message })))
  }
  const pinAction = (resultId: string) => {
    if (running) return null
    const st = pinned[resultId]
    if (st === 'done') {
      return (
        <span className="ev-pinned">
          Pinned · <Link to="/dashboard">Open the dashboard</Link>
        </span>
      )
    }
    return (
      <>
        <button type="button" className="linkbtn" onClick={() => pin(resultId)} disabled={st === 'busy'}>
          {st === 'busy' ? 'Pinning…' : 'Pin to dashboard'}
        </button>
        {st && st !== 'busy' && <span className="how-err">{st}</span>}
      </>
    )
  }

  const toolCount = view.calls.length
  const provider = providerName(view.provider, ai?.provider === view.provider ? ai.provider_label : undefined)
  const errTitle = (view.error?.code && ERROR_TITLES[view.error.code]) || 'This answer could not be finished'
  const errHint = view.error?.code ? ERROR_HINTS[view.error.code] : undefined
  const settingsHint =
    isAdmin && (!configured || view.error?.code === 'not_configured' || view.error?.code === 'limit_reached')
  const tokens = view.usage ? view.usage.input_tokens + view.usage.output_tokens : 0

  return (
    <section className="answer-wrap">
      <div className="crumb answer-crumb">
        <Link to="/ask">Ask</Link> / <span>{view.question}</span>
      </div>

      <header className="answer-head">
        <div className="answer-who">
          <span className="avatar" aria-hidden="true">
            {initials(view.account || '?')}
          </span>
          {view.account || 'Someone'} · {whenLong(view.createdAt)}
        </div>
        <h1>{view.question}</h1>
        <div className="answer-meta">
          <span className="ai-chip">
            <Sparkle size={11} />
            AI
          </span>
          <span>
            {view.model || 'AI'}
            {' · '}
            {toolCount === 1 ? '1 tool' : `${toolCount} tools`}
            {running ? ' so far · working…' : view.durationMs > 0 ? ` · ${fmtMs(view.durationMs)}` : ''}
          </span>
          {view.followUpOf && (
            <Link className="link" to={`/ask/${encodeURIComponent(view.followUpOf)}`}>
              Follows up on an earlier question
            </Link>
          )}
        </div>
      </header>

      <AnswerBody text={text} results={results} tail={tail} actionFor={pinAction} />

      {view.status === 'done' && around && around.length > 0 && (
        <section className="card around" aria-labelledby="around-h">
          <h2 id="around-h">What happened around then</h2>
          <p className="sub">From your timeline, the two weeks before this question. An answer cites an entry only when it explains the change.</p>
          <div className="around-list">
            {around.slice(0, 8).map((e) => (
              <Link key={e.id} to="/timeline" className={`around-chip k-${e.kind}`}>
                <span className="around-day">{e.day.slice(5)}</span>
                <span className="around-kind">{e.status === 'needs_description' ? 'detected' : e.kind}</span>
                {e.title}
              </Link>
            ))}
          </div>
        </section>
      )}

      {view.status === 'done' && <SaveFinding questionId={id} answer={view.text} onSaved={refreshPending} />}

      {view.status === 'error' && (
        <div className="card answer-error" role="alert">
          <h2>{errTitle}</h2>
          {view.error?.message && <p>{view.error.message}</p>}
          {errHint && <p className="muted">{errHint}</p>}
          {askErr && <div className="banner warn">⚠ {askErr}</div>}
          <div className="answer-error-actions">
            {view.error?.code === 'network' && live && !fromServer ? (
              <button type="button" className="btn primary" onClick={() => setFromServer(true)}>
                Check again
              </button>
            ) : (
              <button type="button" className="btn primary" onClick={retry} disabled={asking || isDemo || !configured}>
                {asking ? 'Asking…' : 'Try again'}
              </button>
            )}
            {settingsHint && (
              <Link className="btn" to="/settings/ai">
                Open Settings → AI
              </Link>
            )}
          </div>
        </div>
      )}

      {(toolCount > 0 || view.status === 'done') && (
        <details className="card how" open={howOpen} onToggle={(e) => setHowOpen(e.currentTarget.open)}>
          <summary>
            <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M4 6l4 4 4-4" />
            </svg>
            {running ? 'How Mixdive is getting this' : 'How Mixdive got this'}
          </summary>
          <p className="how-intro">
            {view.provider === 'demo'
              ? 'This answer was prepared in advance for the demo: no model was called. The calls below are the ones a model would make on your own server, and every card above was computed from the sample data.'
              : toolCount === 0
              ? `${view.model || 'The model'} answered without calling a tool.`
              : `${view.model || 'The model'} called these read-only tools on this server, in this order. Each one returned a small summary, never raw events.`}
          </p>
          {toolCount > 0 && (
            <ol className="how-list">
              {view.calls.map((c, i) => {
                // A chart the answer never placed can be opened here, once
                // the answer is finished and its markers are known.
                const extra = !running && c.done && c.chart && !referenced.has(c.id)
                const open = shownCharts.has(c.id)
                return (
                  <li key={c.id || i}>
                    <span className="how-n">{i + 1}</span>
                    <code>
                      {c.tool} {inputJson(c.input)}
                    </code>
                    {extra && (
                      <button
                        type="button"
                        className="linkbtn how-show"
                        aria-expanded={open}
                        onClick={() =>
                          setShownCharts((s) => {
                            const n = new Set(s)
                            if (n.has(c.id)) n.delete(c.id)
                            else n.add(c.id)
                            return n
                          })
                        }
                      >
                        {open ? 'Hide chart' : 'Show chart'}
                      </button>
                    )}
                    <span className="how-ms">
                      {c.done ? fmtMs(c.ms) : <span className="spin" role="img" aria-label="running" />}
                    </span>
                    {c.error && <span className="how-err">{c.error}</span>}
                    {extra && open && (
                      <div className="how-chart">
                        <Evidence chart={c.chart!} tool={c.tool} input={c.input} index={0} total={0} />
                      </div>
                    )}
                  </li>
                )
              })}
            </ol>
          )}
          {view.usage && view.provider !== 'demo' && (view.status === 'done' || tokens > 0) && (
            <p className="how-foot">
              {fmtTokens(tokens)} tokens (
              {fmtTokens(view.usage.input_tokens)} in, {fmtTokens(view.usage.output_tokens)} out) · {fmtCost(view.cost)}
              {view.cost !== null && view.provider !== 'openai_compatible' ? ` on your ${provider} account` : ''}
              {view.steps > 0 ? ` · ${view.steps === 1 ? '1 step' : `${view.steps} steps`}` : ''}
              {view.durationMs > 0 ? ` · ${fmtMs(view.durationMs)}` : ''}
              <br />
              {toolCount > 0
                ? `Your data stayed on this server: the model read only ${toolCount === 1 ? 'the tool result' : `the ${toolCount} tool results`} above.`
                : 'No tool read your data for this answer.'}
            </p>
          )}
        </details>
      )}

      <div className="answer-follow">
        <AskBox
          id="ask-follow-up"
          label="Ask a follow-up"
          hideLabel
          value={followUp}
          onChange={setFollowUp}
          onSubmit={sendFollowUp}
          busy={asking}
          disabled={isDemo || !configured || running}
          placeholder={
            isDemo
              ? 'Follow-ups need your own server and AI key; this demo answers its suggested questions'
              : !configured
                ? 'Connect an AI provider to ask a follow-up'
                : running
                  ? 'You can ask a follow-up once this answer is finished'
                  : 'Ask a follow-up…'
          }
        />
        {askErr && view.status !== 'error' && (
          <div className="banner warn ask-error" role="alert">
            ⚠ {askErr}
          </div>
        )}
      </div>
    </section>
  )
}

// SaveFinding offers the answer's verdict as a finding for the project's
// knowledge. It is saved as a proposal: another member confirms it before
// it becomes memory and later answers build on it.
function SaveFinding({ questionId, answer, onSaved }: { questionId: string; answer: string; onSaved: () => void }) {
  const verdict = firstSentence(answer)
  const [state, setState] = useState<'offer' | 'busy' | 'saved' | 'skipped' | string>('offer')
  const [text, setText] = useState(verdict)
  if (!verdict) return null
  const save = () => {
    setState('busy')
    api
      .addKnowledge({ kind: 'finding', title: text.slice(0, 140), body: text, propose: true, question_id: questionId })
      .then(() => {
        setState('saved')
        onSaved()
      })
      .catch((err: Error) => setState(err.message))
  }
  if (state === 'skipped') {
    return (
      <p className="muted finding-skipped">
        Not saved. <button type="button" className="linkbtn" onClick={() => setState('offer')}>Save it after all</button>
      </p>
    )
  }
  return (
    <section className="card finding" aria-labelledby="finding-h">
      <span className="ai-chip">
        <Sparkle size={11} />
        AI
      </span>
      <h2 id="finding-h">Save as a finding?</h2>
      {state === 'saved' ? (
        <p>
          Saved, waiting for a member to confirm it. <Link to="/knowledge">Open in Knowledge</Link>
        </p>
      ) : (
        <>
          <textarea className="finding-text" value={text} maxLength={2000} onChange={(e) => setText(e.target.value)} rows={2} aria-label="The finding" />
          <p className="muted">
            A member confirms it before it becomes memory. It keeps this answer as its evidence, and later answers build on it.
          </p>
          {state !== 'offer' && state !== 'busy' && <div className="banner warn">⚠ {state}</div>}
          <div className="finding-actions">
            <button type="button" className="btn primary" onClick={save} disabled={state === 'busy' || !text.trim()}>
              {state === 'busy' ? 'Saving…' : 'Save to Knowledge'}
            </button>
            <button type="button" className="btn" onClick={() => setState('skipped')}>
              Not now
            </button>
          </div>
        </>
      )}
    </section>
  )
}

// firstSentence is an answer's verdict: its first line, markdown and
// evidence markers taken out.
function firstSentence(answer: string): string {
  const line = answer.split('\n').map((l) => l.trim()).find((l) => l && !l.startsWith('[[')) ?? ''
  return line.replace(/\[\[r\d+\]\]/g, '').replace(/\*\*|__|\*|`/g, '').replace(/^#+\s*/, '').trim()
}
