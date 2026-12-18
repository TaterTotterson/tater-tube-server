-- +goose Up
CREATE TABLE tater_retro_covers (
    cover_key TEXT PRIMARY KEY,
    generation TEXT NOT NULL,
    version TEXT NOT NULL,
    cached BOOLEAN NOT NULL
);

-- +goose Down
DROP TABLE tater_retro_covers;
