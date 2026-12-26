import { useCallback, useEffect, useReducer, useRef } from 'react'
import { ApiError, type Booking, createBooking, getHold, getSeats, putHold, type SeatMap } from '../api/client'
import { type LiveConnection, watchShow } from '../api/live'
import { useAuth } from '../components/auth'
import { heldSeats, initialState, needsHoldRequest, reducer } from './reducer'

const CONFIRM_WAITS = [1_000, 2_000, 4_000]
const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms))
const messageOf = (error: unknown) => (error instanceof Error ? error.message : 'Something went wrong. Please try again.')
const statusOf = (error: unknown) => (error instanceof ApiError ? error.status : -1)

/** Connects the seat-map reducer to the server. */
export function useSeatMap(showId: string) {
  const { user, setUser } = useAuth()
  const [state, dispatch] = useReducer(reducer, initialState)
  const connection = useRef<LiveConnection | null>(null)
  // The newest version, for requests that begin outside a render.
  const version = useRef(0)
  version.current = state.holdVersion
  const userId = user === undefined ? undefined : (user?.id ?? null)

  const readHold = useCallback(
    async (signal?: AbortSignal) => {
      if (userId === null) {
        dispatch({ type: 'holdRead', hold: null, version: version.current })
        return
      }
      const asked = version.current
      try {
        const hold = await getHold(showId, signal)
        if (!signal?.aborted) dispatch({ type: 'holdRead', hold, version: asked })
      } catch (error) {
        if (signal?.aborted) return
        if (statusOf(error) === 401) setUser(null)
        dispatch({ type: 'holdReadFailed' })
        throw error
      }
    },
    [showId, userId, setUser],
  )

  // The live socket. It opens again after login, so the server sees the
  // cookie and learns whose hold this is.
  useEffect(() => {
    if (userId === undefined) return
    const load = async (signal: AbortSignal, show: (map: SeatMap) => void) => {
      const map = await getSeats(showId, signal)
      if (signal.aborted) return
      show(map)
      await readHold(signal)
    }
    const live = watchShow(showId, {
      onOpen: (signal) => {
        dispatch({ type: 'socketOpened' }) // from here on, messages are queued
        load(signal, (map) => dispatch({ type: 'mapLoaded', map })).then(
          () => signal.aborted || live.healthy(),
          (error: unknown) => {
            if (signal.aborted) return
            dispatch({ type: 'mapFailed', notice: messageOf(error) }) // shown only if there is no map yet
            live.restart()
          },
        )
      },
      // Without the socket the map can look old, but booking still works.
      onRefused: (signal) => {
        load(signal, (map) => dispatch({ type: 'mapReadWithoutSocket', map })).catch((error: unknown) => {
          if (!signal.aborted) dispatch({ type: 'mapFailed', notice: messageOf(error) })
        })
      },
      onMessage: (message) => dispatch({ type: 'message', message }),
      onClose: () => dispatch({ type: 'socketClosed' }),
    })
    connection.current = live
    return () => live.stop()
  }, [showId, userId, readHold])

  // A message was skipped: start again with a fresh map.
  useEffect(() => {
    if (state.gap) connection.current?.restart()
  }, [state.gap])

  useEffect(() => {
    if (state.holdStale) readHold().catch(() => {}) // the countdown and the next request put it right
  }, [state.holdStale, readHold])

  // Logged out here or in another tab. Seats tapped by a guest are kept.
  const lastUser = useRef(userId)
  useEffect(() => {
    if (lastUser.current && userId === null) dispatch({ type: 'loggedOut' })
    lastUser.current = userId
  }, [userId])

  // Tell the server about the newest list, one request at a time. This also
  // sends the seats a guest tapped, as soon as login succeeds.
  const shouldAsk = !!userId && needsHoldRequest(state)
  useEffect(() => {
    if (!shouldAsk) return
    dispatch({ type: 'holdStarted' })
    putHold(showId, state.wanted).then(
      (hold) => dispatch({ type: 'holdAnswered', hold }),
      (error: unknown) => {
        if (statusOf(error) === 401) {
          lastUser.current = null // the session ended by itself: keep the tapped seats
          dispatch({ type: 'loginNeeded' })
          setUser(null)
          return
        }
        const unsure = !(error instanceof ApiError) || error.temporary
        dispatch({ type: 'holdRefused', notice: messageOf(error), unsure })
      },
    )
  }, [shouldAsk, showId, state.wanted, setUser])

  // One key per hold, used again on every retry, so a retry can never book
  // twice.
  const keys = useRef(new Map<string, string>())
  const confirm = async (): Promise<Booking | null> => {
    if (!state.hold || state.confirming) return null
    const { id } = state.hold
    const key = keys.current.get(id) ?? crypto.randomUUID()
    keys.current.set(id, key)
    dispatch({ type: 'confirmStarted' })
    for (let attempt = 0; ; attempt++) {
      try {
        return await createBooking(id, key)
      } catch (error) {
        const pause = CONFIRM_WAITS[attempt]
        if (error instanceof ApiError && error.temporary && pause !== undefined) {
          await wait(pause)
          continue
        }
        const status = statusOf(error)
        dispatch({ type: 'confirmFailed', notice: messageOf(error), holdGone: status === 409 || status === 410 })
        if (status === 401) setUser(null)
        return null
      }
    }
  }

  return {
    state,
    dispatch,
    confirm,
    /** Everything I tapped is really held. */
    settled: !state.holdInFlight && state.hold !== null && !needsHoldRequest(state) && heldSeats(state).length > 0,
  }
}
