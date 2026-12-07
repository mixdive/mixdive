import { useSyncExternalStore } from 'react'
import { ask, AskError, Chart, Question } from './api'

// Questions being answered in this tab. A question streams for a while,
// and the asker is taken to its answer page as soon as the server names it
// (the `start` event): the stream therefore lives here, at module level,
// not in a component, so leaving the home screen does not abort it, and
// the answer page renders whatever has arrived so far. Entries are
// replaced, never mutated, so a subscribed screen re-renders on every
// change.

export interface LiveTool {
  id: string
  name: string
  input: unknown
  done: boolean
  ms: number
  error: string
  chart: Chart | null
}

export interface LiveAnswer {
  id: string
  question: string
  followUpOf: string
  provider: string
  model: string
  text: string
  tools: LiveTool[]
  status: 'running' | 'done' | 'error'
  error: AskError | null
  // The saved question, once the stream's `done` event delivered it.
  final: Question | null
  startedAt: number
}

// AskFailure is a question refused before the server named it: nothing
// was saved, so there is no answer page to go to.
export class AskFailure extends Error {
  code: string
  constructor(e: AskError) {
    super(e.message)
    this.code = e.code
  }
}

const live = new Map<string, LiveAnswer>()
const listeners = new Set<() => void>()

function put(a: LiveAnswer) {
  live.set(a.id, a)
  listeners.forEach((l) => l())
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => {
    listeners.delete(l)
  }
}

export function peekLive(id: string): LiveAnswer | undefined {
  return live.get(id)
}

export function useLiveAnswer(id: string | undefined): LiveAnswer | undefined {
  return useSyncExternalStore(subscribe, () => (id ? live.get(id) : undefined))
}

// startAsk asks a question and resolves with its id once the server has
// named it; the rest of the stream keeps arriving in the store. A question
// refused before that rejects with an AskFailure carrying the server's
// message.
export function startAsk(question: string, followUpOf: string): Promise<string> {
  return new Promise((resolve, reject) => {
    let cur: LiveAnswer | null = null
    const update = (fn: (a: LiveAnswer) => LiveAnswer) => {
      if (!cur) return
      cur = fn(cur)
      put(cur)
    }
    ask(question, followUpOf || undefined, {
      start: (s) => {
        cur = {
          id: s.id,
          question,
          followUpOf,
          provider: s.provider,
          model: s.model,
          text: '',
          tools: [],
          status: 'running',
          error: null,
          final: null,
          startedAt: Date.now(),
        }
        put(cur)
        resolve(s.id)
      },
      text: (t) => update((a) => ({ ...a, text: a.text + (t.text ?? '') })),
      tool: (t) =>
        update((a) => ({
          ...a,
          tools: [...a.tools, { id: t.result_id, name: t.name, input: t.input, done: false, ms: 0, error: '', chart: null }],
        })),
      tool_done: (t) =>
        update((a) => {
          const finished = { done: true, ms: t.ms ?? 0, error: t.error, chart: t.chart }
          const known = a.tools.some((x) => x.id === t.result_id)
          const tools = known
            ? a.tools.map((x) => (x.id === t.result_id ? { ...x, ...finished } : x))
            : [...a.tools, { id: t.result_id, name: t.name, input: {}, ...finished }]
          return { ...a, tools }
        }),
      done: (q) => {
        if (!cur) {
          // A server that skipped `start` still named the question here.
          cur = {
            id: q.id, question, followUpOf, provider: q.provider, model: q.model, text: q.answer,
            tools: [], status: 'done', error: null, final: q, startedAt: Date.now(),
          }
          put(cur)
          resolve(q.id)
          return
        }
        update((a) => ({ ...a, status: 'done', final: q, text: q.answer }))
      },
      error: (e) => {
        if (!cur) {
          reject(new AskFailure(e))
          return
        }
        update((a) => ({ ...a, status: 'error', error: e }))
      },
    })
  })
}
