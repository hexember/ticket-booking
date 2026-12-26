import { expect, it } from 'vitest'
import { toLocalHold } from './client'
import { reconnectDelay } from './live'

it('waits longer after each failure, up to 30 seconds', () => {
  expect([0, 1, 2, 3, 10].map((n) => reconnectDelay(n, 1))).toEqual([1000, 2000, 4000, 8000, 30000])
})

it('spreads clients out', () => {
  expect(reconnectDelay(3, 0)).toBe(4000)
  expect(reconnectDelay(3, 0.5)).toBe(6000)
})

it('counts down on the server clock, whatever this device thinks the time is', () => {
  const server = { hold_id: 'h', seat_ids: ['12'], expires_at: '2026-12-25T12:10:00Z', server_time: '2026-12-25T12:00:00Z' }
  const wrongClock = Date.parse('2020-01-01T00:00:00Z')
  expect(toLocalHold(server, wrongClock).endsAt - wrongClock).toBe(10 * 60_000)
})
