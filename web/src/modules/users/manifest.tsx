import UserDetail from './UserDetail'
import Users from './Users'
import { ModuleManifest } from '../index'

// User analytics: profiles and per-user activity — pages live beside this
// manifest. Its nav renders under its own User analytics sidebar group.
const users: ModuleManifest = {
  key: 'users',
  title: 'User analytics',
  nav: [
    {
      to: '/users',
      label: 'Users',
      icon: (
        <svg width="15" height="15" viewBox="0 0 15 15" fill="none">
          <circle cx="7.5" cy="4.6" r="3" fill="currentColor" />
          <path d="M1.8 13.4a5.8 5.8 0 0 1 11.4 0Z" fill="currentColor" />
        </svg>
      ),
    },
  ],
  icon: (
    <svg width="15" height="15" viewBox="0 0 15 15" fill="none">
      <circle cx="7.5" cy="4.6" r="3" fill="currentColor" />
      <path d="M1.8 13.4a5.8 5.8 0 0 1 11.4 0Z" fill="currentColor" />
    </svg>
  ),
  highlights: ['A profile per user', 'Activity by event & role', 'Top users on every report', 'Deletion on request'],
  routes: [
    { path: '/users', element: <Users /> },
    { path: '/users/:userId', element: <UserDetail /> },
  ],
  landing: '/users',
}

export default users
