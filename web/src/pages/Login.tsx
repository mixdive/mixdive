import { FormEvent, useState } from 'react'
import { api, DemoSignIn } from '../api'
import Captcha from '../components/Captcha'
import Logo from '../components/Logo'

// Sign-in — in front of every console screen. Nobody signs up: an owner or
// admin adds people under Settings → Members, with a first password. When
// an owner or admin turned the captcha on, the form carries it. A server in
// demo mode (and only one) opens the form filled in with its demo account.
export default function Login({
  onSignedIn,
  captchaSiteKey = '',
  demo = null,
}: {
  onSignedIn: () => void
  captchaSiteKey?: string
  demo?: DemoSignIn | null
}) {
  const [token, setToken] = useState('')
  // Bumped after a refused submit: a captcha token is good for one check.
  const [round, setRound] = useState(0)
  // A demo opens with its account filled in: one click on Sign in.
  const [email, setEmail] = useState(demo?.email ?? '')
  const [password, setPassword] = useState(demo?.password ?? '')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    if (captchaSiteKey && !token) {
      setError('Complete the captcha first.')
      return
    }
    setBusy(true)
    api
      .login(email, password, token || undefined)
      .then(() => onSignedIn())
      .catch((err) => {
        setError(err.message)
        if (captchaSiteKey) setRound((r) => r + 1)
      })
      .finally(() => setBusy(false))
  }

  return (
    <div className="app bare">
      <main className="main">
        <form className="auth-card" onSubmit={submit}>
          <div className="logo">
            <Logo size={26} />
            <b style={{ fontSize: 17 }}>Mixdive</b>
          </div>
          <h1>Sign in</h1>
          <div className="sub">Product analytics for your apps and websites.</div>
          {error && <div className="banner warn">⚠ {error}</div>}
          {demo && (
            <div className="banner info">
              A demo with the sample data of {demo.company}. It is read-only: look at everything, nothing you change is
              saved.
            </div>
          )}
          <div className="field">
            <label>Email</label>
            <input type="email" placeholder="you@company.com" value={email} onChange={(e) => setEmail(e.target.value)} required />
          </div>
          <div className="field">
            <label>Password</label>
            <input type="password" placeholder="••••••••••" value={password} onChange={(e) => setPassword(e.target.value)} required />
          </div>
          {captchaSiteKey && <Captcha siteKey={captchaSiteKey} onToken={setToken} round={round} onError={setError} />}
          <button className="btn primary" style={{ width: '100%', justifyContent: 'center' }} disabled={busy}>
            Sign in
          </button>
          {!demo && (
            <div className="auth-foot">No account, or forgot your password? An owner or admin of your organization can add you or set a new one.</div>
          )}
        </form>
      </main>
    </div>
  )
}
