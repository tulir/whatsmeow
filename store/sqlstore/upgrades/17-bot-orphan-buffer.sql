-- v17 (compatible with v8+): Add buffer for bot messages waiting for their root secret
CREATE TABLE whatsmeow_bot_orphan_buffer (
	our_jid    TEXT   NOT NULL,
	chat_jid   TEXT   NOT NULL,
	root_id    TEXT   NOT NULL,
	message_id TEXT   NOT NULL,
	stanza     bytea  NOT NULL,
	timestamp  BIGINT NOT NULL,

	PRIMARY KEY (our_jid, chat_jid, root_id, message_id),
	FOREIGN KEY (our_jid) REFERENCES whatsmeow_device(jid) ON DELETE CASCADE ON UPDATE CASCADE
);

CREATE INDEX whatsmeow_bot_orphan_buffer_timestamp_idx ON whatsmeow_bot_orphan_buffer (our_jid, timestamp);
