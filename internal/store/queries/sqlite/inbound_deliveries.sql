-- name: InsertInboundDelivery :execrows
INSERT INTO inbound_deliveries (endpoint_id, key, state, received_at)
VALUES (?, ?, 'pending', ?)
ON CONFLICT (endpoint_id, key) DO NOTHING;

-- name: GetInboundDelivery :one
SELECT state, received_at
FROM inbound_deliveries
WHERE endpoint_id = ? AND key = ?;

-- The old received_at in the WHERE makes the takeover a compare-and-swap, so
-- two replicas cannot both take over one abandoned row.
-- name: TakeOverInboundDelivery :execrows
UPDATE inbound_deliveries
SET received_at = ?
WHERE endpoint_id = ? AND key = ? AND state = 'pending' AND received_at = ?;

-- name: FinishInboundDelivery :exec
UPDATE inbound_deliveries
SET state = 'done'
WHERE endpoint_id = ? AND key = ?;

-- name: ReleaseInboundDelivery :exec
DELETE FROM inbound_deliveries
WHERE endpoint_id = ? AND key = ? AND state = 'pending';

-- name: DeleteInboundDeliveriesBefore :exec
DELETE FROM inbound_deliveries WHERE received_at < ?;
