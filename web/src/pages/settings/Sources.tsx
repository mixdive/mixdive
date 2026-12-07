import { FormEvent, useEffect, useState } from 'react'
import { api, AppRow, GitHubRepo, GitHubSource } from '../../api'
import { whenShort } from '../../askFormat'
import Loading from '../../components/Loading'
import { docsUrl } from '../../components/GettingStarted'

// Settings → Sources: where the project's timeline is filled from outside
// the console. GitHub releases (a repository per app, read once an hour)
// and the timeline API a deploy script calls with a backend key.

export default function Sources() {
  const [gh, setGh] = useState<GitHubSource | null>(null)
  const [timelineUrl, setTimelineUrl] = useState('')
  const [apps, setApps] = useState<AppRow[]>([])
  const [repos, setRepos] = useState<GitHubRepo[]>([])
  const [token, setToken] = useState('')
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [demo, setDemo] = useState(false)

  const apply = (g: GitHubSource) => {
    setGh(g)
    setRepos(g.repos.length ? g.repos : [{ repo: '', app_id: '' }])
    setToken('')
  }
  useEffect(() => {
    api
      .sources()
      .then((r) => {
        apply(r.github)
        setTimelineUrl(r.timeline_url || window.location.origin + '/ingest/timeline')
      })
      .catch((e: Error) => setMsg({ ok: false, text: e.message }))
    api
      .apps()
      .then((r) => setApps(r.apps))
      .catch(() => {})
    api
      .setupStatus()
      .then((st) => setDemo(!!st.demo))
      .catch(() => {})
  }, [])

  const save = (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setMsg(null)
    api
      .saveGitHub({ repos: repos.filter((r) => r.repo.trim()), ...(token.trim() ? { token: token.trim() } : {}) })
      .then((g) => {
        apply(g)
        setMsg({ ok: true, text: 'Saved. Releases are read within the hour, or now with "Read releases now".' })
      })
      .catch((err: Error) => setMsg({ ok: false, text: err.message }))
      .finally(() => setBusy(false))
  }
  const sync = () => {
    setBusy(true)
    setMsg(null)
    api
      .syncGitHub()
      .then((r) => {
        apply(r.github)
        setMsg(r.error ? { ok: false, text: r.error } : { ok: true, text: `Read ${r.read} releases.` })
      })
      .catch((err: Error) => setMsg({ ok: false, text: err.message }))
      .finally(() => setBusy(false))
  }

  if (!gh) return msg ? <div className="banner warn">⚠ {msg.text}</div> : <Loading />
  const backend = apps.find((a) => a.platform === 'backend' || a.platform === 'other')
  const curl = `curl -X POST ${timelineUrl} \\
  -H "X-Api-Key: ${backend ? 'YOUR_BACKEND_KEY' : 'A_BACKEND_APP_KEY'}" \\
  -H "Content-Type: application/json" \\
  -d '{"id":"deploy-4812","kind":"release","title":"Web 2.3.0","description":"New onboarding step 2","app_version":"2.3.0"}'`

  return (
    <>
      <form className="card" onSubmit={save}>
        <div className="ai-head">
          <div>
            <h2>GitHub releases</h2>
            <div className="sub">
              Each release of a repository you map becomes a timeline entry: its tag is the app version, its notes are
              what changed. Read once an hour; drafts are skipped.
            </div>
          </div>
          <span className={`ai-status ${gh.connected ? 'on' : 'off'}`}>
            <i aria-hidden="true" />
            {gh.connected ? 'Connected' : 'Not connected'}
          </span>
        </div>
        {demo && <div className="banner info">In the demo, nothing is read from GitHub.</div>}
        {repos.map((r, i) => (
          <div key={i} className="field-row src-repo">
            <div className="field">
              <label htmlFor={`repo-${i}`}>Repository</label>
              <input
                id={`repo-${i}`}
                type="text"
                placeholder="acme/app"
                value={r.repo}
                onChange={(e) => setRepos((rs) => rs.map((x, j) => (j === i ? { ...x, repo: e.target.value } : x)))}
              />
            </div>
            <div className="field">
              <label htmlFor={`app-${i}`}>Its app</label>
              <select
                id={`app-${i}`}
                value={r.app_id}
                onChange={(e) => setRepos((rs) => rs.map((x, j) => (j === i ? { ...x, app_id: e.target.value } : x)))}
              >
                <option value="">Every app</option>
                {apps.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
              </select>
            </div>
            <button type="button" className="linkbtn danger-text" onClick={() => setRepos((rs) => rs.filter((_, j) => j !== i))}>
              Remove
            </button>
          </div>
        ))}
        {repos.length < 10 && (
          <button type="button" className="linkbtn" onClick={() => setRepos((rs) => [...rs, { repo: '', app_id: '' }])}>
            + Add a repository
          </button>
        )}
        <div className="field">
          <label htmlFor="gh-token">Token</label>
          {gh.token_set && <div className="hint">A token is saved ({gh.token_hint || '…'}); type a new one to replace it.</div>}
          <input id="gh-token" type="password" autoComplete="off" placeholder={gh.token_set ? 'Replace the token' : 'github_pat_… (only for private repositories)'} value={token} onChange={(e) => setToken(e.target.value)} />
          <div className="hint">A fine-grained token with read access to the repositories' contents. Public repositories need none. Stored in your database and never shown again.</div>
        </div>
        {gh.last_sync_at && (
          <p className="muted">
            Last read {whenShort(gh.last_sync_at)} · {gh.imported} releases on the timeline
            {gh.last_error && <span className="how-err"> · {gh.last_error}</span>}
          </p>
        )}
        {msg && <div className={`banner ${msg.ok ? 'info' : 'warn'}`}>{msg.ok ? msg.text : `⚠ ${msg.text}`}</div>}
        <div className="ai-save">
          <button className="btn primary" disabled={busy}>
            Save
          </button>
          <button type="button" className="btn" disabled={busy || !gh.connected} onClick={sync}>
            Read releases now
          </button>
          {gh.connected && (
            <button
              type="button"
              className="linkbtn danger-text"
              disabled={busy}
              onClick={() =>
                api
                  .disconnectGitHub()
                  .then(apply)
                  .catch((err: Error) => setMsg({ ok: false, text: err.message }))
              }
            >
              Disconnect
            </button>
          )}
        </div>
      </form>

      <div className="card">
        <h2>Your deploy script or CI</h2>
        <p className="sub">
          One call puts a deploy, an incident or an experiment on the timeline. Use the key of a backend app: a web or
          mobile key is refused here. The same id updates the entry instead of adding another.
        </p>
        <pre className="snippet wrap">
          <code>{curl}</code>
        </pre>
        <p className="muted">
          Kinds: release, campaign, pricing, incident, experiment, announcement, other.{' '}
          <a href={docsUrl('/integrations/timeline/')} target="_blank" rel="noreferrer">
            The full reference →
          </a>
        </p>
      </div>
    </>
  )
}
