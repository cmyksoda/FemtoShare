package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log"

	"github.com/cmyksoda/femtoshare/femtoshare"
	"github.com/cmyksoda/femtoshare/store"
	"github.com/cmyksoda/femtoshare/store/sqlite/file"
)

func (s Store) GetEntriesMetadata() ([]femtoshare.UploadMetadata, error) {
	rows, err := s.db.Query(`
	SELECT
		entries.id AS id,
		entries.filename AS filename,
		entries.note AS note,
		entries.content_type AS content_type,
		entries.upload_time AS upload_time,
		entries.expiration_time AS expiration_time,
		sizes.file_size AS file_size
	FROM
		entries
	INNER JOIN
		(
			SELECT
				id,
				SUM(LENGTH(chunk)) AS file_size
			FROM
				entries_data
			GROUP BY
				id
		) sizes ON entries.id = sizes.id`)
	if err != nil {
		return []femtoshare.UploadMetadata{}, err
	}

	ee := []femtoshare.UploadMetadata{}
	for rows.Next() {
		var id string
		var filename string
		var note *string
		var contentType string
		var uploadTimeRaw string
		var expirationTimeRaw string
		var fileSizeRaw uint64
		if err = rows.Scan(&id, &filename, &note, &contentType, &uploadTimeRaw, &expirationTimeRaw, &fileSizeRaw); err != nil {
			return []femtoshare.UploadMetadata{}, err
		}
		entryID, err := femtoshare.EntryIDFromString(id)
		if err != nil {
			return []femtoshare.UploadMetadata{}, fmt.Errorf("failed to parse entry ID from database: %w", err)
		}

		ut, err := parseDatetime(uploadTimeRaw)
		if err != nil {
			return []femtoshare.UploadMetadata{}, err
		}

		et, err := parseDatetime(expirationTimeRaw)
		if err != nil {
			return []femtoshare.UploadMetadata{}, err
		}
		expiration, err := femtoshare.NewExpirationTime(et)
		if err != nil {
			return []femtoshare.UploadMetadata{}, fmt.Errorf("failed to parse expiration time from database: %w", err)
		}

		fileSize, err := femtoshare.FileSizeFromUint64(fileSizeRaw)
		if err != nil {
			return []femtoshare.UploadMetadata{}, err
		}

		ee = append(ee, femtoshare.UploadMetadata{
			ID:          entryID,
			Filename:    femtoshare.Filename(filename),
			Note:        femtoshare.FileNote{Value: note},
			ContentType: femtoshare.ContentType(contentType),
			Uploaded:    ut,
			Expires:     expiration,
			Size:        fileSize,
		})
	}

	return ee, nil
}

func (s Store) ReadEntryFile(id femtoshare.EntryID) (io.ReadSeeker, error) {
	r, err := file.NewReader(s.db, id)
	if err != nil {
		return nil, err
	}

	return r, nil
}

func (s Store) GetEntryMetadata(id femtoshare.EntryID) (femtoshare.UploadMetadata, error) {
	var filename string
	var note *string
	var contentType string
	var uploadTimeRaw string
	var expirationTimeRaw string
	var downloadPassphraseRaw *string
	var fileSizeRaw uint64
	var guestLinkID *femtoshare.GuestLinkID
	err := s.db.QueryRow(`
	SELECT
		entries.filename AS filename,
		entries.note AS note,
		entries.content_type AS content_type,
		entries.upload_time AS upload_time,
		entries.expiration_time AS expiration_time,
		entries.download_passphrase AS download_passphrase,
		sizes.file_size AS file_size,
		entries.guest_link_id AS guest_link_id
	FROM
		entries
	INNER JOIN
		(
			SELECT
				id,
				SUM(LENGTH(chunk)) AS file_size
			FROM
				entries_data
			GROUP BY
				id
		) sizes ON entries.id = sizes.id
	WHERE
		entries.id = :entry_id`, sql.Named("entry_id", id.String())).Scan(&filename, &note, &contentType, &uploadTimeRaw, &expirationTimeRaw, &downloadPassphraseRaw, &fileSizeRaw, &guestLinkID)
	if err == sql.ErrNoRows {
		return femtoshare.UploadMetadata{}, store.EntryNotFoundError{ID: id}
	} else if err != nil {
		return femtoshare.UploadMetadata{}, err
	}

	var guestLink femtoshare.GuestLink
	if guestLinkID != nil && !guestLinkID.Empty() {
		guestLink, err = s.GetGuestLink(*guestLinkID)
		if err != nil {
			return femtoshare.UploadMetadata{}, err
		}
	}

	ut, err := parseDatetime(uploadTimeRaw)
	if err != nil {
		return femtoshare.UploadMetadata{}, err
	}

	et, err := parseDatetime(expirationTimeRaw)
	if err != nil {
		return femtoshare.UploadMetadata{}, err
	}
	expiration, err := femtoshare.NewExpirationTime(et)
	if err != nil {
		return femtoshare.UploadMetadata{}, fmt.Errorf("failed to parse expiration time from database: %w", err)
	}

	fileSize, err := femtoshare.FileSizeFromUint64(fileSizeRaw)
	if err != nil {
		return femtoshare.UploadMetadata{}, err
	}
	downloadPassphrase, err := parseDownloadPassphrase(downloadPassphraseRaw)
	if err != nil {
		return femtoshare.UploadMetadata{}, err
	}

	return femtoshare.UploadMetadata{
		ID:                 id,
		Filename:           femtoshare.Filename(filename),
		GuestLink:          guestLink,
		Note:               femtoshare.FileNote{Value: note},
		ContentType:        femtoshare.ContentType(contentType),
		Uploaded:           ut,
		Expires:            expiration,
		Size:               fileSize,
		DownloadPassphrase: downloadPassphrase,
	}, nil
}

func (s Store) InsertEntry(reader io.Reader, metadata femtoshare.UploadMetadata) error {
	log.Printf("saving new entry %s", metadata.ID)

	// Note: We deliberately don't use a transaction here, as it bloats memory, so
	// we can end up in a state with orphaned entries data. We clean it up in
	// Purge().
	// See: https://github.com/mtlynch/picoshare/issues/284
	w := file.NewWriter(s.db, metadata.ID, s.chunkSize)
	if _, err := io.Copy(w, reader); err != nil {
		return err
	}

	// Close() flushes the buffer, and it can fail.
	if err := w.Close(); err != nil {
		return err
	}

	_, err := s.db.Exec(`
	INSERT INTO
		entries
	(
		id,
		guest_link_id,
		filename,
		note,
		content_type,
		upload_time,
		expiration_time,
		download_passphrase
	)
	VALUES(:entry_id, NULLIF(:guest_link_id, ''), :filename, :note, :content_type, :upload_time, :expiration_time, :download_passphrase)`,
		sql.Named("entry_id", metadata.ID.String()),
		sql.Named("guest_link_id", metadata.GuestLink.ID),
		sql.Named("filename", metadata.Filename),
		sql.Named("note", metadata.Note.Value),
		sql.Named("content_type", metadata.ContentType),
		sql.Named("upload_time", formatTime(metadata.Uploaded)),
		sql.Named("expiration_time", formatExpirationTime(metadata.Expires)),
		sql.Named("download_passphrase", downloadPassphraseString(metadata.DownloadPassphrase)),
	)
	if err != nil {
		log.Printf("insert into entries table failed, aborting transaction: %v", err)
		return err
	}

	return nil
}

// ReplaceEntryFile swaps an entry's file contents in place, keeping its ID so
// existing share links stay valid.
func (s Store) ReplaceEntryFile(id femtoshare.EntryID, reader io.Reader, contentType femtoshare.ContentType, filename femtoshare.Filename) error {
	log.Printf("replacing file contents of entry %s", id)

	// Stage the new chunks under a throwaway ID so readers never see a
	// half-written file.
	stagingID := femtoshare.NewEntryID()
	w := file.NewWriter(s.db, stagingID, s.chunkSize)
	written, err := io.Copy(w, reader)
	if err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer func() {
		if err := tx.Rollback(); err != nil && err != sql.ErrTxDone {
			log.Printf("failed to rollback replace entry file: %v", err)
		}
	}()

	// The orphan purge can delete staged chunks if it runs mid-write.
	var stagedChunks int64
	if err := tx.QueryRow(`
	SELECT
		COUNT(*)
	FROM
		entries_data
	WHERE
		id = :staging_id`, sql.Named("staging_id", stagingID.String())).Scan(&stagedChunks); err != nil {
		return err
	}
	chunkSize := int64(s.chunkSize)
	if expected := (written + chunkSize - 1) / chunkSize; stagedChunks != expected {
		return fmt.Errorf("staged %d chunks for entry %s but expected %d", stagedChunks, id, expected)
	}

	res, err := tx.Exec(`
	UPDATE entries
	SET
		content_type = :content_type,
		filename = :filename
	WHERE
		id = :entry_id`,
		sql.Named("content_type", contentType),
		sql.Named("filename", filename),
		sql.Named("entry_id", id.String()))
	if err != nil {
		return err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return store.EntryNotFoundError{ID: id}
	}

	if _, err := tx.Exec(`
	DELETE FROM
		entries_data
	WHERE
		id = :entry_id`, sql.Named("entry_id", id.String())); err != nil {
		return err
	}

	if _, err := tx.Exec(`
	UPDATE entries_data
	SET
		id = :entry_id
	WHERE
		id = :staging_id`,
		sql.Named("entry_id", id.String()),
		sql.Named("staging_id", stagingID.String())); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	s.reclaimFreeSpace()

	return nil
}

func parseDownloadPassphrase(raw *string) (femtoshare.DownloadPassphrase, error) {
	if raw == nil {
		return femtoshare.DownloadPassphrase{}, nil
	}
	return femtoshare.NewDownloadPassphrase(*raw)
}

func downloadPassphraseString(passphrase femtoshare.DownloadPassphrase) *string {
	if passphrase.Empty() {
		return nil
	}
	return new(passphrase.String())
}

func (s Store) UpdateEntryMetadata(id femtoshare.EntryID, metadata femtoshare.UploadMetadata) error {
	log.Printf("updating metadata for entry %s", id)

	res, err := s.db.Exec(`
	UPDATE entries
	SET
		filename = :filename,
		expiration_time = :expiration_time,
		note = :note,
		download_passphrase = :download_passphrase
	WHERE
		id = :entry_id`,
		sql.Named("filename", metadata.Filename),
		sql.Named("expiration_time", formatExpirationTime(metadata.Expires)),
		sql.Named("note", metadata.Note.Value),
		sql.Named("download_passphrase", downloadPassphraseString(metadata.DownloadPassphrase)),
		sql.Named("entry_id", id.String()))
	if err != nil {
		return err
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return store.EntryNotFoundError{ID: id}
	}

	return nil
}

func (s Store) DeleteEntry(id femtoshare.EntryID) error {
	log.Printf("deleting entry %v", id)

	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}

	defer func() {
		if err := tx.Rollback(); err != nil && err != sql.ErrTxDone {
			log.Printf("failed to rollback delete entry: %v", err)
		}
	}()

	if _, err := tx.Exec(`
	DELETE FROM
		downloads
	WHERE
		entry_id = :entry_id`, sql.Named("entry_id", id.String())); err != nil {
		log.Printf("delete from downloads table failed, aborting transaction: %v", err)
		return err
	}

	if _, err := tx.Exec(`
	DELETE FROM
		entries_data
	WHERE
		id = :entry_id`, sql.Named("entry_id", id.String())); err != nil {
		log.Printf("delete from entries_data table failed, aborting transaction: %v", err)
		return err
	}

	if _, err := tx.Exec(`
	DELETE FROM
		entries
	WHERE
		id = :entry_id`, sql.Named("entry_id", id.String())); err != nil {
		log.Printf("delete from entries table failed, aborting transaction: %v", err)
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	s.reclaimFreeSpace()

	return nil
}
