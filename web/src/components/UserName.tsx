import { ReactNode, useState } from 'react'
import { initials, photoUrl } from '../format'

// UserAvatar is a user's profile photo — the predefined picture field — or
// their initials when none was sent or it fails to load. The photo is
// whatever URL the company's own apps sent, so it loads lazily and with no
// referrer: the photo host learns nothing about the console page.
export function UserAvatar({ name, username, picture, large }: {
  name?: string
  username?: string
  picture?: string
  large?: boolean
}) {
  const src = photoUrl(picture)
  // The source that failed, so a different photo (another user on a
  // reused row, the next user page) gets its own try.
  const [failed, setFailed] = useState('')
  const label = name || username || ''
  const cls = `avatar${large ? ' lg' : ''}`
  if (src && failed !== src) {
    return (
      <span className={cls}>
        <img src={src} alt="" loading="lazy" decoding="async" referrerPolicy="no-referrer" onError={() => setFailed(src)} />
      </span>
    )
  }
  return (
    <span className={`${cls}${label ? '' : ' none'}`} aria-hidden="true">
      {label ? initials(label) : ''}
    </span>
  )
}

// UserName shows a user the same way in every list: photo, then the name,
// falling back to the username, then to `fallback` (the raw id in mono by
// default). With both a name and a username the username follows in muted
// text — usernames need not be unique, so it adds to the name and the photo
// rather than standing in for them.
export default function UserName({ id, name, username, picture, fallback, showUsername = true, bold = true }: {
  id: string
  name?: string
  username?: string
  picture?: string
  fallback?: ReactNode
  showUsername?: boolean
  bold?: boolean
}) {
  const primary = name || username
  return (
    <span className="user-name">
      <UserAvatar name={name} username={username} picture={picture} />
      {primary ? (bold ? <b>{primary}</b> : <span>{primary}</span>) : fallback ?? <span className="mono">{id}</span>}
      {showUsername && name && username && <span className="handle">{username}</span>}
    </span>
  )
}
