// Everything the seat map page knows, and how each event changes it. This
// file has no side effects. useSeatMap.ts does the talking.
import type { Hold, Seat, SeatMap, Show } from '../api/client'

export const MAX_SEATS = 6

type ServerStatus = SeatMap['seats'][number]['status']

/** What a seat looks like to this user. */
export type SeatView = ServerStatus | 'picking' | 'mine'

/** One live message. It never says who holds a seat. */
export type LiveMessage = { seq: number; held?: string[]; released?: string[]; booked?: string[] }

export type State = {
  show: Show | null
  seats: Seat[]
  status: Record<string, ServerStatus>
  seq: number

  /** True while the map follows the live socket. */
  live: boolean
  /** Messages that arrived before the map did. */
  queue: LiveMessage[]
  /** A message was skipped, so the map must be fetched again. */
  gap: boolean

  hold: Hold | null
  /** False until the server has said whether I hold anything. */
  holdKnown: boolean
  /** My hold may have changed elsewhere, so ask again. */
  holdStale: boolean
  /** Goes up whenever a hold request starts. Older answers are ignored. */
  holdVersion: number
  /** The seats the user wants. The server may not have agreed yet. */
  wanted: string[]
  holdInFlight: boolean
  confirming: boolean

  notice: string | null
}

export const initialState: State = {
  show: null,
  seats: [],
  status: {},
  seq: 0,
  live: false,
  queue: [],
  gap: false,
  hold: null,
  holdKnown: false,
  holdStale: false,
  holdVersion: 0,
  wanted: [],
  holdInFlight: false,
  confirming: false,
  notice: null,
}

export type Action =
  | { type: 'socketOpened' }
  | { type: 'socketClosed' }
  | { type: 'mapLoaded'; map: SeatMap }
  | { type: 'mapReadWithoutSocket'; map: SeatMap }
  | { type: 'mapFailed'; notice: string }
  | { type: 'message'; message: LiveMessage }
  | { type: 'seatTapped'; seatId: string }
  | { type: 'holdRead'; hold: Hold | null; version: number }
  | { type: 'holdReadFailed' }
  | { type: 'holdStarted' }
  | { type: 'holdAnswered'; hold: Hold | null }
  | { type: 'holdRefused'; notice: string; unsure: boolean }
  | { type: 'loginNeeded' }
  | { type: 'loggedOut' }
  | { type: 'timeUp' }
  | { type: 'confirmStarted' }
  | { type: 'confirmFailed'; notice: string; holdGone: boolean }
  | { type: 'noticeClosed' }

export const sameSeats = (a: string[], b: string[]) => a.length === b.length && a.every((id) => b.includes(id))

export const heldSeats = (state: State) => state.hold?.seatIds ?? []

/** True if the server should be told about a new list of seats. */
export const needsHoldRequest = (state: State) =>
  state.holdKnown && !state.holdInFlight && !state.confirming && !sameSeats(state.wanted, heldSeats(state))

export function viewOf(state: State, seatId: string): SeatView {
  const held = heldSeats(state).includes(seatId)
  const wanted = state.wanted.includes(seatId)
  // Only the server's yes makes a seat mine.
  if (held && wanted) return 'mine'
  if (held !== wanted) return 'picking'
  return state.status[seatId] ?? 'booked'
}

function applyMessage(state: State, message: LiveMessage): State {
  if (message.seq <= state.seq) return state // the map already includes it
  if (message.seq !== state.seq + 1) return { ...state, gap: true }

  const status = { ...state.status }
  for (const id of message.held ?? []) status[id] = 'held'
  for (const id of message.released ?? []) status[id] = 'free'
  for (const id of message.booked ?? []) status[id] = 'booked'

  // My own seats changed and I did not ask for it: the time ran out, or
  // another tab did something. The message cannot say which, so ask.
  const changed = [...(message.released ?? []), ...(message.booked ?? [])]
  const surprising = !state.holdInFlight && !state.confirming && changed.some((id) => heldSeats(state).includes(id))
  return { ...state, seq: message.seq, status, holdStale: state.holdStale || surprising }
}

function withHold(state: State, hold: Hold | null): State {
  return { ...state, hold, holdKnown: true, holdStale: false }
}

const lostHold = (state: State, notice: string): State => ({ ...withHold(state, null), wanted: [], notice })

export function reducer(state: State, action: Action): State {
  switch (action.type) {
    case 'socketOpened':
      return { ...state, live: false, queue: [], gap: false }

    case 'socketClosed':
      return { ...state, live: false }

    case 'mapLoaded': {
      const { show, seq, seats } = action.map
      const status = Object.fromEntries(seats.map((s) => [s.id, s.status]))
      const base = { ...state, show, seq, seats, status, live: true, queue: [], gap: false, notice: state.show ? state.notice : null }
      return state.queue.reduce(applyMessage, base)
    }

    case 'mapReadWithoutSocket': {
      // Good enough to choose from. The server still decides every hold.
      if (state.live) return state
      const { show, seq, seats } = action.map
      return { ...state, show, seq, seats, status: Object.fromEntries(seats.map((s) => [s.id, s.status])), notice: state.show ? state.notice : null }
    }

    case 'mapFailed':
      return state.show ? state : { ...state, notice: action.notice }

    case 'message':
      return state.live ? applyMessage(state, action.message) : { ...state, queue: [...state.queue, action.message] }

    case 'seatTapped': {
      if (state.confirming) return state
      const { seatId } = action
      if (state.wanted.includes(seatId)) {
        return { ...state, wanted: state.wanted.filter((id) => id !== seatId), notice: null }
      }
      const view = viewOf(state, seatId)
      if (view === 'held' || view === 'booked') return state
      if (state.wanted.length >= MAX_SEATS) {
        return { ...state, notice: `You can choose up to ${MAX_SEATS} seats.` }
      }
      return { ...state, wanted: [...state.wanted, seatId], notice: null }
    }

    case 'holdRead': {
      if (state.holdInFlight || state.confirming || action.version !== state.holdVersion) return state
      if (action.hold) {
        // Keep seats tapped since the last answer; otherwise show what I hold.
        const untouched = sameSeats(state.wanted, heldSeats(state))
        return { ...withHold(state, action.hold), wanted: untouched ? action.hold.seatIds : state.wanted }
      }
      if (state.hold) return lostHold(state, 'Your seats were given back. Please choose again.')
      return withHold(state, null)
    }

    case 'holdReadFailed':
      return { ...state, holdStale: false }

    case 'holdStarted':
      return { ...state, holdInFlight: true, holdStale: false, holdVersion: state.holdVersion + 1 }

    case 'holdAnswered': {
      // wanted stays: if the user tapped on meanwhile, a new request follows.
      const next = { ...withHold(state, action.hold), holdInFlight: false }
      if (state.live) return next // a message brings the change, in order
      const status = { ...state.status }
      for (const id of heldSeats(state)) status[id] = 'free'
      for (const id of heldSeats(next)) status[id] = 'held'
      return { ...next, status }
    }

    case 'holdRefused':
      // The server kept whatever I had before, so go back to that. Ask, in
      // case another tab changed it while this request was on its way.
      return {
        ...state,
        holdInFlight: false,
        holdStale: action.unsure || state.hold !== null,
        wanted: heldSeats(state),
        notice: action.notice,
      }

    case 'loginNeeded':
      // Remember the tapped seats. They are held right after login.
      return { ...state, hold: null, holdInFlight: false, confirming: false }

    case 'loggedOut':
      return { ...withHold(state, null), wanted: [], holdInFlight: false, confirming: false }

    case 'timeUp':
      if (state.confirming || !state.hold) return state
      return lostHold(state, 'Your time ran out, so the seats were given back.')

    case 'confirmStarted':
      return { ...state, confirming: true, holdVersion: state.holdVersion + 1, holdStale: false, notice: null }

    case 'confirmFailed':
      return action.holdGone
        ? { ...lostHold(state, action.notice), confirming: false }
        : { ...state, confirming: false, holdStale: true, notice: action.notice }

    case 'noticeClosed':
      return { ...state, notice: null }
  }
}
