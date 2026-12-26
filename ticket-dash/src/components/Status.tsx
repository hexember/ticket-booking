import type { Loaded } from './useLoad'

/** What to show while data is missing. */
export function Status({ loaded }: { loaded: Loaded<unknown> }) {
  if (loaded.error) {
    return (
      <p role="alert" className="error">
        {loaded.error} <button onClick={loaded.retry}>Try again</button>
      </p>
    )
  }
  return <p role="status">Loading…</p>
}
