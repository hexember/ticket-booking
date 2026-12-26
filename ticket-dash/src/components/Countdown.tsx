import { useEffect, useEffectEvent, useState } from 'react'

/** Whole seconds left. Never below zero. */
const secondsLeft = (endsAt: number) => Math.max(0, Math.ceil((endsAt - Date.now()) / 1000))

/**
 * Shows the time left. Every tick works it out again from the end time, so a
 * sleeping tab is right as soon as it wakes.
 */
export function Countdown({ endsAt, onEnd }: { endsAt: number; onEnd: () => void }) {
  const [left, setLeft] = useState(() => secondsLeft(endsAt))
  const ended = useEffectEvent(onEnd)

  useEffect(() => {
    const update = () => {
      const now = secondsLeft(endsAt)
      setLeft(now)
      if (now === 0) {
        clearInterval(timer)
        ended()
      }
    }
    const timer = setInterval(update, 500)
    update()
    document.addEventListener('visibilitychange', update)
    return () => {
      clearInterval(timer)
      document.removeEventListener('visibilitychange', update)
    }
  }, [endsAt])

  const text = `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`
  return (
    <span role="timer" aria-label={`Time left: ${text}`}>
      {text}
    </span>
  )
}
