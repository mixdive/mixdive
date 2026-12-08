import { req } from '../../api'

// The feedback module's console API (modules/feedback on the server).

export interface FbOption {
  key: string
  label: string
  open?: boolean
}

// A person as the console shows them: the name and photo the portal
// knows, completed by the user analytics profile with the same id when
// there is one (profile true — then first_seen and last_seen say when
// they were seen in the product, and the console links to their page).
export interface FbPerson {
  id: string
  name: string
  photo: string
  profile: boolean
  first_seen?: string
  last_seen?: string
}

export interface FbEntry {
  id: string
  title: string
  type: string
  status: string
  votes: number
  created_at: string
  updated_at: string
  status_at?: string
  author: FbPerson | null
}

export interface FbSummary {
  open: number
  closed: number
  total: number
  votes: number
  open_votes: number
  new_30d: number
  by_status: Record<string, number>
  people: number
  // null while user analytics is off in the project.
  active_people: number | null
}

export interface FbList {
  summary: FbSummary
  entries: FbEntry[]
  matches: number
  page: number
  page_size: number
  statuses: FbOption[]
  types: FbOption[]
  portal: { on: boolean; url: string }
}

export interface FbDetail extends FbEntry {
  body: string
  // The open portal's address, "" while it is closed.
  portal_url: string
  imported: boolean
  voters: { person: FbPerson; voted_at: string }[]
  voters_shown: number
  active_voters: number
  voters_with_profile: number
  active_days: number
  statuses: FbOption[]
  types: FbOption[]
}

export interface FbSettings {
  on: boolean
  public: boolean
  slug: string
  suggested_slug: string
  // The portal's path on the server, and the link people use: the
  // portal's own domain once it has answered there over HTTPS.
  portal_url: string
  address: string
  server_url: string
  server_host: string
  domain: string
  domain_url: string
  domain_live: boolean
  title: string
  intro: string
  logo: string
  sign_in_url: string
  sign_in_label: string
  secret: string
}

export type FbSettingsChange = Partial<
  Omit<FbSettings, 'suggested_slug' | 'portal_url' | 'address' | 'server_url' | 'server_host' | 'domain_url' | 'domain_live'>
> & { new_secret?: boolean }

export const feedbackApi = {
  list: (p: { status?: string; type?: string; sort?: string; q?: string; page?: number }) => {
    const qs = new URLSearchParams()
    Object.entries(p).forEach(([k, v]) => {
      if (v !== undefined && v !== '' && v !== null) qs.set(k, String(v))
    })
    const s = qs.toString()
    return req<FbList>(`/api/feedback${s ? `?${s}` : ''}`)
  },
  get: (id: string) => req<FbDetail>(`/api/feedback/${encodeURIComponent(id)}`),
  update: (id: string, body: { status?: string; type?: string }) =>
    req<FbEntry>(`/api/feedback/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(body) }),
  remove: (id: string) => req<void>(`/api/feedback/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  settings: () => req<FbSettings>('/api/settings/feedback'),
  saveSettings: (body: FbSettingsChange) =>
    req<FbSettings>('/api/settings/feedback', { method: 'PUT', body: JSON.stringify(body) }),
}
