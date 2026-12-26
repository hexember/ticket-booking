ALTER TABLE booking_seats DROP COLUMN price_cents;
ALTER TABLE seats DROP COLUMN price_group_id;
DROP TABLE price_groups;
