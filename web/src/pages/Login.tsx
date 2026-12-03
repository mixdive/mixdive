import { FormEvent, useState } from 'react'
import { api } from '../api'
import Captcha from '../components/Captcha'
import Logo from '../components/Logo'

// Sign-in — in front of every console screen. Nobody signs up: an owner or
// admin adds people under Settings → Members, with a first password. When
// an owner or admin turned the captcha on, the form carries it.
export default function Login({ onSignedIn, captchaSiteKey = '' }: { onSignedIn: () => void; captchaSiteKey?: string }) {
  const [token, setToken] = useState('')
  // Bumped after a refused submit: a captcha token is good for one check.
  const [round, setRound] = useState(0)
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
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
          <div className="auth-foot">No account, or forgot your password? An owner or admin of your organization can add you or set a new one.</div>
        </form>
      </main>
    </div>
  )
}
