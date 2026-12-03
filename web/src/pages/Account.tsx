import { FormEvent, useEffect, useState } from 'react'
import { api, Me } from '../api'
import PlatformFrame from '../components/PlatformFrame'

// The account page: the signed-in person's own name and password, and
// their role in the organization. A forgotten password is set again by an
// owner or admin under Settings → Members — there is no reset mail.
export default function AccountPage({ me, onLogout }: { me: Me; onLogout: () => void }) {
  const [name, setName] = useState(me.user.name)
  const [nameSaved, setNameSaved] = useState(false)
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [pwSaved, setPwSaved] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    document.title = 'Mixdive - Account'
  }, [])

  const saveName = (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    setNameSaved(false)
    api
      .updateAccount({ name })
      .then(() => setNameSaved(true))
      .catch((err) => setError(err.message))
  }
  const savePassword = (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    setPwSaved(false)
    if (next.length < 8) {
      setError('The new password needs at least 8 characters.')
      return
    }
    if (next !== confirm) {
      setError('The new passwords do not match.')
      return
    }
    api
      .updateAccount({ password: next, current_password: current })
      .then(() => {
        setPwSaved(true)
        setCurrent('')
        setNext('')
        setConfirm('')
      })
      .catch((err) => setError(err.message))
  }

  return (
    <PlatformFrame user={me.user} onLogout={onLogout}>
      <section style={{ maxWidth: 640 }}>
        <h1>Account</h1>
        <div className="page-sub">{me.user.email}</div>
        {error && <div className="banner warn">⚠ {error}</div>}
        <form className="card" onSubmit={saveName}>
          <h2>Name</h2>
          <div className="field">
            <label>Your name</label>
            <input type="text" value={name} onChange={(e) => setName(e.target.value)} required />
          </div>
          <button className="btn primary">Save</button>
          {nameSaved && <span style={{ marginLeft: 10, fontSize: 12.5, color: 'var(--good-text)' }}>Saved.</span>}
        </form>
        <form className="card" onSubmit={savePassword}>
          <h2>Password</h2>
          <div className="field">
            <label>Current password</label>
            <input type="password" value={current} onChange={(e) => setCurrent(e.target.value)} required />
          </div>
          <div className="field">
            <label>New password</label>
            <input type="password" value={next} onChange={(e) => setNext(e.target.value)} required />
          </div>
          <div className="field">
            <label>Confirm new password</label>
            <input type="password" value={confirm} onChange={(e) => setConfirm(e.target.value)} required />
          </div>
          <button className="btn primary">Change password</button>
          {pwSaved && <span style={{ marginLeft: 10, fontSize: 12.5, color: 'var(--good-text)' }}>Changed.</span>}
        </form>
        <div className="card">
          <h2>Organization</h2>
          <div className="sub">Your role covers every project of the organization.</div>
          <table>
            <tbody>
              {me.organizations.map((o) => (
                <tr key={o.id}>
                  <td><b>{o.name}</b></td>
                  <td><span className={`chip${o.role === 'member' ? '' : ' blue'}`}>{o.role}</span></td>
                  <td className="muted">{o.projects.length} project{o.projects.length === 1 ? '' : 's'}</td>
                  <td style={{ textAlign: 'right' }}>
                    {o.projects[0] && <a className="link" href={`/p/${encodeURIComponent(o.projects[0].id)}/`}>Open →</a>}
                  </td>
                </tr>
              ))}
              {me.organizations.length === 0 && (
                <tr><td className="empty-row">You are not a member of the organization. Ask an owner or admin to add you.</td></tr>
              )}
            </tbody>
          </table>
        </div>
      </section>
    </PlatformFrame>
  )
}
