import { FormEvent, Fragment, useState } from 'react'
import { matchPath, NavLink, useLocation, useNavigate } from 'react-router-dom'
import { Account, api, OrgSummary } from '../api'
import { useApp } from '../App'
import { initials } from '../format'
import { MODULES, landingPath } from '../modules'
import Logo from './Logo'
import Modal from './Modal'
import { docsUrl } from './GettingStarted'

// Sidebar: logo (→ the landing screen from anywhere), the project switcher
// (every project of the organization, and "New project" for its owners and
// admins), the nav groups, and the bottom row with the identity menu
// (account, documentation, sign out) + gear (owners and admins).
//
// Every enabled module is its own group, labeled with the module title —
// Event analytics, Web analytics, User analytics, Data models. Favorited
// events render inside Event analytics right after the Events entry; the
// dynamic model links are Data models' entries. A module with nothing to
// list renders no group at all.

const modelIcon = (
  <svg width="15" height="15" viewBox="0 0 15 15" fill="none">
    <ellipse cx="7.5" cy="3.6" rx="5.4" ry="2.1" fill="currentColor" />
    <path d="M2.1 3.6v3.3c0 1.16 2.42 2.1 5.4 2.1s5.4-.94 5.4-2.1V3.6" fill="currentColor" opacity="0.62" />
    <path d="M2.1 7.9v3.3c0 1.16 2.42 2.1 5.4 2.1s5.4-.94 5.4-2.1V7.9" fill="currentColor" opacity="0.38" />
  </svg>
)

const starIcon = (
  <svg width="15" height="15" viewBox="0 0 15 15" fill="none">
    <path
      d="M7.5 1.6l1.72 3.5 3.86.56-2.8 2.72.66 3.85L7.5 10.4l-3.44 1.83.66-3.85-2.8-2.72 3.86-.56Z"
      fill="currentColor"
    />
  </svg>
)

export default function Sidebar({ user, onLogout }: { user: Account; onLogout: () => void }) {
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const { favorites, models, featureEnabled, projectName, project, isAdmin } = useApp()
  const inSettings = pathname.startsWith('/settings')
  const [userMenu, setUserMenu] = useState(false)
  const [switcher, setSwitcher] = useState(false)

  // A favorited event's report highlights its favorite entry, and /events
  // is a prefix of every report URL — without this guard the Events link
  // lights up beside it, two active rows at once.
  const report = matchPath('/events/:key', pathname)
  const onFavoriteReport = report != null && favorites.some((f) => f.key === report.params.key)

  const dataModels = featureEnabled('entities') ? models.filter((m) => !m.builtin) : []
  const landing = landingPath(featureEnabled) ?? '/'

  const entryClass = (isActive: boolean, to: string) =>
    isActive && !(to === '/events' && onFavoriteReport) ? 'active' : ''

  // One group per enabled module, in presentation order; only modules with
  // something to show make it in, so the first visible label carries no
  // extra top margin.
  const groups = MODULES.filter((m) => featureEnabled(m.key))
    .map((m) => ({
      key: m.key,
      title: m.title,
      nav: m.nav,
      favs: m.key === 'events' ? favorites : [],
      modelLinks: m.key === 'entities' ? dataModels : [],
    }))
    .filter((g) => g.nav.length > 0 || g.favs.length > 0 || g.modelLinks.length > 0)

  return (
    <aside className="sidebar">
      <div className="logo" style={{ cursor: 'pointer' }} title="Back to the start screen" onClick={() => navigate(landing)}>
        {/* 16px sizes the mark to the 16px wordmark beside it — the 22px
            default reads oversized in the sidebar. */}
        <Logo size={16} />
        <b>Mixdive</b>
      </div>
      {/* The project on screen and its organization; a click lists every
          project the account can open. */}
      <div className="switch-wrap">
        <button className="project-switch" title={`${project.org_name} · ${projectName}`} onClick={() => setSwitcher((o) => !o)}>
          <span className="org">{project.org_name}</span>
          <span className="name">{projectName}</span>
          <svg width="10" height="10" viewBox="0 0 10 10" fill="none" className="caret">
            <path d="M2 3.5 5 6.5l3-3" stroke="currentColor" strokeWidth="1.4" fill="none" />
          </svg>
        </button>
        {switcher && <Switcher current={project.id} onClose={() => setSwitcher(false)} />}
      </div>

      <div className="nav">
        {groups.map((g, i) => (
          <Fragment key={g.key}>
            <div className="nav-label" style={i > 0 ? { marginTop: 14 } : undefined}>{g.title}</div>
            {g.nav.map((e) => (
              <NavLink key={e.to} to={e.to} className={({ isActive }) => entryClass(isActive, e.to)}>
                {e.icon}
                {e.label}
              </NavLink>
            ))}
            {/* Favorited events — starred pins directly under the Events
                entry. */}
            {g.favs.map((f) => (
              <NavLink key={f.key} to={`/events/${encodeURIComponent(f.key)}`} className={({ isActive }) => (isActive ? 'active' : '')} end>
                {starIcon}
                <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{f.name}</span>
              </NavLink>
            ))}
            {/* Every registered custom model — the Data models group's
                dynamic entries. */}
            {g.modelLinks.map((m) => (
              <NavLink
                key={m.key}
                to={`/models/${encodeURIComponent(m.key)}`}
                className={({ isActive }) => (isActive ? 'active' : '')}
              >
                {modelIcon}
                <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{m.name}</span>
              </NavLink>
            ))}
          </Fragment>
        ))}
      </div>

      <div className="side-bottom">
        <div className="gear-row">
          <div className="user-wrap">
            <button className="me" title="Account" onClick={() => setUserMenu((o) => !o)}>
              <span className="avatar">{initials(user.name)}</span> {user.name.split(' ')[0]} · {project.role}
            </button>
            {userMenu && (
              <>
                <div className="menu-backdrop" onClick={() => setUserMenu(false)} />
                <div className="user-menu">
                  <div className="menu-label">{user.name}</div>
                  <a href="/account">Account</a>
                  <a href={docsUrl('/')} target="_blank" rel="noreferrer" onClick={() => setUserMenu(false)}>
                    Documentation
                  </a>
                  <button
                    onClick={() => {
                      setUserMenu(false)
                      onLogout()
                    }}
                  >
                    Sign out
                  </button>
                </div>
              </>
            )}
          </div>
          {isAdmin && (
            <button
              className={`gear-btn${inSettings ? ' active' : ''}`}
              title="Settings (owners and admins)"
              onClick={() => navigate('/settings/general')}
            >
              <svg width="16" height="16" viewBox="0 0 16 16" fill="none">
                <circle cx="8" cy="8" r="2.3" fill="currentColor" />
                <path
                  d="M8 1l1.1 2.3 2.5-.6.6 2.5L14.5 6.3 13.2 8l1.3 1.7-2.3 1.1.6 2.5-2.5-.6L8 15l-1.1-2.3-2.5.6-.6-2.5L1.5 9.7 2.8 8 1.5 6.3l2.3-1.1-.6-2.5 2.5.6Z"
                  fill="currentColor" opacity="0.45"
                />
              </svg>
            </button>
          )}
        </div>
      </div>
    </aside>
  )
}

// Switcher lists the organization's projects. Opening another project is
// a full page load: the console of one project never keeps another's data
// in memory. The organization's owners and admins add a project here.
function Switcher({ current, onClose }: { current: string; onClose: () => void }) {
  const { organizations } = useApp()
  const [adding, setAdding] = useState<OrgSummary | null>(null)
  return (
    <>
      <div className="menu-backdrop" onClick={onClose} />
      <div className="switch-menu">
        {organizations.map((o) => (
          <div key={o.id} className="switch-org">
            <div className="menu-label">{o.name}</div>
            {o.projects.map((p) => (
              <a key={p.id} href={`/p/${encodeURIComponent(p.id)}/`} className={p.id === current ? 'on' : ''}>
                {p.name}
              </a>
            ))}
            {(o.role === 'owner' || o.role === 'admin') && (
              <button className="add" onClick={() => setAdding(o)}>
                + New project
              </button>
            )}
          </div>
        ))}
      </div>
      {adding && <NewProject org={adding} onClose={() => setAdding(null)} />}
    </>
  )
}

function NewProject({ org, onClose }: { org: OrgSummary; onClose: () => void }) {
  const [name, setName] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    api
      .createProject(org.id, name)
      .then((r) => window.location.assign(`/p/${encodeURIComponent(r.project.id)}/`))
      .catch((err) => {
        setError(err.message)
        setBusy(false)
      })
  }
  return (
    <Modal
      title="New project"
      sub={`In ${org.name}. A project keeps its own apps, keys and data — one per app, website or product.`}
      onClose={onClose}
      foot={
        <>
          <button className="btn" onClick={onClose}>
            Cancel
          </button>
          <button className="btn primary" form="new-project" disabled={busy || !name.trim()}>
            Create project
          </button>
        </>
      }
    >
      <form id="new-project" onSubmit={submit}>
        {error && <div className="banner warn">⚠ {error}</div>}
        <div className="field">
          <label>Project name</label>
          <input autoFocus type="text" placeholder="Acme iOS app" value={name} maxLength={80} onChange={(e) => setName(e.target.value)} />
        </div>
      </form>
    </Modal>
  )
}
