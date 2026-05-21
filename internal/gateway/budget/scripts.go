package budget

const reserveScript = `
local request_key = KEYS[1]
local details = cjson.decode(ARGV[1])
local ttl = tonumber(ARGV[2])

if redis.call("HGET", request_key, "status") == "reserved" then
  return 1
end

for _, item in ipairs(details) do
  local prefix = "budget:" .. item.policy_id .. ":" .. item.period_key .. ":"
  local used_tokens = tonumber(redis.call("GET", prefix .. "used_tokens") or "0")
  local reserved_tokens = tonumber(redis.call("GET", prefix .. "reserved_tokens") or "0")
  local used_cost = tonumber(redis.call("GET", prefix .. "used_cost_micros") or "0")
  local reserved_cost = tonumber(redis.call("GET", prefix .. "reserved_cost_micros") or "0")
  if item.limit_tokens > 0 and used_tokens + reserved_tokens + item.estimated_tokens > item.limit_tokens then
    return 0
  end
  if item.limit_cost_micros > 0 and used_cost + reserved_cost + item.estimated_cost_micros > item.limit_cost_micros then
    return 0
  end
end

for _, item in ipairs(details) do
  local prefix = "budget:" .. item.policy_id .. ":" .. item.period_key .. ":"
  redis.call("INCRBY", prefix .. "reserved_tokens", item.estimated_tokens)
  redis.call("INCRBY", prefix .. "reserved_cost_micros", item.estimated_cost_micros)
  redis.call("EXPIRE", prefix .. "reserved_tokens", ttl)
  redis.call("EXPIRE", prefix .. "reserved_cost_micros", ttl)
end

redis.call("HSET", request_key, "status", "reserved", "details", ARGV[1])
redis.call("EXPIRE", request_key, 86400)
return 1
`

const finalizeScript = `
local request_key = KEYS[1]
local details = cjson.decode(ARGV[1])
local actual_tokens = tonumber(ARGV[2])
local actual_cost_micros = tonumber(ARGV[3])
local ttl = tonumber(ARGV[4])

if redis.call("HGET", request_key, "status") ~= "reserved" then
  return 0
end

for _, item in ipairs(details) do
  local prefix = "budget:" .. item.policy_id .. ":" .. item.period_key .. ":"
  redis.call("DECRBY", prefix .. "reserved_tokens", item.estimated_tokens)
  redis.call("DECRBY", prefix .. "reserved_cost_micros", item.estimated_cost_micros)
  redis.call("INCRBY", prefix .. "used_tokens", actual_tokens)
  redis.call("INCRBY", prefix .. "used_cost_micros", actual_cost_micros)
  redis.call("EXPIRE", prefix .. "used_tokens", ttl)
  redis.call("EXPIRE", prefix .. "used_cost_micros", ttl)
end

redis.call("HSET", request_key, "status", "finalized")
redis.call("EXPIRE", request_key, 86400)
return 1
`

const cancelScript = `
local request_key = KEYS[1]
local details = cjson.decode(ARGV[1])

if redis.call("HGET", request_key, "status") ~= "reserved" then
  return 0
end

for _, item in ipairs(details) do
  local prefix = "budget:" .. item.policy_id .. ":" .. item.period_key .. ":"
  redis.call("DECRBY", prefix .. "reserved_tokens", item.estimated_tokens)
  redis.call("DECRBY", prefix .. "reserved_cost_micros", item.estimated_cost_micros)
end

redis.call("HSET", request_key, "status", "cancelled")
redis.call("EXPIRE", request_key, 86400)
return 1
`
