package logx

import (
	"os"
	"strings"
	"testing"
)

func TestPrintfAppendsOneLine(t *testing.T) {
	root := t.TempDir()
	Open(root, "ai-ws")
	defer Close()
	Printf("run: %s", "task td-1")
	Printf("multi\nline")

	data, err := os.ReadFile(Path(root))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "ai-ws[") || !strings.HasSuffix(lines[0], "run: task td-1") || !strings.HasSuffix(lines[1], "multi ⏎ line") {
		t.Fatalf("log = %q", data)
	}
}

func TestPrintfWithoutOpenDoesNothing(t *testing.T) {
	Close()
	Printf("dropped") // must not panic or write anywhere
}

func TestOpenTrimsToNewerHalf(t *testing.T) {
	root := t.TempDir()
	defer func(n int64) { MaxSize = n }(MaxSize)
	MaxSize = 100
	var b strings.Builder
	for i := range 20 {
		b.WriteString(strings.Repeat("x", 9) + string(rune('a'+i)) + "\n")
	}
	if err := os.WriteFile(Path(root), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	Open(root, "ai-ws")
	defer Close()

	data, _ := os.ReadFile(Path(root))
	if int64(len(data)) > MaxSize/2 || !strings.HasSuffix(string(data), "xxxxxxxxxt\n") || !strings.HasPrefix(string(data), "xxxxxxxxx") {
		t.Fatalf("trimmed log = %q", data)
	}
}
