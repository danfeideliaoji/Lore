package coordinator

import (
	"encoding/hex"
	"testing"
)

func TestCryptoIDGeneratorProducesSchemaCompatibleTaskID(t *testing.T) {
	id, err := (CryptoIDGenerator{}).New()
	if err != nil {
		t.Fatalf("New() error = %v, want nil", err)
	}
	if len(id) != 26 {
		t.Fatalf("task ID length = %d, want 26 for tasks.task_id", len(id))
	}
	if _, err := hex.DecodeString(id); err != nil {
		t.Fatalf("task ID %q is not lowercase hexadecimal: %v", id, err)
	}
}
