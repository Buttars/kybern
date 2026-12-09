package watchd

import (
	"os"
	"strings"
	"testing"

	"github.com/Buttars/kybern/internal/logx"
)

func TestWarnfIsLogged(t *testing.T) {
	root := t.TempDir()
	logx.Open(root, "ai-ws")
	t.Cleanup(logx.Close)
	warnf("pruning %s: %v", "/repo", "boom")
	data, err := os.ReadFile(logx.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "pruning /repo: boom") {
		t.Fatalf("log = %q, want the warning", data)
	}
}
