import { OtpInput } from './otp-input'
import type { ComponentProps } from 'react'

type SecondFactorInputProps = ComponentProps<typeof OtpInput> & { recoveryMode: boolean }

export function SecondFactorInput({ recoveryMode, ...input }: SecondFactorInputProps) {
  if (!recoveryMode) return <OtpInput {...input} />

  return (
    <div className="login-field">
      <label className="field-label" htmlFor={input.id}>Код восстановления</label>
      <input
        className="field auth-code"
        id={input.id}
        value={input.value}
        onChange={(event) => input.onChange(event.target.value)}
        disabled={input.disabled}
        aria-describedby={input.describedBy}
        aria-invalid={input.invalid}
        autoCapitalize="none"
        spellCheck={false}
        required
      />
    </div>
  )
}
