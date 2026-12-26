package catalog

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const seedTimezone = "Asia/Kathmandu"

type seedLayout struct {
	venue, city, name string
	sections          []string
	rows, perRow      int
}

type seedPrice struct {
	group string
	cents int
}

type seedShow struct {
	event, venue, layout string
	hour                 int
	days                 []int // days after the first
}

var (
	seedEvents = []Event{
		{Category: "film", Title: "The Last Monsoon", Description: "A family waits for rain in a valley that has forgotten it.", DurationMin: new(128)},
		{Category: "film", Title: "Paper Kites", Description: "Two rival kite makers, one festival and a very windy week.", DurationMin: new(104)},
		{Category: "concert", Title: "Himalayan Echoes Live", Description: "An evening of folk and rock under the open sky.", DurationMin: new(150)},
		{Category: "sport", Title: "Valley United v Lakeside FC", Description: "The season's first derby."},
	}
	seedLayouts = []seedLayout{
		{"Himal Cinema", "Kathmandu", "Screen 1", []string{""}, 10, 10},
		{"Himal Cinema", "Kathmandu", "Screen 2", []string{""}, 10, 10},
		{"Valley Stadium", "Lalitpur", "Main bowl", []string{"North Stand", "South Stand", "East Stand", "West Stand"}, 5, 20},
	}
	// Which seat is in which group is decided below, where seats are made.
	seedPrices = []seedPrice{{"VIP", 10000}, {"Front row", 5000}, {"General", 1000}}

	everyDay  = []int{0, 1, 2, 3, 4, 5, 6}
	seedShows = []seedShow{
		{"The Last Monsoon", "Himal Cinema", "Screen 1", 14, everyDay},
		{"The Last Monsoon", "Himal Cinema", "Screen 1", 19, everyDay},
		{"Paper Kites", "Himal Cinema", "Screen 2", 15, everyDay},
		{"Paper Kites", "Himal Cinema", "Screen 2", 20, everyDay},
		{"Himalayan Echoes Live", "Valley Stadium", "Main bowl", 18, []int{0, 2, 4, 6}},
		{"Valley United v Lakeside FC", "Valley Stadium", "Main bowl", 15, []int{1, 3, 5}},
	}
)

// Seed adds sample data: a cinema and a stadium, four events, and shows for
// the seven days after now. Running it again adds only what is missing.
func Seed(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	loc, err := time.LoadLocation(seedTimezone)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for _, e := range seedEvents {
			if _, err := tx.Exec(ctx, `
				INSERT INTO events (category, title, description, duration_min)
				SELECT $1, $2, $3, $4 WHERE NOT EXISTS (SELECT 1 FROM events WHERE title = $2)`,
				e.Category, e.Title, e.Description, e.DurationMin); err != nil {
				return err
			}
		}
		for _, l := range seedLayouts {
			if _, err := tx.Exec(ctx, `
				INSERT INTO venues (name, city, timezone)
				SELECT $1, $2, $3 WHERE NOT EXISTS (SELECT 1 FROM venues WHERE name = $1)`,
				l.venue, l.city, seedTimezone); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO layouts (venue_id, name) SELECT id, $2 FROM venues WHERE name = $1
				ON CONFLICT DO NOTHING`, l.venue, l.name); err != nil {
				return err
			}
			for _, p := range seedPrices {
				if _, err := tx.Exec(ctx, `
					INSERT INTO price_groups (layout_id, name, price_cents)
					SELECT l.id, $3, $4 FROM layouts l JOIN venues v ON v.id = l.venue_id
					WHERE v.name = $1 AND l.name = $2
					ON CONFLICT DO NOTHING`, l.venue, l.name, p.group, p.cents); err != nil {
					return err
				}
			}
			// In each section, VIP is the middle 60% of the first two rows. The
			// rest of the first three rows is Front row, and all others General.
			// Sample seats that already exist move to their group.
			if _, err := tx.Exec(ctx, `
				INSERT INTO seats (layout_id, section, row_label, number, price_group_id)
				SELECT l.id, section, chr(64 + r), n, g.id
				FROM layouts l JOIN venues v ON v.id = l.venue_id,
				     unnest($3::text[]) section, generate_series(1, $4::int) r, generate_series(1, $5::int) n,
				     price_groups g
				WHERE v.name = $1 AND l.name = $2 AND g.layout_id = l.id
				  AND g.name = CASE
				      WHEN r <= 2 AND n > $5::int * 0.2 AND n <= $5::int * 0.8 THEN 'VIP'
				      WHEN r <= 3 THEN 'Front row'
				      ELSE 'General' END
				ORDER BY section, r, n
				ON CONFLICT (layout_id, section, row_label, number)
				DO UPDATE SET price_group_id = EXCLUDED.price_group_id`, l.venue, l.name, l.sections, l.rows, l.perRow); err != nil {
				return err
			}
		}
		y, m, d := now.In(loc).Date()
		for _, s := range seedShows {
			for _, day := range s.days {
				if _, err := tx.Exec(ctx, `
					INSERT INTO shows (event_id, layout_id, starts_at)
					SELECT e.id, l.id, $4
					FROM events e, layouts l JOIN venues v ON v.id = l.venue_id
					WHERE e.title = $1 AND v.name = $2 AND l.name = $3
					ON CONFLICT DO NOTHING`,
					s.event, s.venue, s.layout, time.Date(y, m, d+1+day, s.hour, 0, 0, 0, loc)); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
