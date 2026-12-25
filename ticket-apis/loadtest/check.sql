\pset footer off
SELECT count(*) AS seats_sold_twice
FROM (SELECT 1 FROM booking_seats GROUP BY show_id, seat_id HAVING count(*) > 1) twice;

SELECT count(DISTINCT b.id) AS load_test_bookings,
       count(*)             AS seats_booked,
       count(DISTINCT (s.show_id, s.seat_id)) AS different_seats
FROM bookings b
JOIN users u         ON u.id = b.user_id AND u.phone LIKE '+9779600%'
JOIN booking_seats s ON s.booking_id = b.id;

SELECT count(*) AS bookings_without_seats
FROM bookings b WHERE NOT EXISTS (SELECT 1 FROM booking_seats s WHERE s.booking_id = b.id);
