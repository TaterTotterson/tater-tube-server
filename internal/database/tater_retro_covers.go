package database

import "context"

// Only store opaque keys and cache revisions. Paths always come from a current
// library index, never a worker request or a previous library configuration.
type RetroCover struct {
	Generation string
	Version    string
	Cached     bool
}

func (r *Repository) RetroCovers(ctx context.Context) (map[string]RetroCover, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT cover_key, generation, version, cached FROM tater_retro_covers")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make(map[string]RetroCover)
	for rows.Next() {
		var id string
		var c RetroCover
		if err := rows.Scan(&id, &c.Generation, &c.Version, &c.Cached); err != nil {
			return nil, err
		}
		items[id] = c
	}
	return items, rows.Err()
}

func (r *Repository) SaveRetroCover(ctx context.Context, key string, c RetroCover) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO tater_retro_covers (cover_key, generation, version, cached)
		VALUES (?, ?, ?, ?) ON CONFLICT (cover_key) DO UPDATE SET
		generation=excluded.generation, version=excluded.version, cached=excluded.cached`,
		key, c.Generation, c.Version, c.Cached)
	return err
}
