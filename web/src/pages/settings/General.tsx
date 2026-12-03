import { FormEvent, useEffect, useState } from 'react'
import { api } from '../../api'
import { useApp } from '../../App'
import Modal from '../../components/Modal'

// Settings → General: the project's name, and deleting the project. The
// server URL its integrations use is the server's (Settings → Server), and
// the key dialog under Apps & API keys shows it; the raw-event retention
// window is on Settings → Storage, beside the figures it governs.
export default function General() {
  const { setProjectName, project } = useApp()
  const [name, setName] = useState('')
  const [saved, setSaved] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [deleting, setDeleting] = useState(false)

  useEffect(() => {
    api.general().then((g) => setName(g.project_name)).catch(() => {})
  }, [])

  const save = (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setSaved(false)
    setError(null)
    api
      .saveGeneral({ project_name: name })
      .then((g) => {
        setProjectName(g.project_name)
        setSaved(true)
      })
      .catch((err) => setError(err.message))
      .finally(() => setBusy(false))
  }

  return (
    <>
      <form className="card" onSubmit={save}>
        <h2>Project</h2>
        <div className="sub">
          A project of {project.org_name}, with its own apps, keys and data — no other project can see them.
        </div>
        {error && <div className="banner warn">⚠ {error}</div>}
        <div className="field">
          <label>Project name</label>
          <input type="text" value={name} maxLength={80} onChange={(e) => setName(e.target.value)} required />
          <div className="hint">Shown in the sidebar, the project switcher and the browser tab.</div>
        </div>
        <button className="btn primary" disabled={busy}>Save</button>
        {saved && <span style={{ marginLeft: 10, fontSize: 12.5, color: 'var(--good-text)' }}>Saved.</span>}
      </form>

      <div className="card danger">
        <h2>Delete this project</h2>
        <div className="sub">
          Removes the project, its apps and API keys, and all of its data. Its keys stop working at once; the data
          is deleted in the background. The organization's other projects are not touched.
        </div>
        <button className="btn danger" onClick={() => setDeleting(true)}>Delete project…</button>
      </div>
      {deleting && <DeleteProject name={project.name} onClose={() => setDeleting(false)} />}
    </>
  )
}

function DeleteProject({ name, onClose }: { name: string; onClose: () => void }) {
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const run = () => {
    setBusy(true)
    setError(null)
    api
      .deleteProject(confirm)
      .then(() => window.location.assign('/'))
      .catch((err) => {
        setError(err.message)
        setBusy(false)
      })
  }
  return (
    <Modal
      title="Delete this project?"
      sub="This cannot be undone."
      onClose={onClose}
      foot={
        <>
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn danger" disabled={busy || confirm !== name} onClick={run}>Delete project</button>
        </>
      }
    >
      {error && <div className="banner warn">⚠ {error}</div>}
      <div className="banner warn">⚠ Every event, user, record, report and API key of <b>{name}</b> goes.</div>
      <div className="field">
        <label>Type the project name to confirm</label>
        <input
          autoFocus
          type="text"
          placeholder={name}
          value={confirm}
          onChange={(e) => setConfirm(e.target.value)}
          onKeyDown={(e) => e.key === 'Enter' && confirm === name && run()}
        />
      </div>
    </Modal>
  )
}
