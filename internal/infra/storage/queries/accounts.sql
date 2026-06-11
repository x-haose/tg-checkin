-- name: ListStoredAccounts :many
SELECT * FROM accounts ORDER BY created_at;

-- name: UpsertStoredAccount :exec
INSERT INTO accounts (id, phone, display_name, created_at)
VALUES (?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    phone        = excluded.phone,
    display_name = excluded.display_name;

-- name: DeleteStoredAccount :exec
DELETE FROM accounts WHERE id = ?;
