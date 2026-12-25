-- KEYS[1]: code key, prefix included   ARGV: hmac of the guess, max wrong tries
-- Checks and counts in one step, so parallel guesses cannot slip past.
local want = redis.call('HGET', KEYS[1], 'hmac')
if not want then return 0 end
if want == ARGV[1] then
  redis.call('DEL', KEYS[1])                 -- a code works once
  return 1
end
if redis.call('HINCRBY', KEYS[1], 'wrong', 1) >= tonumber(ARGV[2]) then
  redis.call('DEL', KEYS[1])
end
return 0
