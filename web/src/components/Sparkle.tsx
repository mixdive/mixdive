// The AI mark: a four-point sparkle with a small second one, on the
// 15×15 grid of the console's hand-drawn icons. It marks Ask in the sidebar
// and anything an AI wrote.
export default function Sparkle({ size = 15 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 15 15" fill="none" aria-hidden="true">
      <path d="M6.6 2.2 8 6.4l4.2 1.4L8 9.2l-1.4 4.2-1.4-4.2L1 7.8l4.2-1.4Z" fill="currentColor" />
      <path d="M12.2 1 12.75 2.45 14.2 3 12.75 3.55 12.2 5 11.65 3.55 10.2 3 11.65 2.45Z" fill="currentColor" opacity="0.55" />
    </svg>
  )
}
