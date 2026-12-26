-- KEYS[1]: code key, prefix included   ARGV: hmac of the code to forget
-- Leaves a newer code alone.
if redis.call('HGET', KEYS[1], 'hmac') == ARGV[1] then redis.call('DEL', KEYS[1]) end
return 1
