import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api, HomeData } from '../api'
import { useApp } from '../App'
import { firstName, providerName, whenShort } from '../askFormat'
import { startAsk } from '../askStore'
import AskBox, { AskBoxHandle } from '../components/AskBox'
import Sparkle from '../components/Sparkle'
import { fmtFull } from '../format'

// Ask, the start screen: the question box, questions to start from, the
// day's numbers, what waits in the project's memory (a detected version to
// describe, proposals to confirm) and the team's recent questions. Until
// an owner or admin connects an AI provider the box says how; the numbers,
// the memory and the recent questions work without one. In the demo the
// suggested questions carry answers prepared in advance.

const RECENT_SHOWN = 8

function greeting(): string {
  const h = new Date().getHours()
  if (h < 12) return 'Good morning'
  if (h < 18) return 'Good afternoon'
  return 'Good evening'
}

export default function Ask() {
  const { user, featureEnabled, ai, refreshAi, demo, isAdmin } = useApp()
  const navigate = useNavigate()
  const box = useRef<AskBoxHandle>(null)
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [home, setHome] = useState<HomeData | null>(null)
  const [allRecent, setAllRecent] = useState(false)

  useEffect(() => {
    refreshAi()
    api.home().then(setHome).catch(() => {})
  }, [])

  // An unknown status (a failed read) lets people try: the server answers
  // a question it cannot take with its own reason.
  const configured = ai ? ai.configured : true
  const canAsk = demo || configured

  const ask = (q: string) => {
    q = q.trim()
    if (!q || !canAsk) return
    setBusy(true)
    setError(null)
    startAsk(q, '')
      .then((id) => navigate(`/ask/${encodeURIComponent(id)}`))
      .catch((err: Error) => {
        setError(err.message)
        setBusy(false)
      })
  }

  const pick = (s: string) => {
    // A demo answers its suggestions straight away; elsewhere the question
    // lands in the box to be edited first.
    if (demo) {
      ask(s)
      return
    }
    setText(s)
    box.current?.focus()
  }

  const about = [
    featureEnabled('events') && 'customers',
    'your timeline',
    'what your team knows',
  ].filter(Boolean) as string[]
  const label = `Ask about ${about.slice(0, -1).join(', ')} and ${about[about.length - 1]}`

  const recent = home?.recent ?? []
  const shown = allRecent ? recent : recent.slice(0, RECENT_SHOWN)
  const suggestions = home?.suggestions ?? []
  const today = home?.today
  const waiting = home?.waiting
  const proposals = (waiting?.knowledge_proposals ?? 0) + (waiting?.timeline_proposals ?? 0)

  return (
    <section className="ask-wrap">
      {demo && (
        <div className="banner info" role="note">
          Demo with sample data. Try one of the suggested questions: their answers were prepared in advance and no AI
          is used.
        </div>
      )}
      <div className="ask-greet">
        <p>
          {greeting()}, {firstName(user.name)}
        </p>
        <h1>What would you like to know?</h1>
      </div>

      <div>
        <AskBox
          ref={box}
          id="ask-question"
          large
          label={label}
          value={text}
          onChange={setText}
          onSubmit={() => ask(text)}
          busy={busy}
          disabled={!canAsk}
          placeholder={
            demo
              ? 'In this demo, pick a suggested question below'
              : configured
                ? 'Ask a question in your own words…'
                : 'Connect an AI provider to start asking'
          }
        />
        {error && (
          <div className="banner warn ask-error" role="alert">
            ⚠ {error}
          </div>
        )}
      </div>

      {!demo && !configured && (
        <div className="card ask-setup">
          <span className="ask-setup-ic">
            <Sparkle size={22} />
          </span>
          <div className="ask-setup-text">
            <h2>Add an AI key to start asking</h2>
            <p>The day's numbers, your timeline, your knowledge and the dashboard work without one.</p>
            <p className="muted">
              Use Anthropic, OpenAI, Google Gemini, or a model you run yourself through an OpenAI-compatible endpoint
              such as Ollama, which keeps everything on your own network.
              {ai?.mcp && ' You can also ask from Claude, ChatGPT or Cursor today, under Connect AI tools.'}
            </p>
            {!isAdmin && <p className="muted">An owner or admin connects one under Settings → AI.</p>}
          </div>
          {isAdmin && (
            <Link className="btn primary" to="/settings/ai">
              Set up AI
            </Link>
          )}
        </div>
      )}

      {canAsk && suggestions.length > 0 && (
        <div className="ask-chips" aria-label="Suggested questions">
          {suggestions.map((s) => (
            <button key={s} type="button" className="chipl" onClick={() => pick(s)} disabled={busy}>
              {s}
            </button>
          ))}
        </div>
      )}

      {waiting && (waiting.versions.length > 0 || proposals > 0) && (
        <section aria-labelledby="waiting-h" className="ask-section">
          <h2 id="waiting-h" className="ask-section-h">
            Waiting for your team
          </h2>
          <div className="card waiting-list">
            {waiting.versions.map((v) => (
              <div key={v.id} className="waiting-row">
                <span className="wait-mark" aria-hidden="true">
                  ◆
                </span>
                <span className="waiting-text">
                  <b>{v.title}</b> on {whenShort(v.at)}, and nobody has said what changed yet.
                </span>
                <Link className="btn sm" to="/timeline">
                  Describe it
                </Link>
              </div>
            ))}
            {proposals > 0 && (
              <div className="waiting-row">
                <span className="wait-mark" aria-hidden="true">
                  ✎
                </span>
                <span className="waiting-text">
                  {proposals === 1 ? 'One proposal is' : `${proposals} proposals are`} waiting for a member to confirm
                  {proposals === 1 ? ' it' : ' them'} before {proposals === 1 ? 'it becomes' : 'they become'} memory.
                </span>
                <Link className="btn sm" to={waiting.knowledge_proposals > 0 ? '/knowledge' : '/timeline'}>
                  Review
                </Link>
              </div>
            )}
          </div>
        </section>
      )}

      {today && (today.visitors !== null || today.sign_ups !== null || today.people_week !== null || today.events > 0) && (
        <section aria-labelledby="today-h" className="ask-section">
          <h2 id="today-h" className="ask-section-h">
            Today
          </h2>
          <div className="tiles today-tiles">
            {today.visitors !== null && (
              <div className="tile">
                <div className="label">Visitors today</div>
                <div className="value">{fmtFull(today.visitors)}</div>
              </div>
            )}
            {today.sign_ups !== null ? (
              <div className="tile">
                <div className="label">Sign-ups today</div>
                <div className="value">{fmtFull(today.sign_ups)}</div>
                {today.sign_ups_usual !== null && (
                  <div className="delta">so far · usually about {Math.round(today.sign_ups_usual)} a day</div>
                )}
              </div>
            ) : (
              <div className="tile">
                <div className="label">Events today</div>
                <div className="value">{fmtFull(today.events)}</div>
              </div>
            )}
            {today.people_week !== null && (
              <div className="tile">
                <div className="label">Active people</div>
                <div className="value">{fmtFull(today.people_week)}</div>
                <div className="delta">seen in the last 7 days</div>
              </div>
            )}
          </div>
        </section>
      )}

      {recent.length > 0 && (
        <section aria-labelledby="recent-h" className="ask-section">
          <h2 id="recent-h" className="ask-section-h">
            Recent questions from your team
          </h2>
          <div className="recent-list">
            {shown.map((q) => (
              <Link key={q.id} className="recent-row" to={`/ask/${encodeURIComponent(q.id)}`}>
                <span className="recent-q">{q.question}</span>
                {q.status === 'running' && <span className="chip mini blue">answering…</span>}
                {q.status === 'error' && <span className="chip mini">not answered</span>}
                <span className="recent-who">
                  {firstName(q.account_name) || 'Someone'} · {whenShort(q.created_at)}
                </span>
              </Link>
            ))}
            {recent.length > RECENT_SHOWN && (
              <button type="button" className="recent-more" onClick={() => setAllRecent((v) => !v)}>
                {allRecent ? 'Show fewer' : `Show all ${recent.length}`}
              </button>
            )}
          </div>
        </section>
      )}

      {demo ? (
        <p className="ask-foot">
          This demo uses no AI. On your own server, answers are written by the AI provider your admin picks, and the
          questions run on that server.
        </p>
      ) : ai?.configured ? (
        <p className="ask-foot">
          Answers are written by {ai.model} through {providerName(ai.provider, ai.provider_label)}. The tools that read
          your data run on this server. {ai.mcp && <Link to="/connect-ai">Use Mixdive from your own AI tools</Link>}
        </p>
      ) : (
        ai?.mcp && (
          <p className="ask-foot">
            No AI key on this server yet. You can still ask from Claude, ChatGPT or Cursor over MCP:{' '}
            <Link to="/connect-ai">Connect AI tools</Link>
          </p>
        )
      )}
    </section>
  )
}
