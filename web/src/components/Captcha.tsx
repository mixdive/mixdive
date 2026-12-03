import { useEffect, useRef } from 'react'

// The Cloudflare Turnstile widget, shown on the sign-in form once an owner
// or admin turns the captcha on, and under Settings → Server to test a new
// pair of keys. Nothing loads from Cloudflare
// until a site key exists.

interface Turnstile {
  render: (el: HTMLElement, opts: Record<string, unknown>) => string
  reset: (id: string) => void
  remove: (id: string) => void
}
declare global {
  interface Window {
    turnstile?: Turnstile
  }
}

let script: Promise<Turnstile> | null = null

function loadTurnstile(): Promise<Turnstile> {
  if (window.turnstile) return Promise.resolve(window.turnstile)
  if (!script) {
    script = new Promise((resolve, reject) => {
      const el = document.createElement('script')
      el.src = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
      el.async = true
      el.onload = () => (window.turnstile ? resolve(window.turnstile) : reject(new Error('Turnstile did not load')))
      el.onerror = () => {
        script = null
        reject(new Error('Turnstile did not load'))
      }
      document.head.appendChild(el)
    })
  }
  return script
}

// Captcha renders the widget and reports its token ("" while there is
// none: not solved yet, expired, or failed). A token is good for one
// check; bump `round` after a failed submit to get a fresh one.
export default function Captcha({
  siteKey,
  onToken,
  round = 0,
  onError,
}: {
  siteKey: string
  onToken: (token: string) => void
  round?: number
  onError?: (message: string) => void
}) {
  const box = useRef<HTMLDivElement>(null)
  const widget = useRef<string | null>(null)
  // The latest callbacks, without re-rendering the widget when they change.
  const cb = useRef({ onToken, onError })
  cb.current = { onToken, onError }

  useEffect(() => {
    let gone = false
    onToken('')
    loadTurnstile()
      .then((t) => {
        if (gone || !box.current) return
        widget.current = t.render(box.current, {
          sitekey: siteKey,
          theme: 'light',
          size: 'flexible',
          callback: (token: string) => cb.current.onToken(token),
          'expired-callback': () => cb.current.onToken(''),
          'error-callback': () => {
            cb.current.onToken('')
            cb.current.onError?.('The captcha could not start. Check the site key, and that the widget allows this host name.')
          },
        })
      })
      .catch((err: Error) => cb.current.onError?.(`${err.message}. Is challenges.cloudflare.com blocked on this network?`))
    return () => {
      gone = true
      if (widget.current && window.turnstile) window.turnstile.remove(widget.current)
      widget.current = null
    }
  }, [siteKey])

  useEffect(() => {
    if (round > 0 && widget.current && window.turnstile) {
      cb.current.onToken('')
      window.turnstile.reset(widget.current)
    }
  }, [round])

  return <div ref={box} className="captcha" />
}
