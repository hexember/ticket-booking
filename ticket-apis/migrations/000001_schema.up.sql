CREATE TABLE users (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  phone      text NOT NULL UNIQUE,            -- E.164, e.g. +97798...
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE events (
  id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  category     text NOT NULL,                 -- film, play, concert, sport...
  title        text NOT NULL,
  description  text NOT NULL DEFAULT '',
  duration_min int  CHECK (duration_min > 0), -- empty if not known
  image_url    text
);
CREATE TABLE venues (
  id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name     text NOT NULL,
  city     text NOT NULL,
  timezone text NOT NULL                      -- e.g. Asia/Kolkata
);
CREATE TABLE layouts (
  id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  venue_id  bigint NOT NULL REFERENCES venues(id),
  name      text NOT NULL,                    -- Screen 2, Football layout
  UNIQUE (venue_id, name)
);
CREATE TABLE seats (
  id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  layout_id bigint NOT NULL REFERENCES layouts(id),
  section   text NOT NULL DEFAULT '',         -- North Stand, Balcony; '' if none
  row_label text NOT NULL,
  number    int  NOT NULL,
  UNIQUE (layout_id, section, row_label, number),
  UNIQUE (id, layout_id)
);
CREATE TABLE shows (
  id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  event_id  bigint NOT NULL REFERENCES events(id),
  layout_id bigint NOT NULL REFERENCES layouts(id),
  starts_at timestamptz NOT NULL,
  UNIQUE (layout_id, starts_at),
  UNIQUE (id, layout_id)
);
CREATE INDEX shows_event_time ON shows (event_id, starts_at);

CREATE TABLE bookings (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  user_id         bigint NOT NULL REFERENCES users(id),
  show_id         bigint NOT NULL REFERENCES shows(id),
  hold_id         uuid   NOT NULL,
  idempotency_key uuid   NOT NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT bookings_hold_once UNIQUE (hold_id),
  CONSTRAINT bookings_idem_once UNIQUE (user_id, idempotency_key),
  UNIQUE (id, show_id)
);
CREATE INDEX bookings_user_time ON bookings (user_id, created_at DESC);

CREATE TABLE booking_seats (
  booking_id bigint NOT NULL,
  show_id    bigint NOT NULL,
  layout_id  bigint NOT NULL,
  seat_id    bigint NOT NULL,
  PRIMARY KEY (booking_id, seat_id),
  -- THE LAST WALL: one show, one seat, one booking.
  CONSTRAINT one_booking_per_seat UNIQUE (show_id, seat_id),
  FOREIGN KEY (booking_id, show_id) REFERENCES bookings (id, show_id),
  FOREIGN KEY (show_id, layout_id)  REFERENCES shows (id, layout_id),
  FOREIGN KEY (seat_id, layout_id)  REFERENCES seats (id, layout_id)
);
