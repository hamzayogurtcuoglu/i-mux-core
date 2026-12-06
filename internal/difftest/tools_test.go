//go:build difftest

package difftest

import (
	"os"
	"testing"
)

// TestRemoveTools (C12.12): the folder the scripts' programs were built in is removed when the
// test binary ends.
func TestRemoveTools(t *testing.T) {
	saved := toolsDir
	t.Cleanup(func() { toolsDir = saved })
	dir, err := os.MkdirTemp("", "imux-dt-tools-test-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+string(os.PathSeparator)+"faketui", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	toolsDir = dir
	removeTools()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the tools' folder stayed: %v", err)
	}
	removeTools() // nothing built: nothing happens
}
