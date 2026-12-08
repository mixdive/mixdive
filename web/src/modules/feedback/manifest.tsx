import Feedback from './Feedback'
import FeedbackDetail from './FeedbackDetail'
import SettingsFeedback from './SettingsFeedback'
import { ModuleManifest } from '../index'

// Feedback analytics: the requests posted on the project's feedback
// portal, and the portal's settings. Pages live beside this manifest; the
// portal itself is served by the server (modules/feedback).
const bubble = (
  <svg width="15" height="15" viewBox="0 0 15 15" fill="none">
    <path d="M2 3.2A1.7 1.7 0 0 1 3.7 1.5h7.6A1.7 1.7 0 0 1 13 3.2v5.6a1.7 1.7 0 0 1-1.7 1.7H6.2l-3.1 2.5c-.4.3-1 0-1-.5V3.2Z" fill="currentColor" />
    <path d="M7.5 3.6 9 6.7H6Z" fill="#fff" />
  </svg>
)

const feedback: ModuleManifest = {
  key: 'feedback',
  title: 'Feedback analytics',
  nav: [{ to: '/feedback', label: 'Requests', icon: bubble }],
  icon: bubble,
  highlights: ['A portal your users sign in to', 'Requests ranked by votes', 'Who asks, with their analytics', 'Simple statuses your users see'],
  routes: [
    { path: '/feedback', element: <Feedback /> },
    { path: '/feedback/:id', element: <FeedbackDetail /> },
  ],
  landing: '/feedback',
  settings: [{ key: 'feedback', label: 'Feedback portal', element: <SettingsFeedback /> }],
}

export default feedback
