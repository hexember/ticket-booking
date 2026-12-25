-- KEYS[1]: prefix   ARGV: show, user
-- The caller's hold on this show, or an empty list.
local P = KEYS[1]
local id = redis.call('GET', P .. 'userhold:' .. ARGV[1] .. ':' .. ARGV[2])
if not id then return {} end
local v = redis.call('HMGET', P .. 'hold:' .. id, 'seats', 'expires_at')
if not v[1] then return {} end
return {id, v[1], v[2]}
