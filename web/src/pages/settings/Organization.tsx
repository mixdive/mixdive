import { FormEvent, useEffect, useState } from 'react'
import { api, Member, Role } from '../../api'
import { useApp } from '../../App'
import Modal from '../../components/Modal'

const ROLE_HINT: Record<Role, string> = {
  owner: 'everything, including choosing the owners',
  admin: 'projects, settings, apps & keys, members and the server',
  member: 'reads every report of every project',
}

// Settings → Organization → General: the organization's name. A server has
// one organization; it is not deleted, only renamed. Its members are the
// next panel.
export default function Organization() {
  const { project } = useApp()
  const orgId = project.org_id
  const [name, setName] = useState(project.org_name)
  const [saved, setSaved] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const rename = (e: FormEvent) => {
    e.preventDefault()
    setSaved(false)
    setError(null)
    api
      .renameOrg(orgId, name)
      .then(() => setSaved(true))
      .catch((err) => setError(err.message))
  }

  return (
    <form className="card" onSubmit={rename}>
      <h2>Organization</h2>
      <div className="sub">Your company or team. Its projects keep their data apart; its members can open every one of them.</div>
      {error && <div className="banner warn">⚠ {error}</div>}
      <div className="field">
        <label>Organization name</label>
        <input type="text" value={name} maxLength={80} onChange={(e) => setName(e.target.value)} required />
      </div>
      <button className="btn primary">Save</button>
      {saved && <span style={{ marginLeft: 10, fontSize: 12.5, color: 'var(--good-text)' }}>Saved — the switcher shows it on the next page load.</span>}
    </form>
  )
}

// Settings → Organization → Members: who can sign in to this server and
// their roles — a role covers every project. Nobody signs up: an owner or
// admin adds each person with a first password, sets a new one when a
// password is forgotten (there is no reset mail), and removes people,
// which deletes their account.
export function Members() {
  const { project } = useApp()
  const orgId = project.org_id
  const [members, setMembers] = useState<Member[] | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [message, setMessage] = useState<string | null>(null)
  const [adding, setAdding] = useState(false)
  const [resetting, setResetting] = useState<Member | null>(null)
  const [removing, setRemoving] = useState<Member | null>(null)
  const owner = project.role === 'owner'

  const load = () =>
    api
      .members(orgId)
      .then((r) => {
        setMembers(r.members)
        setLoadError(null)
      })
      .catch((err: Error) => setLoadError(err.message))
  useEffect(() => {
    load()
  }, [orgId])

  const changeRole = (m: Member, role: Role) => {
    setError(null)
    setMessage(null)
    api
      .updateMember(orgId, m.account_id, { role })
      .then(load)
      .catch((err) => setError(err.message))
  }

  return (
    <>
      <div className="card" style={{ paddingBottom: 8 }}>
        <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 12 }}>
          <div>
            <h2>Members</h2>
            <div className="sub">
              <b>Owner</b>: {ROLE_HINT.owner}. <b>Admin</b>: {ROLE_HINT.admin}. <b>Member</b>: {ROLE_HINT.member}.
            </div>
          </div>
          <button className="btn primary" style={{ flex: 'none', whiteSpace: 'nowrap' }} onClick={() => setAdding(true)}>Add member</button>
        </div>
        {loadError && <div className="banner warn">⚠ Could not load members: {loadError}</div>}
        {error && <div className="banner warn">⚠ {error}</div>}
        {message && <div className="banner info">✓ {message}</div>}
        <table>
          <thead>
            <tr>
              <th>Name</th>
              <th>Email</th>
              <th>Role</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            {members === null && (
              <tr><td colSpan={4} className="muted">Loading members…</td></tr>
            )}
            {members?.map((m) => {
              // Changing an owner, or making someone owner, takes an owner.
              const locked = !owner && m.role === 'owner'
              return (
                <tr key={m.account_id}>
                  <td>
                    <b>{m.name}</b>
                    {m.you && <> <span className="chip mini">you</span></>}
                    {!m.active && <> <span className="chip mini">switched off</span></>}
                  </td>
                  <td>{m.email}</td>
                  <td>
                    <select value={m.role} disabled={locked} onChange={(e) => changeRole(m, e.target.value as Role)}>
                      {(owner || m.role === 'owner') && <option value="owner">owner</option>}
                      <option value="admin">admin</option>
                      <option value="member">member</option>
                    </select>
                  </td>
                  <td style={{ textAlign: 'right', whiteSpace: 'nowrap' }}>
                    {!m.you && !locked && (
                      <>
                        <button className="btn small" onClick={() => setResetting(m)}>Set password…</button>{' '}
                        <button className="btn small" onClick={() => setRemoving(m)}>Remove…</button>
                      </>
                    )}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
        <div className="hint" style={{ padding: '10px 0 4px' }}>
          Mixdive sends no email: tell each person their first password yourself. They change it under Account, in the
          menu at the bottom of the sidebar.
        </div>
      </div>

      {adding && (
        <AddMember
          orgId={orgId}
          canAddOwner={owner}
          onClose={() => setAdding(false)}
          onAdded={(m) => {
            setAdding(false)
            setMessage(`${m.name} can now sign in as ${m.email} with the password you chose.`)
            load()
          }}
        />
      )}
      {resetting && (
        <SetPassword
          orgId={orgId}
          member={resetting}
          onClose={() => setResetting(null)}
          onDone={() => {
            setMessage(`New password set for ${resetting.email}. They are signed out everywhere.`)
            setResetting(null)
          }}
        />
      )}
      {removing && (
        <RemoveMember
          orgId={orgId}
          member={removing}
          onClose={() => setRemoving(null)}
          onDone={() => {
            setMessage(`${removing.name} was removed, and their account deleted.`)
            setRemoving(null)
            load()
          }}
        />
      )}
    </>
  )
}

function AddMember({
  orgId,
  canAddOwner,
  onClose,
  onAdded,
}: {
  orgId: string
  canAddOwner: boolean
  onClose: () => void
  onAdded: (m: Member) => void
}) {
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<Role>('member')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    api
      .addMember(orgId, { name, email, role, password })
      .then((r) => onAdded(r.member))
      .catch((err) => {
        setError(err.message)
        setBusy(false)
      })
  }
  return (
    <Modal
      title="Add a member"
      sub="This creates their account. Tell them the first password yourself — Mixdive sends no invitation mail."
      onClose={onClose}
      foot={
        <>
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn primary" form="add-member" disabled={busy || !name.trim() || !email.trim() || password.length < 8}>
            Add member
          </button>
        </>
      }
    >
      <form id="add-member" onSubmit={submit}>
        {error && <div className="banner warn">⚠ {error}</div>}
        <div className="field">
          <label>Name</label>
          <input autoFocus type="text" placeholder="Grace Hopper" value={name} onChange={(e) => setName(e.target.value)} required />
        </div>
        <div className="field">
          <label>Email</label>
          <input type="email" placeholder="colleague@company.com" value={email} onChange={(e) => setEmail(e.target.value)} required />
          <div className="hint">What they sign in with.</div>
        </div>
        <div className="field">
          <label>Role</label>
          <select value={role} onChange={(e) => setRole(e.target.value as Role)}>
            <option value="member">member — {ROLE_HINT.member}</option>
            <option value="admin">admin — {ROLE_HINT.admin}</option>
            {canAddOwner && <option value="owner">owner — {ROLE_HINT.owner}</option>}
          </select>
        </div>
        <div className="field">
          <label>First password</label>
          <input type="text" autoComplete="off" value={password} onChange={(e) => setPassword(e.target.value)} required />
          <div className="hint">At least 8 characters. They can change it after signing in.</div>
        </div>
      </form>
    </Modal>
  )
}

function SetPassword({ orgId, member, onClose, onDone }: { orgId: string; member: Member; onClose: () => void; onDone: () => void }) {
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const run = (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    api
      .updateMember(orgId, member.account_id, { password })
      .then(onDone)
      .catch((err) => setError(err.message))
  }
  return (
    <Modal
      title="Set a new password"
      sub={`For ${member.name} (${member.email}). They are signed out everywhere; tell them the new password yourself, and they can change it under Account.`}
      onClose={onClose}
      foot={
        <>
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn primary" form="set-password" disabled={password.length < 8}>Set password</button>
        </>
      }
    >
      <form id="set-password" onSubmit={run}>
        {error && <div className="banner warn">⚠ {error}</div>}
        <div className="field">
          <label>New password</label>
          <input autoFocus type="text" autoComplete="off" value={password} onChange={(e) => setPassword(e.target.value)} />
          <div className="hint">At least 8 characters.</div>
        </div>
      </form>
    </Modal>
  )
}

function RemoveMember({ orgId, member, onClose, onDone }: { orgId: string; member: Member; onClose: () => void; onDone: () => void }) {
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const run = () => {
    setBusy(true)
    setError(null)
    api
      .removeMember(orgId, member.account_id)
      .then(onDone)
      .catch((err) => {
        setError(err.message)
        setBusy(false)
      })
  }
  return (
    <Modal
      title={`Remove ${member.name}?`}
      sub="Their account is deleted and they are signed out at once. The data they looked at stays; nothing in any project changes."
      onClose={onClose}
      foot={
        <>
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn danger" disabled={busy} onClick={run}>Remove and delete account</button>
        </>
      }
    >
      {error && <div className="banner warn">⚠ {error}</div>}
      <div className="banner warn">⚠ {member.email} will no longer be able to sign in. To let them back in, add them again.</div>
    </Modal>
  )
}
