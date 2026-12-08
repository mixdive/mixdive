import { ReactElement } from 'react'
import entities from './entities/manifest'
import events from './events/manifest'
import feedback from './feedback/manifest'
import users from './users/manifest'
import webstats from './webstats/manifest'

// The web half of the feature-module system:
// each module ships a manifest — its sidebar entries, its routes, and where
// "/" lands when it is the first enabled module — and the shell (App.tsx,
// Sidebar.tsx) derives everything from the enabled set the server reports
// via GET /api/modules. An enabled module's screens join the menu; a
// disabled module's routes and links simply do not exist.

export interface NavEntry {
  to: string
  label: string
  icon: ReactElement
}

export interface ModuleManifest {
  key: string
  // The module title — the sidebar group label (each module is its own
  // group). Matches the Go registry's title; kept here so
  // the sidebar labels survive a failed /api/modules read.
  title: string
  nav: NavEntry[]
  routes: { path: string; element: ReactElement }[]
  // Landing path candidate: "/" redirects to the first enabled module (in
  // MODULES order) that declares one.
  landing?: string
  // The module-level icon and highlights, rendered on the
  // welcome screen's feature cards — the icon scales up there, so
  // keep it the same 15×15 grid as the nav icons.
  icon: ReactElement
  highlights: string[]
  // Settings panels the module brings, shown under the project's settings
  // only while the module is enabled.
  settings?: { key: string; label: string; element: ReactElement }[]
}

// Presentation order — matches the server registry's order (main.go).
export const MODULES: ModuleManifest[] = [events, webstats, users, entities, feedback]

// landingPath picks where "/" goes for a given enabled set: the
// first enabled module declaring a landing, or null when nothing with a
// screen is enabled.
export function landingPath(enabled: (key: string) => boolean): string | null {
  for (const m of MODULES) {
    if (m.landing && enabled(m.key)) return m.landing
  }
  return null
}
