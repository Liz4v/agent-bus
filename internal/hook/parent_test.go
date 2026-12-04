package hook

import (
	"os"
	"testing"
)

// TestParentPIDOfSelf checks the platform's default ParentOf on the real
// process table. On macOS a /proc-only implementation failed here, and the
// Stop hook silently found no shim.
func TestParentPIDOfSelf(t *testing.T) {
	got, err := DefaultEnv().ParentOf(os.Getpid())
	if err != nil {
		t.Fatalf("ParentOf(self): %v", err)
	}
	if got != os.Getppid() {
		t.Fatalf("ParentOf(self) = %d, want %d", got, os.Getppid())
	}
}
