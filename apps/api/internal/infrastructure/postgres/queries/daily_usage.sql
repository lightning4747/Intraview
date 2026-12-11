-- name: IncrementDailyUsageIfUnderCap :one
INSERT INTO daily_usage (day, resource, count)
VALUES (current_date, $1, 1)
ON CONFLICT (day, resource) DO UPDATE
SET count = daily_usage.count + 1
WHERE daily_usage.count < $2
RETURNING count;
