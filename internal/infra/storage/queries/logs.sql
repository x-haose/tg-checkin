-- name: AppendLog :exec
INSERT INTO run_logs (task_id, account_id, at, kind, ok, message, reply, err)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: LogsByTask :many
SELECT * FROM run_logs WHERE task_id = ? ORDER BY at DESC;

-- name: RecentLogs :many
SELECT l.task_id, l.at, l.kind, l.ok, l.message, l.reply, l.err, t.title AS title
FROM run_logs l
LEFT JOIN tasks t ON t.id = l.task_id
ORDER BY l.at DESC
LIMIT ?;

-- name: RecentLogsByAccount :many
SELECT l.task_id, l.at, l.kind, l.ok, l.message, l.reply, l.err, t.title AS title
FROM run_logs l
LEFT JOIN tasks t ON t.id = l.task_id
WHERE l.account_id = sqlc.arg(account_id)
ORDER BY l.at DESC
LIMIT sqlc.arg(max_rows);

-- name: DailyRuns :many
SELECT
    CAST(strftime('%Y-%m-%d', at, 'unixepoch', 'localtime') AS TEXT) AS day,
    CAST(COUNT(*) AS INTEGER) AS total
FROM run_logs
WHERE at >= sqlc.arg(since) AND kind <> 'reply_match' AND kind <> 'reply_unmatch'
GROUP BY day;

-- name: DailyRunsByAccount :many
SELECT
    CAST(strftime('%Y-%m-%d', at, 'unixepoch', 'localtime') AS TEXT) AS day,
    CAST(COUNT(*) AS INTEGER) AS total
FROM run_logs
WHERE at >= sqlc.arg(since) AND kind <> 'reply_match' AND kind <> 'reply_unmatch'
  AND account_id = sqlc.arg(account_id)
GROUP BY day;

-- name: DailySuccess :many
SELECT
    CAST(strftime('%Y-%m-%d', at, 'unixepoch', 'localtime') AS TEXT) AS day,
    CAST(COUNT(*) AS INTEGER) AS ok
FROM run_logs
WHERE at >= sqlc.arg(since) AND ok = 1
GROUP BY day;

-- name: DailySuccessByAccount :many
SELECT
    CAST(strftime('%Y-%m-%d', at, 'unixepoch', 'localtime') AS TEXT) AS day,
    CAST(COUNT(*) AS INTEGER) AS ok
FROM run_logs
WHERE at >= sqlc.arg(since) AND ok = 1
  AND account_id = sqlc.arg(account_id)
GROUP BY day;

-- name: BackfillLogsAccount :exec
UPDATE run_logs SET account_id = ? WHERE account_id = '';
