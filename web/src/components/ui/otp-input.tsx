import { useRef, useState, type ChangeEvent } from 'react'

export const OTP_LENGTH = 6

type OtpInputProps = {
  id: string
  value: string
  onChange: (value: string) => void
  describedBy?: string
  invalid: boolean
  disabled: boolean
}

export function OtpInput({ id, value, onChange, describedBy, invalid, disabled }: OtpInputProps) {
  const inputRef = useRef<HTMLInputElement>(null)
  const [cursor, setCursor] = useState(0)

  function updateCode(event: ChangeEvent<HTMLInputElement>) {
    const input = event.currentTarget
    const digits = input.value.replace(/[^0-9]/g, '').slice(0, OTP_LENGTH)
    const position = Math.min(digits.length, input.value.slice(0, input.selectionStart ?? input.value.length).replace(/[^0-9]/g, '').length)

    if (input.value !== digits) {
      input.value = digits
      input.setSelectionRange(position, position)
    }

    setCursor(position)
    onChange(digits)
  }

  function selectCell(index: number) {
    const input = inputRef.current
    if (!input || disabled) return

    const start = Math.min(index, value.length)
    input.focus()
    input.setSelectionRange(start, Math.min(start + 1, value.length))
    setCursor(start)
  }

  return (
    <label className="otp-field" data-invalid={invalid} data-disabled={disabled}>
      <span className="sr-only">Код из приложения</span>
      <input
        ref={inputRef}
        className="otp-input"
        id={id}
        type="text"
        inputMode="numeric"
        autoComplete="one-time-code"
        pattern="[0-9]{6}"
        value={value}
        onChange={updateCode}
        onSelect={event => setCursor(event.currentTarget.selectionStart ?? value.length)}
        aria-describedby={describedBy}
        aria-invalid={invalid}
        disabled={disabled}
        required
      />
      <span className="otp-cells" aria-hidden="true">
        {Array.from({ length: OTP_LENGTH }, (_, index) => (
          <span
            key={index}
            className="otp-cell"
            data-active={index === Math.min(cursor, value.length, OTP_LENGTH - 1)}
            onClick={event => {
              event.preventDefault()
              selectCell(index)
            }}
          >
            {value[index] && <span className="otp-digit" key={value[index]}>{value[index]}</span>}
          </span>
        ))}
      </span>
    </label>
  )
}
