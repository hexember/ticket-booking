-- Every seat belongs to one price group of its layout, such as VIP.
CREATE TABLE price_groups (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  layout_id   bigint NOT NULL REFERENCES layouts(id),
  name        text NOT NULL,                  -- VIP, Front row, General...
  price_cents int  NOT NULL CHECK (price_cents >= 0), -- US cents for one seat
  UNIQUE (layout_id, name),
  UNIQUE (id, layout_id)
);

-- Seats that already exist start in a General group at $10.
INSERT INTO price_groups (layout_id, name, price_cents) SELECT id, 'General', 1000 FROM layouts;

ALTER TABLE seats ADD COLUMN price_group_id bigint;
UPDATE seats s SET price_group_id = g.id FROM price_groups g WHERE g.layout_id = s.layout_id;
ALTER TABLE seats
  ALTER COLUMN price_group_id SET NOT NULL,
  ADD FOREIGN KEY (price_group_id, layout_id) REFERENCES price_groups (id, layout_id);

-- The price when the seat was booked, so a later change never alters a ticket.
ALTER TABLE booking_seats ADD COLUMN price_cents int CHECK (price_cents >= 0);
UPDATE booking_seats SET price_cents = 1000;
ALTER TABLE booking_seats ALTER COLUMN price_cents SET NOT NULL;
