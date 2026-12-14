-- Code generated from ../sqlite by internal/store/queries/gen. DO NOT EDIT.
--
-- The statements are the SQLite ones with ? replaced by $n. Edit the SQLite
-- file and run make generate.

-- name: InsertInboundDelivery :execrows
INSERT INTO inbound_deliveries (endpoint_id, key, state, received_at)
VALUES ($1, $2, 'pending', $3)
ON CONFLICT (endpoint_id, key) DO NOTHING;

-- name: GetInboundDelivery :one
SELECT state, received_at
FROM inbound_deliveries
WHERE endpoint_id = $1 AND key = $2;

-- The old received_at in the WHERE makes the takeover a compare-and-swap, so
-- two replicas cannot both take over one abandoned row.
-- name: TakeOverInboundDelivery :execrows
UPDATE inbound_deliveries
SET received_at = $1
WHERE endpoint_id = $2 AND key = $3 AND state = 'pending' AND received_at = $4;

-- name: FinishInboundDelivery :exec
UPDATE inbound_deliveries
SET state = 'done'
WHERE endpoint_id = $1 AND key = $2;

-- name: ReleaseInboundDelivery :exec
DELETE FROM inbound_deliveries
WHERE endpoint_id = $1 AND key = $2 AND state = 'pending';

-- name: DeleteInboundDeliveriesBefore :exec
DELETE FROM inbound_deliveries WHERE received_at < $1;
