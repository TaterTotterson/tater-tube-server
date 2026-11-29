package database

import (
	"context"
	"database/sql"
)

type TaterSeekPreview struct {
	SourceSize        int64
	SourceModifiedNS  int64
	SourceFingerprint string
	ArchiveSize       int64
	ArchiveModifiedNS int64
}

func (r *Repository) GetTaterSeekPreview(ctx context.Context, mediaPath string) (TaterSeekPreview, bool, error) {
	var record TaterSeekPreview
	err := r.db.QueryRowContext(ctx, `
		SELECT source_size, source_modified_ns, source_fingerprint, archive_size, archive_modified_ns
		FROM tater_seek_previews WHERE media_path = ?`, mediaPath).Scan(
		&record.SourceSize, &record.SourceModifiedNS, &record.SourceFingerprint, &record.ArchiveSize, &record.ArchiveModifiedNS,
	)
	if err == sql.ErrNoRows {
		return record, false, nil
	}
	return record, err == nil, err
}

func (r *Repository) SaveTaterSeekPreview(ctx context.Context, mediaPath string, record TaterSeekPreview) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO tater_seek_previews (media_path, source_size, source_modified_ns, source_fingerprint, archive_size, archive_modified_ns)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (media_path) DO UPDATE SET source_size = excluded.source_size,
			source_modified_ns = excluded.source_modified_ns, source_fingerprint = excluded.source_fingerprint,
			archive_size = excluded.archive_size, archive_modified_ns = excluded.archive_modified_ns`,
		mediaPath, record.SourceSize, record.SourceModifiedNS, record.SourceFingerprint, record.ArchiveSize, record.ArchiveModifiedNS,
	)
	return err
}

func (r *Repository) HasTaterSeekPreviewIdentity(ctx context.Context, fingerprint string, size, modifiedNS int64) (bool, error) {
	var found int
	err := r.db.QueryRowContext(ctx, `
		SELECT 1 FROM tater_seek_previews
		WHERE source_fingerprint = ? AND archive_size = ? AND archive_modified_ns = ? LIMIT 1`,
		fingerprint, size, modifiedNS,
	).Scan(&found)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}
