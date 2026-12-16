package transport

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The prepared requests this suite and the Java one write for each other, in testdata/cross/prepared-<language>-
// <kind>.json: the same three requests in both languages, so the JSON each writes is the JSON the other reads, byte
// for byte. Regenerate the Go files deliberately: go test ./transport -run PreparedCross -update (Java:
// -Dprepared.regenerate=true writes the Java ones).
var update = flag.Bool("update", false, "rewrite the prepared-go-*.json fixtures from ToJSON")

func crossRequests(t *testing.T) map[string]*PreparedRequest {
	t.Helper()
	return map[string]*PreparedRequest{
		"submit":         rPreparedSubmit(t),
		"status":         rPreparedStatus(t),
		"status-history": rPreparedHistory(t),
	}
}

func crossPath(language, kind string) string {
	return filepath.Join("..", "..", "testdata", "cross", "prepared-"+language+"-"+kind+".json")
}

func readCross(t *testing.T, language, kind string) string {
	t.Helper()
	content, err := os.ReadFile(crossPath(language, kind))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimRight(string(content), "\r\n")
}

func TestPreparedCross_theGoFilesAreWhatToJSONWrites(t *testing.T) {
	for kind, request := range crossRequests(t) {
		if *update {
			if err := os.WriteFile(crossPath("go", kind), []byte(request.ToJSON()+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := readCross(t, "go", kind); got != request.ToJSON() {
			t.Errorf("prepared-go-%s.json is stale: rerun with -update\n file: %s\n wrote: %s", kind, got, request.ToJSON())
		}
	}
}

func TestPreparedCross_whatJavaWroteIsReadBackAndIsWhatGoWrites(t *testing.T) {
	for kind, request := range crossRequests(t) {
		text := readCross(t, "java", kind)
		restored, err := PreparedRequestFromJSON(text)
		if err != nil {
			t.Fatalf("prepared-java-%s.json: %v", kind, err)
		}
		if !restored.Equal(request) {
			t.Errorf("prepared-java-%s.json restores to %v, want %v", kind, restored, request)
		}
		if text != request.ToJSON() {
			t.Errorf("prepared-java-%s.json differs from what Go writes:\n java: %s\n go:   %s", kind, text, request.ToJSON())
		}
	}
}
