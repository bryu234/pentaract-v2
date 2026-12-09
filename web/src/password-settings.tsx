import { useState, type FormEvent } from 'react'
import { AccountDialog } from '@/components/ui/account-dialog'
import { api } from './api'

export function PasswordSettings() {
  const [open, setOpen] = useState(false)
  const [changed, setChanged] = useState(false)

  return (
    <div className="panel settings-card">
      <h2>Пароль</h2>
      {changed && <p role="status">Пароль изменён. Остальные сессии завершены.</p>}
      <div className="settings-actions">
        <button className="btn" onClick={() => {
          setChanged(false)
          setOpen(true)
        }}>
          Сменить пароль
        </button>
      </div>
      {open && (
        <PasswordDialog
          onClose={() => setOpen(false)}
          onChanged={() => {
            setChanged(true)
            setOpen(false)
          }}
        />
      )}
    </div>
  )
}

function PasswordDialog({ onClose, onChanged }: { onClose: () => void; onChanged: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    const fields = new FormData(event.currentTarget)
    const currentPassword = fields.get('current_password')
    const newPassword = fields.get('new_password')
    if (newPassword !== fields.get('confirm_password')) {
      setError('Новые пароли не совпадают.')
      return
    }

    setError('')
    setBusy(true)
    try {
      await api('/settings/password', {
        method: 'POST',
        body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }),
      })
      onChanged()
    } catch (e) {
      const message = (e as Error).message
      if (message === 'invalid password') {
        setError('Неверный текущий пароль.')
      } else if (message === 'password must contain at least 12 characters') {
        setError('Новый пароль должен содержать не менее 12 символов.')
      } else {
        setError(message)
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <AccountDialog title="Смена пароля" busy={busy} onClose={onClose}>
      <form className="login-form" onSubmit={submit} aria-busy={busy}>
        {error && <div className="login-summary" role="alert">{error}</div>}
        <div className="login-field">
          <label className="field-label" htmlFor="current-password">Текущий пароль</label>
          <input className="field" id="current-password" name="current_password" type="password" autoComplete="current-password" disabled={busy} required />
        </div>
        <div className="login-field">
          <label className="field-label" htmlFor="new-password">Новый пароль</label>
          <input className="field" id="new-password" name="new_password" type="password" autoComplete="new-password" aria-describedby="new-password-help" minLength={12} disabled={busy} required />
          <span className="form-help" id="new-password-help">Не менее 12 символов.</span>
        </div>
        <div className="login-field">
          <label className="field-label" htmlFor="confirm-password">Повторите новый пароль</label>
          <input className="field" id="confirm-password" name="confirm_password" type="password" autoComplete="new-password" disabled={busy} required />
        </div>
        <button className="btn btn-primary" disabled={busy}>{busy ? 'Сохраняем…' : 'Сменить пароль'}</button>
      </form>
    </AccountDialog>
  )
}
