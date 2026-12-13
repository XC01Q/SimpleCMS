CREATE TABLE IF NOT EXISTS mod_hello_notes (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	message    TEXT NOT NULL,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO mod_hello_notes (message)
SELECT 'Hello from SimpleCMS module!'
WHERE NOT EXISTS (SELECT 1 FROM mod_hello_notes);
