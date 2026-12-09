import { useLayoutEffect, useRef, type ReactNode } from 'react'

export function AccountDialog({
  title,
  children,
  busy,
  onClose,
}: {
  title: string
  children: ReactNode
  busy: boolean
  onClose: () => void
}) {
  const ref = useRef<HTMLDialogElement>(null)
  useLayoutEffect(() => {
    const dialog = ref.current
    dialog?.showModal()
    return () => dialog?.close()
  }, [])

  return (
    <dialog
      ref={ref}
      className="dialog account-dialog"
      aria-labelledby="account-dialog-title"
      onCancel={(event) => {
        event.preventDefault()
        if (!busy) onClose()
      }}
    >
      <div className="dialog-head">
        <h2 id="account-dialog-title">{title}</h2>
        <button type="button" className="icon-btn" aria-label="Закрыть" onClick={onClose} disabled={busy}>×</button>
      </div>
      {children}
    </dialog>
  )
}
