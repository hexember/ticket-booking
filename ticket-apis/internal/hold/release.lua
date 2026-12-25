-- KEYS[1]: prefix   ARGV: show, user
-- Gives back the caller's own hold, unless a booking is being confirmed.
local P = KEYS[1]
local show, user = ARGV[1], ARGV[2]
local ptr = P .. 'userhold:' .. show .. ':' .. user
local id = redis.call('GET', ptr)
if not id then return 'NO_HOLD' end
local h = P .. 'hold:' .. id
if redis.call('HEXISTS', h, 'confirming') == 1 then return 'CONFIRMING' end

-- A seat may turn out to be booked by someone else, if Redis had lost its
-- list of booked seats. Never announce such a seat as free.
local released, booked = {}, {}
for _, s in ipairs(cjson.decode(redis.call('HGET', h, 'seats'))) do
  local k = P .. 'seat:' .. show .. ':' .. s
  if redis.call('GET', k) == id then redis.call('DEL', k) end
  if redis.call('SISMEMBER', P .. 'booked:' .. show, s) == 1 then
    booked[#booked + 1] = s
  else
    released[#released + 1] = s
  end
end
redis.call('DEL', ptr, h)
redis.call('ZREM', P .. 'holds:expiry', id)
local ev = {seq = redis.call('INCR', P .. 'seq:' .. show)}
if #released > 0 then ev.released = released end
if #booked > 0 then ev.booked = booked end
redis.call('PUBLISH', P .. 'show:' .. show, cjson.encode(ev))
return 'OK'
