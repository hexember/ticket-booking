import { type SubmitEvent, useEffect, useRef, useState } from 'react'
import { ApiError, sendCode, verifyCode } from '../api/client'
import { useAuth } from './auth'
import styles from './LoginDialog.module.css'

/**
 * Not modal on purpose: people can keep choosing seats while it is open.
 * After login the seat map page holds the seats by itself.
 */
export function LoginDialog({ reason, onClose }: { reason?: string; onClose: () => void }) {
  const { setUser } = useAuth()
  const [number, setNumber] = useState('')
  const [code, setCode] = useState('')
  const [step, setStep] = useState<'phone' | 'code'>('phone')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const input = useRef<HTMLInputElement>(null)
  const phone = `+977${number.replace(/\D/g, '')}`

  useEffect(() => input.current?.focus({ preventScroll: true }), [step])

  async function attempt(action: () => Promise<void>) {
    setBusy(true)
    setError(null)
    try {
      await action()
    } catch (e) {
      setError(e instanceof ApiError ? e.message : 'Something went wrong. Please try again.')
    } finally {
      setBusy(false)
    }
  }

  const send = () =>
    attempt(async () => {
      await sendCode(phone)
      setCode('')
      setStep('code')
    })
  const verify = () =>
    attempt(async () => {
      setUser(await verifyCode(phone, code.trim()))
      onClose()
    })

  function submit(event: SubmitEvent) {
    event.preventDefault()
    if (!busy) void (step === 'phone' ? send() : verify())
  }

  return (
    <dialog open className={styles.dialog} aria-labelledby="login-title" onKeyDown={(e) => e.key === 'Escape' && onClose()}>
      <form onSubmit={submit}>
        <div className={styles.head}>
          <h2 id="login-title">Log in</h2>
          <button type="button" className="quiet" onClick={onClose}>
            Close
          </button>
        </div>
        {reason && <p>{reason}</p>}
        {step === 'phone' ? (
          <label>
            Mobile number
            <span className={styles.phone}>
              <span>+977</span>
              <input
                ref={input}
                type="tel"
                inputMode="numeric"
                autoComplete="tel-national"
                placeholder="98XXXXXXXX"
                value={number}
                onChange={(e) => setNumber(e.target.value)}
                required
              />
            </span>
          </label>
        ) : (
          <label>
            Code sent to {phone}
            <input
              ref={input}
              className={styles.code}
              inputMode="numeric"
              autoComplete="one-time-code"
              maxLength={6}
              value={code}
              onChange={(e) => setCode(e.target.value)}
              required
            />
          </label>
        )}
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
        <button className="primary" disabled={busy}>
          {step === 'phone' ? 'Send code' : 'Log in'}
        </button>
        {step === 'code' && (
          <button type="button" className="quiet" disabled={busy} onClick={() => setStep('phone')}>
            Change number or get a new code
          </button>
        )}
      </form>
    </dialog>
  )
}
