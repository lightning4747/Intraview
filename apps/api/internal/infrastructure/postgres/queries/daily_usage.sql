-- name: IncrementDailyUsageIfUnderCap :one
INSERT INTO daily_usage (day, resource, count)
SELECT current_date, $1, 1
WHERE sqlc.arg(cap)::int > 0
ON CONFLICT (day, resource) DO UPDATE
SET count = daily_usage.count + 1
WHERE daily_usage.count < sqlc.arg(cap)::int
RETURNING count;

-- name: GetDailyUsage :one
SELECT count
FROM daily_usage
WHERE day = current_date AND resource = $1;
