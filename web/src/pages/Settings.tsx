import { Fragment, ReactElement } from 'react'
import { NavLink, useParams } from 'react-router-dom'
import { useApp } from '../App'
import { MODULES } from '../modules'
import Ai from './settings/Ai'
import Apps from './settings/Apps'
import General from './settings/General'
import Logs from './settings/Logs'
import Mcp from './settings/Mcp'
import Models from '../modules/entities/SettingsModels'
import Modules from './settings/Modules'
import Organization, { Members } from './settings/Organization'
import Server from './settings/Server'
import Sources from './settings/Sources'
import Storage from './settings/Storage'

// Every settings panel belongs to one scope, and the subnav and the page
// head say which: the project on screen, or the organization — shared by
// every project, and with it the server itself (Server). Storage carries
// the ingestion observability too; Logs is the received log beside it;
// Data models belongs to the data-models module and leaves the subnav with
// it.
type Scope = 'project' | 'organization'

type Panel = { key: string; label: string; scope: Scope; feature?: string; element?: ReactElement }

const PANELS: Panel[] = [
  { key: 'general', label: 'General', scope: 'project' },
  { key: 'apps', label: 'Apps & API keys', scope: 'project' },
  { key: 'modules', label: 'Modules', scope: 'project' },
  { key: 'models', label: 'Data models', scope: 'project', feature: 'entities' },
  { key: 'storage', label: 'Storage', scope: 'project' },
  { key: 'logs', label: 'Logs', scope: 'project' },
  { key: 'sources', label: 'Sources', scope: 'project' },
  { key: 'organization', label: 'General', scope: 'organization' },
  { key: 'members', label: 'Members', scope: 'organization' },
  { key: 'ai', label: 'AI', scope: 'organization' },
  { key: 'mcp', label: 'MCP access', scope: 'organization' },
  { key: 'server', label: 'Server', scope: 'organization' },
]

// Settings area behind the gear icon — the project's settings and the
// organization's, for the organization's owners and admins. The API
// enforces the same with 403s and 404s; this is just the UI face.
export default function Settings() {
  const { isAdmin, featureEnabled, project } = useApp()
  const { panel: rawPanel = 'general' } = useParams()
  // A module's own panels follow the project's panels it sits among,
  // after Data models, while the module is on.
  const modulePanels: Panel[] = MODULES.flatMap((m) =>
    (m.settings ?? []).map((p) => ({ key: p.key, label: p.label, scope: 'project' as Scope, feature: m.key, element: p.element })),
  )
  const all: Panel[] = [...PANELS.slice(0, 4), ...modulePanels, ...PANELS.slice(4)]
  const panels = all.filter((p) => isAdmin && (!p.feature || featureEnabled(p.feature)))
  // An unknown panel (or a disabled module's) falls back to the first one.
  const current = panels.find((p) => p.key === rawPanel) ?? panels[0]

  if (!current) {
    return (
      <section>
        <h1>Settings</h1>
        <div className="page-sub">Only the organization's owners and admins can see this area.</div>
      </section>
    )
  }

  const heads: Record<Scope, { title: string; sub: string; group: string }> = {
    project: {
      title: 'Project settings',
      sub: `${project.name} — these apply to this project only.`,
      group: project.name,
    },
    organization: {
      title: 'Organization settings',
      sub: `${project.org_name} — these apply to every project, and to this server.`,
      group: project.org_name,
    },
  }
  const head = heads[current.scope]
  const scopes = (['project', 'organization'] as Scope[]).filter((sc) => panels.some((p) => p.scope === sc))
  const scopeLabel: Record<Scope, string> = { project: 'Project', organization: 'Organization' }

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>{head.title}</h1>
          <div className="page-sub">{head.sub}</div>
        </div>
      </div>
      <div className="settings-wrap">
        <nav className="subnav">
          {scopes.map((sc) => (
            <Fragment key={sc}>
              <div className="group" title={heads[sc].group}>
                <span className="scope">{scopeLabel[sc]}</span>
                <span className="name">{heads[sc].group}</span>
              </div>
              {panels
                .filter((p) => p.scope === sc)
                .map((p) => (
                  <NavLink key={p.key} to={`/settings/${p.key}`} className={() => (p.key === current.key ? 'on' : '')}>
                    {p.label}
                  </NavLink>
                ))}
            </Fragment>
          ))}
          {isAdmin && (
            <div className="note">
              Only the organization's <b>owners</b> and <b>admins</b> can see the project and organization settings.
            </div>
          )}
        </nav>
        <div className="settings-content">
          {current.key === 'general' && <General />}
          {current.key === 'modules' && <Modules />}
          {current.key === 'apps' && <Apps />}
          {current.key === 'models' && <Models />}
          {current.key === 'storage' && <Storage />}
          {current.key === 'logs' && <Logs />}
          {current.key === 'organization' && <Organization />}
          {current.key === 'members' && <Members />}
          {current.key === 'server' && <Server />}
          {current.key === 'ai' && <Ai />}
          {current.key === 'mcp' && <Mcp />}
          {current.key === 'sources' && <Sources />}
          {current.element}
        </div>
      </div>
    </section>
  )
}
