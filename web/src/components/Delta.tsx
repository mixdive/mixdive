import { deltaPct } from '../format'

// Tile delta line. Used by the events overview and web analytics tiles.
export default function Delta({ cur, prev, days }: { cur: number; prev: number; days: number }) {
  const pct = deltaPct(cur, prev)
  if (pct === null) return <div className="delta">— vs previous {days} days</div>
  return (
    <div className={`delta ${pct >= 0 ? 'up' : 'down'}`}>
      {pct >= 0 ? '↑' : '↓'} {Math.abs(pct).toFixed(1)}% vs previous {days} days
    </div>
  )
}
