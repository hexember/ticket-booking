// Every API call lives here. The types come from openapi.yaml (npm run types).
import type { components, paths } from './schema'

type Schemas = components['schemas']
export type User = Schemas['User']
export type Event = Schemas['Event']
export type VenueShows = Schemas['VenueShows']
export type Show = Schemas['Show']
export type Seat = Schemas['Seat']
export type SeatMap = Schemas['SeatMap']
export type Booking = Schemas['Booking']
type ServerHold = Schemas['Hold']

/** A hold, with its end on this device's clock. */
export type Hold = { id: string; seatIds: string[]; endsAt: number }

export class ApiError extends Error {
  readonly status: number // 0 if the server could not be reached
  readonly code: string
  constructor(status: number, code: string, message: string) {
    super(message)
    this.status = status
    this.code = code
  }
  /** True if the same request may well work a moment later. */
  get temporary() {
    return this.status === 0 || this.status >= 500
  }
}

type Path = keyof paths
type Options = { body?: unknown; headers?: Record<string, string>; signal?: AbortSignal }

/** The path must be one from openapi.yaml. {id} and the query are filled in. */
async function request<T>(method: string, path: Path, params: Record<string, string>, options: Options = {}): Promise<T> {
  let url: string = path
  const query = new URLSearchParams()
  for (const [name, value] of Object.entries(params)) {
    if (url.includes(`{${name}}`)) url = url.replace(`{${name}}`, encodeURIComponent(value))
    else if (value) query.set(name, value)
  }
  if (query.size > 0) url += `?${query}`

  let response: Response
  try {
    response = await fetch(url, {
      method,
      signal: options.signal,
      headers: { ...(options.body ? { 'Content-Type': 'application/json' } : {}), ...options.headers },
      body: options.body ? JSON.stringify(options.body) : undefined,
    })
  } catch (error) {
    if (options.signal?.aborted) throw error
    throw new ApiError(0, 'network', 'We cannot reach the server. Check your connection and try again.')
  }
  if (response.status === 204) return undefined as T
  const body: unknown = await response.json().catch(() => undefined)
  if (!response.ok) {
    const error = (body as Schemas['Error'] | undefined)?.error
    throw new ApiError(response.status, error?.code ?? 'unknown', error?.message ?? 'Something went wrong. Please try again.')
  }
  return body as T
}

/**
 * Phone clocks drift, so the end of a hold is worked out from the server's
 * clock. Measuring from when the request left makes the countdown end a
 * moment early, never late.
 */
export function toLocalHold(hold: ServerHold, sentAt: number): Hold {
  const left = Date.parse(hold.expires_at) - Date.parse(hold.server_time)
  return { id: hold.hold_id, seatIds: hold.seat_ids, endsAt: sentAt + left }
}

export const sendCode = (phone: string) => request<void>('POST', '/api/v1/auth/otp/send', {}, { body: { phone } })

export const verifyCode = (phone: string, code: string) =>
  request<User>('POST', '/api/v1/auth/otp/verify', {}, { body: { phone, code } })

export const logout = () => request<void>('POST', '/api/v1/auth/logout', {})

/** The logged-in user, or null for a guest. */
export async function getMe(): Promise<User | null> {
  try {
    return await request<User>('GET', '/api/v1/auth/me', {})
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) return null
    throw error
  }
}

export const listEvents = async (category: string, signal?: AbortSignal) =>
  (await request<{ events: Event[] }>('GET', '/api/v1/events', { category }, { signal })).events

export const listEventShows = async (eventId: string, filter: { city: string; date: string }, signal?: AbortSignal) =>
  (await request<{ venues: VenueShows[] }>('GET', '/api/v1/events/{id}/shows', { id: eventId, ...filter }, { signal })).venues

export const getSeats = (showId: string, signal?: AbortSignal) =>
  request<SeatMap>('GET', '/api/v1/shows/{id}/seats', { id: showId }, { signal })

export async function getHold(showId: string, signal?: AbortSignal): Promise<Hold | null> {
  const sentAt = Date.now()
  try {
    return toLocalHold(await request<ServerHold>('GET', '/api/v1/shows/{id}/hold', { id: showId }, { signal }), sentAt)
  } catch (error) {
    if (error instanceof ApiError && error.status === 404) return null
    throw error
  }
}

/** Makes these the seats I hold. An empty list gives them all back. */
export async function putHold(showId: string, seatIds: string[]): Promise<Hold | null> {
  if (seatIds.length === 0) {
    await request<void>('DELETE', '/api/v1/shows/{id}/hold', { id: showId })
    return null
  }
  const sentAt = Date.now()
  const hold = await request<ServerHold>('PUT', '/api/v1/shows/{id}/hold', { id: showId }, { body: { seat_ids: seatIds } })
  return toLocalHold(hold, sentAt)
}

export const createBooking = (holdId: string, idempotencyKey: string) =>
  request<Booking>('POST', '/api/v1/bookings', {}, { body: { hold_id: holdId }, headers: { 'Idempotency-Key': idempotencyKey } })

export const listBookings = async (signal?: AbortSignal) =>
  (await request<{ bookings: Booking[] }>('GET', '/api/v1/bookings', {}, { signal })).bookings
