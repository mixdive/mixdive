import { FormEvent, useState } from 'react'
import { api, OrgSummary } from '../api'
import Logo from '../components/Logo'

// What a signed-in account sees when there is no project to open: the
// organization's projects were all deleted, or the account belongs to no
// organization (on a database from an earlier version). An owner or admin
// creates a project here; anyone else is told whom to ask.
export default function Onboarding({ org, onLogout }: { org?: OrgSummary; onLogout: () => void }) {
  const [project, setProject] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const canCreate = !!org && (org.role === 'owner' || org.role === 'admin')

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!org) return
    setBusy(true)
    setError(null)
    api
      .createProject(org.id, project)
      .then((r) => window.location.assign(`/p/${r.project.id}/`))
      .catch((err) => {
        setError(err.message)
        setBusy(false)
      })
  }

  return (
    <div className="app bare">
      <main className="main">
        <form className="auth-card" style={{ width: 440 }} onSubmit={submit}>
          <div className="logo">
            <Logo size={26} />
            <b style={{ fontSize: 17 }}>Mixdive</b>
          </div>
          <h1>{canCreate ? 'Create a project' : 'No project to open yet'}</h1>
          <div className="sub">
            {canCreate
              ? `${org!.name} has no project. A project keeps one app, website or product's data apart, and everyone in the organization can open it.`
              : org
                ? `${org.name} has no project yet. An owner or admin can create one.`
                : 'Your account does not belong to this server’s organization. Ask an owner or admin to add you under Settings → Members.'}
          </div>
          {error && <div className="banner warn">⚠ {error}</div>}
          {canCreate && (
            <>
              <div className="field">
                <label>Project name</label>
                <input type="text" placeholder="Acme web app" value={project} onChange={(e) => setProject(e.target.value)} maxLength={80} required />
                <div className="hint">You can rename it later.</div>
              </div>
              <button className="btn primary" style={{ width: '100%', justifyContent: 'center' }} disabled={busy}>
                Create project
              </button>
            </>
          )}
          <div className="auth-foot">
            <a className="link" href="/" onClick={(e) => { e.preventDefault(); onLogout() }}>
              Sign out
            </a>
          </div>
        </form>
      </main>
    </div>
  )
}
