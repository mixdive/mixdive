import { ReactNode } from 'react'
import { Account } from '../api'
import Logo from './Logo'

// PlatformFrame wraps the pages that belong to no project — the account
// page: the brand, a way back to the projects, the
// signed-in account and sign-out. No sidebar: nothing here reads a
// project's data.
export default function PlatformFrame({ user, onLogout, children }: { user: Account; onLogout: () => void; children: ReactNode }) {
  return (
    <div className="platform">
      <header className="platform-bar">
        <a className="logo" href="/" title="Back to my projects">
          <Logo size={18} />
          <b>Mixdive</b>
        </a>
        <a className="link" href="/">← My projects</a>
        <span className="who">
          {user.name}
        </span>
        <button className="btn small" onClick={onLogout}>Sign out</button>
      </header>
      <main className="main">{children}</main>
    </div>
  )
}
