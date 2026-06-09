-- name: GetAccount :one
SELECT * FROM account WHERE id = 1;

-- name: UpsertAccount :exec
INSERT INTO account (id, stage, user_id, phone, display_name)
VALUES (1, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    stage        = excluded.stage,
    user_id      = excluded.user_id,
    phone        = excluded.phone,
    display_name = excluded.display_name;
