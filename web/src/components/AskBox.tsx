import { forwardRef, KeyboardEvent, useImperativeHandle, useLayoutEffect, useRef } from 'react'

// The question box of the Ask screens: a textarea that grows with its
// text (to a cap, then scrolls), Enter to send, Shift+Enter for a new line.
// `large` is the home screen's box, the default the follow-up box under an
// answer.

export const MAX_QUESTION = 2000

export interface AskBoxHandle {
  focus: () => void
}

const AskBox = forwardRef<
  AskBoxHandle,
  {
    id: string
    label: string
    // Hide the label visually, keeping it for screen readers.
    hideLabel?: boolean
    value: string
    onChange: (v: string) => void
    onSubmit: () => void
    placeholder: string
    disabled?: boolean
    busy?: boolean
    large?: boolean
  }
>(function AskBox({ id, label, hideLabel, value, onChange, onSubmit, placeholder, disabled, busy, large }, ref) {
  const ta = useRef<HTMLTextAreaElement>(null)
  useImperativeHandle(ref, () => ({
    focus: () => {
      const el = ta.current
      if (!el) return
      el.focus()
      el.setSelectionRange(el.value.length, el.value.length)
    },
  }))

  useLayoutEffect(() => {
    const el = ta.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = `${el.scrollHeight}px`
  }, [value])

  const empty = value.trim() === ''
  const tooLong = value.length > MAX_QUESTION
  const send = () => {
    if (!disabled && !busy && !empty && !tooLong) onSubmit()
  }
  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault()
      send()
    }
  }

  return (
    <div className={`askbox${large ? ' large' : ''}${disabled ? ' disabled' : ''}`}>
      <label htmlFor={id} className={hideLabel ? 'sr-only' : undefined}>
        {label}
      </label>
      <div className="askbox-row">
        <textarea
          id={id}
          ref={ta}
          rows={1}
          value={value}
          placeholder={placeholder}
          disabled={disabled}
          aria-invalid={tooLong || undefined}
          onChange={(e) => onChange(e.target.value)}
          onKeyDown={onKey}
        />
        <button type="button" className="btn primary" onClick={send} disabled={disabled || busy || empty || tooLong}>
          {busy ? 'Asking…' : 'Ask'}
          {!busy && (
            <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M3 8h10M9 4l4 4-4 4" />
            </svg>
          )}
        </button>
      </div>
      {value.length > MAX_QUESTION - 200 && (
        <div className={`askbox-count${tooLong ? ' over' : ''}`} aria-live="polite">
          {value.length.toLocaleString('en-US')} of {MAX_QUESTION.toLocaleString('en-US')} characters
        </div>
      )}
    </div>
  )
})

export default AskBox
