import type { FormEvent, ReactNode } from 'react'
import { FolderOutlined, InfoOutlined } from '@mui/icons-material'

export function Brand() {
  return (
    <span className="brand">
      <span className="brand-mark">P</span>
      <span className="brand-name">Pentaract</span>
    </span>
  )
}
export function Intro({
  eyebrow,
  title,
  description,
  action,
}: {
  eyebrow: string
  title: string
  description: string
  action?: ReactNode
}) {
  return (
    <div className="page-intro">
      <div>
        <span className="eyebrow">{eyebrow}</span>
        <h1>{title}</h1>
        <p className="lead">{description}</p>
      </div>
      {action}
    </div>
  )
}
export function Feedback({
  children,
  onClose,
}: {
  children: ReactNode
  onClose?: () => void
}) {
  return (
    <div className="notice" role="alert">
      <InfoOutlined />
      <div>
        <span>{children}</span>
      </div>
      {onClose && (
        <button
          type="button"
          className="icon-btn"
          onClick={onClose}
          aria-label="Закрыть"
        >
          ×
        </button>
      )}
    </div>
  )
}
export function Empty({
  title,
  description,
  action,
}: {
  title: string
  description: string
  action?: ReactNode
}) {
  return (
    <div className="empty">
      <span className="empty-symbol">
        <FolderOutlined />
      </span>
      <h2>{title}</h2>
      <p>{description}</p>
      {action}
    </div>
  )
}
export function DialogShell({
  title,
  children,
  onClose,
  onSubmit,
  submitLabel,
  disabled = false,
}: {
  title: string
  children: ReactNode
  onClose: () => void
  onSubmit: (e: FormEvent) => void
  submitLabel: string
  disabled?: boolean
}) {
  return (
    <div
      className="dialog-backdrop"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div
        className="dialog"
        role="dialog"
        aria-modal="true"
        aria-label={title}
      >
        <div className="dialog-head">
          <h2>{title}</h2>
          <button
            type="button"
            className="icon-btn"
            onClick={onClose}
            aria-label="Закрыть"
          >
            ×
          </button>
        </div>
        <form onSubmit={onSubmit}>
          {children}
          <div className="dialog-actions">
            <button className="btn" type="button" onClick={onClose}>
              Отмена
            </button>
            <button
              className="btn btn-primary"
              type="submit"
              disabled={disabled}
            >
              {submitLabel}
            </button>
          </div>
        </form>
      </div>
    </div>
  )
}
