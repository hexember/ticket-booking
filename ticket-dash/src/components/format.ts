// Times are shown on the venue's clock, wherever the customer is.
const format = (options: Intl.DateTimeFormatOptions) => (iso: string, timeZone: string) =>
  new Intl.DateTimeFormat('en-GB', { ...options, timeZone }).format(new Date(iso))

export const day = format({ weekday: 'long', day: 'numeric', month: 'long' })
export const time = format({ hour: 'numeric', minute: '2-digit', hour12: true })
export const dayAndTime = (iso: string, timeZone: string) => `${day(iso, timeZone)}, ${time(iso, timeZone)}`

export function seatName(seat: { section: string; row: string; number: number }): string {
  return `${seat.section ? `${seat.section}, ` : ''}row ${seat.row}, seat ${seat.number}`
}

export const capitalise = (word: string) => word.charAt(0).toUpperCase() + word.slice(1)

const dollars = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', trailingZeroDisplay: 'stripIfInteger' })
export const money = (cents: number) => dollars.format(cents / 100)
export const totalPrice = (seats: { price_cents: number }[]) => money(seats.reduce((sum, s) => sum + s.price_cents, 0))
