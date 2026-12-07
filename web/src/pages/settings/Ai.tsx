import { FormEvent, useEffect, useState } from 'react'
import { AiProviderInfo, AiSettings, AiSettingsUpdate, AiTestResult, api } from '../../api'
import { useApp } from '../../App'
import { fmtMs, fmtUsd } from '../../askFormat'
import Loading from '../../components/Loading'
import { fmtDate } from '../../format'

// Settings → AI: the provider every project's Ask answers with, its model,
// key and base URL, a connection test that tries the unsaved form, this
// month's spending with the monthly limit, and prices for a model with no
// listed one. The organization's owners and admins; the setting is the
// server's. The saved key never comes back from the server: the panel
// shows its last characters and offers to replace or remove it.

const OTHER = '__other'

// What a model name looks like per provider, for the free-text field.
const MODEL_PLACEHOLDER: Record<string, string> = {
  anthropic: 'claude-…',
  openai: 'gpt-…',
  gemini: 'gemini-…',
  openai_compatible: 'qwen3:…',
}

type TestState = { state: 'idle' } | { state: 'running' } | { state: 'done'; result: AiTestResult } | { state: 'failed'; error: string }

function dayLabel(iso: string): string {
  return fmtDate(new Date(iso + 'T00:00:00Z'))
}

export default function Ai() {
  const { refreshAi } = useApp()
  const [s, setS] = useState<AiSettings | null>(null)
  const [loadErr, setLoadErr] = useState<string | null>(null)
  const [provider, setProvider] = useState('')
  const [model, setModel] = useState('')
  const [modelOther, setModelOther] = useState(false)
  const [baseUrl, setBaseUrl] = useState('')
  const [key, setKey] = useState('')
  const [replacing, setReplacing] = useState(false)
  const [confirmRemove, setConfirmRemove] = useState(false)
  const [limit, setLimit] = useState('0')
  const [priceIn, setPriceIn] = useState('')
  const [priceOut, setPriceOut] = useState('')
  const [busy, setBusy] = useState(false)
  const [saved, setSaved] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [test, setTest] = useState<TestState>({ state: 'idle' })

  const apply = (r: AiSettings) => {
    setS(r)
    setProvider(r.provider)
    const p = r.providers.find((x) => x.key === r.provider)
    const m = r.model || p?.default_model || ''
    setModel(m)
    setModelOther(!!p && p.models.length > 0 && m !== '' && !p.models.includes(m))
    setBaseUrl(r.base_url ?? '')
    setLimit(String(r.monthly_limit_usd ?? 0))
    setPriceIn(r.price_input ? String(r.price_input) : '')
    setPriceOut(r.price_output ? String(r.price_output) : '')
    setKey('')
    setReplacing(false)
    setConfirmRemove(false)
  }

  useEffect(() => {
    api
      .aiSettings()
      .then(apply)
      .catch((err: Error) => setLoadErr(err.message))
  }, [])

  if (!s) {
    if (!loadErr) return <Loading />
    return <div className="banner warn">⚠ Could not load the AI settings: {loadErr}</div>
  }

  const providers = s.providers ?? []
  const prov: AiProviderInfo | undefined = providers.find((p) => p.key === provider)
  const listed = (prov?.models.length ?? 0) > 0
  // The saved key is shown only for the provider it was saved for; a new
  // provider wants its own key.
  const savedKeyApplies = s.key_set && provider === s.provider
  const showKeyInput = !savedKeyApplies || replacing
  const short = (label: string) => label.split(' (')[0]
  const savedLabel = short(providers.find((p) => p.key === s.provider)?.label ?? s.provider)
  // A key saved for another provider is never sent to this one.
  const dropSavedKey = s.key_set && !savedKeyApplies && !key.trim()
  const hint = s.key_hint.replace(/^…/, '')
  const configured = s.provider !== '' && (s.key_set || !providers.find((p) => p.key === s.provider)?.needs_key)

  const changed = () => {
    setSaved(false)
    setTest({ state: 'idle' })
  }

  const pickProvider = (k: string) => {
    const p = providers.find((x) => x.key === k)
    setProvider(k)
    setModel(p?.default_model || '')
    setModelOther(false)
    // A provider that needs a base URL starts from its usual one (Ollama's
    // address for an OpenAI-compatible endpoint).
    setBaseUrl(k === s.provider ? s.base_url ?? '' : p?.needs_base_url ? p.default_base_url : '')
    setKey('')
    setReplacing(false)
    changed()
  }

  const pickModel = (v: string) => {
    if (v === OTHER) {
      setModelOther(true)
      setModel('')
    } else {
      setModelOther(false)
      setModel(v)
    }
    changed()
  }

  // The form's checks, before anything is sent. Returns the problem, or
  // null when the form can be saved.
  const problem = (): string | null => {
    if (!prov) return 'Choose a provider.'
    if (!model.trim()) return 'Enter the model to use.'
    if (prov.needs_base_url && !baseUrl.trim()) return `Enter the base URL of your ${short(prov.label)} server.`
    if (baseUrl.trim() && !/^https?:\/\/\S+$/i.test(baseUrl.trim())) return 'The base URL must start with http:// or https://.'
    if (prov.needs_key && !savedKeyApplies && !key.trim()) return `Enter an API key for ${short(prov.label)}.`
    const n = Number(limit)
    if (limit.trim() === '' || !isFinite(n) || n < 0) return 'Enter a monthly limit in dollars, or 0 for none.'
    return null
  }

  const save = (e: FormEvent) => {
    e.preventDefault()
    const p = problem()
    setSaved(false)
    if (p) {
      setError(p)
      return
    }
    setError(null)
    setBusy(true)
    const body: AiSettingsUpdate = {
      provider,
      model: model.trim(),
      base_url: baseUrl.trim(),
      monthly_limit_usd: Number(limit),
      price_input: Number(priceIn || 0),
      price_output: Number(priceOut || 0),
    }
    if (key.trim()) body.api_key = key.trim()
    else if (dropSavedKey) body.clear_key = true
    api
      .saveAiSettings(body)
      .then((r) => {
        apply(r)
        setSaved(true)
        refreshAi()
      })
      .catch((err: Error) => setError(err.message))
      .finally(() => setBusy(false))
  }

  const runTest = () => {
    if (!prov || !model.trim()) {
      setTest({ state: 'failed', error: prov ? 'Enter the model to try.' : 'Choose a provider first.' })
      return
    }
    setTest({ state: 'running' })
    // Exactly what the form shows: a left-out key means the saved one,
    // which is tried only with the provider it was saved for. An empty base
    // URL means the provider's usual one.
    const body: { provider: string; model: string; api_key?: string; base_url: string } = {
      provider,
      model: model.trim(),
      base_url: baseUrl.trim(),
    }
    if (key.trim()) body.api_key = key.trim()
    else if (dropSavedKey) body.api_key = ''
    api
      .testAi(body)
      .then((result) => setTest({ state: 'done', result }))
      .catch((err: Error) => setTest({ state: 'failed', error: err.message }))
  }

  const removeKey = () => {
    setBusy(true)
    setError(null)
    api
      .saveAiSettings({ clear_key: true })
      .then((r) => {
        apply(r)
        refreshAi()
      })
      .catch((err: Error) => setError(err.message))
      .finally(() => setBusy(false))
  }

  const limitN = s.monthly_limit_usd
  const spent = s.usage.usd
  const pct = limitN > 0 ? Math.min(100, (spent / limitN) * 100) : 0
  const placeholder = MODEL_PLACEHOLDER[provider] ?? 'model name'

  return (
    <form className="card ai-panel" onSubmit={save} noValidate>
      <div className="ai-head">
        <div>
          <h2>AI assistant</h2>
          <div className="sub">
            Ask answers questions with this model. Everything else in Mixdive works without one.
          </div>
        </div>
        <span className={`ai-status ${configured ? 'on' : 'off'}`}>
          <i aria-hidden="true" />
          {configured ? 'Connected' : 'Not connected'}
        </span>
      </div>

      {error && (
        <div className="banner warn" role="alert">
          ⚠ {error}
        </div>
      )}

      <div className="ai-grid">
        <div className="field">
          <label htmlFor="ai-provider">Provider</label>
          <select id="ai-provider" value={provider} onChange={(e) => pickProvider(e.target.value)}>
            {!prov && <option value="">Choose a provider…</option>}
            {providers.map((p) => (
              <option key={p.key} value={p.key}>
                {p.label}
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label htmlFor={listed ? 'ai-model' : 'ai-model-text'}>Model</label>
          {listed && (
            <select
              id="ai-model"
              value={modelOther ? OTHER : model}
              onChange={(e) => pickModel(e.target.value)}
            >
              {!modelOther && model === '' && <option value="">Choose a model…</option>}
              {prov!.models.map((m) => (
                <option key={m} value={m}>
                  {m}
                  {m === prov!.default_model ? ' (default)' : ''}
                </option>
              ))}
              <option value={OTHER}>Other…</option>
            </select>
          )}
          {(!listed || modelOther) && (
            <input
              id="ai-model-text"
              type="text"
              className={listed ? 'ai-model-other' : undefined}
              aria-label={listed ? 'Model name' : undefined}
              value={model}
              placeholder={placeholder}
              disabled={!prov}
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => {
                setModel(e.target.value)
                changed()
              }}
            />
          )}
          {!listed && prov && <div className="hint">The model's id as the provider names it.</div>}
        </div>
        {prov?.needs_base_url && (
          <div className="field">
            <label htmlFor="ai-base">Base URL</label>
            <input
              id="ai-base"
              type="url"
              className="mono-input"
              value={baseUrl}
              placeholder={prov.default_base_url}
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => {
                setBaseUrl(e.target.value)
                changed()
              }}
            />
            <div className="hint">Reached from this server, not from your browser.</div>
          </div>
        )}
      </div>

      <div className="field">
        <label htmlFor="ai-key" id="ai-key-label">
          {prov && !prov.needs_key ? 'API key (optional)' : 'API key'}
        </label>
        {showKeyInput ? (
          <div className="ai-key-row">
            <input
              id="ai-key"
              type="password"
              className="mono-input"
              value={key}
              autoComplete="new-password"
              spellCheck={false}
              placeholder={prov && !prov.needs_key ? 'Only if your endpoint asks for one' : 'Paste the key'}
              onChange={(e) => {
                setKey(e.target.value)
                changed()
              }}
            />
            {replacing && (
              <button
                type="button"
                className="btn"
                onClick={() => {
                  setReplacing(false)
                  setKey('')
                }}
              >
                Cancel
              </button>
            )}
          </div>
        ) : (
          <div className="ai-key-row">
            <span className="key-saved" aria-labelledby="ai-key-label">
              {hint ? (
                <>
                  Saved key ending in <span className="mono">{hint}</span>
                </>
              ) : (
                'A key is saved'
              )}
            </span>
            <button type="button" className="btn" onClick={() => setReplacing(true)}>
              Replace
            </button>
          </div>
        )}
        <div className="hint">
          {s.key_set && !savedKeyApplies
            ? prov && !prov.needs_key
              ? `The key saved for ${savedLabel} is removed when you save. Enter one only if your endpoint asks for a key.`
              : `The key saved for ${savedLabel} is not used for ${prov ? short(prov.label) : 'this provider'}. Enter its own key.`
            : 'Stored in your database and never shown again. Replace it any time.'}
          {savedKeyApplies && !replacing && (
            <>
              {' '}
              {confirmRemove ? (
                <span className="ai-confirm">
                  Remove it? Ask stops answering until a new key is saved.{' '}
                  <button type="button" className="linkbtn danger" onClick={removeKey} disabled={busy}>
                    Remove key
                  </button>{' '}
                  <button type="button" className="linkbtn" onClick={() => setConfirmRemove(false)}>
                    Cancel
                  </button>
                </span>
              ) : (
                <button type="button" className="linkbtn danger" onClick={() => setConfirmRemove(true)}>
                  Remove key
                </button>
              )}
            </>
          )}
        </div>
      </div>

      {prov && !prov.needs_base_url && (
        <details className="advanced ai-advanced" open={s.base_url !== '' && provider === s.provider}>
          <summary>Advanced</summary>
          <div className="adv-body">
            <div className="field" style={{ marginBottom: 0 }}>
              <label htmlFor="ai-base-override">Base URL override</label>
              <input
                id="ai-base-override"
                type="url"
                className="mono-input"
                value={baseUrl}
                placeholder={prov.default_base_url}
                autoComplete="off"
                spellCheck={false}
                onChange={(e) => {
                  setBaseUrl(e.target.value)
                  changed()
                }}
              />
              <div className="hint">Leave empty to use {prov.default_base_url}. Set it for a proxy or a regional endpoint.</div>
            </div>
          </div>
        </details>
      )}

      <div className="ai-test">
        <button type="button" className="btn" onClick={runTest} disabled={test.state === 'running'}>
          {test.state === 'running' ? 'Testing…' : 'Test connection'}
        </button>
        <span role="status" className="ai-test-result">
          {test.state === 'done' && test.result.ok && (
            <span className="ok">
              ✓ Connected{test.result.model ? ` to ${test.result.model}` : ''} · answered in {fmtMs(test.result.ms)}
            </span>
          )}
          {test.state === 'done' && !test.result.ok && <span className="bad">✗ {test.result.error || 'The provider did not answer.'}</span>}
          {test.state === 'failed' && <span className="bad">✗ {test.error}</span>}
          {test.state === 'idle' && <span className="muted">Tries the values above, saved or not.</span>}
        </span>
      </div>

      <div className="ai-section">
        <h3>Usage and limits</h3>
        <div className="ai-usage">
          <span>
            This month: <b>{s.usage.questions.toLocaleString('en-US')}</b>{' '}
            {s.usage.questions === 1 ? 'question' : 'questions'} · about <b>{fmtUsd(spent)}</b> on your provider account
          </span>
          {limitN > 0 && (
            <span className="muted">
              {fmtUsd(spent)} of {fmtUsd(limitN)}
            </span>
          )}
        </div>
        {limitN > 0 && (
          <div
            className={`meter${pct >= 100 ? ' full' : ''}`}
            role="img"
            aria-label={`${Math.round(pct)} percent of the ${fmtUsd(limitN)} monthly limit used`}
          >
            <div style={{ width: `${pct}%` }} />
          </div>
        )}
        <div className="hint ai-usage-hint">
          Counts again from {dayLabel(s.usage.resets_on)}, across every project of this server. Estimated from token
          counts and the model's prices
          {s.usage.unpriced > 0 ? `; ${s.usage.unpriced} answers from a model with no known price are not in it` : ''}.
        </div>
        <div className="field ai-limit">
          <label htmlFor="ai-limit">Monthly limit</label>
          <div className="prefixed">
            <span aria-hidden="true">$</span>
            <input
              id="ai-limit"
              type="text"
              inputMode="decimal"
              value={limit}
              onChange={(e) => {
                setLimit(e.target.value)
                setSaved(false)
              }}
            />
          </div>
          <div className="hint">0 means no limit. Once it is reached, asking pauses until next month; the dashboard keeps refreshing.</div>
        </div>
        {s.provider && provider === s.provider && !s.price_listed && (
          <fieldset className="field ai-prices">
            <legend>Price per million tokens</legend>
            <div className="ai-price-row">
              <div>
                <label htmlFor="ai-pin">Input</label>
                <div className="prefixed">
                  <span aria-hidden="true">$</span>
                  <input id="ai-pin" type="text" inputMode="decimal" placeholder="none" value={priceIn} onChange={(e) => setPriceIn(e.target.value)} />
                </div>
              </div>
              <div>
                <label htmlFor="ai-pout">Output</label>
                <div className="prefixed">
                  <span aria-hidden="true">$</span>
                  <input id="ai-pout" type="text" inputMode="decimal" placeholder="none" value={priceOut} onChange={(e) => setPriceOut(e.target.value)} />
                </div>
              </div>
            </div>
            <div className="hint">This model has no listed price. Fill these in so spending can be estimated; leave them empty for a model that costs nothing to run.</div>
          </fieldset>
        )}
      </div>

      <div className="ai-section">
        <details className="ai-receives" open>
          <summary>What is sent to the provider</summary>
          <div className="ai-receives-body">
            <ul>
              <li>The question, and for a follow-up the earlier questions and answers of that conversation, as text.</li>
              <li>The definitions of the tools it may call.</li>
              <li>The tools' results: aggregated numbers and labels worked out on this server, at most 25 rows each.</li>
              <li>The confirmed knowledge of the project being asked about.</li>
              <li>Never the database itself, never raw events, and never contact details: email addresses and phone numbers are always taken out of tool results before anything leaves this server.</li>
            </ul>
            <p>
              Names of people can appear in results, for example in a list of top users. With a model you run yourself,
              such as Ollama, vLLM or LM Studio on your own hardware, nothing leaves your network.
            </p>
          </div>
        </details>
      </div>

      <div className="ai-save">
        <button className="btn primary" disabled={busy}>
          Save changes
        </button>
        {saved && <span className="ai-saved">Saved.</span>}
      </div>
    </form>
  )
}
