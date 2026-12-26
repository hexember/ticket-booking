import { useState } from 'react'
import { Link, useParams } from 'react-router'
import { listEvents, listEventShows, type VenueShows } from '../api/client'
import { day, time } from '../components/format'
import { Status } from '../components/Status'
import { useLoad } from '../components/useLoad'
import styles from './pages.module.css'

/** Splits one venue's shows by local day. The API sends them in time order. */
function byDay(venue: VenueShows) {
  const days = new Map<string, VenueShows['shows']>()
  for (const show of venue.shows) {
    const key = day(show.starts_at, venue.timezone)
    days.set(key, [...(days.get(key) ?? []), show])
  }
  return [...days]
}

export function EventPage() {
  const { id = '' } = useParams()
  const [city, setCity] = useState('')
  const [date, setDate] = useState('')
  const event = useLoad(id, async (signal) => (await listEvents('', signal)).find((e) => e.id === id) ?? null)
  const everywhere = useLoad(id, (signal) => listEventShows(id, { city: '', date: '' }, signal))
  const venues = useLoad(`${id}|${city}|${date}`, (signal) => listEventShows(id, { city, date }, signal))
  const cities = [...new Set(everywhere.data?.map((v) => v.city))].sort()

  return (
    <div className="stack">
      <div>
        <h1>{event.data?.title ?? 'Shows'}</h1>
        <p className="soft">{event.data?.description}</p>
      </div>
      <div className={styles.fields}>
        <label>
          City
          <select value={city} onChange={(e) => setCity(e.target.value)}>
            <option value="">All cities</option>
            {cities.map((c) => (
              <option key={c}>{c}</option>
            ))}
          </select>
        </label>
        <label>
          Date
          <input type="date" value={date} onChange={(e) => setDate(e.target.value)} />
        </label>
      </div>
      {!venues.data ? (
        <Status loaded={venues} />
      ) : venues.data.length === 0 ? (
        <p>No shows match. Try another city or date.</p>
      ) : (
        venues.data.map((venue) => (
          <section key={venue.id} className={styles.card}>
            <h2>{venue.name}</h2>
            <p className="soft">{venue.city}. Times are local to the venue.</p>
            {byDay(venue).map(([name, shows]) => (
              <div key={name} className={styles.day}>
                <h3>{name}</h3>
                <ul>
                  {shows.map((show) => (
                    <li key={show.id}>
                      <Link to={`/shows/${show.id}`}>
                        {time(show.starts_at, venue.timezone)} <span className="soft">{show.layout_name}</span>
                      </Link>
                    </li>
                  ))}
                </ul>
              </div>
            ))}
          </section>
        ))
      )}
    </div>
  )
}
