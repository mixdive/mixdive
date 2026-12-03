import EventReport from './EventReport'
import Events from './Events'
import { ModuleManifest } from '../index'

// Event analytics: the flagship module — pages live beside this manifest.
// Its sidebar group also carries the favorited-event pins.
const events: ModuleManifest = {
  key: 'events',
  title: 'Event analytics',
  nav: [
    {
      to: '/events',
      label: 'Events',
      icon: (
        <svg width="15" height="15" viewBox="0 0 15 15" fill="none">
          <rect x="1.5" y="8" width="3" height="5.5" rx="1" fill="currentColor" />
          <rect x="6" y="4.5" width="3" height="9" rx="1" fill="currentColor" />
          <rect x="10.5" y="1.5" width="3" height="12" rx="1" fill="currentColor" />
        </svg>
      ),
    },
  ],
  icon: (
    <svg width="15" height="15" viewBox="0 0 15 15" fill="none">
      <rect x="1.5" y="8" width="3" height="5.5" rx="1" fill="currentColor" />
      <rect x="6" y="4.5" width="3" height="9" rx="1" fill="currentColor" />
      <rect x="10.5" y="1.5" width="3" height="12" rx="1" fill="currentColor" />
    </svg>
  ),
  highlights: ['A report screen per event', 'Trends, averages & measures', 'Property breakdowns', 'Favorites & raw log'],
  routes: [
    { path: '/events', element: <Events /> },
    { path: '/events/:eventKey', element: <EventReport /> },
  ],
  // Events is the landing screen while enabled.
  landing: '/events',
}

export default events
