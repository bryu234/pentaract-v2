import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { OTP_LENGTH, OtpInput } from '@/components/ui/otp-input'
import { Feedback } from '@/components/ui/workspace'
import { api } from './api'

type Enrollment = {
  enrollment_id: string
  manual_secret: string
  otpauth_uri: string
}

const statusKey = ['totp-settings']
const endpoint = '/settings/2fa'
const invalidCodeMessage = 'Неверный код. Попробуйте ещё раз.'

export function TotpSettings() {
  const status = useQuery({
    queryKey: statusKey,
    queryFn: () => api<{ enabled: boolean }>(endpoint),
  })
  const [action, setAction] = useState<'enable' | 'disable' | null>(null)
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [enrollment, setEnrollment] = useState<Enrollment | null>(null)
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  function closeForm() {
    setAction(null)
    setPassword('')
    setCode('')
    setEnrollment(null)
    setError('')
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (busy) return
    setBusy(true)
    setError('')
    try {
      if (action === 'disable') {
        await api(`${endpoint}/disable`, {
          method: 'POST',
          body: JSON.stringify({ password, code }),
        })
        closeForm()
        await status.refetch()
      } else if (enrollment) {
        const result = await api<{ recovery_codes: string[] }>(`${endpoint}/enable`, {
          method: 'POST',
          body: JSON.stringify({ enrollment_id: enrollment.enrollment_id, code }),
        })
        setRecoveryCodes(result.recovery_codes)
        closeForm()
        await status.refetch()
      } else {
        const result = await api<Enrollment>(`${endpoint}/enrollment`, {
          method: 'POST',
          body: JSON.stringify({ password }),
        })
        setPassword('')
        setEnrollment(result)
      }
    } catch (e) {
      const message = (e as Error).message
      if (message === 'invalid password') {
        setError('Неверный пароль.')
      } else if (message === 'invalid second factor') {
        setError(invalidCodeMessage)
        setCode('')
      } else if (message === 'TOTP enrollment expired') {
        setEnrollment(null)
        setCode('')
        setError('Начните подключение заново.')
      } else if (message === '2FA status changed') {
        closeForm()
        setError('Статус двухфакторной аутентификации изменился.')
        await status.refetch()
      } else {
        setError(message)
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="panel settings-card">
      <div className="settings-heading">
        <h2>Двухфакторная аутентификация</h2>
        {status.data && (
          <span className="tag">
            {status.data.enabled ? 'ВКЛЮЧЕНА' : 'ВЫКЛЮЧЕНА'}
          </span>
        )}
      </div>
      {status.isLoading && <p role="status">Загрузка…</p>}
      {status.isError && <Feedback>Не удалось загрузить статус.</Feedback>}
      {error && <Feedback>{error}</Feedback>}
      {recoveryCodes.length > 0 ? (
        <div className="form-grid">
          <Feedback>Сохраните одноразовые коды восстановления.</Feedback>
          <pre className="recovery-codes">{recoveryCodes.join('\n')}</pre>
          <div>
            <button className="btn btn-primary" onClick={() => setRecoveryCodes([])}>
              Я сохранил коды
            </button>
          </div>
        </div>
      ) : action ? (
        <form className="form-grid" onSubmit={submit}>
          {enrollment ? (
            <>
              <div>
                <label className="field-label" htmlFor="totp-secret">
                  Ключ для приложения-аутентификатора
                </label>
                <input className="field" id="totp-secret" value={enrollment.manual_secret} readOnly />
              </div>
              <div>
                <a className="btn" href={enrollment.otpauth_uri}>Открыть в приложении</a>
              </div>
              <div>
                <label className="field-label" htmlFor="totp-code">Шестизначный код</label>
                <OtpInput
                  id="totp-code"
                  value={code}
                  onChange={setCode}
                  invalid={error === invalidCodeMessage}
                  disabled={busy}
                />
              </div>
            </>
          ) : (
            <div>
              <label className="field-label" htmlFor="totp-password">Текущий пароль</label>
              <input
                className="field"
                id="totp-password"
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                disabled={busy}
                required
              />
            </div>
          )}
          {action === 'disable' && (
            <div>
              <label className="field-label" htmlFor="totp-disable-code">
                Код из приложения или код восстановления
              </label>
              <input
                className="field"
                id="totp-disable-code"
                autoComplete="one-time-code"
                value={code}
                onChange={(e) => setCode(e.target.value)}
                disabled={busy}
                required
              />
            </div>
          )}
          <div className="settings-actions">
            <button
              className="btn btn-primary"
              disabled={busy || Boolean(enrollment && code.length !== OTP_LENGTH)}
            >
              {action === 'disable' ? 'Отключить' : enrollment ? 'Подключить' : 'Продолжить'}
            </button>
            <button type="button" className="btn" disabled={busy} onClick={closeForm}>
              Отмена
            </button>
          </div>
        </form>
      ) : status.data && (
        <div className="settings-actions">
          <button className="btn" disabled={busy} onClick={() => {
            setError('')
            setAction(status.data.enabled ? 'disable' : 'enable')
          }}>
            {status.data.enabled ? 'Отключить' : 'Подключить'}
          </button>
        </div>
      )}
    </div>
  )
}
