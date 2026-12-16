package model

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestIso4217_theEmbeddedListIsTheJdksListInTestdata(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "iso4217", "codes.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Fields(string(data))
	got := make([]string, 0, len(iso4217))
	for code := range iso4217 {
		got = append(got, code)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("the embedded list has %d codes, testdata/iso4217/codes.txt has %d; regenerate one from the other",
			len(got), len(want))
	}
}
