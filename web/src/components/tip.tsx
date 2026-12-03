import { ReactNode, useLayoutEffect, useRef, useState } from 'react'

interface TipState {
  content: ReactNode
  x: number
  y: number
}

// Chart tooltip: fixed-position, follows the pointer, flips when it would
// leave the viewport.
export function useTip() {
  const [tip, setTip] = useState<TipState | null>(null)
  const ref = useRef<HTMLDivElement>(null)

  useLayoutEffect(() => {
    const el = ref.current
    if (!el || !tip) return
    const r = el.getBoundingClientRect()
    let left = tip.x + 14
    let top = tip.y - r.height - 10
    if (left + r.width > window.innerWidth - 8) left = tip.x - r.width - 14
    if (top < 8) top = tip.y + 16
    el.style.left = `${left}px`
    el.style.top = `${top}px`
  }, [tip])

  const tipEl = tip ? (
    <div className="chart-tip" ref={ref} style={{ left: -9999, top: -9999 }}>
      {tip.content}
    </div>
  ) : null

  return {
    tipEl,
    showTip: (content: ReactNode, x: number, y: number) => setTip({ content, x, y }),
    hideTip: () => setTip(null),
  }
}
