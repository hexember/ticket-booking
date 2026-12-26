// Load test: browsing, then holds, then the whole path to a booking.
//
//   make loadtest VUS=500
//
// Each virtual user acts like a person, with about a second between steps.
import exec from 'k6/execution'
import http from 'k6/http'
import { sleep } from 'k6'
import { SharedArray } from 'k6/data'
import { Counter } from 'k6/metrics'

const BASE = __ENV.BASE || 'http://localhost:8080'
const VUS = Number(__ENV.VUS || 100)
const STEP = Number(__ENV.STEP || 20) // seconds for each of the three parts
const RAMP = 5

const sessions = new SharedArray('sessions', () => JSON.parse(open('./sessions.json')))
const booked = new Counter('booked')
const taken = new Counter('seats_taken')

// A 409 means someone else was quicker. That is a normal answer.
http.setResponseCallback(http.expectedStatuses(200, 201, 204, 409))

const part = (name, start) => ({
  executor: 'ramping-vus',
  exec: name,
  startTime: `${start}s`,
  startVUs: 0,
  stages: [
    { duration: `${RAMP}s`, target: VUS },
    { duration: `${STEP}s`, target: VUS },
  ],
  gracefulStop: '10s',
  gracefulRampDown: '5s',
})
const PART = RAMP + STEP + 10

// Naming a metric here makes k6 report it on its own.
const NAMES = ['GET events', 'GET shows', 'GET seats', 'PUT hold', 'DELETE hold', 'POST booking']
const PARTS = ['browse', 'hold', 'book']
const report = {}
for (const p of PARTS) {
  report[`http_req_duration{scenario:${p}}`] = ['max>=0']
  report[`http_req_failed{scenario:${p}}`] = ['rate>=0']
  report[`http_reqs{scenario:${p}}`] = ['count>=0']
}
for (const n of NAMES) report[`http_req_duration{name:${n}}`] = ['max>=0']

export const options = {
  scenarios: { browse: part('browse', 0), hold: part('hold', PART), book: part('book', 2 * PART) },
  thresholds: report,
  summaryTrendStats: ['med', 'p(95)', 'p(99)', 'max'],
  setupTimeout: '30s',
}

const pick = (list) => list[Math.floor(Math.random() * list.length)]
const think = () => sleep(0.5 + Math.random())

// A different customer each time, so that nobody reaches a per-user limit.
function customer() {
  const token = sessions[exec.scenario.iterationInTest % sessions.length]
  const params = (name, headers = {}) => ({
    tags: { name },
    headers: { Cookie: `session=${token}`, Origin: BASE, 'Content-Type': 'application/json', ...headers },
  })
  return {
    get: (name, path) => http.get(`${BASE}/api/v1${path}`, params(name)),
    hold: (show, seats) =>
      http.put(`${BASE}/api/v1/shows/${show}/hold`, JSON.stringify({ seat_ids: seats }), params('PUT hold')),
    release: (show) => http.del(`${BASE}/api/v1/shows/${show}/hold`, null, params('DELETE hold')),
    book: (hold) =>
      http.post(`${BASE}/api/v1/bookings`, JSON.stringify({ hold_id: hold }), params('POST booking', { 'Idempotency-Key': crypto.randomUUID() })),
  }
}

export function setup() {
  const get = (path) => http.get(`${BASE}/api/v1${path}`, { headers: { Cookie: `session=${sessions[0]}` } }).json()
  const events = get('/events').events.map((e) => e.id)
  const shows = events.flatMap((id) => get(`/events/${id}/shows`).venues.flatMap((v) => v.shows.map((s) => s.id)))
  return { events, shows }
}

// Half of all customers want the same show.
const chooseShow = ({ shows }) => (Math.random() < 0.5 ? shows[0] : pick(shows))

/** Opens the seat map and picks one or two free seats next to each other. */
function chooseSeats(c, show) {
  const response = c.get('GET seats', `/shows/${show}/seats`)
  if (response.status !== 200) return []
  const free = response.json('seats').filter((s) => s.status === 'free')
  if (free.length === 0) return []
  const first = Math.floor(Math.random() * free.length)
  return free.slice(first, first + 1 + Math.floor(Math.random() * 2)).map((s) => s.id)
}

export function browse(data) {
  const c = customer()
  c.get('GET events', '/events')
  think()
  c.get('GET shows', `/events/${pick(data.events)}/shows`)
  think()
  c.get('GET seats', `/shows/${chooseShow(data)}/seats`)
  think()
}

/** Changes their mind: holds seats, then gives them back. */
export function hold(data) {
  const c = customer()
  const show = chooseShow(data)
  const seats = chooseSeats(c, show)
  think()
  if (seats.length === 0) return
  const response = c.hold(show, seats)
  if (response.status === 409) taken.add(1)
  think()
  if (response.status === 200) c.release(show)
}

export function book(data) {
  const c = customer()
  const show = chooseShow(data)
  const seats = chooseSeats(c, show)
  think()
  if (seats.length === 0) return
  const response = c.hold(show, seats)
  if (response.status === 409) taken.add(1)
  if (response.status !== 200) return
  think()
  const booking = c.book(response.json('hold_id'))
  if (booking.status === 201) booked.add(1)
  if (booking.status === 409) taken.add(1)
}

export function handleSummary({ metrics }) {
  const ms = (v) => (v === undefined ? '-' : v.toFixed(1)).padStart(9)
  const row = (label, m) =>
    m && m.values.max > 0 ? `${label.padEnd(16)}${['med', 'p(95)', 'p(99)', 'max'].map((k) => ms(m.values[k])).join('')}` : null
  const lines = [`${VUS} users at once`, '', `milliseconds         p50      p95      p99      max`]
  for (const n of NAMES) lines.push(row(n, metrics[`http_req_duration{name:${n}}`]))
  lines.push('')
  for (const p of PARTS) {
    const requests = metrics[`http_reqs{scenario:${p}}`]?.values.count ?? 0
    const failed = (metrics[`http_req_failed{scenario:${p}}`]?.values.rate ?? 0) * 100
    lines.push(row(p, metrics[`http_req_duration{scenario:${p}}`]))
    lines.push(`${''.padEnd(16)}${requests} requests, about ${Math.round(requests / (RAMP + STEP))} a second, ${failed.toFixed(2)}% errors`)
  }
  lines.push('', `booked: ${metrics.booked?.values.count ?? 0}, told "seats taken": ${metrics.seats_taken?.values.count ?? 0}`, '')
  return { stdout: `${lines.filter((l) => l !== null).join('\n')}\n` }
}
