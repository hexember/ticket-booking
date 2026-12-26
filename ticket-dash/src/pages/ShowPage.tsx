import { useCallback, useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import { useAuth } from '../components/auth'
import { Countdown } from '../components/Countdown'
import { capitalise, dayAndTime, money, seatName, totalPrice } from '../components/format'
import { LoginDialog } from '../components/LoginDialog'
import { SeatMap } from '../seatmap/SeatMap'
import { useSeatMap } from '../seatmap/useSeatMap'
import styles from './ShowPage.module.css'

export function ShowPage() {
  const { id = '' } = useParams()
  return <Show key={id} id={id} />
}

function Show({ id }: { id: string }) {
  const { user } = useAuth()
  const { state, dispatch, confirm, settled } = useSeatMap(id)
  const [loginOpen, setLoginOpen] = useState(false)
  const navigate = useNavigate()
  const { show, hold, wanted, live, confirming, notice } = state

  const tap = useCallback(
    (seatId: string) => {
      dispatch({ type: 'seatTapped', seatId })
      if (!user) setLoginOpen(true)
    },
    [dispatch, user],
  )

  async function book() {
    const booking = await confirm()
    if (booking) await navigate('/tickets', { state: { booked: booking.id } })
  }

  if (!show) return notice ? <p role="alert">{notice}</p> : <p role="status">Loading the seat map…</p>

  const chosen = state.seats.filter((s) => wanted.includes(s.id))
  return (
    <div className={styles.page}>
      <div>
        <h1>{show.event_title}</h1>
        <p>{dayAndTime(show.starts_at, show.timezone)}</p>
        <p className="soft">
          {show.venue_name}, {show.city} · {show.layout_name}
        </p>
      </div>

      <SeatMap state={state} onTap={tap} />

      <aside className={styles.panel} aria-label="Your seats">
        <h2>Your seats</h2>
        {!live && <p role="status">Reconnecting. The map may be out of date.</p>}
        {notice && (
          <p role="alert" className={styles.notice}>
            {notice}
          </p>
        )}
        {chosen.length === 0 ? (
          <p className="soft">Tap up to 6 seats.</p>
        ) : (
          <>
            <ul>
              {chosen.map((seat) => (
                <li key={seat.id}>
                  {capitalise(seatName(seat))}
                  <br />
                  <span className="soft">
                    {seat.price_group}, {money(seat.price_cents)}
                  </span>
                </li>
              ))}
            </ul>
            <p>
              Total <strong>{totalPrice(chosen)}</strong>
            </p>
          </>
        )}
        {user === null && chosen.length > 0 && !loginOpen && (
          <button className="primary" onClick={() => setLoginOpen(true)}>
            Log in to hold these seats
          </button>
        )}
        {hold && (
          <>
            <p>
              Held for you for{' '}
              <strong className={styles.time}>
                <Countdown endsAt={hold.endsAt} onEnd={() => dispatch({ type: 'timeUp' })} />
              </strong>
            </p>
            <button className="primary" disabled={!settled || confirming} onClick={() => void book()}>
              {confirming ? 'Confirming…' : 'Confirm booking'}
            </button>
          </>
        )}
      </aside>

      {loginOpen && user === null && (
        <LoginDialog
          reason="We will hold the seats you tapped as soon as you are in. You can keep choosing."
          onClose={() => setLoginOpen(false)}
        />
      )}
    </div>
  )
}
