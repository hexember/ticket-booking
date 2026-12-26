import { useState } from 'react'
import { useLocation } from 'react-router'
import { listBookings } from '../api/client'
import { useAuth } from '../components/auth'
import { capitalise, dayAndTime, money, seatName, totalPrice } from '../components/format'
import { LoginDialog } from '../components/LoginDialog'
import { Status } from '../components/Status'
import { useLoad } from '../components/useLoad'
import styles from './pages.module.css'

export function TicketsPage() {
  const { user } = useAuth()
  const [loginOpen, setLoginOpen] = useState(false)
  if (user === undefined) return <p role="status">Loading…</p>
  if (user === null) {
    return (
      <div className="stack">
        <h1>My tickets</h1>
        <p>
          Log in to see your tickets. <button onClick={() => setLoginOpen(true)}>Log in</button>
        </p>
        {loginOpen && <LoginDialog onClose={() => setLoginOpen(false)} />}
      </div>
    )
  }
  return <Tickets userId={user.id} />
}

function Tickets({ userId }: { userId: string }) {
  const justBooked = (useLocation().state as { booked?: string } | null)?.booked
  const bookings = useLoad(userId, listBookings)
  return (
    <div className="stack">
      <h1>My tickets</h1>
      {justBooked && <p role="status">Booked. Your seats are yours.</p>}
      {!bookings.data ? (
        <Status loaded={bookings} />
      ) : bookings.data.length === 0 ? (
        <p>You have no tickets yet.</p>
      ) : (
        <ul className="stack">
          {bookings.data.map(({ id, show, seats }) => (
            <li key={id} className={styles.card}>
              <h2>{show.event_title}</h2>
              <p>{dayAndTime(show.starts_at, show.timezone)}</p>
              <p className="soft">
                {show.venue_name}, {show.city} · {show.layout_name}
              </p>
              <ul>
                {seats.map((seat) => (
                  <li key={seat.id}>
                    {capitalise(seatName(seat))} · {seat.price_group}, {money(seat.price_cents)}
                  </li>
                ))}
              </ul>
              <p>
                Total <strong>{totalPrice(seats)}</strong>
              </p>
              <p className="soft">Booking number {id}</p>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
