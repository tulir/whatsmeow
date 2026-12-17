-- v17 (compatible with v8+): Add device foreign key to privacy tokens table

DELETE FROM whatsmeow_privacy_tokens
WHERE NOT EXISTS (SELECT 1 FROM whatsmeow_device WHERE whatsmeow_device.jid=whatsmeow_privacy_tokens.our_jid);

-- only: postgres until "end only"
ALTER TABLE whatsmeow_privacy_tokens
	ADD CONSTRAINT whatsmeow_privacy_tokens_device_fkey
	FOREIGN KEY (our_jid) REFERENCES whatsmeow_device(jid) ON DELETE CASCADE ON UPDATE CASCADE;
-- end only postgres

-- only: sqlite until "end only"
CREATE TABLE whatsmeow_privacy_tokens_new (
	our_jid          TEXT,
	their_jid        TEXT,
	token            bytea  NOT NULL,
	timestamp        BIGINT NOT NULL,
	sender_timestamp BIGINT,
	PRIMARY KEY (our_jid, their_jid),
	FOREIGN KEY (our_jid) REFERENCES whatsmeow_device(jid) ON DELETE CASCADE ON UPDATE CASCADE
);

INSERT INTO whatsmeow_privacy_tokens_new (our_jid, their_jid, token, timestamp, sender_timestamp)
SELECT our_jid, their_jid, token, timestamp, sender_timestamp FROM whatsmeow_privacy_tokens;

DROP TABLE whatsmeow_privacy_tokens;
ALTER TABLE whatsmeow_privacy_tokens_new RENAME TO whatsmeow_privacy_tokens;

CREATE INDEX idx_whatsmeow_privacy_tokens_our_jid_timestamp
ON whatsmeow_privacy_tokens (our_jid, timestamp);
-- end only sqlite
