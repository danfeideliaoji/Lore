package project

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Read history independently of Store so a successful Save cannot hide lost backups.
func savedHistory(t *testing.T, dir string) map[string]bool {
	t.Helper()
	seen := map[string]bool{}
	add := func(data []byte) {
		var d diskDocument
		if err := json.Unmarshal(data, &d); err != nil {
			t.Fatal(err)
		}
		seen[d.Outline] = true
	}
	files, _ := filepath.Glob(filepath.Join(dir, "backups", "*.json"))
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		add(data)
	}
	archives, _ := filepath.Glob(filepath.Join(dir, "backup-archives", "*.zip"))
	for _, file := range archives {
		z, err := zip.OpenReader(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range z.File {
			r, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(r)
			r.Close()
			if err != nil {
				t.Fatal(err)
			}
			add(data)
		}
		z.Close()
	}
	return seen
}

func fullBackups(t *testing.T) (*Store, Document, string) {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	d, err := s.Create(context.Background(), testID, "归档恢复")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 32; i++ {
		f := d.Fields
		f.Outline = fmt.Sprintf("稿件%d", i)
		d, err = s.Save(context.Background(), d.ID, d.Revision, f)
		if err != nil {
			t.Fatal(err)
		}
	}
	dir, _ := s.Dir(d.ID)
	return s, d, dir
}

func TestProjectArchiveUnknownPublicationRecovers(t *testing.T) {
	for _, published := range []bool{false, true} {
		t.Run(fmt.Sprint(published), func(t *testing.T) {
			s, d, dir := fullBackups(t)
			s.replace = func(from, to string) error {
				if !strings.HasSuffix(to, ".zip") {
					return replaceFile(from, to)
				}
				if published {
					if err := replaceFile(from, to); err != nil {
						return err
					}
				}
				return io.ErrUnexpectedEOF
			}
			f := d.Fields
			f.Outline = "归档后的稿件"
			if _, err := s.Save(context.Background(), d.ID, d.Revision, f); !errors.Is(err, ErrUnknown) {
				t.Fatalf("not unknown: %v", err)
			}
			if err := s.CheckWritable(context.Background()); !errors.Is(err, ErrUnknown) {
				t.Fatal("writer not frozen", err)
			}
			got, err := s.Get(context.Background(), d.ID)
			if err != nil || got.Revision != d.Revision {
				t.Fatal("failed archive changed current document", err)
			}
			s.Close()
			reopened, err := Open(filepath.Dir(dir))
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			if _, err = reopened.Save(context.Background(), d.ID, d.Revision, f); err != nil {
				t.Fatal("retry", err)
			}
			history := savedHistory(t, dir)
			if !history[""] {
				t.Fatal("initial version lost")
			}
			for i := 1; i <= 32; i++ {
				if !history[fmt.Sprintf("稿件%d", i)] {
					t.Fatalf("lost revision %d", i)
				}
			}
		})
	}
}

func TestProjectArchiveRejectsCorruptionAndCapacityWithoutCleanup(t *testing.T) {
	for _, mode := range []string{"snapshot", "archive", "capacity", "foreign_file"} {
		t.Run(mode, func(t *testing.T) {
			s, d, dir := fullBackups(t)
			names, err := backupFiles(filepath.Join(dir, "backups"), ".json", 32)
			if err != nil {
				t.Fatal(err)
			}
			archives := filepath.Join(dir, "backup-archives")
			if err = os.MkdirAll(archives, 0700); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "snapshot":
				err = os.WriteFile(filepath.Join(dir, "backups", names[0]), []byte("corrupt"), 0600)
			case "archive":
				err = os.WriteFile(filepath.Join(archives, hash([]byte(strings.Join(names, "\n")))+".zip"), []byte("corrupt"), 0600)
			case "capacity":
				var file *os.File
				file, err = os.Create(filepath.Join(archives, strings.Repeat("0", 64)+".zip"))
				if err == nil {
					err = file.Truncate(maxBackupArchiveBytes)
					file.Close()
				}
			case "foreign_file":
				err = os.WriteFile(filepath.Join(dir, "backups", "notes.txt"), []byte("do not remove"), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			f := d.Fields
			f.Outline = "不能覆盖"
			if _, err = s.Save(context.Background(), d.ID, d.Revision, f); err == nil {
				t.Fatal("accepted unsafe archive")
			}
			files, err := os.ReadDir(filepath.Join(dir, "backups"))
			if err != nil {
				t.Fatal(err)
			}
			want := 32
			if mode == "foreign_file" {
				want++
			}
			if len(files) != want {
				t.Fatal("cleaned unverified backups")
			}
			got, err := s.Get(context.Background(), d.ID)
			if err != nil || got.Revision != d.Revision {
				t.Fatal("current document changed", err)
			}
		})
	}
}

func TestProjectRecoversUnpublishedBackupTemps(t *testing.T) {
	for _, subdir := range []string{"backups", "backup-archives"} {
		t.Run(subdir, func(t *testing.T) {
			s, d, dir := fullBackups(t)
			target := filepath.Join(dir, subdir)
			if err := os.MkdirAll(target, 0700); err != nil {
				t.Fatal(err)
			}
			file, err := os.CreateTemp(target, ".save-")
			if err != nil {
				t.Fatal(err)
			}
			name := file.Name()
			if _, err = file.Write([]byte("crash during publication")); err != nil {
				t.Fatal(err)
			}
			file.Close()
			s.Close()
			reopened, err := Open(filepath.Dir(dir))
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			f := d.Fields
			f.Outline = "崩溃后继续编辑"
			if _, err = reopened.Save(context.Background(), d.ID, d.Revision, f); err != nil {
				t.Fatal("unpublished temp blocked recovery", err)
			}
			if _, err = os.Lstat(name); !os.IsNotExist(err) {
				t.Fatal("stale temp was not cleaned", err)
			}
			history := savedHistory(t, dir)
			if !history[""] || !history["稿件32"] {
				t.Fatal("confirmed history lost")
			}
		})
	}
}

func TestProjectSavesPastBackupLimitWithoutLosingHistory(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	d, err := s.Create(ctx, testID, "持续编辑")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 80; i++ {
		fields := d.Fields
		fields.Outline = fmt.Sprintf("稿件%d", i)
		d, err = s.Save(ctx, d.ID, d.Revision, fields)
		if err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
	}
	dir, _ := s.Dir(testID)
	history := savedHistory(t, dir)
	if !history[""] {
		t.Fatal("initial document lost")
	}
	for i := 1; i < 80; i++ {
		if !history[fmt.Sprintf("稿件%d", i)] {
			t.Fatalf("revision %d lost", i)
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "backups", "*.json"))
	if len(files) > 32 {
		t.Fatalf("unbounded hot backups: %d", len(files))
	}
	s.Close()
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, testID)
	if err != nil || got.Outline != "稿件80" {
		t.Fatalf("recovery: %v %#v", err, got)
	}
}
