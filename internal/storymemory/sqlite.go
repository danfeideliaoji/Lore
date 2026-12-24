package storymemory

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const dbName = "story.db"

//go:embed 001_story.sql
var schemaV1 string

func Open(root string) (*Store, error) {
	return openStore(root, false)
}

func openStore(root string, readOnly bool) (*Store, error) {
	if !validText(root, 4096) {
		return nil, fmt.Errorf("invalid story root")
	}
	if !readOnly {
		if err := os.MkdirAll(root, 0700); err != nil {
			return nil, err
		}
	}
	lockPath := filepath.Join(root, ".writer.lock")
	path, err := filepath.Abs(filepath.Join(root, dbName))
	if err != nil {
		return nil, err
	}
	for _, name := range []string{lockPath, path} {
		info, err := os.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("invalid story file: %s", name)
		}
	}
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockFile(lock); err != nil {
		lock.Close()
		return nil, fmt.Errorf("story library already in use: %w", err)
	}
	s := &Store{lock: lock, commit: (*sql.Tx).Commit}
	ok := false
	defer func() {
		if !ok {
			s.Close()
		}
	}()
	// Restrict permissions before SQLite opens a newly created database.
	if !readOnly {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
		if err != nil {
			return nil, err
		}
		if err = f.Close(); err != nil {
			return nil, err
		}
	}
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path}
	if readOnly {
		u.RawQuery = "mode=ro"
	} else {
		u.RawQuery = "mode=rw&_pragma=synchronous(FULL)"
	}
	s.db, err = sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	s.db.SetMaxOpenConns(1)
	if err = checkSchema(s.db, readOnly); err != nil {
		return nil, err
	}
	_, s.hash, err = scanEvents(context.Background(), s.db, func(r record) error {
		next, tree, err := s.advance(r.Event)
		if err != nil {
			return fmt.Errorf("invalid event %d: %w", r.Sequence, err)
		}
		s.snapshot, s.tree = next, tree
		return nil
	})
	if err != nil {
		return nil, err
	}
	ok = true
	return s, nil
}

func checkSchema(db *sql.DB, readOnly bool) error {
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version == 1 {
		return nil
	}
	if version != 0 || readOnly {
		return fmt.Errorf("unsupported story schema %d", version)
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if err = tx.QueryRow("SELECT count(*) FROM sqlite_schema").Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return errors.New("unrecognized story database")
	}
	if _, err = tx.Exec(schemaV1); err != nil {
		return err
	}
	return tx.Commit()
}

// Recovery and portable export share the same ordered, verified row stream.
func scanEvents(ctx context.Context, db *sql.DB, visit func(record) error) (uint64, string, error) {
	var revision, seq uint64
	var head, previous string
	if err := db.QueryRowContext(ctx, "SELECT revision,hash FROM story_head WHERE id=1").Scan(&revision, &head); err != nil {
		return 0, "", err
	}
	rows, err := db.QueryContext(ctx, "SELECT sequence,kind,record FROM story_events ORDER BY sequence")
	if err != nil {
		return 0, "", err
	}
	defer rows.Close()
	for rows.Next() {
		var id uint64
		var kind string
		var data []byte
		if err := rows.Scan(&id, &kind, &data); err != nil {
			return 0, "", err
		}
		var r record
		if id != seq+1 || len(data) > MaxRecordBytes || decodeStrict(data, &r) != nil || r.Version != 1 || r.Sequence != id || r.Event.Kind != kind || r.Previous != previous || r.Hash != digest(r.signedRecord) {
			return 0, "", fmt.Errorf("story integrity mismatch at event %d", id)
		}
		if err := visit(r); err != nil {
			return 0, "", err
		}
		previous, seq = r.Hash, id
	}
	if err := rows.Err(); err != nil {
		return 0, "", err
	}
	if revision != seq || head != previous {
		return 0, "", errors.New("story head mismatch")
	}
	return seq, previous, nil
}

func (s *Store) insert(ctx context.Context, r record, data []byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "UPDATE story_head SET revision=?, hash=? WHERE id=1 AND revision=? AND hash=?", r.Sequence, r.Hash, r.Sequence-1, r.Previous)
	if err != nil {
		return writeError(err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO story_events(sequence,kind,record) VALUES(?,?,?)", r.Sequence, r.Event.Kind, data); err != nil {
		return writeError(err)
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = s.commit(tx); err != nil {
		s.poisoned = true
		return fmt.Errorf("%w: %v", ErrCommitUnknown, err)
	}
	return nil
}

func writeError(err error) error {
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_FULL {
		return ErrFull
	}
	return err
}
