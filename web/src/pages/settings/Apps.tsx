import { FormEvent, useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api, AppRow, Platform } from '../../api'
import { useApp } from '../../App'
import { CONTACT_EMAIL, docsUrl, eventSnippet, goEventSnippet, MoreSdks, nextSnippet, nodeEventSnippet, reactSnippet, webTagSnippet } from '../../components/GettingStarted'
import Modal from '../../components/Modal'
import { fmtDayLong, platformName } from '../../format'
import { aiPrompt } from './aiPrompt'

// Settings → Apps & API keys: define apps, generate keys, rotate, revoke.
// No app is ever created automatically: the admin creates each one here. `?new=1` opens the add modal straight
// away — the getting-started heroes link here.
//
// One modal hands over everything an integration needs: the server URL and
// the API key as plain values, then where the app sends from, that way's
// guide and its code, one way at a time (two snippets side by side read as
// two steps). The code is always shown, and beneath it a prompt lets an AI
// coding assistant do the same integration in the person's own project.
// Show key reopens it at any time, and Rotate lives inside it behind
// a confirmation: as a row button it would read as the way to see the key,
// and every click would silently cut off the clients using the old one.
export default function Apps() {
  // Null while the first fetch is in flight — a loading list must never
  // render as "no apps yet".
  const [apps, setApps] = useState<AppRow[] | null>(null)
  const [params, setParams] = useSearchParams()
  const [adding, setAdding] = useState(params.get('new') === '1')
  const [keyFor, setKeyFor] = useState<{ app: AppRow; created: boolean } | null>(null)

  const load = () => api.apps().then((r) => setApps(r.apps)).catch(() => {})
  useEffect(() => {
    load()
  }, [])
  // The deep link is a one-shot: drop it once the modal is open, so a
  // reload does not reopen it.
  useEffect(() => {
    if (params.get('new') === '1') setParams({}, { replace: true })
  }, [params, setParams])

  const setActive = (a: AppRow, active: boolean) => {
    api.updateApp(a.id, { active }).then(load)
  }

  return (
    <>
      <div className="card" style={{ paddingBottom: 8 }}>
        <h2>Apps &amp; API keys</h2>
        <div className="sub">
          Add one app for each place that sends data — a website, a mobile app, a backend. Each gets its own API key, and
          every event is stamped with the app it came from. <b>Show key</b> gives you the key, this server's URL and the
          code for your platform.{' '}
          <a className="link" href={docsUrl('/concepts/apps-and-api-keys/')} target="_blank" rel="noreferrer">Apps and API keys →</a>
          {' '}More SDKs are on the way — ask for yours at{' '}
          <a className="link" href={`mailto:${CONTACT_EMAIL}`}>{CONTACT_EMAIL}</a>.
        </div>
        <table>
          <thead>
            <tr>
              <th>App</th>
              <th>Platform</th>
              <th>API key</th>
              <th>Created</th>
              <th>Status</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            {apps === null && (
              <tr>
                <td colSpan={6} className="empty-row loading">Loading apps…</td>
              </tr>
            )}
            {apps?.length === 0 && (
              <tr>
                <td colSpan={6} className="empty-row">
                  No apps yet — add one to get an API key. Nothing can be sent to Mixdive until an app exists.{' '}
                  <a className="link" href={docsUrl('/start/quick-start/')} target="_blank" rel="noreferrer">Quick start →</a>
                </td>
              </tr>
            )}
            {(apps ?? []).map((a) => (
              <tr key={a.id}>
                <td><b>{a.name}</b></td>
                <td><span className="chip">{platformName(a.platform)}</span></td>
                <td className="mono">{a.key_masked}</td>
                <td>{fmtDayLong(a.created_at)}</td>
                <td>
                  {a.active ? (
                    <span className="status good"><span className="ic">●</span> active</span>
                  ) : (
                    <span className="status"><span className="ic" style={{ color: 'var(--muted)' }}>●</span> inactive</span>
                  )}
                </td>
                <td className="num" style={{ whiteSpace: 'nowrap' }}>
                  {a.active ? (
                    <>
                      <button className="btn small" onClick={() => setKeyFor({ app: a, created: false })}>Show key</button>{' '}
                      <button className="btn small danger" onClick={() => setActive(a, false)} title="Stop accepting data sent with this app's key. You can activate it again.">Revoke</button>
                    </>
                  ) : (
                    <button className="btn small" onClick={() => setActive(a, true)}>Activate</button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        <div style={{ padding: '10px 0 12px' }}>
          <button className="btn primary" onClick={() => setAdding(true)}>＋ Add app</button>
        </div>
      </div>

      {adding && (
        <AddAppModal
          onClose={() => setAdding(false)}
          onCreated={(app) => {
            setAdding(false)
            setKeyFor({ app, created: true })
            load()
          }}
        />
      )}
      {keyFor && (
        <KeyModal app={keyFor.app} created={keyFor.created} onRotated={load} onClose={() => setKeyFor(null)} />
      )}
    </>
  )
}

function AddAppModal({ onClose, onCreated }: { onClose: () => void; onCreated: (app: AppRow) => void }) {
  const [name, setName] = useState('')
  const [platform, setPlatform] = useState<Platform>('web')
  const [busy, setBusy] = useState(false)

  const create = (e: FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return
    setBusy(true)
    api
      .createApp({ name: name.trim(), platform })
      .then((r) => onCreated(r.app))
      .finally(() => setBusy(false))
  }

  return (
    <Modal
      title="Add app"
      sub="Mixdive generates the API key. Next you'll see it with this server's URL and the code for your platform."
      onClose={onClose}
      foot={
        <>
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn primary" onClick={create} disabled={busy}>Create app</button>
        </>
      }
    >
      <div className="field">
        <label>Name</label>
        <input type="text" placeholder="iOS app" value={name} onChange={(e) => setName(e.target.value)} autoFocus />
      </div>
      <div className="field">
        <label>Platform</label>
        <select value={platform} onChange={(e) => setPlatform(e.target.value as Platform)}>
          <option value="web">web</option>
          <option value="ios">iOS</option>
          <option value="android">Android</option>
          <option value="backend">backend</option>
          <option value="other">other</option>
        </select>
      </div>
    </Modal>
  )
}

// The ways in the key modal offers, each with its guide and its code built
// on the server URL and the real key.
type Way = 'web' | 'react' | 'next' | 'node' | 'go' | 'http'

// `name` is how the AI box's sentence refers to the way.
const WAYS: Record<Way, { label: string; name: string; lead: string; guide: string; guideLabel: string; code: (base: string) => string }> = {
  web: {
    label: 'Web tag',
    name: 'the web tag',
    lead: 'One line in your site’s HTML. Page views, visitors and sessions are sent on their own.',
    guide: '/integrations/web-tag/',
    guideLabel: 'Web tag guide',
    code: webTagSnippet,
  },
  react: {
    label: 'React',
    name: 'React',
    lead: 'A provider around your app and a hook for your own events.',
    guide: '/integrations/react/',
    guideLabel: 'React guide',
    code: reactSnippet,
  },
  next: {
    label: 'Next.js',
    name: 'Next.js',
    lead: 'A provider in the root layout sends page views on its own. Events from Server Actions and Route Handlers use a backend app’s key.',
    guide: '/integrations/nextjs/',
    guideLabel: 'Next.js guide',
    code: nextSnippet,
  },
  node: {
    label: 'Node.js',
    name: 'Node.js',
    lead: 'One client per process. Calls return at once and never throw; await flush() only where the process may stop right after.',
    guide: '/integrations/node/',
    guideLabel: 'Node.js guide',
    code: (base) => nodeEventSnippet(base),
  },
  go: {
    label: 'Go SDK',
    name: 'the Go SDK',
    lead: 'Fire-and-forget from your backend: create one client at startup and track from anywhere.',
    guide: '/integrations/go-sdk/',
    guideLabel: 'Go SDK guide',
    code: (base) => goEventSnippet(base),
  },
  http: {
    label: 'HTTP API',
    name: 'the HTTP API',
    lead: 'Plain HTTPS requests with the key in a header, from any language.',
    guide: '/integrations/http-api/',
    guideLabel: 'HTTP API guide',
    code: (base) => eventSnippet(base),
  },
}

// Which ways fit a platform, the first one chosen. Native iOS and Android
// SDKs do not exist yet, so mobile apps get the HTTP API alone.
const WAYS_FOR: Record<Platform, Way[]> = {
  web: ['web', 'react', 'next', 'http'],
  backend: ['node', 'go', 'http'],
  other: ['node', 'go', 'http'],
  ios: ['http'],
  android: ['http'],
}

function CopyButton({ text, label = 'Copy', className = 'btn small' }: { text: string; label?: string; className?: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <button
      type="button"
      className={className}
      disabled={!text}
      onClick={() => navigator.clipboard.writeText(text).then(() => setCopied(true))}
    >
      {copied ? 'Copied' : label}
    </button>
  )
}

function KeyModal({ app, created, onRotated, onClose }: {
  app: AppRow
  // Just created: the modal opens on the response, which carries the key.
  created: boolean
  onRotated: () => void
  onClose: () => void
}) {
  const { serverUrl } = useApp()
  const base = serverUrl || window.location.origin
  const [key, setKey] = useState(app.api_key ?? '')
  const [error, setError] = useState<string | null>(null)
  const [rotated, setRotated] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [busy, setBusy] = useState(false)
  const ways = WAYS_FOR[app.platform] ?? ['http']
  const [way, setWay] = useState<Way>(ways[0])

  useEffect(() => {
    if (app.api_key) return
    api.appKey(app.id).then((r) => setKey(r.app.api_key ?? '')).catch((err: Error) => setError(err.message))
  }, [app.id, app.api_key])

  const rotate = () => {
    setBusy(true)
    setError(null)
    api
      .rotateApp(app.id)
      .then((r) => {
        setKey(r.app.api_key ?? '')
        setRotated(true)
        setConfirming(false)
        onRotated()
      })
      .catch((err: Error) => setError(err.message))
      .finally(() => setBusy(false))
  }

  const w = WAYS[way]
  const code = w.code(base).replace('YOUR_API_KEY', key || 'YOUR_API_KEY')
  const prompt = aiPrompt(way, { base, key: key || 'YOUR_API_KEY', app: app.name, platform: app.platform })
  const mobile = app.platform === 'ios' || app.platform === 'android'

  return (
    <Modal
      wide
      title={created ? `${app.name} is ready` : `API key for ${app.name}`}
      sub={`${platformName(app.platform)} app · these two values are all any SDK or the HTTP API needs.`}
      onClose={onClose}
      foot={<button className="btn primary" onClick={onClose}>Done</button>}
    >
      {error && <div className="banner warn">⚠ {error}</div>}
      {rotated && (
        <div className="banner info">
          New key issued. The old one stopped working just now — update every client that used it.
        </div>
      )}

      <div className="key-step">1 · Your connection details</div>
      <div className="field">
        <label>Server URL</label>
        <div className="copy-row">
          <input type="text" className="mono" readOnly value={base} onFocus={(e) => e.target.select()} />
          <CopyButton text={base} />
        </div>
      </div>
      <div className="field">
        <label>API key</label>
        <div className="copy-row">
          <input type="text" className="mono" readOnly value={key || 'Loading…'} onFocus={(e) => e.target.select()} />
          <CopyButton text={key} />
        </div>
        <div className="hint">Keep it in your app's configuration. You can come back here for it any time with Show key.</div>
      </div>

      <div className="key-step">2 · Send data from your app</div>
      {ways.length > 1 && (
        <div className="seg" role="tablist" aria-label="Way in" style={{ marginBottom: 10 }}>
          {ways.map((k) => (
            <button key={k} type="button" role="tab" aria-selected={k === way} className={k === way ? 'on' : ''} onClick={() => setWay(k)}>
              {WAYS[k].label}
            </button>
          ))}
        </div>
      )}
      <div className="key-way">
        {mobile && <>Native iOS and Android SDKs are planned; the HTTP API works from any app today. </>}
        {w.lead}{' '}
        <a className="link" href={docsUrl(w.guide)} target="_blank" rel="noreferrer">{w.guideLabel} →</a>
      </div>
      <pre className="snippet wrap key-code">{code}</pre>
      <CopyButton key={`code-${way}`} text={code} label="Copy code" />

      <div className="ai-box">
        <div className="ai-head">
          <span className="ai-ic" aria-hidden="true">
            {/* Sparkle: "an assistant does it". */}
            <svg width="16" height="16" viewBox="0 0 16 16" fill="currentColor">
              <path d="M8 1.2c.3 2.9 1.9 4.5 4.8 4.8-2.9.3-4.5 1.9-4.8 4.8-.3-2.9-1.9-4.5-4.8-4.8C6.1 5.7 7.7 4.1 8 1.2Z" />
              <path d="M12.6 9.6c.15 1.4.9 2.15 2.3 2.3-1.4.15-2.15.9-2.3 2.3-.15-1.4-.9-2.15-2.3-2.3 1.4-.15 2.15-.9 2.3-2.3Z" opacity="0.75" />
            </svg>
          </span>
          <div className="ai-title">
            <b>Or let your AI assistant do it</b>
            Paste this prompt into Claude Code, Cursor, GitHub Copilot or the AI assistant you use, opened in your
            project. It sets Mixdive up with {w.name}, your server URL and your key, names your signed-in users, and
            agrees the events with you before adding any.
          </div>
          <CopyButton key={`prompt-${way}`} text={prompt} label="Copy prompt" className="btn small primary" />
        </div>
        <pre className="snippet wrap ai-prompt">{prompt}</pre>
        <div className="hint">
          The prompt carries your API key. A key can send data to this server, never read anything from it.
        </div>
      </div>
      <MoreSdks />

      {!created && (
        <div className="key-rotate">
          <div className="key-step">Rotate key</div>
          {confirming ? (
            <>
              <div className="banner warn">
                ⚠ The current key stops working the moment you rotate. Every client sending with it is cut off until
                you give it the new key.
              </div>
              <button className="btn small" onClick={() => setConfirming(false)} disabled={busy}>Cancel</button>{' '}
              <button className="btn small danger" onClick={rotate} disabled={busy}>Rotate key now</button>
            </>
          ) : (
            <>
              <div className="hint" style={{ marginBottom: 8 }}>
                Only if this key leaked. Rotating issues a new key and stops the current one immediately.
              </div>
              <button className="btn small" onClick={() => setConfirming(true)}>Rotate key…</button>
            </>
          )}
        </div>
      )}
    </Modal>
  )
}
