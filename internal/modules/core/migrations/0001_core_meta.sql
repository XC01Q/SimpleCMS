CREATE TABLE IF NOT EXISTS module_metadata (
	module_id      TEXT PRIMARY KEY,
	initialized_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT OR IGNORE INTO module_metadata (module_id) VALUES ('core');
