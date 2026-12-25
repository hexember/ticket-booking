-- KEYS[1]: prefix   ARGV: show, user, new_hold_id, ttl_ms, seat_id...
local P = KEYS[1]
local show, user, id, ttl = ARGV[1], ARGV[2], ARGV[3], tonumber(ARGV[4])
local t = redis.call('TIME')
local now = t[1] * 1000 + math.floor(t[2] / 1000)
local booked, ptr = P .. 'booked:' .. show, P .. 'userhold:' .. show .. ':' .. user
local function seatkey(s) return P .. 'seat:' .. show .. ':' .. s end

if redis.call('EXISTS', P .. 'booked_ready:' .. show) == 0 then
  return {'NOT_READY'}
end
local mine = redis.call('GET', ptr)
if mine and redis.call('HEXISTS', P .. 'hold:' .. mine, 'confirming') == 1 then
  return {'CONFIRMING'}
end

-- 1. Check every seat before touching any of them.
local seats, want, taken = {}, {}, {}
for i = 5, #ARGV do
  local s = ARGV[i]
  local owner = redis.call('GET', seatkey(s))
  if redis.call('SISMEMBER', booked, s) == 1 or (owner and owner ~= mine) then
    taken[#taken + 1] = s
  end
  seats[#seats + 1] = s
  want[s] = true
end
if #taken > 0 then return {'TAKEN', cjson.encode(taken)} end

-- 2. Changing seats keeps the same hold and the ORIGINAL expiry.
local expires, released = now + ttl, {}
if mine then
  id = mine
  expires = tonumber(redis.call('HGET', P .. 'hold:' .. id, 'expires_at'))
  for _, s in ipairs(cjson.decode(redis.call('HGET', P .. 'hold:' .. id, 'seats'))) do
    if not want[s] then
      redis.call('DEL', seatkey(s))
      released[#released + 1] = s
    end
  end
end

-- 3. Take all seats.
for _, s in ipairs(seats) do
  redis.call('SET', seatkey(s), id, 'PXAT', expires)
end
redis.call('SET', ptr, id, 'PXAT', expires)
redis.call('HSET', P .. 'hold:' .. id, 'user', user, 'show', show,
  'seats', cjson.encode(seats), 'expires_at', expires)
redis.call('PEXPIREAT', P .. 'hold:' .. id, expires + 3600000)
redis.call('ZADD', P .. 'holds:expiry', expires, id)

local seq = redis.call('INCR', P .. 'seq:' .. show)
local ev = {seq = seq, held = seats}
if #released > 0 then ev.released = released end
redis.call('PUBLISH', P .. 'show:' .. show, cjson.encode(ev))
return {'OK', id, tostring(expires)}
