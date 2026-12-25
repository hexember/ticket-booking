// Keeps one WebSocket open per seat map, and says when to start again.
import type { LiveMessage } from '../seatmap/reducer'

const FIRST_WAIT = 1_000
const LONGEST_WAIT = 30_000
/** After this long in the background the socket may be dead without a sign. */
const HIDDEN_TOO_LONG = 20_000

/**
 * Wait longer after each failed try. The randomness keeps thousands of
 * phones from coming back in the same second.
 */
export function reconnectDelay(failures: number, random = Math.random()): number {
  return Math.min(LONGEST_WAIT, FIRST_WAIT * 2 ** failures) * (0.5 + random / 2)
}

type Handlers = {
  /** Fetch the map now. The signal ends when this socket does. */
  onOpen: (signal: AbortSignal) => void
  onMessage: (message: LiveMessage) => void
  /** The socket would not open at all. The rest of the API may still work. */
  onRefused: (signal: AbortSignal) => void
  onClose: () => void
}

export type LiveConnection = {
  /** Drop this socket and start again from the beginning. */
  restart: () => void
  /** Map and hold are loaded, so the next failure starts with a short wait. */
  healthy: () => void
  stop: () => void
}

export function watchShow(showId: string, handlers: Handlers): LiveConnection {
  const url = `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/v1/shows/${encodeURIComponent(showId)}/live`
  let socket: WebSocket | null = null
  let life = new AbortController()
  let timer: ReturnType<typeof setTimeout> | undefined
  let failures = 0
  let hiddenSince: number | null = null

  function open() {
    clearTimeout(timer)
    life.abort()
    const mine = new WebSocket(url)
    socket = mine
    life = new AbortController()
    const { signal } = life
    let opened = false
    mine.onopen = () => {
      opened = true
      if (socket === mine) handlers.onOpen(signal)
    }
    mine.onmessage = (event) => socket === mine && handlers.onMessage(JSON.parse(event.data as string) as LiveMessage)
    mine.onclose = () => {
      if (socket !== mine) return
      retry()
      if (!opened) {
        life = new AbortController() // ends when the next try begins
        handlers.onRefused(life.signal)
      }
    }
  }

  function drop() {
    const old = socket
    socket = null // its events no longer count
    life.abort()
    old?.close()
    handlers.onClose()
  }

  function retry() {
    drop()
    clearTimeout(timer)
    timer = setTimeout(open, reconnectDelay(failures++))
  }

  function reconnectNow() {
    drop()
    open()
  }

  // Tell the server why the socket is about to close. Both are best effort,
  // and the last one counts: closing a tab fires "hidden" first.
  const say = (word: 'hidden' | 'leaving') => {
    if (socket?.readyState === WebSocket.OPEN) socket.send(word)
  }
  const onVisibility = () => {
    if (document.visibilityState === 'hidden') {
      hiddenSince = Date.now()
      say('hidden')
    } else {
      const away = hiddenSince === null ? 0 : Date.now() - hiddenSince
      hiddenSince = null
      if (away > HIDDEN_TOO_LONG) reconnectNow()
    }
  }
  const onPageHide = () => say('leaving')
  const onPageShow = (event: PageTransitionEvent) => event.persisted && reconnectNow()
  // A lost network does not close a socket by itself.
  const onOffline = () => {
    clearTimeout(timer)
    drop()
  }
  const onOnline = () => reconnectNow()

  document.addEventListener('visibilitychange', onVisibility)
  window.addEventListener('pagehide', onPageHide)
  window.addEventListener('pageshow', onPageShow)
  window.addEventListener('offline', onOffline)
  window.addEventListener('online', onOnline)
  open()

  return {
    restart: retry,
    healthy: () => (failures = 0),
    stop() {
      document.removeEventListener('visibilitychange', onVisibility)
      window.removeEventListener('pagehide', onPageHide)
      window.removeEventListener('pageshow', onPageShow)
      window.removeEventListener('offline', onOffline)
      window.removeEventListener('online', onOnline)
      clearTimeout(timer)
      say('leaving')
      drop()
    },
  }
}
