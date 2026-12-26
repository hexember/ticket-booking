// Package catalog reads events, venues, shows and layouts. Everything here
// changes rarely, so it is kept in memory for a minute. Seat status is not
// here: it must never be cached.
package catalog

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	cacheTTL     = time.Minute
	queryTimeout = time.Second
)

var ErrNotFound = errors.New("not found")

type Event struct {
	ID          int64   `json:"id,string"`
	Category    string  `json:"category"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	DurationMin *int    `json:"duration_min"`
	ImageURL    *string `json:"image_url"`
}

// Show carries the names a page needs, so it can be drawn from one answer.
type Show struct {
	ID         int64     `json:"id,string"`
	EventID    int64     `json:"event_id,string"`
	EventTitle string    `json:"event_title"`
	VenueID    int64     `json:"venue_id,string"`
	VenueName  string    `json:"venue_name"`
	City       string    `json:"city"`
	Timezone   string    `json:"timezone"`
	LayoutID   int64     `json:"-"`
	LayoutName string    `json:"layout_name"`
	StartsAt   time.Time `json:"starts_at"`
}

type Seat struct {
	ID      int64  `json:"id,string"`
	Section string `json:"section"`
	Row     string `json:"row"`
	Number  int    `json:"number"`

	PriceGroup string `json:"price_group"`
	PriceCents int    `json:"price_cents"` // US cents
}

// Layout is every seat of one layout, in the order a page shows them.
type Layout struct {
	Seats []Seat
	byID  map[string]Seat
}

// Seat finds a seat by the ID used in JSON.
func (l *Layout) Seat(id string) (Seat, bool) {
	s, ok := l.byID[id]
	return s, ok
}

type Catalog struct {
	pool       *pgxpool.Pool
	events     *cache[struct{}, []Event]
	eventShows *cache[int64, []Show]
	shows      *cache[int64, Show]
	layouts    *cache[int64, *Layout]
}

func New(pool *pgxpool.Pool) *Catalog {
	c := &Catalog{pool: pool}
	c.events = newCache(cacheTTL, c.loadEvents)
	c.eventShows = newCache(cacheTTL, c.loadEventShows)
	c.shows = newCache(cacheTTL, c.loadShow)
	c.layouts = newCache(cacheTTL, c.loadLayout)
	return c
}

// Events lists events by title. An empty category means all of them.
func (c *Catalog) Events(ctx context.Context, category string) ([]Event, error) {
	all, err := c.events.get(ctx, struct{}{})
	if err != nil {
		return nil, err
	}
	out := []Event{}
	for _, e := range all {
		if category == "" || e.Category == category {
			out = append(out, e)
		}
	}
	return out, nil
}

// ShowFilter narrows EventShows. Empty fields match everything.
type ShowFilter struct {
	City string
	Date string // YYYY-MM-DD, local to the venue
}

// EventShows lists the shows of one event that start after now, by time.
func (c *Catalog) EventShows(ctx context.Context, eventID int64, f ShowFilter, now time.Time) ([]Show, error) {
	all, err := c.eventShows.get(ctx, eventID)
	if err != nil {
		return nil, err
	}
	out := []Show{}
	for _, s := range all {
		if !s.StartsAt.After(now) || (f.City != "" && s.City != f.City) {
			continue
		}
		if f.Date != "" {
			loc, err := time.LoadLocation(s.Timezone)
			if err != nil {
				return nil, err
			}
			if s.StartsAt.In(loc).Format(time.DateOnly) != f.Date {
				continue
			}
		}
		out = append(out, s)
	}
	return out, nil
}

func (c *Catalog) Show(ctx context.Context, id int64) (Show, error) { return c.shows.get(ctx, id) }

func (c *Catalog) Layout(ctx context.Context, id int64) (*Layout, error) {
	return c.layouts.get(ctx, id)
}

func (c *Catalog) loadEvents(ctx context.Context, _ struct{}) ([]Event, error) {
	rows, err := c.pool.Query(ctx,
		`SELECT id, category, title, description, duration_min, image_url FROM events ORDER BY title, id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Event])
}

const selectShow = `
	SELECT s.id, e.id, e.title, v.id, v.name, v.city, v.timezone, l.id, l.name, s.starts_at
	FROM shows s
	JOIN events e  ON e.id = s.event_id
	JOIN layouts l ON l.id = s.layout_id
	JOIN venues v  ON v.id = l.venue_id `

func scanShow(row pgx.CollectableRow) (Show, error) {
	s, err := pgx.RowToStructByPos[Show](row)
	s.StartsAt = s.StartsAt.UTC()
	return s, err
}

func (c *Catalog) loadEventShows(ctx context.Context, eventID int64) ([]Show, error) {
	var exists bool
	err := c.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM events WHERE id = $1)`, eventID).Scan(&exists)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := c.pool.Query(ctx, selectShow+`WHERE s.event_id = $1 ORDER BY s.starts_at, s.id`, eventID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanShow)
}

func (c *Catalog) loadShow(ctx context.Context, id int64) (Show, error) {
	rows, err := c.pool.Query(ctx, selectShow+`WHERE s.id = $1`, id)
	if err != nil {
		return Show{}, err
	}
	s, err := pgx.CollectExactlyOneRow(rows, scanShow)
	if errors.Is(err, pgx.ErrNoRows) {
		return Show{}, ErrNotFound
	}
	return s, err
}

func (c *Catalog) loadLayout(ctx context.Context, id int64) (*Layout, error) {
	// Rows sort A, B ... Z, AA, so shorter labels come first.
	rows, err := c.pool.Query(ctx, `
		SELECT s.id, s.section, s.row_label, s.number, g.name, g.price_cents
		FROM seats s JOIN price_groups g ON g.id = s.price_group_id
		WHERE s.layout_id = $1
		ORDER BY s.section, length(s.row_label), s.row_label, s.number`, id)
	if err != nil {
		return nil, err
	}
	seats, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Seat])
	if err != nil {
		return nil, err
	}
	l := &Layout{Seats: seats, byID: make(map[string]Seat, len(seats))}
	for _, s := range seats {
		l.byID[strconv.FormatInt(s.ID, 10)] = s
	}
	return l, nil
}
