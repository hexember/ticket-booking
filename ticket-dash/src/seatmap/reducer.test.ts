import { describe, expect, it } from 'vitest'
import type { Hold, SeatMap } from '../api/client'
import { type Action, initialState, type LiveMessage, needsHoldRequest, reducer, type State, viewOf } from './reducer'

const ids = ['11', '12', '13', '14', '15', '16', '17']

function map(seq: number, taken: Record<string, 'held' | 'booked'> = {}): SeatMap {
  return {
    seq,
    show: {
      id: '1', event_id: '1', event_title: 'E', venue_id: '1', venue_name: 'V',
      city: 'C', timezone: 'Asia/Kathmandu', layout_name: 'L', starts_at: '2026-12-26T08:15:00Z',
    },
    seats: ids.map((id, i) => ({ id, section: '', row: 'A', number: i + 1, price_group: 'General', price_cents: 1000, status: taken[id] ?? 'free' })),
  }
}

const hold = (...seatIds: string[]): Hold => ({ id: 'h1', seatIds, endsAt: 1000 })
const message = (m: LiveMessage): Action => ({ type: 'message', message: m })
const tap = (seatId: string): Action => ({ type: 'seatTapped', seatId })
const run = (state: State, ...actions: Action[]) => actions.reduce(reducer, state)

/** A page that is live at seq 5, logged in, with nothing held. */
const live = run(
  initialState,
  { type: 'socketOpened' },
  { type: 'mapLoaded', map: map(5) },
  { type: 'holdRead', hold: null, version: 0 },
)
const holding = run(live, tap('12'), { type: 'holdStarted' }, { type: 'holdAnswered', hold: hold('12') })

describe('never show a wrong map', () => {
  it('queues early messages, drops old ones and applies the rest', () => {
    const s = run(
      initialState,
      { type: 'socketOpened' },
      message({ seq: 4, held: ['11'] }),
      message({ seq: 5, released: ['11'] }),
      message({ seq: 6, held: ['12'] }),
      message({ seq: 7, booked: ['13'] }),
      { type: 'mapLoaded', map: map(5) },
    )
    expect(['11', '12', '13'].map((id) => viewOf(s, id))).toEqual(['free', 'held', 'booked'])
    expect(s).toMatchObject({ seq: 7, live: true, gap: false, queue: [] })
  })

  it('ignores a message it has already seen', () => {
    expect(run(live, message({ seq: 5, held: ['11'] }))).toEqual(live)
  })

  it('notices a skipped number and leaves the map alone', () => {
    const s = run(live, message({ seq: 7, held: ['11'] }))
    expect(s.gap).toBe(true)
    expect(viewOf(s, '11')).toBe('free')
  })

  it('notices a gap inside the queue too', () => {
    const s = run(initialState, { type: 'socketOpened' }, message({ seq: 8, held: ['11'] }), { type: 'mapLoaded', map: map(5) })
    expect(s.gap).toBe(true)
  })

  it('takes the new map after a reconnect, even if its number is lower', () => {
    const s = run(live, { type: 'socketClosed' }, { type: 'socketOpened' }, { type: 'mapLoaded', map: map(1, { '11': 'booked' }) })
    expect(s.seq).toBe(1)
    expect(viewOf(s, '11')).toBe('booked')
  })

  it('shows a map without the socket, but never over a live one', () => {
    const offline = run(initialState, { type: 'mapReadWithoutSocket', map: map(3, { '11': 'booked' }) })
    expect(viewOf(offline, '11')).toBe('booked')
    expect(offline.live).toBe(false)
    expect(run(live, { type: 'mapReadWithoutSocket', map: map(3, { '11': 'booked' }) })).toEqual(live)
  })

  it('says why there is no map, and forgets that once there is one', () => {
    const failed = run(initialState, { type: 'mapFailed', notice: 'There is no such show.' })
    expect(failed.notice).toMatch(/no such show/)
    expect(run(failed, { type: 'socketOpened' }, { type: 'mapLoaded', map: map(1) }).notice).toBeNull()
  })

  it('applies one message with seats held and released', () => {
    const s = run(live, message({ seq: 6, held: ['11', '12'] }), message({ seq: 7, held: ['12', '13'], released: ['11'] }))
    expect(['11', '12', '13'].map((id) => viewOf(s, id))).toEqual(['free', 'held', 'held'])
  })
})

describe('picking seats', () => {
  it('shows a tapped seat as picking until the server says yes', () => {
    const tapped = run(live, tap('12'))
    expect(viewOf(tapped, '12')).toBe('picking')
    // The live message arrives first and says only "held".
    const told = run(tapped, { type: 'holdStarted' }, message({ seq: 6, held: ['12'] }))
    expect(viewOf(told, '12')).toBe('picking')
    expect(viewOf(run(told, { type: 'holdAnswered', hold: hold('12') }), '12')).toBe('mine')
  })

  it('sends one request at a time, then the newest list', () => {
    const inFlight = run(live, tap('12'), { type: 'holdStarted' }, tap('13'), tap('14'), tap('13'))
    expect(needsHoldRequest(inFlight)).toBe(false)
    const answered = run(inFlight, { type: 'holdAnswered', hold: hold('12') })
    expect(needsHoldRequest(answered)).toBe(true)
    expect(answered.wanted).toEqual(['12', '14'])
  })

  it('asks for nothing when the list is what I hold', () => {
    expect(needsHoldRequest(live)).toBe(false)
    expect(needsHoldRequest(holding)).toBe(false)
  })

  it('waits until it knows about an earlier hold', () => {
    const s = run(initialState, { type: 'socketOpened' }, { type: 'mapLoaded', map: map(5) }, tap('12'))
    expect(needsHoldRequest(s)).toBe(false)
  })

  it('ignores taps on seats other people have', () => {
    const s = run(live, message({ seq: 6, held: ['11'], booked: ['12'] }))
    expect(run(s, tap('11'), tap('12')).wanted).toEqual([])
  })

  it('stops at six seats', () => {
    const s = run(live, ...ids.map(tap))
    expect(s.wanted).toHaveLength(6)
    expect(s.notice).toMatch(/up to 6/)
  })

  it('goes back to what I had when a seat is taken', () => {
    const s = run(holding, tap('13'), { type: 'holdStarted' }, { type: 'holdRefused', notice: 'Sorry', unsure: false })
    expect(s.wanted).toEqual(['12'])
    expect(viewOf(s, '12')).toBe('mine')
    expect(s.notice).toBe('Sorry')
    expect(needsHoldRequest(s)).toBe(false)
  })

  it('checks what I hold after a refusal, in case another tab changed it', () => {
    const refused: Action = { type: 'holdRefused', notice: 'Sorry', unsure: false }
    expect(run(holding, tap('13'), { type: 'holdStarted' }, refused).holdStale).toBe(true)
    expect(run(live, tap('13'), { type: 'holdStarted' }, refused).holdStale).toBe(false)
  })

  it('shows a seat I gave back as free even without the socket', () => {
    const s = run(holding, { type: 'mapLoaded', map: map(6, { '12': 'held' }) }, { type: 'socketClosed' }, tap('12'), { type: 'holdStarted' }, { type: 'holdAnswered', hold: null })
    expect(viewOf(s, '12')).toBe('free')
  })

  it('remembers tapped seats through login', () => {
    const guest = run(live, tap('12'), tap('13'), { type: 'holdStarted' }, { type: 'loginNeeded' })
    expect(guest.wanted).toEqual(['12', '13'])
    expect(needsHoldRequest(guest)).toBe(true)
  })
})

describe('my hold', () => {
  it('is restored after a page reload', () => {
    const s = run(live, { type: 'holdRead', hold: hold('12', '13'), version: 0 })
    expect(viewOf(s, '13')).toBe('mine')
    expect(needsHoldRequest(s)).toBe(false)
  })

  it('ignores an answer that is older than the last request', () => {
    expect(run(holding, { type: 'holdRead', hold: null, version: 0 })).toEqual(holding)
  })

  it('checks again when my seats are released and I did not ask', () => {
    const s = run(holding, message({ seq: 6, held: ['12'] }), message({ seq: 7, released: ['12'] }))
    expect(s.holdStale).toBe(true)
    const gone = run(s, { type: 'holdRead', hold: null, version: s.holdVersion })
    expect(gone).toMatchObject({ hold: null, wanted: [], holdStale: false })
    expect(viewOf(gone, '12')).toBe('free')
  })

  it('does not mistake my own swap for a loss', () => {
    const s = run(holding, tap('12'), tap('13'), { type: 'holdStarted' }, message({ seq: 6, held: ['13'], released: ['12'] }))
    expect(s.holdStale).toBe(false)
  })

  it('ends when the time is up, but never while confirming', () => {
    expect(run(holding, { type: 'timeUp' })).toMatchObject({ hold: null, wanted: [] })
    const confirming = run(holding, { type: 'confirmStarted' })
    expect(run(confirming, { type: 'timeUp' })).toEqual(confirming)
    expect(run(confirming, tap('13'))).toEqual(confirming)
  })

  it('stays after a failed confirm unless the server says it is gone', () => {
    const confirming = run(holding, { type: 'confirmStarted' })
    expect(run(confirming, { type: 'confirmFailed', notice: 'Try again', holdGone: false }).hold).not.toBeNull()
    expect(run(confirming, { type: 'confirmFailed', notice: 'Gone', holdGone: true })).toMatchObject({ hold: null, wanted: [], confirming: false })
  })
})
