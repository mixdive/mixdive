import { FormEvent, useEffect, useState } from 'react'
import { useApp } from '../../App'
import Loading from '../../components/Loading'
import { docsUrl } from '../../components/GettingStarted'
import { FbSettings, FbSettingsChange, feedbackApi } from './api'
import './feedback.css'

// Settings → Feedback portal (project): where the portal lives, what it
// says, and the sign-in through the company's own app. The portal opens
// only with an address and a connected sign-in; the server refuses
// anything else.

function CopyButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <button type="button" className="btn small" disabled={!text} onClick={() => navigator.clipboard.writeText(text).then(() => setCopied(true))}>
      {copied ? 'Copied' : 'Copy'}
    </button>
  )
}

// newSecret makes a signing secret in the browser: 32 random bytes,
// base64url — the format the server generates too.
function newSecret(): string {
  const b = crypto.getRandomValues(new Uint8Array(32))
  return btoa(String.fromCharCode(...b)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

// goSnippet uses the Go SDK, which checks the callback against the
// portal's addresses: its own domain, and its page on the server (a path
// there allows that portal's pages and nothing else on the server).
function goSnippet(portals: string[]): string {
  return `import "github.com/mixdive/mixdive-go"

// Your sign-in page for the portal. The person is signed in to your
// app here, as on any other page of it.
func feedbackSignIn(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	back, err := mixdive.NewFeedbackSignIn(user.Id).
		SetName(user.Name).
		SetPicture(user.PhotoUrl).
		RedirectURL(os.Getenv("MIXDIVE_FEEDBACK_SECRET"), r.URL.Query().Get("callback_url"),
			// Where the portal answers: people are sent back only there.
			${portals.map((p) => `"${p}"`).join(', ')})
	if errors.Is(err, mixdive.ErrFeedbackCallback) {
		http.Error(w, "unknown portal", http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, "try again", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, back, http.StatusFound)
}`
}

function nodeSnippet(origins: string[]): string {
  return `import { createHmac } from 'node:crypto'

const b64 = (v) => Buffer.from(JSON.stringify(v)).toString('base64url')

// The portal's sign-in token: a JSON Web Token signed with the secret.
function feedbackToken(user) {
  const head = b64({ alg: 'HS256', typ: 'JWT' })
  const claims = b64({ userId: user.id, username: user.name, photoUrl: user.photo,
    exp: Math.floor(Date.now() / 1000) + 600 })
  const sig = createHmac('sha256', process.env.MIXDIVE_FEEDBACK_SECRET)
    .update(head + '.' + claims).digest('base64url')
  return head + '.' + claims + '.' + sig
}

// Where the portal answers: people are sent back only there.
const portalOrigins = [${origins.map((o) => `'${o}'`).join(', ')}]

// Your sign-in page for the portal, behind your app's own sign-in.
app.get('/feedback-sign-in', requireUser, (req, res) => {
  const back = String(req.query.callback_url || '')
  let origin = ''
  try { origin = new URL(back).origin } catch {}
  if (!portalOrigins.includes(origin)) return res.status(400).end()
  const sep = back.includes('?') ? '&' : '?'
  res.redirect(back + sep + 'auth.custom=' + encodeURIComponent(feedbackToken(req.user)))
})`
}

// DomainHint says where the portal's own domain stands: what to point at
// this server, whether the portal answers there yet, and what happens to
// the address above.
function DomainHint({ st, domain }: { st: FbSettings; domain: string }) {
  const target = st.server_host ? <span className="mono">{st.server_host}</span> : 'this server'
  if (!domain) {
    return (
      <div className="hint">
        Serve the portal on a name of yours, like feedback.example.com, instead of the address above. Point it at
        this server first: a CNAME record to {target}.
      </div>
    )
  }
  if (domain !== st.domain) {
    return (
      <div className="hint">
        Point <span className="mono">{domain}</span> at this server (a CNAME record to {target}), then save. The address
        above keeps working until the portal answers on the new name.
      </div>
    )
  }
  if (st.domain_live) {
    return (
      <div className="hint">
        <span className="fb-live">Live.</span> People reach the portal at{' '}
        <a className="link" href={st.domain_url} target="_blank" rel="noreferrer">{st.domain_url}</a>, and the address above
        forwards there.
      </div>
    )
  }
  return (
    <div className="hint">
      Waiting for the first visit on{' '}
      <a className="link" href={st.domain_url} target="_blank" rel="noreferrer">{st.domain_url}</a>. Point the name at this
      server (a CNAME record to {target}) and open it: once it answers over HTTPS, the address above forwards there. The
      Docker Compose install gets the certificate on that first visit; behind another proxy, add the name there too.
    </div>
  )
}

export default function SettingsFeedback() {
  const { demo } = useApp()
  const [st, setSt] = useState<FbSettings | null>(null)
  const [form, setForm] = useState<FbSettingsChange>({})
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [showSecret, setShowSecret] = useState(false)
  const [lang, setLang] = useState<'go' | 'node'>('go')

  const apply = (s: FbSettings) => {
    setSt(s)
    setForm({
      on: s.on, public: s.public, slug: s.slug || s.suggested_slug, domain: s.domain, title: s.title, intro: s.intro, logo: s.logo,
      sign_in_url: s.sign_in_url, sign_in_label: s.sign_in_label, secret: s.secret,
    })
  }
  useEffect(() => {
    feedbackApi
      .settings()
      .then(apply)
      .catch((e: Error) => setMsg({ ok: false, text: e.message }))
  }, [])

  const save = (change: FbSettingsChange, done: string) => {
    setBusy(true)
    setMsg(null)
    feedbackApi
      .saveSettings(change)
      .then((s) => {
        apply(s)
        setMsg({ ok: true, text: done })
      })
      .catch((err: Error) => setMsg({ ok: false, text: err.message }))
      .finally(() => setBusy(false))
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save(form, form.on ? 'Saved. Your portal is open.' : 'Saved. The portal stays closed until you open it.')
  }

  if (!st) return msg ? <div className="banner warn">⚠ {msg.text}</div> : <Loading />

  const set = <K extends keyof FbSettingsChange>(k: K, v: FbSettingsChange[K]) => setForm((f) => ({ ...f, [k]: v }))
  const base = (st.server_url || window.location.origin).replace(/\/$/, '')
  const address = `${base}/feedback/${form.slug || st.suggested_slug}`
  const ready = !!(form.slug && form.sign_in_url && form.secret)
  const domain = (form.domain ?? '').trim().toLowerCase().replace(/^https?:\/\//, '').replace(/\/+$/, '')
  // The origins the portal answers on, for the sign-in page's check: the
  // server's address, and the portal's domain when it has one.
  let own = base
  try {
    own = new URL(base).origin
  } catch {
    // keep the address as given
  }
  const origins = [own, ...(domain ? [`https://${domain}`] : [])]
  const portals = [...(domain ? [`https://${domain}`] : []), address]

  return (
    <form onSubmit={submit}>
      {demo && <div className="banner info">In the demo, nothing here is saved, and the sample portal signs nobody in.</div>}
      <div className="card">
        <div className="ai-head">
          <div>
            <h2>Your feedback portal</h2>
            <div className="sub">
              A board where your users post requests and vote on each other's, signed in with their account in your app.
              Give it an address, link to it from your app, and the requests show up under Feedback analytics → Requests.
            </div>
          </div>
          <span className={`ai-status ${st.on ? 'on' : 'off'}`}>
            <i aria-hidden="true" />
            {st.on ? 'Open' : 'Closed'}
          </span>
        </div>

        <div className="field">
          <label htmlFor="fb-slug">Address</label>
          <div className="fb-url">
            <span className="fb-prefix" title={`${base}/feedback/`}>{base}/feedback/</span>
            <input id="fb-slug" type="text" value={form.slug ?? ''} onChange={(e) => set('slug', e.target.value.toLowerCase())} placeholder={st.suggested_slug} />
          </div>
          <div className="hint">
            {st.domain_live && domain === st.domain ? (
              <>Lowercase letters, digits and dashes. It forwards to your domain below.</>
            ) : (
              <>
                Lowercase letters, digits and dashes. This is the link you give your users:{' '}
                {st.on && st.slug ? (
                  <a className="link" href={st.portal_url} target="_blank" rel="noreferrer">{st.portal_url}</a>
                ) : (
                  <span className="mono">{address}</span>
                )}
              </>
            )}
          </div>
        </div>
        <div className="field">
          <label htmlFor="fb-domain">
            Your own domain <span className="muted">(optional)</span>
          </label>
          <input id="fb-domain" type="text" inputMode="url" autoComplete="off" spellCheck={false} value={form.domain ?? ''}
            onChange={(e) => set('domain', e.target.value)} placeholder="feedback.example.com" />
          <DomainHint st={st} domain={domain} />
        </div>
        <div className="field">
          <label htmlFor="fb-title">Title</label>
          <input id="fb-title" type="text" value={form.title ?? ''} onChange={(e) => set('title', e.target.value)} maxLength={120} />
        </div>
        <div className="field">
          <label htmlFor="fb-intro">Introduction</label>
          <textarea id="fb-intro" rows={3} value={form.intro ?? ''} onChange={(e) => set('intro', e.target.value)} maxLength={600}
            placeholder="Tell us what would make the product better for you, and vote for the ideas you want most." />
        </div>
        <div className="field">
          <label htmlFor="fb-logo">Logo</label>
          <input id="fb-logo" type="url" value={form.logo ?? ''} onChange={(e) => set('logo', e.target.value)} placeholder="https://…/logo.png" />
          <div className="hint">An https address of a square image, shown beside the title.</div>
        </div>
        <div className="field">
          <label className="check">
            <input type="checkbox" checked={!!form.public} onChange={(e) => set('public', e.target.checked)} />
            <span>
              <b>Anyone with the link can read the board.</b> Posting and voting always take a sign-in. Off, the board asks
              everyone to sign in first.
            </span>
          </label>
        </div>
      </div>

      <div className="card">
        <h2>Sign-in through your app</h2>
        <div className="sub">
          Your users never make an account here: the portal sends them to a page of your app, your app signs them in as
          usual and sends them back with a short-lived token signed with the secret below. The token names the person with
          the user id your app sends Mixdive, so every request lines up with that person's analytics.
        </div>
        <ol className="fb-steps">
          <li>The portal opens <span className="mono">your sign-in page?callback_url=…</span></li>
          <li>Your app sends the person back to that <span className="mono">callback_url</span> with <span className="mono">auth.custom=&lt;token&gt;</span> added.</li>
          <li>The token is a JSON Web Token (HS256) with <span className="mono">userId</span>, and optionally <span className="mono">username</span>, <span className="mono">photoUrl</span> and <span className="mono">exp</span>.</li>
        </ol>
        <div className="field">
          <label htmlFor="fb-signin">Your sign-in page</label>
          <input id="fb-signin" type="url" value={form.sign_in_url ?? ''} onChange={(e) => set('sign_in_url', e.target.value)} placeholder="https://app.example.com/feedback-sign-in" />
        </div>
        <div className="field">
          <label htmlFor="fb-label">Button text</label>
          <input id="fb-label" type="text" value={form.sign_in_label ?? ''} onChange={(e) => set('sign_in_label', e.target.value)} placeholder="Sign in" maxLength={120} />
        </div>
        <div className="field">
          <label htmlFor="fb-secret">Secret</label>
          <div className="fb-secret">
            <input id="fb-secret" className="mono" type={showSecret ? 'text' : 'password'} autoComplete="off" value={form.secret ?? ''}
              onChange={(e) => set('secret', e.target.value)} placeholder="Generate one, or paste the one your app already uses" />
            <button type="button" className="btn small" onClick={() => setShowSecret((v) => !v)}>{showSecret ? 'Hide' : 'Show'}</button>
            <CopyButton text={form.secret ?? ''} />
          </div>
          <div className="hint">
            Keep it in your app's server configuration, never in a browser or a mobile app.{' '}
            <button type="button" className="linkbtn" disabled={busy}
              onClick={() => {
                set('secret', newSecret())
                setShowSecret(true)
              }}>
              {form.secret ? 'Replace it with a new one' : 'Generate a secret'}
            </button>
            {st.secret && form.secret !== st.secret && (
              <> Once you save, tokens signed with the old secret stop working: update your app at the same time.</>
            )}
          </div>
        </div>

        <div className="seg" role="tablist" aria-label="Language" style={{ marginBottom: 10 }}>
          {(['go', 'node'] as const).map((k) => (
            <button key={k} type="button" className={lang === k ? 'on' : ''} onClick={() => setLang(k)}>
              {k === 'go' ? 'Go' : 'Node.js'}
            </button>
          ))}
        </div>
        <pre className="snippet wrap">{lang === 'go' ? goSnippet(portals) : nodeSnippet(origins)}</pre>
        <div className="hint" style={{ marginTop: 6 }}>
          The earlier Mixdive feedback platform's token works here unchanged.{' '}
          <a className="link" href={docsUrl('/console/feedback/')} target="_blank" rel="noreferrer">The full guide →</a>
        </div>
      </div>

      <div className="card">
        <div className="field" style={{ marginBottom: 10 }}>
          <label className="check">
            <input type="checkbox" checked={!!form.on} onChange={(e) => set('on', e.target.checked)} />
            <span>
              <b>Open the portal.</b>{' '}
              {ready ? 'People reach it at the address above.' : 'It opens once it has an address, your sign-in page and a secret.'}
            </span>
          </label>
        </div>
        {msg && <div className={`banner ${msg.ok ? 'info' : 'warn'}`}>{msg.ok ? msg.text : `⚠ ${msg.text}`}</div>}
        <div className="ai-save">
          <button className="btn primary" disabled={busy || (!!form.on && !ready)}>
            Save
          </button>
        </div>
      </div>
    </form>
  )
}
