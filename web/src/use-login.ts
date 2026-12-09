import { useEffect, useState, type FormEvent } from 'react'
import { OTP_LENGTH } from '@/components/ui/otp-input'
import { api, setCSRF } from './api'

export function useLogin(onDone: () => void) {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [step, setStep] = useState<'password' | 'otp'>('password')
  const [leaving, setLeaving] = useState(false)
  const [success, setSuccess] = useState(false)
  const [recoveryMode, setRecoveryMode] = useState(false)
  const otpStep = step === 'otp'
  const invalidCodeMessage = 'Неверный код. Попробуйте ещё раз.'
  const invalidCode = error === invalidCodeMessage
  const codeReady = recoveryMode
    ? code.trim().length > 0
    : code.length === OTP_LENGTH
  const locked = busy || leaving || success

  async function transition(next: 'password' | 'otp') {
    if (!matchMedia('(prefers-reduced-motion: reduce)').matches) {
      setLeaving(true)
      await new Promise((resolve) => setTimeout(resolve, 160))
    }
    setStep(next)
    setCode('')
    setError('')
    setRecoveryMode(false)
    setLeaving(false)
  }

  useEffect(() => {
    if (!otpStep) return
    const timer = setTimeout(
      () => {
        setPassword('')
        setCode('')
        setRecoveryMode(false)
        setStep('password')
        setError('Введите пароль ещё раз.')
      },
      5 * 60 * 1000,
    )
    return () => clearTimeout(timer)
  }, [otpStep])

  function updateCode(value: string) {
    setCode(value)
    if (invalidCode) setError('')
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (locked || (otpStep && !codeReady)) return
    setBusy(true)
    setError('')
    try {
      const result = otpStep
        ? await api<{ csrf_token: string }>('/auth/login', {
          method: 'POST',
          body: JSON.stringify({ email, password, code }),
        })
        : await api<{ otp_required: true } | { otp_required: false; csrf_token: string }>('/auth/password', {
          method: 'POST',
          body: JSON.stringify({ email, password }),
        })
      if (!('csrf_token' in result)) {
        await transition('otp')
        return
      }
      setPassword('')
      setCode('')
      setCSRF(result.csrf_token)
      setSuccess(true)
      if (!matchMedia('(prefers-reduced-motion: reduce)').matches) {
        await new Promise((resolve) => setTimeout(resolve, 220))
      }
      onDone()
    } catch (error) {
      const message = (error as Error).message
      if (message === 'invalid credentials') {
        if (otpStep) {
          setPassword('')
          await transition('password')
        }
        setError('Неверный логин или пароль.')
      } else if (message === 'authentication mode changed') {
        setPassword('')
        await transition('password')
        setError('Настройки входа изменились. Введите пароль ещё раз.')
      } else if (message === 'invalid second factor') {
        setError(invalidCodeMessage)
        setCode('')
      } else {
        setError(message)
      }
    } finally {
      setBusy(false)
    }
  }

  function toggleRecoveryMode() {
    setCode('')
    setError('')
    setRecoveryMode(!recoveryMode)
  }

  function backToPassword() {
    setPassword('')
    void transition('password')
  }

  return {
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
  }
}
