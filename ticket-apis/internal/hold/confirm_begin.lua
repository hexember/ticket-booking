-- KEYS[1]: prefix   ARGV: hold_id, user, grace_ms (30000)
local P = KEYS[1]
local id, user, grace = ARGV[1], ARGV[2], tonumber(ARGV[3])
local h = P .. 'hold:' .. id
if redis.call('HGET', h, 'user') ~= user then return {'EXPIRED'} end
local t = redis.call('TIME')
local now = t[1] * 1000 + math.floor(t[2] / 1000)
local show = redis.call('HGET', h, 'show')
local raw = redis.call('HGET', h, 'seats')
local seats = cjson.decode(raw)

-- The hold record outlives the hold, so ask the SEATS who owns them.
for _, s in ipairs(seats) do
  if redis.call('GET', P .. 'seat:' .. show .. ':' .. s) ~= id then
    return {'EXPIRED'}
  end
end

-- Never let the timer run out in the middle of the Postgres write.
local ptr = P .. 'userhold:' .. show .. ':' .. user
local till = math.max(now + grace,
  redis.call('PEXPIRETIME', P .. 'seat:' .. show .. ':' .. seats[1]))
for _, s in ipairs(seats) do
  redis.call('PEXPIREAT', P .. 'seat:' .. show .. ':' .. s, till)
end
redis.call('PEXPIREAT', ptr, till)
redis.call('ZADD', P .. 'holds:expiry', till, id)
redis.call('HSET', h, 'confirming', '1')
return {'OK', show, raw}
