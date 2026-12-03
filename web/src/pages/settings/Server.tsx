import { FormEvent, useEffect, useState } from 'react'
import { api, ServerSettings, ServerSettingsChange, ServerStatus, UpdateInfo } from '../../api'
import Captcha from '../../components/Captcha'
import { docsUrl } from '../../components/GettingStarted'
import { fmtBytes, fmtDateTime, fmtDayLong, fmtFull } from '../../format'

// Settings → Server, for the organization's owners and admins: the server's
// own settings, which every project on it shares — how much it holds, its
// address, the sign-in captcha, the version and its update check. Every
// card saves through the same partial update (PUT /api/server).
export default function Server() {
  const [status, setStatus] = useState<ServerStatus | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [saved, setSaved] = useState<string | null>(null)

  const load = () => api.server().then(setStatus).catch((err) => setError(err.message))
  useEffect(() => {
    load()
  }, [])

  const save: SaveSettings = (body, what) => {
    setError(null)
    setSaved(null)
    return api
      .saveServer(body)
      .then((r) => {
        setStatus((s) => (s ? { ...s, settings: r.settings } : s))
        setSaved(what)
        if (body.update_check !== undefined) load()
        return r.settings
      })
      .catch((err) => setError(err.message))
  }

  return (
    <>
      {error && <div className="banner warn">⚠ {error}</div>}
      {saved && <div className="banner info">✓ {saved}</div>}
      {status && (
        <>
          <TotalsTiles status={status} />
          <AddressCard status={status} save={save} />
          <CaptchaCard settings={status.settings} save={save} />
          <VersionCard status={status} save={save} />
        </>
      )}
    </>
  )
}

type SaveSettings = (body: ServerSettingsChange, what: string) => Promise<ServerSettings | void>

// releasedOn renders the feed's plain YYYY-MM-DD release date as a local
// date (parsed as given it would be UTC midnight, the previous day west of
// Greenwich).
function releasedOn(s: string): string {
  return /^\d{4}-\d{2}-\d{2}$/.test(s) ? fmtDayLong(`${s}T00:00:00`) : ''
}

// updateLine is the sentence under the update toggle: what the last check
// found, or why there is nothing to report. Deliberately never alarming —
// a server with no egress is a supported installation, not a broken one.
function updateLine(u: UpdateInfo): string {
  if (!u.enabled) return 'Off — this server checks for nothing.'
  const when = u.checked_at && !u.checked_at.startsWith('0001') ? fmtDateTime(u.checked_at) : ''
  if (u.error) return when ? `Couldn't check — ${u.error}. Last tried ${when}.` : `Couldn't check — ${u.error}.`
  if (!u.latest) return 'Checking…'
  if (u.available) {
    const on = releasedOn(u.released)
    return `Mixdive ${u.latest} is out${on ? `, released ${on}` : ''}.`
  }
  return when ? `This is the current version. Checked ${when}.` : 'This is the current version.'
}

// TotalsTiles: how many projects and members the server holds, and the
// database's size with the free disk under it.
function TotalsTiles({ status }: { status: ServerStatus }) {
  return (
    <div className="tiles">
      <div className="tile">
        <div className="label">Projects</div>
        <div className="value">{fmtFull(status.totals.projects)}</div>
      </div>
      <div className="tile">
        <div className="label">Members</div>
        <div className="value">{fmtFull(status.totals.members)}</div>
      </div>
      <div className="tile">
        <div className="label">Database size</div>
        <div className="value">{status.disk.db_bytes > 0 ? fmtBytes(status.disk.db_bytes) : '—'}</div>
        <div className="delta">
          {status.disk.fs_total_bytes > 0
            ? `${fmtBytes(status.disk.fs_total_bytes - status.disk.fs_used_bytes)} free of ${fmtBytes(status.disk.fs_total_bytes)}`
            : 'disk not reported by this MongoDB'}
        </div>
      </div>
    </div>
  )
}

// AddressCard: the server URL — where every app and web tag sends data.
function AddressCard({ status, save }: { status: ServerStatus; save: SaveSettings }) {
  const [serverUrl, setServerUrl] = useState(status.settings.server_url)
  const saveUrl = (e: FormEvent) => {
    e.preventDefault()
    save({ server_url: serverUrl.trim().replace(/\/+$/, '') }, 'Server URL saved.').then((s) => {
      if (s) setServerUrl(s.server_url)
    })
  }
  return (
    <div className="card">
      <h2>Server URL</h2>
      <form onSubmit={saveUrl}>
        <div className="field" style={{ marginBottom: 0 }}>
          <div style={{ display: 'flex', gap: 8 }}>
            <input type="url" value={serverUrl} onChange={(e) => setServerUrl(e.target.value)} required style={{ flex: 1 }} />
            <button className="btn primary">Save</button>
          </div>
          <div className="hint">
            The address every app and web tag sends data to, for every project — the base of every integration
            snippet. The bundled proxy obtains its HTTPS certificate for this name.{' '}
            <a className="link" href={docsUrl('/operate/server-settings/')} target="_blank" rel="noreferrer">More →</a>
          </div>
        </div>
      </form>
    </div>
  )
}

// CaptchaCard: the optional sign-in captcha (Cloudflare Turnstile). Turning it on needs the widget solved with the new site key,
// and the server checks that token with the new secret key before it
// saves anything — a wrong pair can never lock everyone out.
function CaptchaCard({ settings, save }: { settings: ServerSettings; save: SaveSettings }) {
  const [site, setSite] = useState('')
  const [secret, setSecret] = useState('')
  // The site key the test widget renders with — set when the person
  // leaves the field, so the widget does not restart on every keystroke.
  const [testKey, setTestKey] = useState('')
  const [token, setToken] = useState('')
  const [round, setRound] = useState(0)
  const [widgetError, setWidgetError] = useState<string | null>(null)
  const [editing, setEditing] = useState(false)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    setWidgetError(null)
  }, [testKey])

  const turnOn = (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    save({ captcha_site_key: site.trim(), captcha_secret_key: secret.trim(), captcha_token: token }, 'The captcha is on for sign-in.')
      .then((s) => {
        if (s && s.captcha_on) {
          setEditing(false)
          setSite('')
          setSecret('')
          setTestKey('')
        } else {
          setRound((r) => r + 1)
        }
      })
      .finally(() => setBusy(false))
  }

  const on = settings.captcha_on
  return (
    <div className="card">
      <h2>Sign-in captcha</h2>
      <div className="sub">
        Every server limits failed sign-ins on its own: after 10 wrong passwords for one email address, that address
        waits 15 minutes. A captcha adds a check that stops automated sign-in attempts before they start. It uses{' '}
        <a className="link" href="https://www.cloudflare.com/application-services/products/turnstile/" target="_blank" rel="noreferrer">
          Cloudflare Turnstile
        </a>
        , free, and stays off until you enter its keys.
      </div>
      {on && !editing && (
        <div className="kv" style={{ marginBottom: 14 }}>
          <span className="k">Status</span>
          <span>
            <span className="chip mini blue">on</span> for sign-in
          </span>
          <span className="k">Site key</span>
          <span className="mono">{settings.captcha_site_key}</span>
        </div>
      )}
      {(!on || editing) && (
        <form onSubmit={turnOn}>
          <div className="field">
            <label>Site key</label>
            <input type="text" value={site} onChange={(e) => setSite(e.target.value)} onBlur={() => setTestKey(site.trim())} placeholder="0x4AAAAAAA…" />
          </div>
          <div className="field">
            <label>Secret key</label>
            <input type="password" autoComplete="off" value={secret} onChange={(e) => setSecret(e.target.value)} placeholder="0x4AAAAAAA…" />
            <div className="hint">
              From the Turnstile widget in your Cloudflare dashboard. Its hostnames must include this server's address
              ({window.location.hostname}). The secret key is kept in this server's database and never shown again.
            </div>
          </div>
          {testKey && (
            <div className="field">
              <label>Test the keys</label>
              <Captcha siteKey={testKey} onToken={setToken} round={round} onError={setWidgetError} />
              {widgetError && <div className="banner warn">⚠ {widgetError}</div>}
              <div className="hint">Solve it once. The server checks the answer with the secret key before turning anything on.</div>
            </div>
          )}
          <button className="btn primary" disabled={busy || !site.trim() || !secret.trim() || !token}>
            Turn the captcha on
          </button>
          {editing && (
            <button type="button" className="btn" style={{ marginLeft: 8 }} onClick={() => setEditing(false)}>
              Cancel
            </button>
          )}
        </form>
      )}
      {on && !editing && (
        <>
          <button className="btn" onClick={() => setEditing(true)}>Replace keys…</button>{' '}
          <button className="btn" onClick={() => save({ captcha_site_key: '' }, 'The captcha is off.')}>Turn off</button>
        </>
      )}
    </div>
  )
}

// VersionCard: the version this server runs, the build, and the check for
// new versions.
function VersionCard({ status, save }: { status: ServerStatus; save: SaveSettings }) {
  return (
    <div className="card">
      <h2>Mixdive Server</h2>
      <div className="kv">
        <span className="k">Version</span>
        <span>
          <b>v{status.deployment.version}</b>
          {status.update.available ? (
            status.update.notes ? (
              <a className="chip mini blue" href={status.update.notes} target="_blank" rel="noreferrer" style={{ marginLeft: 8, textDecoration: 'none' }}>
                v{status.update.latest} available
              </a>
            ) : (
              <span className="chip mini blue" style={{ marginLeft: 8 }}>v{status.update.latest} available</span>
            )
          ) : status.update.enabled && status.update.latest && !status.update.error ? (
            <span className="chip mini" style={{ marginLeft: 8 }}>up to date</span>
          ) : null}
        </span>
        <span className="k">Build</span>
        <span>
          <span className="mono">{status.deployment.build}</span>
          {status.deployment.committed_at && !status.deployment.committed_at.startsWith('0001')
            ? ` · committed ${fmtDayLong(status.deployment.committed_at)}`
            : ''}
        </span>
        <span className="k">Updates</span>
        <span>
          <label className="check" style={{ display: 'flex' }}>
            <input
              type="checkbox"
              checked={status.update.enabled}
              onChange={(e) => save({ update_check: e.target.checked }, 'Update check saved.')}
              style={{ marginTop: 3 }}
            />
            <span>Check for new versions</span>
          </label>
          <div className="sub" style={{ paddingTop: 4 }}>{updateLine(status.update)}</div>
          <div className="sub" style={{ paddingTop: 2 }}>
            The check reads one file on docs.mixdive.com while you have this page open, and sends nothing about this
            server.{' '}
            <a className="link" href={docsUrl('/operate/install/#upgrading')} target="_blank" rel="noreferrer">How to upgrade →</a>
          </div>
        </span>
      </div>
    </div>
  )
}
