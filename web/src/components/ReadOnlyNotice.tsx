import { useEffect, useState } from 'react'
import { setOnReadOnly } from '../api'

// ReadOnlyNotice shows, for a few seconds, the message a demo answers when
// it refuses a change: a demo is read-only, and a click that seems to do
// nothing should say why. A server not in demo mode never sends one.
export default function ReadOnlyNotice() {
  const [note, setNote] = useState<string | null>(null)

  useEffect(() => {
    let timer: number | undefined
    setOnReadOnly((message) => {
      setNote(message)
      window.clearTimeout(timer)
      timer = window.setTimeout(() => setNote(null), 4000)
    })
    return () => {
      setOnReadOnly(null)
      window.clearTimeout(timer)
    }
  }, [])

  if (!note) return null
  return (
    <div className="banner info toast" role="status">
      {note}
    </div>
  )
}
