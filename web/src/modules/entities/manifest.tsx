import EntityDetail from './EntityDetail'
import ModelReport from './ModelReport'
import { ModuleManifest } from '../index'

// Data models: the model and entity screens — pages live beside this
// manifest. No static nav: the sidebar's Data models group lists each
// registered model dynamically, gated on this module's enabled state.
const entities: ModuleManifest = {
  key: 'entities',
  title: 'Data models',
  nav: [],
  icon: (
    <svg width="15" height="15" viewBox="0 0 15 15" fill="none">
      <ellipse cx="7.5" cy="3.6" rx="5.4" ry="2.1" fill="currentColor" />
      <path d="M2.1 3.6v3.3c0 1.16 2.42 2.1 5.4 2.1s5.4-.94 5.4-2.1V3.6" fill="currentColor" opacity="0.62" />
      <path d="M2.1 7.9v3.3c0 1.16 2.42 2.1 5.4 2.1s5.4-.94 5.4-2.1V7.9" fill="currentColor" opacity="0.38" />
    </svg>
  ),
  highlights: ['A screen per kind of thing', 'Live counters per record', 'Merged data & increments', 'Relate events to records'],
  routes: [
    { path: '/models/:modelKey', element: <ModelReport /> },
    { path: '/models/:modelKey/entities/:entityId', element: <EntityDetail /> },
  ],
}

export default entities
