import { ModuleManifest } from '../index'
import Pages from './Pages'
import Technology from './Technology'
import Visitors from './Visitors'

// Web analytics: the visitor screens — pages live beside this manifest.
// Nav order is the conventional analytics order. Session, acquisition and
// geography dimensions are collected too, but no screen shows them yet.
const webstats: ModuleManifest = {
  key: 'web',
  title: 'Web analytics',
  nav: [
    {
      to: '/visitors',
      label: 'Visitors',
      icon: (
        <svg width="15" height="15" viewBox="0 0 15 15" fill="none">
          <circle cx="5.4" cy="4.9" r="2.5" fill="currentColor" />
          <path d="M0.9 12.9a4.6 4.6 0 0 1 9 0Z" fill="currentColor" />
          <circle cx="10.9" cy="4.9" r="2" fill="currentColor" opacity="0.55" />
          <path d="M10.3 8.5a4 4 0 0 1 3.9 4.4h-3.1a5.6 5.6 0 0 0-1.9-4.2 3.9 3.9 0 0 1 1.1-.2Z" fill="currentColor" opacity="0.55" />
        </svg>
      ),
    },
    {
      to: '/pages',
      label: 'Pages',
      icon: (
        <svg width="15" height="15" viewBox="0 0 15 15" fill="none">
          <rect x="2.5" y="1.5" width="10" height="12" rx="1.4" stroke="currentColor" strokeWidth="1.5" fill="none" />
          <path d="M5 5h5M5 7.6h5M5 10.2h3" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
        </svg>
      ),
    },
    {
      to: '/technology',
      label: 'Technology',
      icon: (
        <svg width="15" height="15" viewBox="0 0 15 15" fill="none">
          <rect x="1.5" y="2.5" width="12" height="8" rx="1.2" stroke="currentColor" strokeWidth="1.5" fill="none" />
          <path d="M5.5 13h4" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
        </svg>
      ),
    },
  ],
  icon: (
    <svg width="15" height="15" viewBox="0 0 15 15" fill="none">
      <circle cx="7.5" cy="7.5" r="6" stroke="currentColor" strokeWidth="1.5" fill="none" />
      <path d="M1.5 7.5h12M7.5 1.5c-3.2 3.5-3.2 8.5 0 12 3.2-3.5 3.2-8.5 0-12Z" stroke="currentColor" strokeWidth="1.2" fill="none" />
    </svg>
  ),
  highlights: ['Unique visitors per day', 'Your most viewed pages', 'Browsers, devices & apps', 'No cookies required'],
  routes: [
    { path: '/visitors', element: <Visitors /> },
    { path: '/pages', element: <Pages /> },
    { path: '/technology', element: <Technology /> },
  ],
  landing: '/visitors',
}

export default webstats
