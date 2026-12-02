import { useEffect, useRef } from 'react'
import { Brand } from '@/components/ui/workspace'
import { FlowButton } from '@/components/ui/flow-button'
import { OtpInput } from '@/components/ui/otp-input'
import { useLogin } from './use-login'

export function Login({ onDone }: { onDone: () => void }) {
  const {
    email,
    setEmail,
    password,
    setPassword,
    code,
    updateCode,
    error,
    invalidCode,
    busy,
    step,
    otpStep,
    leaving,
    success,
    recoveryMode,
    codeReady,
    locked,
    submit,
    toggleRecoveryMode,
    backToPassword,
  } = useLogin(onDone)
  const formRef = useRef<HTMLFormElement>(null)
  const codeDescription = error
    ? 'login-description login-error'
    : 'login-description'

  useEffect(() => {
    if (locked) return
    const field = formRef.current?.elements.namedItem(
      otpStep ? 'login-code' : 'login-email',
    )
    if (field instanceof HTMLInputElement) field.focus()
  }, [otpStep, recoveryMode, locked])

  return (
    <main className="auth-page">
      <section
        className={`auth-card${otpStep ? ' auth-card-otp' : ''}${success ? ' auth-complete' : ''}`}
        aria-label="Вход в Pentaract"
      >
        <Brand />
        <div
          className={`auth-stage${leaving ? ' auth-stage-leaving' : ''}`}
          key={step}
        >
          <h1>{otpStep ? 'Подтвердите вход' : 'Вход в Pentaract'}</h1>
          <p className="auth-description" id="login-description">
            {!otpStep
              ? 'Введите логин и пароль.'
              : recoveryMode
                ? 'Введите один из сохранённых кодов восстановления.'
                : 'Введите 6 цифр из приложения-аутентификатора.'}
          </p>
          <form
            ref={formRef}
            className="login-form"
            onSubmit={submit}
            aria-busy={busy}
          >
            {error && (
              <div className="login-summary" id="login-error" role="alert">
                {error}
              </div>
            )}
            {!otpStep ? (
              <>
                <div className="login-field">
                  <label className="field-label" htmlFor="login-email">
                    Логин
                  </label>
                  <input
                    className="field"
                    id="login-email"
                    type="email"
                    autoComplete="username"
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    disabled={locked}
                    required
                  />
                </div>
                <div className="login-field">
                  <label className="field-label" htmlFor="login-password">
                    Пароль
                  </label>
                  <input
                    className="field"
                    id="login-password"
                    type="password"
                    autoComplete="current-password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    disabled={locked}
                    required
                  />
                </div>
                <FlowButton
                  type="submit"
                  className="w-full min-h-[50px]"
                  text={busy ? 'Проверяем…' : 'Войти'}
                  loading={busy}
                  disabled={locked}
                />
              </>
            ) : (
              <>
                {recoveryMode ? (
                  <div className="login-field">
                    <label className="field-label" htmlFor="login-code">
                      Код восстановления
                    </label>
                    <input
                      className="field auth-code"
                      id="login-code"
                      value={code}
                      onChange={(e) => updateCode(e.target.value)}
                      disabled={locked}
                      aria-describedby={codeDescription}
                      aria-invalid={invalidCode}
                      autoCapitalize="none"
                      spellCheck={false}
                      required
                    />
                  </div>
                ) : (
                  <OtpInput
                    id="login-code"
                    value={code}
                    onChange={updateCode}
                    disabled={locked}
                    invalid={invalidCode}
                    describedBy={codeDescription}
                  />
                )}
                <button
                  className="btn auth-otp-submit"
                  type="submit"
                  disabled={locked || !codeReady}
                >
                  {success
                    ? 'Готово'
                    : busy
                      ? 'Проверяем…'
                      : 'Подтвердить вход'}
                </button>
                <div className="auth-otp-actions">
                  <button
                    className="auth-back"
                    type="button"
                    disabled={locked}
                    onClick={toggleRecoveryMode}
                  >
                    {recoveryMode
                      ? 'Использовать код из приложения'
                      : 'Использовать код восстановления'}
                  </button>
                  <button
                    className="auth-back"
                    type="button"
                    disabled={locked}
                    onClick={backToPassword}
                  >
                    Назад к паролю
                  </button>
                </div>
              </>
            )}
          </form>
        </div>
      </section>
    </main>
  )
}
