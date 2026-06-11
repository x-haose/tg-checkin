-- name: ListTasks :many
SELECT * FROM tasks ORDER BY rowid;

-- name: ListTasksByAccount :many
SELECT * FROM tasks WHERE account_id = ? ORDER BY rowid;

-- name: DeleteTasksByAccount :exec
DELETE FROM tasks WHERE account_id = ?;

-- name: GetTask :one
SELECT * FROM tasks WHERE id = ?;

-- name: UpsertTask :exec
INSERT INTO tasks (
    id, account_id, peer_id, title, username, kind, members, status, time, frequency,
    weekdays, lang_code, message, jitter_seconds, streak, enabled, next_run_at,
    topic_id, topic_title, last_run_date, verify, success_words, last_success_date
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(id) DO UPDATE SET
    account_id        = excluded.account_id,
    peer_id           = excluded.peer_id,
    title             = excluded.title,
    username          = excluded.username,
    kind              = excluded.kind,
    members           = excluded.members,
    status            = excluded.status,
    time              = excluded.time,
    frequency         = excluded.frequency,
    weekdays          = excluded.weekdays,
    lang_code         = excluded.lang_code,
    message           = excluded.message,
    jitter_seconds    = excluded.jitter_seconds,
    streak            = excluded.streak,
    enabled           = excluded.enabled,
    next_run_at       = excluded.next_run_at,
    topic_id          = excluded.topic_id,
    topic_title       = excluded.topic_title,
    last_run_date     = excluded.last_run_date,
    verify            = excluded.verify,
    success_words     = excluded.success_words,
    last_success_date = excluded.last_success_date;

-- name: DeleteTask :exec
DELETE FROM tasks WHERE id = ?;

-- name: CountTasks :one
SELECT COUNT(*) FROM tasks;

-- name: BackfillTasksAccount :exec
UPDATE tasks SET account_id = ? WHERE account_id = '';
