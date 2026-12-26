import { useEffect, useState } from 'react'

export type Loaded<T> = { data: T | null; error: string | null; retry: () => void }

/**
 * Loads data when the page opens and whenever key changes. The last answer
 * stays on screen while the next one loads.
 */
export function useLoad<T>(key: string, load: (signal: AbortSignal) => Promise<T>): Loaded<T> {
  const [state, setState] = useState<{ data: T | null; error: string | null }>({ data: null, error: null })
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    const abort = new AbortController()
    load(abort.signal).then(
      (data) => !abort.signal.aborted && setState({ data, error: null }),
      (error: Error) => !abort.signal.aborted && setState({ data: null, error: error.message }),
    )
    return () => abort.abort()
    // load is a new function on every render; key says when it really changed.
  }, [key, attempt])
  return { ...state, retry: () => setAttempt((n) => n + 1) }
}
