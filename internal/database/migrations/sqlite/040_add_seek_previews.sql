-- +goose Up
CREATE TABLE tater_seek_previews (
    media_path TEXT PRIMARY KEY,
    source_size BIGINT NOT NULL,
    source_modified_ns BIGINT NOT NULL,
    source_fingerprint TEXT NOT NULL,
    archive_size BIGINT NOT NULL,
    archive_modified_ns BIGINT NOT NULL
);
CREATE INDEX idx_tater_seek_preview_identity ON tater_seek_previews
    (source_fingerprint, archive_size, archive_modified_ns);

-- +goose Down
DROP TABLE tater_seek_previews;
