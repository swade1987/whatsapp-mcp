package storetest

import (
	"os"
	"testing"
)

// TestExportFixture writes the fixture to the directory WAMCP_FIXTURE_OUT names, which must not hold one
// already, so the real binary can be run against invented chats (`serve --container-dir`). The verify
// skill in .claude/skills/verify uses it. Without the variable it does nothing.
func TestExportFixture(t *testing.T) {
	out := os.Getenv("WAMCP_FIXTURE_OUT")
	if out == "" {
		t.Skip("WAMCP_FIXTURE_OUT is not set")
	}
	if err := os.CopyFS(out, os.DirFS(Build(t))); err != nil {
		t.Fatal(err)
	}
}
