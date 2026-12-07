import { FormEvent, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, McpTokensData } from '../api'
import { useApp } from '../App'
import { whenShort } from '../askFormat'
import Loading from '../components/Loading'

// Connect AI tools: use Mixdive from an assistant you already use —
// Claude Code, Claude Desktop, Cursor. The assistant's model runs at its
// vendor and calls this server's tools over MCP with a personal token,
// which acts as you, in this project. Every member makes their own.

export default function ConnectAi() {
  const { projectName, isAdmin } = useApp()
  const [data, setData] = useState<McpTokensData | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [fresh, setFresh] = useState<{ name: string; token: string } | null>(null)
  const [client, setClient] = useState<'claude-code' | 'claude-desktop' | 'cursor'>('claude-code')

  const load = () => {
    api
      .mcpTokens()
      .then(setData)
      .catch((e: Error) => setError(e.message))
  }
  useEffect(load, [])

  const create = (ev: FormEvent) => {
    ev.preventDefault()
    setBusy(true)
    setError(null)
    api
      .createMcpToken(name.trim() || 'AI assistant')
      .then((t) => {
        setFresh({ name: t.name, token: t.token })
        setName('')
        load()
      })
      .catch((e: Error) => setError(e.message))
      .finally(() => setBusy(false))
  }

  if (!data) return error ? <div className="banner warn">⚠ {error}</div> : <Loading />
  const url = data.url.startsWith('/') ? window.location.origin + data.url : data.url
  const token = fresh?.token ?? 'mxp_YOUR_TOKEN'
  const snippets = {
    'claude-code': `claude mcp add --transport http mixdive ${url} \\\n  --header "Authorization: Bearer ${token}"`,
    'claude-desktop': JSON.stringify(
      { mcpServers: { mixdive: { command: 'npx', args: ['-y', 'mcp-remote', url, '--header', `Authorization: Bearer ${token}`] } } },
      null,
      2,
    ),
    cursor: JSON.stringify({ mcpServers: { mixdive: { url, headers: { Authorization: `Bearer ${token}` } } } }, null, 2),
  }

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>Connect AI tools</h1>
          <div className="page-sub">
            Ask about {projectName} from Claude Code, Claude Desktop or Cursor. Your assistant's model calls Mixdive's
            tools on this server, the same ones Ask uses, with a token that acts as you.
          </div>
        </div>
      </div>

      {data.demo && <div className="banner info">Assistants cannot reach this demo. On your own server, every member connects their own.</div>}
      {!data.enabled && !data.demo && (
        <div className="banner warn">
          An owner or admin turned MCP access off on this server.
          {isAdmin && (
            <>
              {' '}
              <Link to="/settings/mcp">Settings → MCP access</Link>
            </>
          )}
        </div>
      )}

      <div className="card">
        <h2>Address</h2>
        <div className="snippet one-line">
          <code>{url}</code>
        </div>
        <p className="muted">
          Tools offered: {data.groups.join(', ') || 'none'}.
          {data.proposals ? ' Assistants may propose timeline and knowledge entries, which a member confirms.' : ' Assistants only read.'}
        </p>
      </div>

      <div className="card">
        <h2>Your tokens for this project</h2>
        {fresh && (
          <div className="banner info token-fresh">
            <div>
              <b>{fresh.name}</b>: copy the token now, it is shown only once.
            </div>
            <div className="snippet one-line">
              <code>{fresh.token}</code>
            </div>
            <button className="btn sm" onClick={() => navigator.clipboard?.writeText(fresh.token)}>
              Copy
            </button>
          </div>
        )}
        {data.tokens.length === 0 ? (
          <p className="muted">No token yet.</p>
        ) : (
          <table className="table">
            <thead>
              <tr>
                <th>Name</th>
                <th>Token</th>
                <th>Made</th>
                <th>Last used</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {data.tokens.map((t) => (
                <tr key={t.id}>
                  <td>{t.name}</td>
                  <td className="mono">mxp_…{t.hint}</td>
                  <td>{whenShort(t.created_at)}</td>
                  <td>{t.last_used_at ? whenShort(t.last_used_at) : 'never'}</td>
                  <td>
                    <button className="linkbtn danger-text" onClick={() => api.deleteMcpToken(t.id).then(load).catch(() => {})}>
                      Revoke
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        {data.may_create ? (
          <form className="token-form" onSubmit={create}>
            <label htmlFor="tok-name" className="sr-only">
              Token name
            </label>
            <input id="tok-name" type="text" value={name} maxLength={60} onChange={(e) => setName(e.target.value)} placeholder="Claude Code on my laptop" />
            <button className="btn primary" disabled={busy}>
              Make a token
            </button>
          </form>
        ) : (
          !data.demo && data.enabled && <p className="muted">Only owners and admins make tokens on this server.</p>
        )}
        {error && <div className="banner warn">⚠ {error}</div>}
      </div>

      <div className="card">
        <h2>Set up your assistant</h2>
        <div className="seg">
          <button className={client === 'claude-code' ? 'on' : ''} onClick={() => setClient('claude-code')}>
            Claude Code
          </button>
          <button className={client === 'claude-desktop' ? 'on' : ''} onClick={() => setClient('claude-desktop')}>
            Claude Desktop
          </button>
          <button className={client === 'cursor' ? 'on' : ''} onClick={() => setClient('cursor')}>
            Cursor
          </button>
        </div>
        <p className="muted" style={{ marginTop: 10 }}>
          {client === 'claude-code' && 'Run this in a terminal:'}
          {client === 'claude-desktop' && 'Add this to claude_desktop_config.json (Settings → Developer → Edit config), then restart Claude Desktop:'}
          {client === 'cursor' && 'Add this to .cursor/mcp.json in your project, or to ~/.cursor/mcp.json for every project:'}
        </p>
        <pre className="snippet wrap">
          <code>{snippets[client]}</code>
        </pre>
        <p className="muted">
          Then ask, for example: "Using Mixdive, which events grew the most this week, and what does the timeline say
          happened then?"
        </p>
      </div>
    </section>
  )
}
