import { memo, useMemo } from 'react'
import type { Seat } from '../api/client'
import { capitalise, money, seatName } from '../components/format'
import { type SeatView, type State, viewOf } from './reducer'
import styles from './SeatMap.module.css'

const WORDS: Record<SeatView, string> = {
  free: 'free',
  picking: 'being picked',
  mine: 'yours',
  held: 'held by someone else',
  booked: 'booked',
}

/** Marks, so that nothing depends on colour alone. */
const MARKS: Partial<Record<SeatView, string>> = { picking: '…', mine: '✓', held: '–', booked: '×' }

type PriceGroup = { name: string; cents: number; tint: string }

/** The price groups on this map, dearest first. The cheapest has no tint. */
function priceGroups(seats: Seat[]): PriceGroup[] {
  const cents = new Map(seats.map((s) => [s.price_group, s.price_cents]))
  const groups = [...cents].sort((a, b) => b[1] - a[1])
  return groups.map(([name, c], i) => ({ name, cents: c, tint: i === groups.length - 1 ? '' : (styles[`tint${Math.min(i, 1)}`] ?? '') }))
}

type SeatButtonProps = { seat: Seat; view: SeatView; tint: string; onTap: (id: string) => void }

const SeatButton = memo(function SeatButton({ seat, view, tint, onTap }: SeatButtonProps) {
  const taken = view === 'held' || view === 'booked'
  return (
    <button
      type="button"
      className={`${styles.seat} ${tint} ${styles[view]}`}
      aria-label={`${capitalise(seatName(seat))}, ${seat.price_group}, ${money(seat.price_cents)}, ${WORDS[view]}`}
      aria-pressed={taken ? undefined : view !== 'free'}
      aria-disabled={taken} // not "disabled", which would lose keyboard focus
      onClick={() => !taken && onTap(seat.id)}
    >
      {MARKS[view] ?? seat.number}
      <span className={styles.price}>{money(seat.price_cents)}</span>
    </button>
  )
})

/** Groups seats that are already in order. */
function groupBy(seats: Seat[], key: (seat: Seat) => string): [string, Seat[]][] {
  const groups = new Map<string, Seat[]>()
  for (const seat of seats) {
    const group = groups.get(key(seat))
    if (group) group.push(seat)
    else groups.set(key(seat), [seat])
  }
  return [...groups]
}

export function SeatMap({ state, onTap }: { state: State; onTap: (id: string) => void }) {
  const groups = useMemo(() => priceGroups(state.seats), [state.seats])
  const tints = useMemo(() => new Map(groups.map((g) => [g.name, g.tint])), [groups])
  return (
    <div className={styles.map}>
      <ul className={styles.legend} aria-label="Prices">
        {groups.map((group) => (
          <li key={group.name}>
            <span className={`${styles.seat} ${group.tint} ${styles.free}`} aria-hidden="true" />
            {group.name} <strong>{money(group.cents)}</strong>
          </li>
        ))}
      </ul>
      {groupBy(state.seats, (s) => s.section).map(([section, seats]) => (
        <section key={section} aria-label={section || 'Seats'}>
          {section && <h2>{section}</h2>}
          <div className={styles.scroll}>
            {groupBy(seats, (s) => s.row).map(([row, rowSeats]) => (
              <div key={row} className={styles.row} role="group" aria-label={`Row ${row}`}>
                <span className={styles.rowName} aria-hidden="true">
                  {row}
                </span>
                {rowSeats.map((seat) => (
                  <SeatButton
                    key={seat.id}
                    seat={seat}
                    view={viewOf(state, seat.id)}
                    tint={tints.get(seat.price_group) ?? ''}
                    onTap={onTap}
                  />
                ))}
              </div>
            ))}
          </div>
        </section>
      ))}
      <ul className={styles.legend} aria-label="What the marks mean">
        {(['free', 'picking', 'mine', 'held', 'booked'] as const).map((view) => (
          <li key={view}>
            <span className={`${styles.seat} ${styles[view]}`} aria-hidden="true">
              {MARKS[view] ?? '1'}
            </span>
            {capitalise(WORDS[view])}
          </li>
        ))}
      </ul>
    </div>
  )
}
