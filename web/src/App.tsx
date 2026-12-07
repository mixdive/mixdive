import { createContext, useContext, useEffect, useState } from 'react'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import {
  Account,
  AiStatus,
  api,
  ApiError,
  DemoSignIn,
  EventRow,
  Me,
  ModelRow,
  ModuleRow,
  OrgSummary,
  ProjectInfo,
  setCurrentProject,
  setOnUnauthorized,
} from './api'
import ReadOnlyNotice from './components/ReadOnlyNotice'
import Sidebar from './components/Sidebar'
import { MODULES } from './modules'
import AccountPage from './pages/Account'
import Answer from './pages/Answer'
import Ask from './pages/Ask'
import ConnectAi from './pages/ConnectAi'
import Dashboard from './pages/Dashboard'
import Knowledge from './pages/Knowledge'
import Login from './pages/Login'
import Onboarding from './pages/Onboarding'
import Settings from './pages/Settings'
import Setup from './pages/Setup'
import Timeline from './pages/Timeline'
import Welcome from './pages/Welcome'

interface AppState {
  user: Account
  // The organization the account belongs to, with its projects — the
  // switcher's rows (a list, though a server set up today holds one).
  organizations: OrgSummary[]
  // The project on screen, and whether the account may change it (owner or
  // admin of its organization) — which decides whether Settings shows.
  project: ProjectInfo
  isAdmin: boolean
  // The project name — shown under the brand and in the tab title,
  // renameable under Settings → General.
  projectName: string
  setProjectName: (name: string) => void
  // The address clients reach the server at (Settings → Server) — every
  // integration snippet the console shows is built on it; empty falls back
  // to the page's origin.
  serverUrl: string
  // Favorited events shown in the sidebar. Refreshed after every
  // star/unstar toggle.
  favorites: EventRow[]
  refreshFavorites: () => void
  // Registered data models shown in the sidebar's Data models group.
  // Refreshed after a model is renamed in settings.
  models: ModelRow[]
  refreshModels: () => void
  // Feature modules of this project: the sidebar, route table and Settings
  // → Modules derive from the enabled set. Refreshed after every toggle so
  // the console reshapes without a reload.
  features: ModuleRow[]
  refreshFeatures: () => void
  featureEnabled: (key: string) => boolean
  // Whether Ask can answer (GET /api/ai/status): null until known.
  ai: AiStatus | null
  refreshAi: () => void
  // The server runs the read-only demo: Ask answers its suggested
  // questions from prepared answers, and every change is refused.
  demo: boolean
  // What waits for a member in the project's memory — the sidebar's
  // badges: timeline drafts and proposals, knowledge proposals.
  pending: { timeline: number; knowledge: number }
  refreshPending: () => void
}

const AppContext = createContext<AppState | null>(null)
export function useApp(): AppState {
  const ctx = useContext(AppContext)
  if (!ctx) throw new Error('useApp outside provider')
  return ctx
}

// The project a URL is about: /p/<id>/… — everything a project shows lives
// under that prefix, so a link to a report names its project.
function projectInPath(): string {
  const m = window.location.pathname.match(/^\/p\/([^/]+)/)
  return m ? decodeURIComponent(m[1]) : ''
}

// Where a signed-in account lands when the URL names no project: the last
// project it opened, else the first one it can open.
function landingProject(me: Me): string {
  const all = me.organizations.flatMap((o) => o.projects.map((p) => p.id))
  if (me.last_project_id && all.includes(me.last_project_id)) return me.last_project_id
  return all[0] ?? ''
}

type Boot = 'loading' | 'setup' | 'login' | 'ready'

// The whole app, with the notice a demo's refused changes raise above
// every screen.
export default function App() {
  return (
    <>
      <Shell />
      <ReadOnlyNotice />
    </>
  )
}

// Boot flow: unconfigured server → the setup form only; configured →
// sign-in unless a valid session exists; then, by the URL, a project's
// console, the account page, or — when there is no project to open — the
// screen that creates one.
function Shell() {
  const [boot, setBoot] = useState<Boot>('loading')
  const [me, setMe] = useState<Me | null>(null)
  const [serverUrl, setServerUrl] = useState('')
  const [captchaSiteKey, setCaptchaSiteKey] = useState('')
  const [demo, setDemo] = useState<DemoSignIn | null>(null)
  const [bootError, setBootError] = useState<string | null>(null)

  const loadMe = () =>
    api
      .me()
      .then((m) => {
        setMe(m)
        setBoot('ready')
      })
      .catch(() => setBoot('login'))

  useEffect(() => {
    setOnUnauthorized(() => {
      setMe(null)
      setBoot('login')
    })
    api
      .setupStatus()
      .then((st) => {
        setServerUrl(st.server_url ?? '')
        setCaptchaSiteKey(st.captcha_site_key ?? '')
        setDemo(st.demo ?? null)
        if (!st.configured) {
          setBoot('setup')
          return
        }
        return loadMe()
      })
      .catch(() => setBootError('API unreachable — is the server running?'))
  }, [])

  if (bootError) {
    return (
      <div className="app bare">
        <main className="main">
          <div className="auth-card">
            <h1>Mixdive</h1>
            <div className="sub">{bootError}</div>
          </div>
        </main>
      </div>
    )
  }
  if (boot === 'loading') return null
  // After setup, the first project opens on its welcome screen.
  if (boot === 'setup') return <Setup onDone={(id) => window.location.assign(`/p/${encodeURIComponent(id)}/`)} />
  if (boot === 'login' || !me) {
    return <Login onSignedIn={loadMe} captchaSiteKey={captchaSiteKey} demo={demo} />
  }

  const logout = () => {
    api.logout().finally(() => window.location.assign('/'))
  }

  const path = window.location.pathname
  const projectId = projectInPath()
  if (projectId) {
    return <ProjectConsole projectId={projectId} me={me} serverUrl={serverUrl} demo={demo !== null} onLogout={logout} />
  }
  if (path === '/account') return <AccountPage me={me} onLogout={logout} />
  // Signing in, or any other address: open the landing project.
  const landing = landingProject(me)
  if (landing) {
    window.location.replace(`/p/${encodeURIComponent(landing)}/`)
    return null
  }
  // No project left (all deleted), or no organization at all.
  return <Onboarding org={me.organizations[0]} onLogout={logout} />
}

// ProjectConsole is the console of one project: everything below it reads
// and writes that project only. Every API call names the project, and the
// server answers only if the signed-in account is a member of its
// organization.
function ProjectConsole({
  projectId,
  me,
  serverUrl,
  demo,
  onLogout,
}: {
  projectId: string
  me: Me
  serverUrl: string
  demo: boolean
  onLogout: () => void
}) {
  // Named before any request goes out.
  setCurrentProject(projectId)
  const [project, setProject] = useState<ProjectInfo | null>(null)
  const [missing, setMissing] = useState(false)
  const [projectName, setProjectName] = useState('')
  const [favorites, setFavorites] = useState<EventRow[]>([])
  const [models, setModels] = useState<ModelRow[]>([])
  const [features, setFeatures] = useState<ModuleRow[]>([])
  const [ai, setAi] = useState<AiStatus | null>(null)
  const [pending, setPending] = useState({ timeline: 0, knowledge: 0 })
  const refreshAi = () => {
    api.aiStatus().then(setAi).catch(() => {})
  }
  const refreshPending = () => {
    api
      .home()
      .then((h) =>
        setPending({ timeline: h.waiting.timeline_proposals + h.waiting.versions.length, knowledge: h.waiting.knowledge_proposals }),
      )
      .catch(() => {})
  }
  // Whether the welcome screen's first module selection has happened.
  // Defaults true so a failed modules read never traps anyone on it.
  const [featuresChosen, setFeaturesChosen] = useState(true)

  // Unknown state (a failed /api/modules read) degrades to enabled: a
  // blinking database must not empty the sidebar.
  const featureEnabled = (key: string) => {
    const m = features.find((f) => f.key === key)
    return m ? m.enabled : true
  }
  // Favorites belong to event analytics and the model links to data
  // models: with the module off its endpoint answers 404, so the fetch is
  // skipped and the list cleared instead of leaving console noise behind.
  const refreshFavorites = () => {
    if (!featureEnabled('events')) {
      setFavorites([])
      return
    }
    api.events(30, 'favorite').then((r) => setFavorites(r.events)).catch(() => {})
  }
  const refreshModels = () => {
    if (!featureEnabled('entities')) {
      setModels([])
      return
    }
    api.models().then((r) => setModels(r.models)).catch(() => {})
  }
  const refreshFeatures = () => {
    api
      .modules()
      .then((r) => {
        setFeatures(r.modules)
        setFeaturesChosen(r.chosen)
      })
      .catch(() => {})
  }

  useEffect(() => {
    // The project and its enabled modules load before the shell renders:
    // the route table and the landing redirect derive from them.
    api
      .project()
      .then((r) => {
        setProject(r.project)
        setProjectName(r.project.name)
        api.setLastProject(projectId).catch(() => {})
        return api
          .modules()
          .then((m) => {
            setFeatures(m.modules)
            setFeaturesChosen(m.chosen)
          })
          .catch(() => {})
      })
      .catch((err) => {
        if (err instanceof ApiError && err.status === 404) setMissing(true)
      })
  }, [projectId])

  useEffect(() => {
    if (!project) return
    refreshAi()
    refreshPending()
  }, [project])

  // Re-runs when the enabled set changes (a Modules toggle), so the
  // sidebar's favorites and model links follow a re-enabled module.
  useEffect(() => {
    if (!project) return
    refreshFavorites()
    refreshModels()
  }, [project, features])

  // The browser tab names the project.
  useEffect(() => {
    document.title = projectName ? `Mixdive - ${projectName}` : 'Mixdive'
  }, [projectName])

  if (missing) {
    return (
      <div className="app bare">
        <main className="main">
          <div className="auth-card">
            <h1>Project not found</h1>
            <div className="sub">This project does not exist, or your account is not a member of its organization.</div>
            <a className="btn primary" href="/" style={{ width: '100%', justifyContent: 'center' }}>
              Open my projects
            </a>
          </div>
        </main>
      </div>
    )
  }
  if (!project) return null

  const isAdmin = project.role === 'owner' || project.role === 'admin'

  // The welcome screen: a full-page module pitch shown to admins until the
  // project's first module selection is saved. Members get the console
  // with everything enabled — the choice is an admin's to make.
  if (isAdmin && !featuresChosen && features.length > 0) {
    return (
      <Welcome
        projectName={projectName}
        modules={features}
        onDone={(mods) => {
          setFeatures(mods)
          setFeaturesChosen(true)
        }}
      />
    )
  }

  // An enabled module's screens exist; a disabled module's routes are
  // simply absent and fall through to the landing redirect.
  const enabledModules = MODULES.filter((m) => featureEnabled(m.key))

  return (
    <AppContext.Provider
      value={{
        user: me.user,
        organizations: me.organizations,
        project,
        isAdmin,
        projectName,
        setProjectName,
        serverUrl,
        favorites,
        refreshFavorites,
        models,
        refreshModels,
        features,
        refreshFeatures,
        featureEnabled,
        ai,
        refreshAi,
        demo,
        pending,
        refreshPending,
      }}
    >
      {/* Every link inside the console is relative to its project. */}
      <BrowserRouter basename={`/p/${encodeURIComponent(projectId)}`}>
        <div className="app">
          <Sidebar user={me.user} onLogout={onLogout} />
          <main className="main">
            {project.purging && (
              <div className="banner info">This project's collected data is being deleted. The screens fill again as new data arrives.</div>
            )}
            <Routes>
              {/* Ask is the landing screen: the question box, today's
                  numbers and what waits in the project's memory. It
                  works without an AI key too (it says how to add one). */}
              <Route path="/" element={<Navigate to="/ask" replace />} />
              <Route path="/ask" element={<Ask />} />
              <Route path="/ask/:id" element={<Answer />} />
              <Route path="/timeline" element={<Timeline />} />
              <Route path="/knowledge" element={<Knowledge />} />
              <Route path="/dashboard" element={<Dashboard />} />
              <Route path="/connect-ai" element={<ConnectAi />} />

              {enabledModules.flatMap((m) =>
                m.routes.map((r) => <Route key={r.path} path={r.path} element={r.element} />),
              )}
              <Route path="/settings" element={<Navigate to="/settings/general" replace />} />
              <Route path="/settings/:panel" element={<Settings />} />
              <Route path="*" element={<Navigate to="/" replace />} />
            </Routes>
          </main>
        </div>
      </BrowserRouter>
    </AppContext.Provider>
  )
}
