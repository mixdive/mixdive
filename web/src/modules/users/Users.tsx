import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, UserRow } from '../../api'
import GettingStarted from '../../components/GettingStarted'
import UserName from '../../components/UserName'
import { fmtFull, relTime } from '../../format'

// Users list: name with the profile photo, username, events (30d), last
// seen. No id or email columns — search still matches them. Profileless
// users show a muted placeholder, never the raw id; the detail page still
// shows the id.
export default function Users() {
  const navigate = useNavigate()
  const [q, setQ] = useState('')
  // Null while the first fetch is in flight — a loading list must never
  // render as "no users".
  const [users, setUsers] = useState<UserRow[] | null>(null)

  useEffect(() => {
    const t = setTimeout(() => {
      api.users(q).then((r) => setUsers(r.users)).catch(() => {})
    }, q ? 250 : 0)
    return () => clearTimeout(t)
  }, [q])

  // Getting started: no user exists yet
  // and no search is narrowing the list — the hero replaces the whole
  // screen, search box included: there is nothing to search.
  if (users !== null && users.length === 0 && !q) {
    return (
      <section>
        <div className="page-head">
          <div>
            <h1>Users</h1>
            <div className="page-sub">
              Your own user IDs, with the data your apps chose to send. Nothing is collected implicitly.
            </div>
          </div>
        </div>
        <GettingStarted
          title="Waiting for your first user"
          lead="Put your own user id on the events you send — or describe a user directly — and Mixdive builds a page for every person."
          benefits={["A profile for every user with everything they ever did", "Roles that tell apart what someone did and what happened to them", "Search by name, email or id, and see who was active when"]}
          docs="/concepts/users/"
        />
      </section>
    )
  }

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>Users</h1>
          <div className="page-sub">
            Your own user IDs, with the data your apps chose to send. Nothing is collected implicitly.
          </div>
        </div>
        <input className="search" placeholder="Search by ID, email, name…" value={q} onChange={(e) => setQ(e.target.value)} />
      </div>
      <div className="card" style={{ padding: '8px 20px 6px' }}>
        <table>
          <thead>
            <tr>
              <th>Name</th>
              <th>Username</th>
              <th className="num">Events (30d)</th>
              <th>Last seen</th>
            </tr>
          </thead>
          <tbody>
            {users === null && (
              <tr>
                <td colSpan={4} className="empty-row loading">Loading users…</td>
              </tr>
            )}
            {users?.length === 0 && (
              <tr>
                <td colSpan={4} className="empty-row">
                  {q ? 'No users match this search.' : 'No users yet — send user data or an identified event.'}
                </td>
              </tr>
            )}
            {(users ?? []).map((u) => (
              <tr key={u.id} className="rowlink" onClick={() => navigate(`/users/${encodeURIComponent(u.id)}`)}>
                <td>
                  <UserName
                    id={u.id}
                    name={u.name}
                    username={u.username}
                    picture={u.picture}
                    showUsername={false}
                    fallback={<span style={{ color: 'var(--muted)' }}>no profile data yet</span>}
                  />
                </td>
                <td style={{ color: 'var(--ink-2)' }}>{u.username}</td>
                <td className="num">{fmtFull(u.events_30d)}</td>
                <td>{relTime(u.last_seen)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  )
}
