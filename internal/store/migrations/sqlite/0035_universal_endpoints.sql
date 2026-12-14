-- +goose Up
-- The previous release ignores these tables: new tables are additive.
-- A universal endpoint is an inbound URL with a sender verifier and a jq
-- transform. secrets is a sealed blob, never plaintext. inbound_deliveries
-- de-duplicates sender retries: pending is claimed, done is delivered.
CREATE TABLE universal_endpoints (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	enabled INTEGER NOT NULL DEFAULT 1,
	plugin_name TEXT NOT NULL DEFAULT '',
	plugin_version TEXT NOT NULL DEFAULT '',
	transform TEXT NOT NULL DEFAULT '',
	verifier TEXT NOT NULL,
	settings TEXT NOT NULL DEFAULT '{}',
	secrets BLOB,
	created_by TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE inbound_deliveries (
	endpoint_id TEXT NOT NULL,
	key TEXT NOT NULL,
	state TEXT NOT NULL CHECK (state IN ('pending', 'done')),
	received_at DATETIME NOT NULL,
	PRIMARY KEY (endpoint_id, key)
);

CREATE INDEX inbound_deliveries_received_at ON inbound_deliveries (received_at);

-- +goose Down
DROP INDEX inbound_deliveries_received_at;

DROP TABLE inbound_deliveries;

DROP TABLE universal_endpoints;
