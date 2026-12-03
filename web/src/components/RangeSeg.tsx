import { rangeNote } from '../format'

// 7/30/90-day range selector with its date note.
export default function RangeSeg({ days, onChange }: { days: number; onChange: (d: number) => void }) {
  return (
    <>
      <div className="seg">
        {[7, 30, 90].map((d) => (
          <button key={d} className={d === days ? 'on' : ''} onClick={() => onChange(d)}>
            {d} days
          </button>
        ))}
      </div>
      <span className="filter-note">{rangeNote(days)}</span>
    </>
  )
}
