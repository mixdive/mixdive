import { FormEvent, useState } from 'react'
import { api } from '../api'
import Logo from '../components/Logo'

// First-run setup — shown only while the server has no configuration;
// afterwards the endpoint is sealed. It creates the server's organization
// with its first project, and the first account, which becomes the
// organization's owner and is signed in right away. Everyone after that is
// added by an owner or admin under Settings → Members.
export default function Setup({ onDone }: { onDone: (projectId: string) => void }) {
  const [org, setOrg] = useState('')
  const [project, setProject] = useState('')
  // The address clients reach the server at — the base of every SDK and
  // web-tag configuration. Pre-filled with where this page was loaded from,
  // which is right unless Mixdive sits behind a proxy under another name.
  const [serverUrl, setServerUrl] = useState(window.location.origin)
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (password.length < 8) {
      setError('Password must be at least 8 characters.')
      return
    }
    if (password !== confirm) {
      setError('Passwords do not match.')
      return
    }
    setBusy(true)
    setError(null)
    api
      .setup({
        organization: org,
        project,
        server_url: serverUrl.trim().replace(/\/+$/, ''),
        name,
        email,
        password,
      })
      .then((r) => onDone(r.project.id))
      .catch((err) => {
        setError(err.message)
        setBusy(false)
      })
  }

  return (
    <div className="app bare">
      <main className="main">
        <form className="auth-card" style={{ width: 480 }} onSubmit={submit}>
          <div className="logo">
            <Logo size={26} />
            <b style={{ fontSize: 17 }}>Mixdive</b>
          </div>
          <h1>Set up your server</h1>
          <div className="sub">
            One-time setup — this form appears only on a fresh server. You become the owner of its organization, and
            you add everyone else yourself.
          </div>
          {error && <div className="banner warn">⚠ {error}</div>}
          <div className="field">
            <label>Organization name</label>
            <input type="text" placeholder="Acme Inc." value={org} onChange={(e) => setOrg(e.target.value)} maxLength={80} required />
            <div className="hint">Your company or team. You can rename it later.</div>
          </div>
          <div className="field">
            <label>First project</label>
            <input type="text" placeholder="Acme web app" value={project} onChange={(e) => setProject(e.target.value)} maxLength={80} required />
            <div className="hint">One app, website or product. Each project keeps its data apart; you can add more later.</div>
          </div>
          <div className="field">
            <label>Server URL</label>
            <input
              type="url"
              placeholder="https://mixdive.example.com"
              value={serverUrl}
              onChange={(e) => setServerUrl(e.target.value)}
              required
            />
            <div className="hint">
              Taken from this page's address — change it if apps and the web tag reach Mixdive under another name
              (behind a proxy, say). If this server has a domain name pointed at it, enter the https:// address: the
              bundled proxy gets its certificate for that name. Every integration snippet is built on it; you can
              change it later under Settings → Server.
              {serverUrl !== window.location.origin && (
                <>
                  {' '}
                  <a className="link" href="#" onClick={(e) => { e.preventDefault(); setServerUrl(window.location.origin) }}>
                    Use this page's address
                  </a>
                </>
              )}
            </div>
          </div>
          <div className="field">
            <label>Your name</label>
            <input type="text" placeholder="Ada Lovelace" value={name} onChange={(e) => setName(e.target.value)} required />
          </div>
          <div className="field">
            <label>Email</label>
            <input type="email" placeholder="ada@example.com" value={email} onChange={(e) => setEmail(e.target.value)} required />
          </div>
          <div className="field">
            <label>Password</label>
            <input type="password" placeholder="••••••••••" value={password} onChange={(e) => setPassword(e.target.value)} required />
          </div>
          <div className="field">
            <label>Confirm password</label>
            <input type="password" placeholder="••••••••••" value={confirm} onChange={(e) => setConfirm(e.target.value)} required />
          </div>
          <button className="btn primary" style={{ width: '100%', justifyContent: 'center' }} disabled={busy}>
            Complete setup &amp; start
          </button>
          <div className="auth-foot">Nobody can sign up on their own: you add people under Settings → Members.</div>
        </form>
      </main>
    </div>
  )
}
