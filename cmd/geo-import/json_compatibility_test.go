package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type legacyGeoCustom struct{}

func (legacyGeoCustom) MarshalJSON() ([]byte, error) { return []byte(`{"z":"<raw>&","a":null}`), nil }

func TestGeoRecordsPreserveLegacyBytesAndPaths(t *testing.T) {
	t.Parallel()
	records := []record{
		{Key: "nil", Data: nil},
		{Key: "values", Data: map[string]any{"z": map[string]any{"b": 2, "a": 1}, "nil": []any(nil), "empty": []any{}, "text": "<tag>& café \u2028\u2029", "invalid": string([]byte{0xff}), "large": int64(9007199254740993), "number": json.Number("1.234567890123456789e+20"), "custom": legacyGeoCustom{}, "raw": json.RawMessage(`{"b":2,"a":1}`)}},
	}
	dir := t.TempDir()
	if err := writeRecords(dir, records); err != nil {
		t.Fatal(err)
	}
	for _, r := range records {
		want, err := json.MarshalIndent(r.Data, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, '\n')
		got, err := os.ReadFile(filepath.Join(dir, "$records", r.Key+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) || sha256.Sum256(got) != sha256.Sum256(want) {
			t.Fatalf("legacy bytes/hash changed for %s: got %s want %s", r.Key, got, want)
		}
	}
}
