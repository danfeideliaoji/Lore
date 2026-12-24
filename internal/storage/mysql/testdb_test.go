package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
)

const testMySQLDSNEnv = "TASK_PLATFORM_TEST_MYSQL_DSN"

func integrationRepository(t *testing.T) *Repository {
	return integrationRepositoryWithLimits(t, Limits{
		MaxPayloadBytes: 1 << 20,
		MaxResultBytes:  1 << 20,
		MaxErrorBytes:   1 << 20,
	})
}

func integrationRepositoryWithLimits(t *testing.T, limits Limits) *Repository {
	t.Helper()

	dsn := os.Getenv(testMySQLDSNEnv)
	if dsn == "" {
		t.Skipf("set %s to run MySQL integration tests", testMySQLDSNEnv)
	}
	config, err := mysqlDriver.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("parse %s: %v", testMySQLDSNEnv, err)
	}
	if !config.ParseTime {
		t.Fatalf("%s must set parseTime=true", testMySQLDSNEnv)
	}
	if config.Loc != time.UTC {
		t.Fatalf("%s must set loc=UTC", testMySQLDSNEnv)
	}

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("open test MySQL database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping test MySQL database: %v", err)
	}
	for _, migration := range []string{"000001_create_tasks.up.sql", "000003_add_task_trace_context.up.sql", "000004_create_task_attempts.up.sql"} {
		if err := applyTestMigration(ctx, db, migration); err != nil {
			t.Fatalf("apply test migration %s: %v", migration, err)
		}
	}
	if _, err := db.ExecContext(ctx, "TRUNCATE TABLE tasks"); err != nil {
		t.Fatalf("truncate tasks: %v", err)
	}
	if _, err := db.ExecContext(ctx, "TRUNCATE TABLE task_attempts"); err != nil {
		t.Fatalf("truncate task attempts: %v", err)
	}
	repository, err := NewRepository(db, limits)
	if err != nil {
		t.Fatalf("create test repository: %v", err)
	}
	return repository
}

func applyTestMigration(ctx context.Context, db *sql.DB, name string) error {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		return errors.New("locate test migration")
	}
	migrationPath := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", "..", "migrations", name))
	migration, err := os.ReadFile(migrationPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", migrationPath, err)
	}
	if _, err := db.ExecContext(ctx, string(migration)); err != nil {
		var mysqlError *mysqlDriver.MySQLError
		if errors.As(err, &mysqlError) && (mysqlError.Number == 1050 || mysqlError.Number == 1060) {
			return nil
		}
		return fmt.Errorf("execute %s: %w", migrationPath, err)
	}
	return nil
}
