package run

import (
	"slices"
	"testing"
)

func TestEnviron(t *testing.T) {
	got := Environ(
		[]string{"PATH=/bin", "GH_TOKEN=inherited", "GITHUB_TOKEN=x", "HOME=/h"},
		[]string{"GH_TOKEN=mine", "GITHUB_TOKEN="},
	)
	want := []string{"PATH=/bin", "HOME=/h", "GH_TOKEN=mine"}
	if !slices.Equal(got, want) {
		t.Fatalf("Environ = %v, want %v", got, want)
	}
}
