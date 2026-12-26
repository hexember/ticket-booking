import { Link, useSearchParams } from 'react-router'
import { listEvents } from '../api/client'
import { capitalise } from '../components/format'
import { Status } from '../components/Status'
import { useLoad } from '../components/useLoad'
import styles from './pages.module.css'

export function EventsPage() {
  const [query, setQuery] = useSearchParams()
  const chosen = query.get('category') ?? ''
  const all = useLoad('all', (signal) => listEvents('', signal))
  const events = useLoad(chosen, (signal) => listEvents(chosen, signal))
  const categories = [...new Set(all.data?.map((e) => e.category))].sort()

  return (
    <div className="stack">
      <h1>What's on</h1>
      <div className={styles.filters} role="group" aria-label="Category">
        {['', ...categories].map((category) => (
          <button
            key={category}
            aria-pressed={category === chosen}
            onClick={() => setQuery(category ? { category } : {}, { replace: true })}
          >
            {category ? capitalise(category) : 'All'}
          </button>
        ))}
      </div>
      {!events.data ? (
        <Status loaded={events} />
      ) : events.data.length === 0 ? (
        <p>No events here right now.</p>
      ) : (
        <ul className={styles.cards}>
          {events.data.map((event) => (
            <li key={event.id} className={styles.card}>
              {event.image_url && <img src={event.image_url} alt="" />}
              <p className="soft">
                {capitalise(event.category)}
                {event.duration_min && ` · ${event.duration_min} min`}
              </p>
              <h2>
                <Link to={`/events/${event.id}`}>{event.title}</Link>
              </h2>
              <p>{event.description}</p>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
