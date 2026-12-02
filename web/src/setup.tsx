import { useState, type FormEvent } from 'react'
import { api, setCSRF } from './api'
import { Brand, Feedback } from '@/components/ui/workspace'

export function Setup({ onDone }: { onDone: () => void }) {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [secret, setSecret] = useState('')
  const [uri, setURI] = useState('')
  const [code, setCode] = useState('')
  const [recovery, setRecovery] = useState<string[]>([])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const start = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      setError('')
      const result = await api<{ manual_secret: string; otpauth_uri: string }>(
        '/setup',
        { method: 'POST', body: JSON.stringify({ email, password }) },
      )
      setSecret(result.manual_secret)
      setURI(result.otpauth_uri)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const verify = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      setError('')
      const result = await api<{
        csrf_token: string
        recovery_codes: string[]
      }>('/setup/verify', { method: 'POST', body: JSON.stringify({ code }) })
      setCSRF(result.csrf_token)
      setRecovery(result.recovery_codes)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="login-shell">
      <aside className="login-story">
        <Brand />
        <div className="login-copy">
          <span className="eyebrow">Личное хранилище</span>
          <h1>
            Ваши файлы.
            <br />
            Ваш порядок.
          </h1>
          <p>
            Спокойное пространство для файлов, папок и понятного контроля
            загрузки.
          </p>
        </div>
      </aside>
      <main className="login-form-side">
        <div className="login-card">
          <span className="eyebrow">Первый запуск</span>
          <h2>Настройка Pentaract</h2>
          <p className="lead">
            Создайте владельца хранилища и включите двухфакторную защиту.
          </p>
          {error && (
            <div className="login-summary" role="alert">
              {error}
            </div>
          )}
          {recovery.length > 0 ? (
            <div className="login-form">
              <Feedback>
                Сохраните одноразовые коды восстановления перед продолжением.
              </Feedback>
              <pre className="recovery-codes">{recovery.join('\n')}</pre>
              <button className="btn btn-primary" onClick={onDone}>
                Я сохранил коды
              </button>
            </div>
          ) : secret ? (
            <form className="login-form" onSubmit={verify}>
              <label className="field-label" htmlFor="setup-secret">
                Секрет для приложения аутентификации
              </label>
              <input
                className="field"
                id="setup-secret"
                value={secret}
                readOnly
              />
              <a className="btn" href={uri}>
                Открыть в приложении
              </a>
              <label className="field-label" htmlFor="setup-code">
                Шестизначный код
              </label>
              <input
                className="field"
                id="setup-code"
                value={code}
                onChange={(e) => setCode(e.target.value)}
                required
              />
              <button className="btn btn-primary" disabled={busy}>
                Проверить TOTP
              </button>
            </form>
          ) : (
            <form className="login-form" onSubmit={start}>
              <label className="field-label" htmlFor="setup-email">
                Email
              </label>
              <input
                className="field"
                id="setup-email"
                type="email"
                autoComplete="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                required
              />
              <label className="field-label" htmlFor="setup-password">
                Пароль (от 12 символов)
              </label>
              <input
                className="field"
                id="setup-password"
                type="password"
                minLength={12}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
              />
              <button className="btn btn-primary" disabled={busy}>
                Создать владельца
              </button>
            </form>
          )}
        </div>
      </main>
    </div>
  )
}
