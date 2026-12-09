import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { OTP_LENGTH } from '@/components/ui/otp-input'
import { SecondFactorInput } from '@/components/ui/second-factor-input'
import { Feedback } from '@/components/ui/workspace'
import { api } from './api'

type Action = 'enable' | 'disable'
type Enrollment = {
  enrollment_id: string
  manual_secret: string
  otpauth_uri: string
  qr_code_data_url: string
}

const endpoint = '/settings/2fa'
const invalidCodeMessage = 'Неверный код. Попробуйте ещё раз.'

export function TotpSettings() {
  const status = useQuery({
    queryKey: ['totp-settings'],
    queryFn: () => api<{ enabled: boolean }>(endpoint),
  })
  const [action, setAction] = useState<Action | null>(null)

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
      {status.data && (
        <div className="settings-actions">
          <button className="btn" onClick={() => setAction(status.data.enabled ? 'disable' : 'enable')}>
            {status.data.enabled ? 'Отключить' : 'Подключить'}
          </button>
        </div>
      )}
      {action && (
        <TotpDialog
          action={action}
          onClose={() => setAction(null)}
          onChange={() => status.refetch()}
        />
      )}
    </div>
  )
}

function TotpDialog({
  action,
  onClose,
  onChange,
}: {
  action: Action
  onClose: () => void
  onChange: () => Promise<unknown>
}) {
  const dialogRef = useRef<HTMLDialogElement>(null)
  const [step, setStep] = useState<'password' | 'code' | 'recovery-codes' | 'status-changed'>('password')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [enrollment, setEnrollment] = useState<Enrollment | null>(null)
  const [recoveryMode, setRecoveryMode] = useState(false)
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const disabling = action === 'disable'
  const codeReady = recoveryMode ? code.trim().length > 0 : code.length === OTP_LENGTH

  useLayoutEffect(() => {
    const dialog = dialogRef.current
    dialog?.showModal()
    return () => dialog?.close()
  }, [])

  useEffect(() => {
    if (busy) return
    dialogRef.current?.querySelector<HTMLElement>('[data-step-focus], #totp-code')?.focus()
  }, [step, recoveryMode, busy])

  useEffect(() => {
    if (!disabling || step !== 'code' || busy) return
    const timer = window.setTimeout(() => resetToPassword('Введите пароль ещё раз.'), 5 * 60 * 1000)
    return () => window.clearTimeout(timer)
  }, [disabling, step, busy])

  function resetToPassword(message = '') {
    setPassword('')
    setCode('')
    setEnrollment(null)
    setRecoveryMode(false)
    setError(message)
    setStep('password')
  }

  function updateCode(value: string) {
    setCode(value)
    if (error === invalidCodeMessage) setError('')
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (busy || (step === 'code' && !codeReady)) return
    setBusy(true)
    setError('')
    try {
      if (step === 'password') {
        if (disabling) {
          await api(`${endpoint}/disable/password`, { method: 'POST', body: JSON.stringify({ password }) })
        } else {
          const result = await api<Enrollment>(`${endpoint}/enrollment`, {
            method: 'POST',
            body: JSON.stringify({ password }),
          })
          setEnrollment(result)
          setPassword('')
        }
        setStep('code')
      } else if (disabling) {
        await api(`${endpoint}/disable`, { method: 'POST', body: JSON.stringify({ password, code }) })
        await onChange()
        onClose()
      } else if (enrollment) {
        const result = await api<{ recovery_codes: string[] }>(`${endpoint}/enable`, {
          method: 'POST',
          body: JSON.stringify({ enrollment_id: enrollment.enrollment_id, code }),
        })
        setRecoveryCodes(result.recovery_codes)
        setEnrollment(null)
        setCode('')
        setStep('recovery-codes')
        await onChange()
      }
    } catch (e) {
      const message = (e as Error).message
      if (message === 'invalid password') {
        resetToPassword('Неверный пароль.')
      } else if (message === 'invalid second factor') {
        setError(invalidCodeMessage)
        setCode('')
      } else if (message === 'TOTP enrollment expired') {
        resetToPassword('Начните подключение заново.')
      } else if (message === '2FA status changed') {
        resetToPassword()
        setStep('status-changed')
        await onChange()
      } else {
        setError(message)
      }
    } finally {
      setBusy(false)
    }
  }

  const title = step === 'recovery-codes' ? 'Коды восстановления'
    : disabling ? 'Отключение двухфакторной аутентификации' : 'Подключение двухфакторной аутентификации'

  return (
    <dialog
      ref={dialogRef}
      className="dialog totp-dialog"
      aria-labelledby="totp-dialog-title"
      onCancel={(event) => {
        event.preventDefault()
        if (!busy) onClose()
      }}
    >
      <div className="dialog-head">
        <h2 id="totp-dialog-title">{title}</h2>
        <button type="button" className="icon-btn" aria-label="Закрыть" onClick={onClose} disabled={busy}>×</button>
      </div>
      {step === 'status-changed' ? (
        <Feedback>Статус двухфакторной аутентификации изменился.</Feedback>
      ) : step === 'recovery-codes' ? (
        <div className="login-form">
          <Feedback>Сохраните одноразовые коды восстановления.</Feedback>
          <pre className="recovery-codes">{recoveryCodes.join('\n')}</pre>
          <button className="btn btn-primary" data-step-focus onClick={onClose} disabled={busy}>Я сохранил коды</button>
        </div>
      ) : (
        <form className="login-form" onSubmit={submit} aria-busy={busy}>
          {error && <div className="login-summary" id="totp-error" role="alert">{error}</div>}
          {step === 'password' ? (
            <>
              <div className="login-field">
                <label className="field-label" htmlFor="totp-password">Текущий пароль</label>
                <input
                  className="field"
                  id="totp-password"
                  type="password"
                  autoComplete="current-password"
                  value={password}
                  onChange={(event) => setPassword(event.target.value)}
                  data-step-focus
                  disabled={busy}
                  required
                />
              </div>
              <button className="btn btn-primary" disabled={busy}>{busy ? 'Проверяем…' : 'Продолжить'}</button>
            </>
          ) : (
            <>
              {enrollment && (
                <div className="totp-enrollment">
                  <p>Отсканируйте QR-код в приложении-аутентификаторе.</p>
                  <img className="totp-qr" src={enrollment.qr_code_data_url} alt="QR-код для подключения аутентификатора" width="304" height="304" />
                  <details>
                    <summary>Ввести ключ вручную</summary>
                    <input className="field" aria-label="Ключ для приложения-аутентификатора" value={enrollment.manual_secret} readOnly />
                  </details>
                  <a className="auth-back" href={enrollment.otpauth_uri}>Открыть в приложении</a>
                </div>
              )}
              <p id="totp-description" className="totp-code-description">
                {recoveryMode ? 'Введите один из сохранённых кодов восстановления.' : 'Введите 6 цифр из приложения-аутентификатора.'}
              </p>
              <SecondFactorInput
                id="totp-code"
                value={code}
                onChange={updateCode}
                invalid={error === invalidCodeMessage}
                disabled={busy}
                describedBy={error ? 'totp-description totp-error' : 'totp-description'}
                recoveryMode={recoveryMode}
              />
              <button className="btn auth-otp-submit" disabled={busy || !codeReady}>
                {busy ? 'Проверяем…' : disabling ? 'Отключить' : 'Подключить'}
              </button>
              {disabling && (
                <div className="auth-otp-actions">
                  <button type="button" className="auth-back" disabled={busy} onClick={() => {
                    updateCode('')
                    setRecoveryMode(!recoveryMode)
                  }}>
                    {recoveryMode ? 'Использовать код из приложения' : 'Использовать код восстановления'}
                  </button>
                  <button type="button" className="auth-back" disabled={busy} onClick={() => resetToPassword()}>
                    Назад к паролю
                  </button>
                </div>
              )}
            </>
          )}
        </form>
      )}
    </dialog>
  )
}
