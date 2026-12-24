package fulfillment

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

	"task-platform/internal/domain"

	mysqlDriver "github.com/go-sql-driver/mysql"
)

const testMySQLDSNEnvironment = "TASK_PLATFORM_TEST_MYSQL_DSN"

type storedFulfillment struct {
	OrderID        string
	FulfillmentRef string
	TaskID         string
	FencingToken   domain.FencingToken
}

func integrationStore(t *testing.T) *MySQLStore {
	t.Helper()
	dsn := os.Getenv(testMySQLDSNEnvironment)
	if dsn == "" {
		t.Skipf("set %s to run MySQL integration tests", testMySQLDSNEnvironment)
	}
	configuration, err := mysqlDriver.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("parse %s: %v", testMySQLDSNEnvironment, err)
	}
	if !configuration.ParseTime || configuration.Loc != time.UTC {
		t.Fatalf("%s must set parseTime=true&loc=UTC", testMySQLDSNEnvironment)
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("open test MySQL database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping test MySQL database: %v", err)
	}
	for _, name := range []string{"000001_create_tasks.up.sql", "000002_create_order_fulfillments.up.sql"} {
		if err := applyMigration(ctx, db, name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, "TRUNCATE TABLE order_fulfillments"); err != nil {
		t.Fatalf("truncate fulfillments: %v", err)
	}
	store, err := NewMySQLStore(db)
	if err != nil {
		t.Fatalf("NewMySQLStore() error = %v", err)
	}
	return store
}

func applyMigration(ctx context.Context, db *sql.DB, name string) error {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		return errors.New("locate fulfillment migration")
	}
	path := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", "..", "migrations", name))
	migration, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if _, err := db.ExecContext(ctx, string(migration)); err != nil {
		var mysqlError *mysqlDriver.MySQLError
		if errors.As(err, &mysqlError) && mysqlError.Number == 1050 {
			return nil
		}
		return fmt.Errorf("execute %s: %w", path, err)
	}
	return nil
}

func readFulfillment(t *testing.T, store *MySQLStore, orderID string) storedFulfillment {
	t.Helper()
	var got storedFulfillment
	if err := store.db.QueryRowContext(t.Context(), `
SELECT order_id, fulfillment_ref, task_id, fencing_token
FROM order_fulfillments
WHERE order_id = ?`, orderID).Scan(&got.OrderID, &got.FulfillmentRef, &got.TaskID, &got.FencingToken); err != nil {
		t.Fatalf("read fulfillment: %v", err)
	}
	return got
}
