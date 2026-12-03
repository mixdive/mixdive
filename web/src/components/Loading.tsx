// Page-level "Loading…" placeholder shown while a screen's first fetch is
// in flight — a loading screen must never read as "no data". The
// .loading reveal is delayed a beat in CSS so fast loads never flash;
// tables reuse the same class on their placeholder row.
export default function Loading() {
  return <div className="loading">Loading…</div>
}
