-- KEYS[1]: prefix   ARGV: show, user, connection_id, 'join' or 'leave', grace_ms
local P = KEYS[1]
local show, user, conn = ARGV[1], ARGV[2], ARGV[3]
local conns = P .. 'conns:' .. show .. ':' .. user
local ptr = P .. 'userhold:' .. show .. ':' .. user
if ARGV[4] == 'join' then
  redis.call('SADD', conns, conn)
  redis.call('PEXPIRE', conns, 3600000)
else
  redis.call('SREM', conns, conn)
  if redis.call('SCARD', conns) > 0 then return 'OTHER_TAB' end
end
local id = redis.call('GET', ptr)
if not id then return 'NO_HOLD' end
local h = P .. 'hold:' .. id
if redis.call('HEXISTS', h, 'confirming') == 1 then return 'CONFIRMING' end

local till = tonumber(redis.call('HGET', h, 'expires_at'))
if ARGV[4] == 'leave' then                 -- shorten, never lengthen
  local t = redis.call('TIME')
  till = math.min(till, t[1] * 1000 + math.floor(t[2] / 1000) + tonumber(ARGV[5]))
end                                        -- join restores the full timer
for _, s in ipairs(cjson.decode(redis.call('HGET', h, 'seats'))) do
  redis.call('PEXPIREAT', P .. 'seat:' .. show .. ':' .. s, till)
end
redis.call('PEXPIREAT', ptr, till)
redis.call('ZADD', P .. 'holds:expiry', till, id)
return 'OK'
