-- name: AppendLog :exec
INSERT INTO run_logs (task_id, at, kind, ok, message, reply, err)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: LogsByTask :many
SELECT * FROM run_logs WHERE task_id = ? ORDER BY at DESC;

-- name: RecentLogs :many
SELECT l.task_id, l.at, l.kind, l.ok, l.message, l.reply, l.err, t.title AS title
FROM run_logs l
LEFT JOIN tasks t ON t.id = l.task_id
ORDER BY l.at DESC
LIMIT ?;

-- name: DailyRuns :many
SELECT
    CAST(strftime('%Y-%m-%d', at, 'unixepoch', 'localtime') AS TEXT) AS day,
    CAST(COUNT(*) AS INTEGER) AS total
FROM run_logs
WHERE at >= sqlc.arg(since) AND kind <> 'reply_match' AND kind <> 'reply_unmatch'
GROUP BY day;

-- name: DailySuccess :many
SELECT
    CAST(strftime('%Y-%m-%d', at, 'unixepoch', 'localtime') AS TEXT) AS day,
    CAST(COUNT(*) AS INTEGER) AS ok
FROM run_logs
WHERE at >= sqlc.arg(since) AND ok = 1
GROUP BY day;
