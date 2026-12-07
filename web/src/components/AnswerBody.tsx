import { ReactNode } from 'react'
import { Chart } from '../api'
import Evidence from './Evidence'

// An answer, rendered from the restricted markdown the server documents:
// paragraphs, **bold**, *italic*, `code`, "- " bullet lists, "1. " numbered
// lists and "### " headings. Nothing else is interpreted. Every character
// reaches the page as React text, so HTML, links and images in an answer
// stay literal text: there is no markup path to inject through.
//
// [[rN]] marks where the chart of result rN goes. A marker on a line of its
// own is drawn there; one inside a paragraph, list item or heading is taken
// out of the text and drawn right after that block, since a chart cannot
// sit inside a sentence. A marker whose result has no chart draws nothing,
// and a result drawn once is not drawn again.
//
// The answer's first block, when it is a paragraph, is the verdict and
// renders larger. Text between charts is grouped into cards, so an answer
// that keeps its charts for the end reads as one card followed by its
// evidence, and one that interleaves them still reads in order.

export interface AnswerResult {
  tool: string
  input: unknown
  chart: Chart | null
}

type Block =
  | { t: 'p'; text: string }
  | { t: 'h'; text: string }
  | { t: 'ul'; items: string[] }
  | { t: 'ol'; items: string[]; start: number }
  | { t: 'ev'; id: string }

const MARKER = /\[\[\s*(r\d+)\s*\]\]/g
const MARKER_LINE = /^\s*(\[\[\s*r\d+\s*\]\]\s*)+$/

function markersIn(text: string): string[] {
  return Array.from(text.matchAll(MARKER), (m) => m[1])
}

function withoutMarkers(text: string): string {
  return text.replace(MARKER, '').replace(/[ \t]{2,}/g, ' ').trim()
}

// The result ids the answer refers to, in order of first mention.
export function referencedIds(text: string): string[] {
  return Array.from(new Set(markersIn(text)))
}

function parse(src: string): Block[] {
  const blocks: Block[] = []
  let para: string[] = []
  let list: { t: 'ul' | 'ol'; items: string[]; start: number } | null = null

  const flushPara = () => {
    if (para.length) blocks.push({ t: 'p', text: para.join(' ') })
    para = []
  }
  const flushList = () => {
    if (list) blocks.push(list.t === 'ul' ? { t: 'ul', items: list.items } : { t: 'ol', items: list.items, start: list.start })
    list = null
  }
  const flush = () => {
    flushPara()
    flushList()
  }

  for (const line of src.replace(/\r\n?/g, '\n').split('\n')) {
    if (!line.trim()) {
      flush()
      continue
    }
    if (MARKER_LINE.test(line)) {
      flush()
      for (const id of markersIn(line)) blocks.push({ t: 'ev', id })
      continue
    }
    const h = /^\s{0,3}#{1,6}\s+(.*?)\s*#*\s*$/.exec(line)
    if (h) {
      flush()
      blocks.push({ t: 'h', text: h[1] })
      continue
    }
    const ul = /^\s*[-•*]\s+(.*)$/.exec(line)
    if (ul) {
      flushPara()
      if (!list || list.t !== 'ul') {
        flushList()
        list = { t: 'ul', items: [], start: 1 }
      }
      list.items.push(ul[1])
      continue
    }
    const ol = /^\s*(\d{1,4})[.)]\s+(.*)$/.exec(line)
    if (ol) {
      flushPara()
      if (!list || list.t !== 'ol') {
        flushList()
        list = { t: 'ol', items: [], start: Number(ol[1]) }
      }
      list.items.push(ol[2])
      continue
    }
    // An indented line under a list item continues it; anything else
    // continues (or starts) a paragraph.
    if (list && /^\s+\S/.test(line)) {
      list.items[list.items.length - 1] += ' ' + line.trim()
      continue
    }
    flushList()
    para.push(line.trim())
  }
  flush()

  // Markers inside text move out to just after their block.
  const out: Block[] = []
  for (const b of blocks) {
    if (b.t === 'ev') {
      out.push(b)
      continue
    }
    const text = b.t === 'p' || b.t === 'h' ? b.text : b.items.join('\n')
    const ids = markersIn(text)
    if (ids.length === 0) {
      out.push(b)
      continue
    }
    if (b.t === 'p' || b.t === 'h') {
      const rest = withoutMarkers(b.text)
      if (rest) out.push({ ...b, text: rest })
    } else {
      const items = b.items.map(withoutMarkers).filter(Boolean)
      if (items.length) out.push({ ...b, items })
    }
    for (const id of ids) out.push({ t: 'ev', id })
  }
  return out
}

// Inline: `code` first (nothing inside it is interpreted), then **bold**
// and *italic*. An asterisk next to a space is left alone, so "3 * 4"
// stays arithmetic; underscores are never emphasis, since event keys such
// as sign_up are full of them.
const EMPH = /\*\*(?=\S)([\s\S]*?\S)\*\*|\*(?=[^\s*])([^*]*?[^\s*])\*/g

function emphasis(text: string, key: string): ReactNode[] {
  const out: ReactNode[] = []
  let last = 0
  let n = 0
  for (const m of text.matchAll(EMPH)) {
    const at = m.index ?? 0
    if (at > last) out.push(text.slice(last, at))
    if (m[1] !== undefined) out.push(<strong key={`${key}b${n++}`}>{emphasis(m[1], `${key}b${n}`)}</strong>)
    else out.push(<em key={`${key}i${n++}`}>{m[2]}</em>)
    last = at + m[0].length
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}

function inline(text: string, key: string): ReactNode[] {
  return text.split(/(`[^`\n]+`)/).flatMap((part, i): ReactNode[] =>
    part.length > 2 && part.startsWith('`') && part.endsWith('`')
      ? [<code key={`${key}c${i}`}>{part.slice(1, -1)}</code>]
      : emphasis(part, `${key}t${i}`),
  )
}

function TextBlock({ b, verdict, k }: { b: Exclude<Block, { t: 'ev' }>; verdict: boolean; k: string }) {
  switch (b.t) {
    case 'p':
      return <p className={verdict ? 'verdict' : undefined}>{inline(b.text, k)}</p>
    case 'h':
      return <h3>{inline(b.text, k)}</h3>
    case 'ul':
      return (
        <ul>
          {b.items.map((it, i) => (
            <li key={i}>{inline(it, `${k}-${i}`)}</li>
          ))}
        </ul>
      )
    case 'ol':
      return (
        <ol start={b.start}>
          {b.items.map((it, i) => (
            <li key={i}>{inline(it, `${k}-${i}`)}</li>
          ))}
        </ol>
      )
  }
}

export default function AnswerBody({
  text,
  results,
  tail,
  actionFor,
}: {
  text: string
  results: Map<string, AnswerResult>
  // The action each evidence card carries (Pin to dashboard), by result id.
  actionFor?: (id: string) => ReactNode
  // Rendered at the end of the last text card (the "still writing" line
  // while an answer streams).
  tail?: ReactNode
}) {
  const blocks = parse(text)

  // Each chart once, at its first marker; "Evidence n of N" counts them.
  const seen = new Set<string>()
  const evidence: string[] = []
  const kept: Block[] = []
  for (const b of blocks) {
    if (b.t === 'ev') {
      if (seen.has(b.id) || !results.get(b.id)?.chart) continue
      seen.add(b.id)
      evidence.push(b.id)
    }
    kept.push(b)
  }

  // Consecutive text blocks share a card; consecutive charts share a row.
  type Group = { t: 'text'; blocks: Exclude<Block, { t: 'ev' }>[] } | { t: 'ev'; ids: string[] }
  const groups: Group[] = []
  for (const b of kept) {
    const g = groups[groups.length - 1]
    if (b.t === 'ev') {
      if (g && g.t === 'ev') g.ids.push(b.id)
      else groups.push({ t: 'ev', ids: [b.id] })
    } else if (g && g.t === 'text') g.blocks.push(b)
    else groups.push({ t: 'text', blocks: [b] })
  }
  const lastText = groups.map((g) => g.t).lastIndexOf('text')
  const first = kept[0]

  return (
    <>
      {groups.map((g, gi) =>
        g.t === 'text' ? (
          <article key={gi} className="card answer-card prose">
            {g.blocks.map((b, bi) => (
              <TextBlock key={bi} b={b} k={`${gi}-${bi}`} verdict={b === first && b.t === 'p'} />
            ))}
            {gi === lastText && tail}
          </article>
        ) : (
          <div key={gi} className="ev-group">
            {g.ids.map((id) => {
              const r = results.get(id)!
              return (
                <Evidence key={id} chart={r.chart!} tool={r.tool} input={r.input} index={evidence.indexOf(id) + 1} total={evidence.length} action={actionFor?.(id)} />
              )
            })}
          </div>
        ),
      )}
      {lastText < 0 && tail && <article className="card answer-card prose">{tail}</article>}
    </>
  )
}
