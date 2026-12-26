-- KEYS[1]: prefix   ARGV: hold_id, result ('booked' or 'failed')
local P = KEYS[1]
local id, result = ARGV[1], ARGV[2]
local h = P .. 'hold:' .. id
local show = redis.call('HGET', h, 'show')
if not show then return 0 end              -- already finished; safe to repeat
if result == 'failed' then
  redis.call('HDEL', h, 'confirming')
  return 1
end
local seats = cjson.decode(redis.call('HGET', h, 'seats'))
for _, s in ipairs(seats) do
  redis.call('SADD', P .. 'booked:' .. show, s)
  local k = P .. 'seat:' .. show .. ':' .. s
  if redis.call('GET', k) == id then redis.call('DEL', k) end
end
local ptr = P .. 'userhold:' .. show .. ':' .. redis.call('HGET', h, 'user')
if redis.call('GET', ptr) == id then redis.call('DEL', ptr) end
redis.call('DEL', h)
redis.call('ZREM', P .. 'holds:expiry', id)
local seq = redis.call('INCR', P .. 'seq:' .. show)
redis.call('PUBLISH', P .. 'show:' .. show, cjson.encode({seq = seq, booked = seats}))
return 1
