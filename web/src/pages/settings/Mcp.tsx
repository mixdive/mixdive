import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, McpSettings } from '../../api'
import { whenShort } from '../../askFormat'
import Loading from '../../components/Loading'

// Settings → MCP access: whether assistants (Claude Code, Claude Desktop,
// Cursor) may reach this server's /mcp with personal tokens, which tool
// groups they get, whether they may propose memory, who makes tokens, and
// every token in the organization with whose it is. Server-wide; the
// organization's owners and admins.

const GROUPS: Record<string, { label: string; what: string }> = {
  project: { label: 'Project', what: 'what exists and which days hold data' },
  analytics: { label: 'Event analytics', what: 'events, counts, breakdowns, funnels' },
  people: { label: 'People', what: 'top users, finding people, one person' },
  records: { label: 'Records', what: 'data models and their records' },
  web: { label: 'Web analytics', what: 'visitors, pages, sources, technology' },
  memory: { label: 'Memory', what: 'the timeline and knowledge' },
}

export default function Mcp() {
  const [s, setS] = useState<McpSettings | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    api.mcpSettings().then(setS).catch((e: Error) => setError(e.message))
  }, [])

  const save = (body: Parameters<typeof api.saveMcpSettings>[0]) => {
    setSaved(false)
    api
      .saveMcpSettings(body)
      .then((r) => {
        setS(r)
        setSaved(true)
      })
      .catch((e: Error) => setError(e.message))
  }

  if (!s) return error ? <div className="banner warn">⚠ {error}</div> : <Loading />
  const groups = s.all_groups
  const toggleGroup = (g: string, on: boolean) => {
    const next = on ? [...s.groups, g] : s.groups.filter((x) => x !== g)
    save({ groups: next })
  }

  return (
    <div className="card mcp-panel">
      <div className="ai-head">
        <div>
          <h2>MCP access</h2>
          <div className="sub">
            Lets an assistant your team already uses answer from this server's data: its model runs at its vendor, and
            the tools run here. Tool results go to that assistant's vendor.
          </div>
        </div>
        <span className={`ai-status ${s.enabled ? 'on' : 'off'}`}>
          <i aria-hidden="true" />
          {s.enabled ? 'On' : 'Off'}
        </span>
      </div>
      {error && <div className="banner warn">⚠ {error}</div>}
      {s.demo && <div className="banner info">The demo takes no assistants. On your own server, MCP is on unless you turn it off.</div>}

      <label className="check">
        <input type="checkbox" checked={s.enabled} onChange={(e) => save({ enabled: e.target.checked })} />
        Assistants may reach <code>{s.url}</code> with a personal token
      </label>

      <div className="ai-section">
        <h3>Tools they get</h3>
        <div className="mcp-groups">
          {groups.map((g) => (
            <label key={g} className="check">
              <input type="checkbox" checked={s.groups.includes(g)} disabled={!s.enabled} onChange={(e) => toggleGroup(g, e.target.checked)} />
              <span>
                <b>{GROUPS[g]?.label ?? g}</b> <span className="muted">· {GROUPS[g]?.what}</span>
              </span>
            </label>
          ))}
        </div>
        <div className="hint">A tool also needs its module on in the project being asked about. Emails and phone numbers are never returned.</div>
      </div>

      <div className="ai-section">
        <h3>Memory and tokens</h3>
        <label className="check">
          <input type="checkbox" checked={s.proposals} disabled={!s.enabled} onChange={(e) => save({ proposals: e.target.checked })} />
          Assistants may propose timeline and knowledge entries (a member confirms each one)
        </label>
        <label className="check">
          <input
            type="checkbox"
            checked={s.tokens_admins_only}
            disabled={!s.enabled}
            onChange={(e) => save({ tokens_admins_only: e.target.checked })}
          />
          Only owners and admins make tokens
        </label>
        {saved && <span className="ai-saved">Saved.</span>}
      </div>

      <div className="ai-section">
        <h3>Everyone's tokens</h3>
        {s.tokens.length === 0 ? (
          <p className="muted">
            No token yet. Each member makes their own under <Link to="/connect-ai">Connect AI tools</Link>.
          </p>
        ) : (
          <table className="table">
            <thead>
              <tr>
                <th>Name</th>
                <th>Whose</th>
                <th>Project</th>
                <th>Last used</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {s.tokens.map((t) => (
                <tr key={t.id}>
                  <td>
                    {t.name} <span className="mono muted">…{t.hint}</span>
                  </td>
                  <td>{t.account_name}</td>
                  <td>{t.project_name}</td>
                  <td>{t.last_used_at ? whenShort(t.last_used_at) : 'never'}</td>
                  <td>
                    <button
                      className="linkbtn danger-text"
                      onClick={() =>
                        api
                          .revokeMcpToken(t.id)
                          .then(() => setS({ ...s, tokens: s.tokens.filter((x) => x.id !== t.id) }))
                          .catch((e: Error) => setError(e.message))
                      }
                    >
                      Revoke
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  )
}
