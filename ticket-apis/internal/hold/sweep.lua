-- KEYS[1]: prefix
-- Every Go server runs this once a second. Returns holds that expired while
-- confirming: Go must look those up in Postgres, then call confirm_finish.
local P = KEYS[1]
local t = redis.call('TIME')
local now = t[1] * 1000 + math.floor(t[2] / 1000)
local unsure = {}
for _, id in ipairs(redis.call('ZRANGEBYSCORE', P .. 'holds:expiry',
                               '-inf', now, 'LIMIT', 0, 100)) do
  local h = P .. 'hold:' .. id
  if redis.call('HEXISTS', h, 'confirming') == 1 then
    unsure[#unsure + 1] = id
  else
    local show, raw = redis.call('HGET', h, 'show'), redis.call('HGET', h, 'seats')
    local free = {}
    for _, s in ipairs(raw and cjson.decode(raw) or {}) do
      -- Someone else may already hold it again: then say nothing.
      if redis.call('EXISTS', P .. 'seat:' .. show .. ':' .. s) == 0
         and redis.call('SISMEMBER', P .. 'booked:' .. show, s) == 0 then
        free[#free + 1] = s
      end
    end
    redis.call('ZREM', P .. 'holds:expiry', id)
    redis.call('DEL', h)
    if #free > 0 then
      local seq = redis.call('INCR', P .. 'seq:' .. show)
      redis.call('PUBLISH', P .. 'show:' .. show,
        cjson.encode({seq = seq, released = free}))
    end
  end
end
return unsure
