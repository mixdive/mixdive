import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, PinCard } from '../api'
import { whenShort } from '../askFormat'
import Evidence from '../components/Evidence'
import Loading from '../components/Loading'

// The dashboard: evidence cards pinned from answers. Each card keeps the
// tool and input that drew it, so every view runs it again and the numbers
// are today's. No AI is involved: the dashboard works without a key.

export default function Dashboard() {
  const [cards, setCards] = useState<PinCard[] | null>(null)
  const [at, setAt] = useState('')
  const [error, setError] = useState<string | null>(null)

  const load = () => {
    api
      .dashboard()
      .then((r) => {
        setCards(r.cards)
        setAt(r.at)
        setError(null)
      })
      .catch((e: Error) => setError(e.message))
  }
  useEffect(load, [])

  const move = (i: number, d: number) => {
    if (!cards) return
    const next = [...cards]
    const [c] = next.splice(i, 1)
    next.splice(i + d, 0, c)
    setCards(next)
    api.orderPins(next.map((x) => x.id)).catch(load)
  }
  const remove = (id: string) => {
    api
      .unpin(id)
      .then(() => setCards((cs) => (cs ? cs.filter((c) => c.id !== id) : cs)))
      .catch(() => {})
  }

  if (!cards) return error ? <div className="banner warn">⚠ {error}</div> : <Loading />
  return (
    <section>
      <div className="page-head">
        <div>
          <h1>Dashboard</h1>
          <div className="page-sub">
            Cards pinned from answers, recalculated on every view{at ? ` · as of ${whenShort(at)}` : ''}. No AI is needed to
            keep them current.
          </div>
        </div>
        <div className="head-actions">
          <button className="btn" onClick={load}>
            Refresh
          </button>
          <Link className="btn primary" to="/ask">
            Ask a question
          </Link>
        </div>
      </div>
      {cards.length === 0 ? (
        <div className="card empty-dash">
          <h2>Nothing pinned yet</h2>
          <p className="muted">
            Ask a question, then choose <b>Pin to dashboard</b> under any evidence card. The card lands here and keeps
            itself current.
          </p>
          <Link className="btn primary" to="/ask">
            Go to Ask
          </Link>
        </div>
      ) : (
        <div className="ev-group dash-grid">
          {cards.map((c, i) =>
            c.chart ? (
              <Evidence
                key={c.id}
                chart={{ ...c.chart, title: c.title || c.chart.title }}
                tool={c.tool}
                input={c.input}
                index={0}
                total={0}
                action={<CardActions i={i} n={cards.length} card={c} move={move} remove={remove} />}
              />
            ) : (
              <section key={c.id} className="evidence half dash-missing">
                <div className="ev-head">
                  <h2>{c.title}</h2>
                </div>
                <p className="muted">{c.error}</p>
                <div className="ev-foot">
                  <CardActions i={i} n={cards.length} card={c} move={move} remove={remove} />
                </div>
              </section>
            ),
          )}
        </div>
      )}
    </section>
  )
}

function CardActions({
  i,
  n,
  card,
  move,
  remove,
}: {
  i: number
  n: number
  card: PinCard
  move: (i: number, d: number) => void
  remove: (id: string) => void
}) {
  return (
    <span className="dash-actions">
      {card.question_id && (
        <Link className="link" to={`/ask/${encodeURIComponent(card.question_id)}`} title={`Pinned by ${card.account_name}`}>
          Answer
        </Link>
      )}
      <button className="linkbtn" disabled={i === 0} onClick={() => move(i, -1)} aria-label="Move earlier">
        ←
      </button>
      <button className="linkbtn" disabled={i === n - 1} onClick={() => move(i, 1)} aria-label="Move later">
        →
      </button>
      <button className="linkbtn danger-text" onClick={() => remove(card.id)}>
        Remove
      </button>
    </span>
  )
}
