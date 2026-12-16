-- +goose Up
CREATE TABLE tater_game_picks (
    profile_id TEXT PRIMARY KEY,
    core_id TEXT NOT NULL,
    picks_json TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);

-- +goose Down
DROP TABLE tater_game_picks;
