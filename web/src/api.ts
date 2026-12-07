// Typed client for the Mixdive API. One function per endpoint; shapes
// mirror the handlers (see handlers/handlers.go route map).

// A role in the organization; it covers every project of the organization.
export type Role = 'owner' | 'admin' | 'member'
export type Platform = 'web' | 'ios' | 'android' | 'backend' | 'other'

export interface Account {
  id: string
  name: string
  email: string
  active: boolean
}

// The organization the signed-in account belongs to, with its role there
// and the organization's projects — the switcher's rows.
export interface OrgSummary {
  id: string
  name: string
  role: Role
  projects: { id: string; name: string }[]
}

export interface Me {
  user: Account
  organizations: OrgSummary[]
  // Where the console lands when the URL names no project; "" when none.
  last_project_id: string
}

// The project the console is showing, with the account's role in its
// organization. purging: its collected data is being deleted right now.
export interface ProjectInfo {
  id: string
  name: string
  org_id: string
  org_name: string
  role: Role
  purging: boolean
}

export interface Member {
  account_id: string
  name: string
  email: string
  active: boolean
  role: Role
  you: boolean
  since: string
}

export interface SetupStatus {
  configured: boolean
  // The address clients reach the server at (Settings → Server) — the base
  // of every integration snippet the console shows.
  server_url: string
  // The captcha's public site key when it is turned on, else "".
  captcha_site_key: string
  // Present only on a server started in demo mode: the sample company and
  // its members, offered on the sign-in page (their password is public).
  demo?: DemoSignIn
}

// A demo's sign-in form opens filled in with this account.
export interface DemoSignIn {
  company: string
  email: string
  password: string
}

// One feature module: user-facing metadata from the server registry
// plus the enabled state. The sidebar, route table, welcome screen and
// Settings → Modules all derive from this shape.
export interface ModuleRow {
  key: string
  title: string
  tagline: string
  description: string
  why: string
  requires: string[]
  enabled: boolean
}

export interface EventRow {
  key: string
  name: string
  description: string
  hidden: boolean
  favorite: boolean
  // Mixdive-defined event (login, sign_up) — present from setup onward,
  // GA4-style vocabulary.
  builtin: boolean
  platforms: string[]
  first_seen: string
  last_seen: string
  events: number
  unique_users: number
}

// One collected event property key, with the settings an admin manages in
// the edit-event modal: the report flag, and the data model the property
// links to ("" when unlinked). suggested_model
// names a model the key reads like an id of — offered, never applied.
export interface PropertyRow {
  key: string
  report: boolean
  ref_model: string
  suggested_model: string
  first_seen: string
  last_seen: string
}

// One "By <property>" card: value buckets, most frequent first.
export interface Breakdown {
  key: string
  values: { value: unknown; count: number }[]
}

export interface SeriesPoint {
  date: string
  v: number
}

// ---- visitor analytics ----

export interface VisitorsReportData {
  days: number
  tiles: {
    total: number
    total_prev: number
    new: number
    new_prev: number
    returning: number
    returning_prev: number
  }
  series: { date: string; total: number; new: number; returning: number }[]
  // The first day any visitor was counted, "" before the first.
  first_day: string
}

export interface PagesReportData {
  days: number
  has_data: boolean
  tiles: {
    views: number
    views_prev: number
    viewers: number
    viewers_prev: number
    unique_pages: number
  }
  series: SeriesPoint[]
  pages: { url: string; title: string; views: number; viewers: number }[]
}

// One value of a session dimension (agg_dims), measured in sessions.
export interface DimRow {
  value: string
  sessions: number
}

// One value of an event bucket (platform, app version), measured in events.
export interface EventValueRow {
  value: string
  events: number
}

export interface TechnologyReportData {
  days: number
  has_data: boolean
  sessions: number
  device_types: DimRow[]
  browsers: DimRow[]
  browser_versions: DimRow[]
  os: DimRow[]
  os_versions: DimRow[]
  resolutions: DimRow[]
  platforms: EventValueRow[]
  app_versions: EventValueRow[]
}

// The events screen's overview strip, over the current filter + range.
export interface EventsTiles {
  events: number
  events_prev: number
  active_users: number
  active_users_prev: number
  tracked: number
}

// A registered data model. `builtin` marks the user model, which links
// to the Users screen and cannot be renamed.
export interface ModelRow {
  key: string
  name: string
  description: string
  builtin: boolean
  entities: number
  first_seen?: string
  last_seen?: string
}

export interface EntityRow {
  id: string
  model: string
  data: Record<string, unknown>
  users: { id: string; role: string }[]
  occurrences: number
  first_seen: string
  last_seen: string
}

export interface ModelReportData {
  model: ModelRow
  tiles: { entities: number; occurrences: number; events: number }
  by_event: { event_key: string; name: string; events: number; entities: number }[]
  entities: EntityRow[]
  page: number
  page_size: number
}

// One record related to the record on screen: its own links, the
// records linking to it, and the records sharing its events (count-weighted,
// retention window). label is the record's name or title data field.
export interface RelatedRecord {
  model: string
  model_name: string
  id: string
  label: string
  links_to: boolean
  linked_from: boolean
  events: number
  last_seen: string
}

export interface EntityDetailData {
  entity: EntityRow
  model: { key: string; name: string }
  related: RelatedRecord[]
  related_total: number
  related_models: { model: string; name: string; records: number }[]
  by_event: { event_key: string; name: string; events: number; last_seen: string }[]
  users: { user_id: string; role: string; events: number; name: string; username: string; picture: string }[]
  activity: {
    event_key: string
    name: string
    app_name: string
    platform: string
    users: { id: string; role: string }[]
    properties: Record<string, unknown>
    timestamp: string
  }[]
}

export interface ReportData {
  event: EventRow
  days: number
  tiles: {
    events: number
    events_prev: number
    unique_users: number
    unique_users_prev: number
    // Everyone active anywhere in the range — the Used-by tile's
    // denominator.
    all_active_users: number
    median: number
    p90: number
    // The range's measure totals — zero when the
    // range never carried the measure, and the tile is not rendered.
    sum: number
    duration: number
  }
  series: SeriesPoint[]
  // One card per property flagged "report" in the edit modal, aggregated
  // over the range's raw occurrences.
  breakdowns: Breakdown[]
  // picture is the profile photo URL, "" when none was sent (as on every
  // user row below).
  top_users: { user_id: string; name: string; username: string; picture: string; events: number }[]
  // One "Top <model>" card per data model the range's occurrences
  // referenced, most referenced first.
  top_records: {
    model: string
    name: string
    records: number
    events: number
    top: { id: string; label: string; events: number }[]
  }[]
}

export interface UserRow {
  id: string
  name: string
  username: string
  picture: string
  events_30d: number
  last_seen: string
}

export interface UserDetailData {
  user: {
    id: string
    name: string
    username: string
    email: string
    // Extended predefined profile fields — empty
    // string / zero when never sent.
    organization: string
    phone: string
    picture: string
    gender: string
    birth_year: number
    custom: Record<string, unknown>
    first_seen: string
    last_seen: string
    deleting: boolean
  }
  // One event key can appear twice, once per role — that is what separates
  // "likes I gave" from "likes I received".
  usage: {
    event_key: string
    name: string
    role: string
    events: number
    last_used: string
  }[]
  // Records this user is related to, per role: named on the
  // record, or touched by the user's own events — events is theirs, in
  // that role, within the retention window. records_total counts them all.
  records: {
    model: string
    model_name: string
    id: string
    label: string
    role: string
    events: number
    named: boolean
    last_seen: string
  }[]
  records_total: number
  activity: {
    event_key: string
    app_name: string
    platform: string
    properties: Record<string, unknown>
    timestamp: string
  }[]
}

// One row of the events screen's Log tab: a raw occurrence with its
// display names resolved. Empty user_id means an anonymous occurrence.
export interface EventLogRow {
  event_key: string
  name: string
  user_id: string
  user_name: string
  user_username: string
  user_picture: string
  app_name: string
  platform: string
  properties: Record<string, unknown>
  timestamp: string
}

// One row of an event report's Log tab — the per-event slice of the
// firehose, so no event columns.
export type ReportLogRow = Omit<EventLogRow, 'event_key' | 'name'>

export interface AppRow {
  id: string
  name: string
  platform: Platform
  key_masked: string
  active: boolean
  created_at: string
  api_key?: string // present in the create, rotate and show-key responses
}

// The current project's general settings. server_url is the platform's,
// read-only here.
export interface GeneralSettings {
  project_name: string
  retention_days: number
  server_url: string
}

export interface QueueStatsData {
  waiting: number
  oldest_age_seconds: number
  rate_per_min: number
  processed_24h: number
  failed_24h: number
  received_total: number
  processed_total: number
  failed_total: number
}

export interface FailedRow {
  app_name: string
  reason: string
  sample: string
  count_24h: number
  last_seen: string
}

// One row of Settings → Logs: a received queue item as the server holds it
// — the app its key resolved to, the endpoint kind, the outcome so far and
// the raw payload (cut at the server's cap, then `truncated`). processed_at
// is null while the item waits; context is the envelope-level context JSON
// stamped on batch items, empty otherwise.
export interface QueueLogRow {
  id: string
  kind: string
  app_name: string
  platform: string
  app_version: string
  status: 'waiting' | 'processed' | 'failed'
  fail_reason: string
  attempts: number
  last_error: string
  device_id: string
  session_id: string
  context: string
  size: number
  body: string
  truncated: boolean
  received_at: string
  processed_at: string | null
}

// One project's footprint. Sizes are estimates: the project's document
// count times the collection's average document size.
export interface StorageData {
  retention_days: number
  raw: { count: number; bytes: number }
  aggregates: { bytes: number }
  entities: { count: number; bytes: number }
  sessions: { count: number; bytes: number }
  devices: { count: number; bytes: number }
  queue: { waiting: number; bytes: number }
}

// What the release feed last said. `enabled` false means the check is
// switched off; `available` is the only field Settings → Server decides
// anything from, and `error` explains a check that could not run.
// checked_at is Go's zero time until the first check.
export interface UpdateInfo {
  enabled: boolean
  checked_at: string
  latest: string
  released: string
  notes: string
  available: boolean
  error: string
}

export interface ServerSettings {
  server_url: string
  update_check: boolean
  captcha_on: boolean
  captcha_site_key: string
}

// A change to the server's settings. Turning the captcha on sends both
// keys with a token the widget produced under the new site key; an empty
// site key turns it off.
export interface ServerSettingsChange {
  server_url?: string
  update_check?: boolean
  captcha_site_key?: string
  captcha_secret_key?: string
  captcha_token?: string
}

// Settings → Server.
export interface ServerStatus {
  settings: ServerSettings
  totals: { members: number; projects: number }
  disk: { db_bytes: number; fs_used_bytes: number; fs_total_bytes: number }
  // The build it runs ("dev" outside a git checkout or a build without an
  // injected commit; committed_at is Go's zero time when the commit time
  // is unknown).
  deployment: { version: string; build: string; commit: string; committed_at: string; modified: boolean }
  update: UpdateInfo
}

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

// Set by App: called when any request comes back 401 (session expired).
export let onUnauthorized: (() => void) | null = null
export function setOnUnauthorized(fn: () => void) {
  onUnauthorized = fn
}

// Set by the console's read-only notice: called when a demo refuses a
// change (a 403 carrying "demo": true), with the server's message.
let onReadOnly: ((message: string) => void) | null = null
export function setOnReadOnly(fn: ((message: string) => void) | null) {
  onReadOnly = fn
}

// The project every request is about, set by the project shell when it
// mounts; the server checks the signed-in account may open it. Empty on
// the screens outside a project (sign-in, account).
let currentProject = ''
export function setCurrentProject(id: string) {
  currentProject = id
}

// quiet: a refused change raises no notice — for the writes the console
// makes on its own, which nobody asked for.
async function req<T>(path: string, init?: RequestInit, quiet = false): Promise<T> {
  const headers: Record<string, string> = {}
  if (init?.body) headers['Content-Type'] = 'application/json'
  if (currentProject) headers['X-Project-Id'] = currentProject
  const res = await fetch(path, { headers, ...init })
  if (res.status === 401 && !path.startsWith('/api/auth/') && onUnauthorized) {
    onUnauthorized()
  }
  if (!res.ok) {
    let msg = res.statusText
    let demo = false
    try {
      const body = await res.json()
      if (body.error) msg = body.error
      demo = body.demo === true
    } catch {
      /* non-JSON error body */
    }
    if (res.status === 403 && demo && !quiet && onReadOnly) onReadOnly(msg)
    throw new ApiError(res.status, msg)
  }
  if (res.status === 204) return undefined as T
  return res.json()
}

export const api = {
  setupStatus: () => req<SetupStatus>('/api/setup/status'),
  // The fresh-install form: the organization, its first project, the
  // server's address and the first owner's account, signed in on success.
  setup: (body: { organization: string; project: string; server_url: string; name: string; email: string; password: string }) =>
    req<{ user: Account; project: { id: string; name: string; org_id: string } }>('/api/setup', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  // chosen: whether the welcome screen's first selection has happened.
  modules: () => req<{ modules: ModuleRow[]; chosen: boolean }>('/api/modules'),
  saveModules: (disabled: string[]) =>
    req<{ modules: ModuleRow[]; chosen: boolean }>('/api/settings/modules', { method: 'PUT', body: JSON.stringify({ disabled }) }),
  login: (email: string, password: string, captcha_token?: string) =>
    req<{ user: Account }>('/api/auth/login', { method: 'POST', body: JSON.stringify({ email, password, captcha_token }) }),
  logout: () => req<void>('/api/auth/logout', { method: 'POST' }),
  me: () => req<Me>('/api/auth/me'),
  updateAccount: (body: { name?: string; password?: string; current_password?: string }) =>
    req<{ user: Account }>('/api/account', { method: 'PATCH', body: JSON.stringify(body) }),
  setLastProject: (projectId: string) =>
    req<void>('/api/account/last-project', { method: 'PUT', body: JSON.stringify({ project_id: projectId }) }, true),

  // The organization and its projects.
  renameOrg: (orgId: string, name: string) =>
    req<{ organization: { id: string; name: string } }>(`/api/orgs/${orgId}`, { method: 'PATCH', body: JSON.stringify({ name }) }),
  members: (orgId: string) => req<{ members: Member[]; role: Role }>(`/api/orgs/${orgId}/members`),
  // A new account with a first password, which the person changes under
  // Account after signing in.
  addMember: (orgId: string, body: { name: string; email: string; role: Role; password: string }) =>
    req<{ member: Member }>(`/api/orgs/${orgId}/members`, { method: 'POST', body: JSON.stringify(body) }),
  updateMember: (orgId: string, accountId: string, body: { role?: Role; password?: string }) =>
    req<{ account_id: string; role: Role }>(`/api/orgs/${orgId}/members/${accountId}`, {
      method: 'PATCH',
      body: JSON.stringify(body),
    }),
  removeMember: (orgId: string, accountId: string) =>
    req<void>(`/api/orgs/${orgId}/members/${accountId}`, { method: 'DELETE' }),
  createProject: (orgId: string, name: string) =>
    req<{ project: { id: string; name: string; org_id: string } }>(`/api/orgs/${orgId}/projects`, {
      method: 'POST',
      body: JSON.stringify({ name }),
    }),
  project: () => req<{ project: ProjectInfo }>('/api/project'),
  deleteProject: (confirm: string) =>
    req<{ deleted: boolean }>('/api/project', { method: 'DELETE', body: JSON.stringify({ confirm }) }),

  // Settings → Server.
  server: () => req<ServerStatus>('/api/server'),
  saveServer: (body: ServerSettingsChange) =>
    req<{ settings: ServerSettings }>('/api/server', { method: 'PUT', body: JSON.stringify(body) }),

  events: (days: number, kind: string) =>
    req<{ events: EventRow[]; days: number; tiles: EventsTiles }>(`/api/events?days=${days}&kind=${kind}`),
  eventsLog: () => req<{ log: EventLogRow[] }>('/api/events/log'),
  report: (key: string, days: number) => req<ReportData>(`/api/events/${encodeURIComponent(key)}/report?days=${days}`),
  eventLog: (key: string) => req<{ log: ReportLogRow[] }>(`/api/events/${encodeURIComponent(key)}/log`),
  updateEvent: (
    key: string,
    body: { display_name?: string; description?: string; hidden?: boolean },
  ) => req<{ event: EventRow }>(`/api/events/${encodeURIComponent(key)}`, { method: 'PATCH', body: JSON.stringify(body) }),
  eventProperties: (key: string) =>
    req<{ properties: PropertyRow[] }>(`/api/events/${encodeURIComponent(key)}/properties`),
  updateEventProperty: (key: string, prop: string, body: { report?: boolean; ref_model?: string }) =>
    req<{ ok: boolean }>(`/api/events/${encodeURIComponent(key)}/properties/${encodeURIComponent(prop)}`, {
      method: 'PATCH',
      body: JSON.stringify(body),
    }),

  models: () => req<{ models: ModelRow[] }>('/api/models'),
  modelReport: (key: string, q: string, page: number) =>
    req<ModelReportData>(`/api/models/${encodeURIComponent(key)}/report?q=${encodeURIComponent(q)}&page=${page}`),
  entity: (modelKey: string, id: string) =>
    req<EntityDetailData>(`/api/models/${encodeURIComponent(modelKey)}/entities/${encodeURIComponent(id)}`),
  updateModel: (key: string, body: { display_name?: string; description?: string }) =>
    req<{ model: ModelRow }>(`/api/models/${encodeURIComponent(key)}`, { method: 'PATCH', body: JSON.stringify(body) }),
  favoriteEvent: (key: string, favorite: boolean) =>
    req<{ event: EventRow }>(`/api/events/${encodeURIComponent(key)}/favorite`, {
      method: 'PUT',
      body: JSON.stringify({ favorite }),
    }),

  users: (q: string) => req<{ users: UserRow[] }>(`/api/users?q=${encodeURIComponent(q)}`),
  user: (id: string, event?: string) =>
    req<UserDetailData>(`/api/users/${encodeURIComponent(id)}${event ? `?event=${encodeURIComponent(event)}` : ''}`),
  deleteUser: (id: string, confirm: string) =>
    req<{ deleting: boolean }>(`/api/users/${encodeURIComponent(id)}`, {
      method: 'DELETE',
      body: JSON.stringify({ confirm }),
    }),

  visitorsReport: (days: number) => req<VisitorsReportData>(`/api/reports/visitors?days=${days}`),
  pagesReport: (days: number) => req<PagesReportData>(`/api/reports/pages?days=${days}`),
  technologyReport: (days: number) => req<TechnologyReportData>(`/api/reports/technology?days=${days}`),

  general: () => req<GeneralSettings>('/api/settings/general'),
  // A partial update: only the fields sent are written (General saves the
  // project name, Storage the retention window).
  saveGeneral: (body: { project_name?: string; retention_days?: number }) =>
    req<GeneralSettings>('/api/settings/general', { method: 'PUT', body: JSON.stringify(body) }),
  apps: () => req<{ apps: AppRow[] }>('/api/settings/apps'),
  createApp: (body: { name: string; platform: Platform }) =>
    req<{ app: AppRow }>('/api/settings/apps', { method: 'POST', body: JSON.stringify(body) }),
  updateApp: (id: string, body: { name?: string; active?: boolean }) =>
    req<{ app: AppRow }>(`/api/settings/apps/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  rotateApp: (id: string) => req<{ app: AppRow }>(`/api/settings/apps/${id}/rotate`, { method: 'POST' }),
  appKey: (id: string) => req<{ app: AppRow }>(`/api/settings/apps/${id}/key`),

  queueStats: () => req<QueueStatsData>('/api/queue/stats'),
  queueFailed: () => req<{ failed: FailedRow[] }>('/api/queue/failed'),
  // Settings → Logs: the last `limit` received items, newest first.
  queueLog: () => req<{ log: QueueLogRow[]; limit: number }>('/api/queue/log'),
  storage: () => req<StorageData>('/api/settings/storage'),
  // Delete all collected data (Settings → Storage's danger zone): the body
  // repeats the project name — the server refuses anything else. The
  // deletion runs in the background.
  deleteAllData: (confirm: string) =>
    req<{ deleting: boolean }>('/api/settings/data/delete', {
      method: 'POST',
      body: JSON.stringify({ confirm }),
    }),
}
