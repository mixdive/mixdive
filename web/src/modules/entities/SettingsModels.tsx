import { FormEvent, useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, ApiError, ModelRow } from '../../api'
import Modal from '../../components/Modal'
import { fmt, relTime } from '../../format'
import { useApp } from '../../App'

// Settings → Data models. Models cannot be created here: they register
// themselves the first time a client sends one. This panel is where they
// get a readable name.
export default function Models() {
  const navigate = useNavigate()
  const { refreshModels } = useApp()
  const [models, setModels] = useState<ModelRow[] | null>(null)
  const [error, setError] = useState('')
  const [editing, setEditing] = useState<ModelRow | null>(null)

  const load = () => {
    api
      .models()
      .then((r) => {
        setModels(r.models)
        setError('')
      })
      .catch((e) => setError(e instanceof ApiError ? e.message : 'could not load models'))
  }
  useEffect(load, [])

  return (
    <>
      <div className="card" style={{ padding: '8px 20px 6px' }}>
        <h2 style={{ padding: '12px 0 4px' }}>Data models</h2>
        <div className="sub">
          A model is a kind of thing your apps track — a post, an order. They appear here automatically the first
          time a client sends one; there is nothing to define up front. The key is immutable; everything else is
          yours to edit.
        </div>
        {error && <div className="banner warn">⚠ {error}</div>}
        <table>
          <thead>
            <tr>
              <th>Name</th>
              <th>Key</th>
              <th className="num">Records</th>
              <th>Last seen</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {models === null && (
              <tr>
                <td colSpan={5} className="empty-row loading">Loading models…</td>
              </tr>
            )}
            {models !== null && models.length === 0 && (
              <tr>
                <td colSpan={5} className="empty-row">Nothing here yet — send a record and it will appear.</td>
              </tr>
            )}
            {(models ?? []).map((m) => (
              <tr key={m.key}>
                <td>
                  <b>{m.name}</b>
                  {m.builtin && <> <span className="chip mini">built-in</span></>}
                  {m.description && (
                    <div style={{ color: 'var(--muted)', fontSize: 12 }}>{m.description}</div>
                  )}
                </td>
                <td className="mono">{m.key}</td>
                <td className="num">{fmt(m.entities)}</td>
                <td style={{ color: 'var(--ink-2)' }}>{m.builtin ? '—' : relTime(m.last_seen)}</td>
                <td className="num">
                  <button
                    className="btn small"
                    onClick={() =>
                      m.builtin ? navigate('/users') : navigate(`/models/${encodeURIComponent(m.key)}`)
                    }
                  >
                    Open
                  </button>{' '}
                  {!m.builtin && (
                    <button className="btn small" onClick={() => setEditing(m)}>
                      Edit
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {editing && (
        <EditModelModal
          model={editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            load()
            refreshModels()
          }}
        />
      )}
    </>
  )
}

// Edit-model modal: display name and description — the flags and the
// collected-fields list are events-only surfaces.
function EditModelModal({
  model,
  onClose,
  onSaved,
}: {
  model: ModelRow
  onClose: () => void
  onSaved: () => void
}) {
  const [name, setName] = useState(model.name)
  const [description, setDescription] = useState(model.description)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const save = (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    api
      .updateModel(model.key, { display_name: name, description })
      .then(() => {
        onSaved()
        onClose()
      })
      .catch((err) => setError(err instanceof ApiError ? err.message : 'could not save'))
      .finally(() => setBusy(false))
  }

  return (
    <Modal
      title="Edit model"
      sub="Models are created automatically when clients send records. Here you give them meaning."
      onClose={onClose}
      foot={
        <>
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn primary" onClick={save} disabled={busy}>Save</button>
        </>
      }
    >
      {error && <div className="banner warn">⚠ {error}</div>}
      <div className="field">
        <label>
          Key <span style={{ fontWeight: 400, color: 'var(--muted)' }}>(unique, immutable — as sent by clients)</span>
        </label>
        <input
          type="text"
          className="mono"
          value={model.key}
          disabled
          style={{ background: 'var(--page)', color: 'var(--muted)' }}
        />
      </div>
      <div className="field">
        <label>Display name</label>
        <input type="text" value={name} onChange={(e) => setName(e.target.value)} />
      </div>
      <div className="field">
        <label>Description</label>
        <textarea rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
      </div>
    </Modal>
  )
}
