import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../api'
import { useApp } from '../App'

// Getting-started hero: a report screen with no data of its kind renders
// this instead of its report chrome. It is deliberately **not technical** —
// no code on a report page; the snippets live in Settings → Apps, in the
// key modal its Show key opens. Three parts: what the screen is waiting
// for, what it will show once data arrives, and the ways in — the SDKs,
// each linking its guide on docs.mixdive.com. Settings is admin-only, so
// non-admins are pointed at their admin; an admin with no app yet gets a
// create-your-first-app call to action — no app or key is ever created on
// their behalf.
export type Way = 'web' | 'react' | 'next' | 'node' | 'go' | 'http'

const WAYS: Record<Way, { label: string; blurb: string; path: string }> = {
  web: { label: 'Web tag', blurb: 'One line on your site. Everything else is automatic.', path: '/integrations/web-tag/' },
  react: { label: 'React', blurb: 'A provider and a hook for React apps.', path: '/integrations/react/' },
  next: { label: 'Next.js', blurb: 'One line in the root layout, and events from Server Actions.', path: '/integrations/nextjs/' },
  node: { label: 'Node.js', blurb: 'Events, profiles and records from your server.', path: '/integrations/node/' },
  go: { label: 'Go SDK', blurb: 'Fire-and-forget from your backend.', path: '/integrations/go-sdk/' },
  http: { label: 'HTTP API', blurb: 'Any language, a handful of endpoints.', path: '/integrations/http-api/' },
}

export default function GettingStarted({ title, lead, benefits, ways = ['web', 'react', 'next', 'node', 'go', 'http'], docs }: {
  title: string
  lead: string
  // What this screen shows once data flows — the reason to send it.
  benefits: string[]
  // Which ways in to offer, in order.
  ways?: Way[]
  // The docs.mixdive.com path of this screen's full guide.
  docs: string
}) {
  const { isAdmin } = useApp()
  // Null while unknown; non-admins never ask (the endpoint is admin-only).
  const [hasApps, setHasApps] = useState<boolean | null>(null)
  useEffect(() => {
    if (!isAdmin) return
    api.apps().then((r) => setHasApps(r.apps.length > 0)).catch(() => {})
  }, [isAdmin])
  const noApps = isAdmin && hasApps === false

  return (
    <div className="getting-started">
      <div className="gs-ic" aria-hidden="true">
        {/* Paper-plane: "send something". */}
        <svg width="22" height="22" viewBox="0 0 22 22" fill="none">
          <path d="M19.8 2.2 2.6 9.4c-.8.34-.74 1.5.1 1.75l6.1 1.85 1.85 6.1c.25.84 1.4.9 1.75.1l7.2-17.2c.3-.73-.43-1.46-1.16-1.16Z" fill="currentColor" opacity="0.85" />
          <path d="M19.5 2.5 8.8 13.2" stroke="#fff" strokeWidth="1.1" strokeLinecap="round" />
        </svg>
      </div>
      <h2>{title}</h2>
      <div className="gs-lead">{lead}</div>
      <div className="gs-cols">
        <div>
          <div className="gs-h">What you'll see here</div>
          <ul className="gs-benefits">
            {benefits.map((b) => (
              <li key={b}>
                <span className="gs-check" aria-hidden="true">✓</span>
                {b}
              </li>
            ))}
          </ul>
        </div>
        <div>
          <div className="gs-h">Pick your way in</div>
          <div className="gs-ways">
            {ways.map((k) => (
              <a key={k} className="gs-way" href={docsUrl(WAYS[k].path)} target="_blank" rel="noreferrer">
                <b>{WAYS[k].label}</b>
                <span>{WAYS[k].blurb}</span>
              </a>
            ))}
          </div>
          <MoreSdks className="gs-more" />
        </div>
      </div>
      <div className="gs-note">
        {noApps ? (
          <>First, create an app to get its API key. It takes ten seconds.</>
        ) : isAdmin ? (
          <>
            Whichever way you pick, it needs an API key from{' '}
            <Link className="link" to="/settings/apps">Settings → Apps</Link>. Show key there gives you the key, this server's URL and the code for each app.
          </>
        ) : (
          <>Whichever way you pick, it needs an API key. Ask one of your admins (Settings → Apps).</>
        )}{' '}
        New data appears here within a minute.{' '}
        <a className="link" href={docsUrl(docs)} target="_blank" rel="noreferrer">Full guide →</a>
      </div>
      {noApps && (
        <div className="gs-cta">
          <Link className="btn primary" to="/settings/apps?new=1">Create your first app &amp; get an API key</Link>
        </div>
      )}
    </div>
  )
}

// The docs site — every hero and every Settings surface links its guide
// there. The one place the docs host is spelled.
export const docsUrl = (path: string) => `https://docs.mixdive.com${path}`

// Where SDK requests go — spelled once, like the docs host.
export const CONTACT_EMAIL = 'hello@mixdive.com'

// "More SDKs are coming": every surface that explains how to integrate
// says so and invites a request by email — the heroes, the API-key modal,
// the Apps panel header.
export function MoreSdks({ className = 'hint' }: { className?: string }) {
  return (
    <div className={className}>
      More SDKs are on the way. Missing one for your platform or language? Tell us at{' '}
      <a className="link" href={`mailto:${CONTACT_EMAIL}`}>{CONTACT_EMAIL}</a>. Requests set the order.
    </div>
  )
}

// Snippet builders for the Settings → Apps key modal, on the base URL the
// caller passes (the configured server URL) so the command works as pasted.
// Report pages show no code.

const curlHead = (base: string) =>
  `curl -X POST ${base}/ingest/event \\\n` +
  `  -H "X-Api-Key: YOUR_API_KEY" -H "Content-Type: application/json" \\\n`

// An ordinary identified event — feeds Events and the per-event reports.
export function eventSnippet(base: string, eventKey = 'my_first_event'): string {
  return (
    curlHead(base) +
    `  -d '{"event_key": "${eventKey}", "user_id": "user-123", "properties": {"plan": "team"}}'`
  )
}

// The same event through the Go SDK (github.com/mixdive/mixdive-go).
export function goEventSnippet(base: string, eventKey = 'my_first_event'): string {
  return (
    `// go get github.com/mixdive/mixdive-go\n` +
    `client := mixdive.New("${base}", "YOUR_API_KEY")\n` +
    `defer client.Close(context.Background())\n\n` +
    `client.Track(mixdive.NewEvent("${eventKey}").\n` +
    `    SetEventUser("user-123").\n` +
    `    SetPropertyString("plan", "team"))`
  )
}

// The web tag: one script line for any site (@mixdive/browser on npm).
// Loaded from the npm CDN mirror until the server serves its own copy, so
// data-server names this installation explicitly.
export function webTagSnippet(base: string): string {
  return (
    `<script defer\n` +
    `  src="https://cdn.jsdelivr.net/npm/@mixdive/browser@0.1/dist/mixdive.js"\n` +
    `  data-key="YOUR_API_KEY"\n` +
    `  data-server="${base}"></script>`
  )
}

// A Next.js app's browser half (@mixdive/next on npm): the provider reads
// both values from the public environment variables.
export function nextSnippet(base: string): string {
  return (
    `# npm i @mixdive/next\n` +
    `# .env.local\n` +
    `NEXT_PUBLIC_MIXDIVE_SERVER=${base}\n` +
    `NEXT_PUBLIC_MIXDIVE_KEY=YOUR_API_KEY\n\n` +
    `// app/layout.tsx, inside <body>\n` +
    `import { MixdiveProvider } from '@mixdive/next'\n\n` +
    `<MixdiveProvider />\n` +
    `{children}`
  )
}

// The same event from a JavaScript server (@mixdive/node on npm).
export function nodeEventSnippet(base: string, eventKey = 'my_first_event'): string {
  return (
    `// npm i @mixdive/node\n` +
    `import { createMixdive } from '@mixdive/node'\n\n` +
    `const mixdive = createMixdive({\n` +
    `  server: '${base}',\n` +
    `  apiKey: 'YOUR_API_KEY',\n` +
    `})\n\n` +
    `mixdive.track('${eventKey}', { plan: 'team' }, {\n` +
    `  user: 'user-123',\n` +
    `})`
  )
}

// The same site through the React bindings (@mixdive/react on npm).
export function reactSnippet(base: string): string {
  return (
    `// npm i @mixdive/react\n` +
    `<MixdiveProvider apiKey="YOUR_API_KEY" server="${base}">\n` +
    `  <App />\n` +
    `</MixdiveProvider>\n\n` +
    `const mixdive = useMixdive()\n` +
    `mixdive.track('checkout_completed', { plan: 'team' })`
  )
}
