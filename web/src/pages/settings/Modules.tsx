import { useEffect, useState } from 'react'
import { api, ModuleRow } from '../../api'
import { useApp } from '../../App'
import Loading from '../../components/Loading'

// Settings → Modules: each module of Mixdive is presented as its own
// product running on the system, with what it does, why to use it, and an
// instant-saving toggle (like the per-property Report toggle). An enabled module's screens join the menu; a disabled
// one is not processed and not shown, while data it already stored stays
// and ages out through the retention window.
export default function Modules() {
  const { refreshFeatures } = useApp()
  const [rows, setRows] = useState<ModuleRow[] | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api.modules().then((r) => setRows(r.modules)).catch((e) => setError(e.message))
  }, [])

  if (error) return <div className="card"><h2>Modules</h2><div className="sub">{error}</div></div>
  if (!rows) return <Loading />

  const titleOf = (key: string) => rows.find((m) => m.key === key)?.title ?? key

  const toggle = (key: string, enable: boolean) => {
    // Dependencies cascade both ways: enabling a module enables what
    // it requires; disabling one disables everything that requires it. The
    // server validates the same rule, so a race cannot store a broken set.
    const next = rows.map((m) => ({ ...m }))
    const byKey = new Map(next.map((m) => [m.key, m]))
    const setEnabled = (k: string, v: boolean) => {
      const m = byKey.get(k)
      if (!m || m.enabled === v) return
      m.enabled = v
      if (v) m.requires.forEach((req) => setEnabled(req, true))
      else next.filter((o) => o.requires.includes(k)).forEach((o) => setEnabled(o.key, false))
    }
    setEnabled(key, enable)
    const disabled = next.filter((m) => !m.enabled).map((m) => m.key)
    setRows(next) // optimistic — the toggle answers immediately
    api
      .saveModules(disabled)
      .then((r) => {
        setRows(r.modules)
        refreshFeatures() // the sidebar and routes reshape right away
      })
      .catch((e) => {
        setError(e.message)
        api.modules().then((r) => setRows(r.modules)).catch(() => {})
      })
  }

  return (
    <>
      <div className="card" style={{ paddingBottom: 10 }}>
        <h2>Modules</h2>
        <div className="sub">
          Mixdive is built from modules — enable what you need, remove what you don't.
          A disabled module stops processing and its screens leave the menu; data it already
          stored stays until the retention window removes it. Sending apps never break: their
          payloads are accepted and ignored.
        </div>
      </div>
      {rows.map((m) => (
        <div className="card" key={m.key}>
          <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 16 }}>
            <div>
              <h2 style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                {m.title}
                <span className={`chip mini${m.enabled ? ' blue' : ''}`}>{m.enabled ? 'enabled' : 'disabled'}</span>
              </h2>
              <div className="sub">{m.tagline}</div>
            </div>
            <label className="check" style={{ whiteSpace: 'nowrap', marginTop: 2 }}>
              <input
                type="checkbox"
                checked={m.enabled}
                onChange={(e) => toggle(m.key, e.target.checked)}
                style={{ marginTop: 3 }}
              />
              <span>Enabled</span>
            </label>
          </div>
          <div className="sub" style={{ paddingTop: 6 }}>{m.description}</div>
          <div className="sub" style={{ paddingTop: 4, paddingBottom: 6 }}>{m.why}</div>
          {m.requires.length > 0 && (
            <div className="sub" style={{ paddingBottom: 6 }}>
              Requires {m.requires.map(titleOf).join(', ')} — disabling that disables this too.
            </div>
          )}
        </div>
      ))}
    </>
  )
}
