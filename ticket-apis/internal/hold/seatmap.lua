-- KEYS[1]: prefix   ARGV: show, seat_id...
-- Reads the change number, booked seats and held seats at one moment.
local P = KEYS[1]
local show = ARGV[1]
if redis.call('EXISTS', P .. 'booked_ready:' .. show) == 0 then
  return {'NOT_READY'}
end
local held = {}
for first = 2, #ARGV, 1000 do                -- unpack has a size limit
  local keys = {}
  for i = first, math.min(first + 999, #ARGV) do
    keys[#keys + 1] = P .. 'seat:' .. show .. ':' .. ARGV[i]
  end
  for i, owner in ipairs(redis.call('MGET', unpack(keys))) do
    if owner then held[#held + 1] = ARGV[first + i - 1] end
  end
end
return {'OK', redis.call('GET', P .. 'seq:' .. show) or '0',
  redis.call('SMEMBERS', P .. 'booked:' .. show), held}
