import { useState } from 'react'
import { api, ModuleRow } from '../api'
import Logo from '../components/Logo'
import { MODULES } from '../modules'

// The welcome screen: the first thing an admin sees after the first
// sign-in — a full-page, marketing-style pitch of every feature module,
// each its own product running on the Mixdive system. Cards toggle by click, dependencies cascade both ways, and the
// first save hands over to the console; afterwards Settings → Modules is
// the management surface and this screen never returns. No app or API key
// is created here — the admin creates the first app under Settings → Apps.
export default function Welcome({
  projectName,
  modules,
  onDone,
}: {
  projectName: string
  modules: ModuleRow[]
  onDone: (modules: ModuleRow[]) => void
}) {
  // What the project starts with: every module, except the ones that
  // start switched off (the feedback portal) — a click adds them.
  const [selected, setSelected] = useState<Record<string, boolean>>(
    Object.fromEntries(modules.map((m) => [m.key, m.enabled])),
  )
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  // Dependencies cascade both ways: selecting a module selects what it
  // requires; deselecting one deselects everything that requires it.
  const toggle = (key: string) =>
    setSelected((cur) => {
      const next = { ...cur }
      const apply = (k: string, v: boolean) => {
        next[k] = v
        const m = modules.find((x) => x.key === k)
        if (v) m?.requires.forEach((req) => apply(req, true))
        else modules.filter((o) => o.requires.includes(k)).forEach((o) => apply(o.key, false))
      }
      apply(key, !cur[key])
      return next
    })

  const chosenCount = modules.filter((m) => selected[m.key]).length
  const titleOf = (key: string) => modules.find((m) => m.key === key)?.title ?? key

  const start = () => {
    setBusy(true)
    setError(null)
    const disabled = modules.filter((m) => !selected[m.key]).map((m) => m.key)
    api
      .saveModules(disabled)
      .then((r) => onDone(r.modules))
      .catch((err) => {
        setError(err.message)
        setBusy(false)
      })
  }

  return (
    <div className="welcome">
      <div className="welcome-inner">
        <div className="logo" style={{ justifyContent: 'center' }}>
          <Logo size={26} />
          <b style={{ fontSize: 17 }}>Mixdive</b>
        </div>
        <h1>Welcome{projectName ? ` to ${projectName}` : ''}.</h1>
        <p className="welcome-sub">
          Mixdive is built from modules — each one a product of its own, all running on your
          server. Turn on what you need, skip what you don't. You can change your mind anytime in
          Settings&nbsp;→&nbsp;Modules.
        </p>

        {error && <div className="banner warn" style={{ maxWidth: 560, margin: '0 auto 18px' }}>⚠ {error}</div>}

        <div className="feat-grid">
          {modules.map((m) => {
            const manifest = MODULES.find((x) => x.key === m.key)
            const on = !!selected[m.key]
            return (
              <button
                type="button"
                key={m.key}
                className={`feat-card${on ? ' on' : ''}`}
                onClick={() => toggle(m.key)}
                aria-pressed={on}
              >
                <span className="feat-check" aria-hidden="true">
                  {on ? (
                    <svg width="12" height="12" viewBox="0 0 12 12" fill="none">
                      <path d="M2.2 6.4 4.8 9l5-6" stroke="#fff" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
                    </svg>
                  ) : null}
                </span>
                <span className="feat-ic">{manifest?.icon}</span>
                <span className="feat-title">{m.title}</span>
                <span className="feat-tagline">{m.tagline}</span>
                <span className="feat-desc">{m.description}</span>
                <span className="feat-list">
                  {(manifest?.highlights ?? []).map((h) => (
                    <span key={h}>
                      <svg width="11" height="11" viewBox="0 0 12 12" fill="none" aria-hidden="true">
                        <path d="M2.2 6.4 4.8 9l5-6" stroke="var(--good)" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
                      </svg>
                      {h}
                    </span>
                  ))}
                </span>
                {m.requires.length > 0 && (
                  <span className="feat-req">Works with {m.requires.map(titleOf).join(' + ')}</span>
                )}
              </button>
            )
          })}
        </div>

        <div className="welcome-cta">
          <button className="btn primary" disabled={busy || chosenCount === 0} onClick={start}>
            {chosenCount === modules.length
              ? 'Start with everything on'
              : `Start with ${chosenCount} of ${modules.length} modules`}
          </button>
          <div className="welcome-note">
            {chosenCount === 0
              ? 'Pick at least one module to start with.'
              : 'Next: create an app under Settings → Apps to get your first API key.'}
          </div>
        </div>
      </div>
    </div>
  )
}
