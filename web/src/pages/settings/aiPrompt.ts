import { Platform } from '../../api'
import { docsUrl } from '../../components/GettingStarted'
import { platformName } from '../../format'

// The key modal's AI prompt: one text per way
// in, filled in with the server URL and the key, that a person pastes into
// the AI coding assistant working in their project. The assistant does the
// setup on its own and proposes the custom events before adding any —
// event keys are permanent, and an assistant left alone would invent
// dozens. Every call and package named here must match the SDK guides on
// docs.mixdive.com, which the prompt also points the assistant at.
export type PromptWay = 'web' | 'react' | 'next' | 'node' | 'go' | 'http'

export function aiPrompt(way: PromptWay, p: { base: string; key: string; app: string; platform: Platform }): string {
  const w = WAYS[way](p)
  return [
    `Integrate Mixdive into this project with ${w.sdk}.`,
    '',
    'Mixdive is the product analytics server this project will report to. Nothing has to be defined on the server first: an event, a property or a user appears the first time it is sent, and Mixdive builds the reports by itself.',
    '',
    '## Connection',
    `- Server URL: ${p.base}`,
    `- API key: ${p.key}`,
    `  (the key of the ${platformName(p.platform)} app "${p.app}" in Mixdive. ${keyNote(p.platform)})`,
    '',
    '## Set it up',
    ...w.setup,
    '',
    '## Name signed-in people',
    ...w.identity,
    '',
    '## Your own events',
    'Do not add custom events straight away. First read the codebase and propose 5 to 10 events: for each one its key, the file and moment it fires, and its properties. Wait for my OK, then add them. Event keys are permanent in Mixdive, so:',
    '- Name them object_verb, past tense, lower_snake_case: order_placed, invite_accepted, report_exported.',
    '- One key per action. Variants go in properties (plan: "team"), never in the key, and never build a key from an id or from user input.',
    '- Cover what matters: the activation moment (when a new user first gets value), the core action people come back for, and conversions. Money goes in the sum measure, not in a property, so reports can total it.',
    '- Properties describe this one occurrence (plan, method, number of results). Facts about the person belong on their profile.',
    '- Never send passwords, tokens, payment card data or free text people typed.',
    '',
    ...w.events,
    '',
    '## When you are done',
    '- Check that the project still builds, and that no code path waits for Mixdive or can fail because of it.',
    '- List what you changed and every event you added, with where it fires.',
    `- Tell me to open the Mixdive console at ${p.base}: data shows up within about a minute on ${w.screens}. Settings → Logs lists every request the server received.`,
    '',
    '## Reference',
    `${docsUrl(w.guide)} is the guide for this integration. If you can read web pages, read it before you start. The whole documentation as one text file for AI tools: ${docsUrl('/llms-full.txt')}`,
  ].join('\n')
}

function keyNote(platform: Platform): string {
  switch (platform) {
    case 'web':
      return 'It can send data and read nothing, so it is made to sit in page source.'
    case 'ios':
    case 'android':
      return 'It can send data and read nothing, so it can ship inside the app.'
    default:
      return 'It can only send data, but keep it out of source control: put it in the environment or secret configuration the project already uses.'
  }
}

type Parts = { sdk: string; guide: string; screens: string; setup: string[]; identity: string[]; events: string[] }

const WAYS: Record<PromptWay, (p: { base: string; key: string; platform: Platform }) => Parts> = {
  web: (p) => ({
    sdk: 'the Mixdive web tag (@mixdive/browser, loaded with a script tag)',
    guide: '/integrations/web-tag/',
    screens: 'Events, Visitors, Pages and Technology',
    setup: [
      '1. Add these two lines to the <head> of every page, in the one layout, template or HTML shell the pages share (not page by page):',
      '```html',
      '<script>window.mixdive=window.mixdive||function(){(mixdive.q=mixdive.q||[]).push(arguments)};</script>',
      `<script defer src="https://cdn.jsdelivr.net/npm/@mixdive/browser@0.1/dist/mixdive.js" data-key="${p.key}" data-server="${p.base}"></script>`,
      '```',
      '   The first line lets the page call `mixdive(...)` before the script has loaded; those calls are queued and sent in order.',
      '2. Page views, visitors and sessions are sent automatically, single-page-app navigation included. Do not send page views by hand.',
      '3. If the site has a cookie or consent banner, load the second line only after analytics consent is given, and call `mixdive(\'reset\')` when consent is withdrawn: the tag keeps a random device id in localStorage. It sets no cookies.',
    ],
    identity: [
      'Where the site knows the signed-in user, call `mixdive(\'identify\', user.id)` with your own stable user id (the one the backend uses too), or `mixdive(\'setUser\', user.id, { name: user.name, email: user.email })` to send the profile as well. Call `mixdive(\'reset\')` on sign-out.',
      'Right after identifying, send the built-in events where they happen: `mixdive(\'signUp\', \'email\')` when an account is created and `mixdive(\'login\', \'google\')` at every sign-in (the argument is the method). If the site has no sign-in, skip this section.',
    ],
    events: [
      'Send an event with `mixdive(\'track\', \'checkout_completed\', { plan: \'team\' }, { sum: 129.9 })`. The last argument is optional: `count`, `sum`, `duration` in seconds, and `id`.',
    ],
  }),
  react: (p) => ({
    sdk: 'the Mixdive React SDK (@mixdive/react)',
    guide: '/integrations/react/',
    screens: 'Events, Visitors, Pages and Technology',
    setup: [
      '1. If this is a Next.js project, stop and tell me: @mixdive/next is the package for it.',
      '2. Install @mixdive/react with the package manager the project uses.',
      '3. Wrap the app root in the provider:',
      '```tsx',
      "import { MixdiveProvider } from '@mixdive/react'",
      '',
      `<MixdiveProvider apiKey="${p.key}" server="${p.base}">`,
      '  <App />',
      '</MixdiveProvider>',
      '```',
      '   If the project keeps public settings in environment variables (VITE_…, REACT_APP_…), put the two values there and read them instead.',
      '4. Page views, visitors and sessions are sent automatically: page views follow history.pushState, which every React router uses. Do not add a page-view effect.',
    ],
    identity: [
      'In the component that knows the signed-in user:',
      '```tsx',
      "import { useMixdive } from '@mixdive/react'",
      '',
      'const mixdive = useMixdive()',
      'useEffect(() => {',
      '  if (user) mixdive.setUser(user.id, { name: user.name, email: user.email })',
      '  else mixdive.reset()',
      '}, [user])',
      '```',
      'Use your own stable user id, the one the backend uses too. Send the built-in events where they happen, after the user is set: `mixdive.signUp(\'email\')` when an account is created and `mixdive.login(\'google\')` at every sign-in (the argument is the method). If the app has no sign-in, skip this section.',
    ],
    events: [
      'Send an event from a component with `const mixdive = useMixdive()`, then `mixdive.track(\'checkout_completed\', { plan: \'team\' }, { sum: 129.9 })` in the handler. The last argument is optional: `count`, `sum`, `duration` in seconds, and `id`.',
    ],
  }),
  next: (p) => ({
    sdk: 'the Mixdive Next.js SDK (@mixdive/next)',
    guide: '/integrations/nextjs/',
    screens: 'Events, Visitors, Pages and Technology',
    setup: [
      '1. Install @mixdive/next with the package manager the project uses.',
      '2. Add to .env.local, and to the deployment\'s environment:',
      '```sh',
      `NEXT_PUBLIC_MIXDIVE_SERVER=${p.base}`,
      `NEXT_PUBLIC_MIXDIVE_KEY=${p.key}`,
      'MIXDIVE_API_KEY=',
      '```',
      '   MIXDIVE_API_KEY is for events sent from the server and must be the key of a separate backend app, which stays secret. Leave it empty and remind me to create a backend app in Mixdive (Settings → Apps & API keys) and fill it in; server-side calls stay switched off until then. If the project has a .env.example, add the three names there without values.',
      '3. App Router: render `<MixdiveProvider />` from \'@mixdive/next\' inside <body> in app/layout.tsx, before {children}. The layout stays a Server Component. Pages Router: wrap `<Component {...pageProps} />` in `<MixdiveProvider>` in pages/_app.tsx.',
      '4. Every navigation is then a page view, with its title. Do not send page views by hand.',
    ],
    identity: [
      'In a client component that knows the signed-in user, use `useMixdive()` from \'@mixdive/next\': call `mixdive.setUser(user.id, { name: user.name, email: user.email })` when someone is signed in and `mixdive.reset()` on sign-out. Use the same user id the server sends.',
      'Send the built-in events from the server, where the account is created and the session starts: ``mixdive.signUp(user.id, \'email\', { id: `sign-up-${user.id}` })`` and `mixdive.login(user.id, \'google\')` (the second argument is the method). If the app has no sign-in, skip this section.',
    ],
    events: [
      'Prefer the server for things that actually happened (saved, paid, sent) and the browser for what people looked at and clicked:',
      '- Client components (`\'use client\'`): `const mixdive = useMixdive()` from \'@mixdive/next\', then `mixdive.track(\'checkout_started\', { plan: \'team\' })` in the handler.',
      '- Server Actions, Route Handlers and middleware: `import { mixdive } from \'@mixdive/next/server\'`, then `mixdive.track(\'order_completed\', { plan }, { user: userId, sum: order.total, records: [{ model: \'order\', id: order.id }] })`. `records` relates the event to the thing it concerns, which gets its own screen in Mixdive.',
      '- Server calls return at once and are delivered after the response. In pages/api routes and getServerSideProps, `await mixdive.flush()` before responding.',
    ],
  }),
  node: (p) => ({
    sdk: 'the Mixdive Node.js SDK (@mixdive/node)',
    guide: '/integrations/node/',
    screens: 'Events and Users',
    setup: [
      '1. Install @mixdive/node with the package manager the project uses. It runs on Node.js 20 and later and in edge runtimes.',
      `2. Add MIXDIVE_SERVER=${p.base} and MIXDIVE_API_KEY=${p.key} to the environment configuration the project already uses, never to source code. If the project has a .env.example, add the two names there without values.`,
      '3. Create one client in its own module and import it wherever events are sent:',
      '```ts',
      "import { createMixdive } from '@mixdive/node'",
      '',
      'export const mixdive = createMixdive({',
      '  server: process.env.MIXDIVE_SERVER!,',
      '  apiKey: process.env.MIXDIVE_API_KEY!,',
      '})',
      '```',
      '   Without a server or a key the client stays off (one notice, then silence), so tests and local runs need nothing.',
      '4. Calls return at once and never throw. In serverless functions and scripts, `await mixdive.flush()` before returning; on graceful shutdown, `await mixdive.close()`.',
    ],
    identity: [
      'A server has no signed-in session to remember, so pass the user on every call: `{ user: user.id }`, your own stable id. Send the profile with `mixdive.setUser(user.id, { name: user.name, email: user.email })` when an account is created or changes (send only what changed).',
      'Send the built-in events where they happen: ``mixdive.signUp(user.id, \'email\', { id: `sign-up-${user.id}` })`` when an account is created and `mixdive.login(user.id, \'password\')` at every sign-in (the second argument is the method).',
    ],
    events: [
      'Send an event with `mixdive.track(\'order_completed\', { plan: \'team\' }, { user: user.id, sum: order.total, records: [{ model: \'order\', id: order.id }] })`. `records` relates the event to the thing it concerns, which gets its own screen in Mixdive.',
    ],
  }),
  go: (p) => ({
    sdk: 'the Mixdive Go SDK (github.com/mixdive/mixdive-go)',
    guide: '/integrations/go-sdk/',
    screens: 'Events and Users',
    setup: [
      '1. `go get github.com/mixdive/mixdive-go`',
      `2. Add MIXDIVE_SERVER=${p.base} and MIXDIVE_API_KEY=${p.key} to the environment configuration the project already uses, never to source code.`,
      '3. Create one client at startup, close it at shutdown, and hand it to the code that sends, the way the project passes its other dependencies:',
      '```go',
      'client := mixdive.New(os.Getenv("MIXDIVE_SERVER"), os.Getenv("MIXDIVE_API_KEY"))',
      'defer client.Close(context.Background())',
      '```',
      '   Every method is a no-op on a nil client, and an empty URL or key gives a client that stays off, so tests and local runs need nothing.',
      '4. Calls return immediately and return no error. Failures go to log.Printf; pass `mixdive.WithErrorHandler(...)` to `New` to use the project\'s logger instead.',
    ],
    identity: [
      'Pass the user on every event with `SetEventUser(user.ID)`, your own stable id. Send the profile when an account is created or changes: `client.SetUser(mixdive.SetUser(user.ID).SetName(user.Name).SetEmail(user.Email))`.',
      'Send the built-in events where they happen: `client.Track(mixdive.SignUp("email").SetId("sign-up-" + user.ID).SetEventUser(user.ID))` when an account is created and `client.Track(mixdive.Login("password").SetEventUser(user.ID))` at every sign-in (the argument is the method).',
    ],
    events: [
      'Send an event with `client.Track(mixdive.NewEvent("order_completed").SetEventUser(user.ID).SetPropertyString("plan", "team").SetSum(order.Total).SetDataModelRelation("order", order.ID))`. `SetDataModelRelation` relates the event to the thing it concerns, which gets its own screen in Mixdive.',
    ],
  }),
  http: (p) => httpParts(p),
}

function httpParts(p: { base: string; key: string; platform: Platform }): Parts {
  const mobile = p.platform === 'ios' || p.platform === 'android'
  const lang = p.platform === 'ios' ? 'Swift' : p.platform === 'android' ? 'Kotlin' : ''
  const intro = mobile
    ? `1. There is no native Mixdive SDK for ${platformName(p.platform)} yet. Write a small Mixdive client in the app's own language (${lang}, unless the app uses something else) and keep it in one file.`
    : p.platform === 'web'
      ? '1. In a browser, the web tag does all of this for you (' + docsUrl('/integrations/web-tag/') + '). Use the HTTP API only where the tag cannot run, and write a small Mixdive client for it in one file.'
      : "1. Write a small Mixdive client in the project's own language and keep it in one file."
  return {
    sdk: 'the Mixdive HTTP API',
    guide: '/integrations/http-api/',
    screens: mobile ? 'Events, Users and Technology' : 'Events and Users',
    setup: [
      intro,
      `2. It sends POST ${p.base}/ingest/batch with the headers \`X-Api-Key: ${p.key}\` and \`Content-Type: application/json\`, plus \`X-App-Version\` with the app's version when it is known. The body is \`{"items": [ ... ]}\` and the answer is 202.`,
      '   An event item: `{"event": "order_completed", "id": "<a UUID made when the event happens>", "user_id": "<your user id>", "properties": {"plan": "team"}, "sum": 129.9}`.',
      '   A profile item: `{"model": "user", "id": "<your user id>", "data": {"name": "Ada Lovelace", "email": "ada@example.com"}}`.',
      '3. It never makes the caller wait: queue items in memory and send them in the background, at most 32 KB per request.',
      '4. Give every event its `id` when it is created and keep it across retries; the server counts an id once. Retry on network errors and 503, never on 400, 401 or 413.',
      ...(mobile
        ? [
            '5. On every event, send a `device_id` (a random UUID made once and kept in the app\'s storage) and a `session_id` (a new random id after 30 minutes without activity). Add `"timestamp"` (RFC 3339) to events sent later than they happened, and send the queue when the app goes to the background.',
          ]
        : []),
    ],
    identity: [
      'Put `user_id` (your own stable user id) on every event of a signed-in user. Send the profile item when an account is created or changes, with only what changed.',
      'Send the built-in events where they happen: `{"event": "sign_up", "id": "sign-up-<user id>", "user_id": "<user id>", "properties": {"method": "email"}}` when an account is created and `{"event": "login", "user_id": "<user id>", "properties": {"method": "password"}}` at every sign-in.',
    ],
    events: [
      `Events use the item shape above. The field-by-field contract is ${docsUrl('/reference/ingest-api/')}.`,
    ],
  }
}
