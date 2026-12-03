import { ReactNode } from 'react'

// Modal dialog.
export default function Modal({
  title,
  sub,
  children,
  foot,
  onClose,
  wide,
}: {
  title: string
  sub?: string
  children: ReactNode
  foot: ReactNode
  onClose: () => void
  // Room for code: the key modal shows snippets and a prompt.
  wide?: boolean
}) {
  return (
    <div className="modal-backdrop" onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div className={wide ? 'modal wide' : 'modal'}>
        <h2>{title}</h2>
        {sub && <div className="sub">{sub}</div>}
        {children}
        <div className="modal-foot">{foot}</div>
      </div>
    </div>
  )
}
