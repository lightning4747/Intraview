-- name: IncrementDailyUsageIfUnderCap :one
INSERT INTO daily_usage (day, resource, count)
SELECT current_date, $1, 1
WHERE sqlc.arg(cap)::int > 0
ON CONFLICT (day, resource) DO UPDATE
SET count = daily_usage.count + 1
WHERE daily_usage.count < sqlc.arg(cap)::int
RETURNING count;
