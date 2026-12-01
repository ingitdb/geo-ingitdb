package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

type legacyWBOptional struct {
	Zero  int   `json:"zero,omitempty"`
	False bool  `json:"false,omitempty"`
	Nil   []any `json:"nil"`
}
type legacyWBCustom struct{}

func (legacyWBCustom) MarshalJSON() ([]byte, error) { return []byte(`{"z":"<raw>&","a":null}`), nil }

func legacyWBMarshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func TestWBRecordAndCachePreserveLegacyBytes(t *testing.T) {
	t.Parallel()
	fixtures := map[string]any{
		"nil": nil, "nilmap": map[string]any(nil), "empty": map[string]any{},
		"values":      map[string]any{"z": map[string]any{"b": 2, "a": 1}, "nil": []any(nil), "empty": []any{}, "optional": legacyWBOptional{}, "text": "<tag>& café \u2028\u2029", "invalid": string([]byte{0xff}), "large": int64(9007199254740993), "number": json.Number("1.234567890123456789e+20"), "custom": legacyWBCustom{}, "raw": json.RawMessage(`{"b":9007199254740993,"a":"<raw>"}`)},
		"cache":       cacheEntry{URL: "https://example.invalid/a?x=1&y=2", FetchedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Body: json.RawMessage(`[{"page":1,"pages":1},[{"value":9007199254740993}]]`)},
		"unsupported": make(chan int), "invalidraw": json.RawMessage(`{"a":`),
	}
	for name, v := range fixtures {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want, wantErr := legacyWBMarshal(v)
			got, err := marshalRecord(v)
			if !reflect.DeepEqual(err, wantErr) {
				t.Fatalf("legacy error mismatch: got %#v want %#v", err, wantErr)
			}
			if !bytes.Equal(got, want) || sha256.Sum256(got) != sha256.Sum256(want) {
				t.Fatalf("legacy bytes/hash mismatch: got %s want %s", got, want)
			}
		})
	}
}

func legacyWBDecodePage(body []byte) (pageMeta, []observation, error) {
	var parts []json.RawMessage
	if err := json.Unmarshal(body, &parts); err != nil {
		return pageMeta{}, nil, err
	}
	if len(parts) < 2 {
		return pageMeta{}, nil, fmt.Errorf("API returned an error payload: %s", truncate(string(body), 200))
	}
	var meta pageMeta
	if err := json.Unmarshal(parts[0], &meta); err != nil {
		return pageMeta{}, nil, err
	}
	var obs []observation
	if err := json.Unmarshal(parts[1], &obs); err != nil {
		return pageMeta{}, nil, err
	}
	return meta, obs, nil
}

func TestWBPagePreservesLegacyValuesAndErrors(t *testing.T) {
	t.Parallel()
	fixtures := []string{
		`[{"page":1,"pages":2},[{"country":{"id":"IE"},"countryiso3code":"IRL","date":"2025","value":9007199254740993}]]`,
		`[{"PAGE":1,"page":2,"pages":1},[{"VALUE":null,"value":7,"value":null}]]`,
		`[{"lastupdated":"\ud800","unknown":1e999},null]`,
		"[{\"lastupdated\":\"\xff\"},[]]",
		`[null,null]`, `null`, `[]`, `[{}]`, `[{},[{"value":18446744073709551615}]]`, `[{},[{"value":"wrong"}]]`, `[{},[]] trailing`, `[{},`,
	}
	for _, body := range fixtures {
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			wantMeta, wantObs, wantErr := legacyWBDecodePage([]byte(body))
			meta, obs, err := decodePage([]byte(body))
			if !reflect.DeepEqual(err, wantErr) || !reflect.DeepEqual(meta, wantMeta) || !reflect.DeepEqual(obs, wantObs) {
				t.Fatalf("legacy decode mismatch: got %#v %#v %#v want %#v %#v %#v", meta, obs, err, wantMeta, wantObs, wantErr)
			}
		})
	}
}

func TestWBCacheReadsLegacyEnvelopeWithoutDownloading(t *testing.T) {
	t.Parallel()
	const u = "https://example.invalid/population?country=IE&format=json"
	body := []byte(`[{"page":1,"pages":1},[{"countryiso3code":"IRL","value":9007199254740993}]]`)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	entry := cacheEntry{URL: u, FetchedAt: at, Body: body}
	old, err := legacyWBMarshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sum := sha256.Sum256([]byte(u))
	path := filepath.Join(dir, "wb-"+hex.EncodeToString(sum[:8])+".json")
	if err = os.WriteFile(path, old, 0o644); err != nil {
		t.Fatal(err)
	}
	inner := &fakeFetcher{err: fmt.Errorf("must not download fixture")}
	cache := cachedFetcher{dir: dir, inner: inner, log: io.Discard, validate: validatePage}
	got, err := cache.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	var expected cacheEntry
	if err = json.Unmarshal(old, &expected); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Body, expected.Body) || !got.FetchedAt.Equal(at) || len(inner.calls) != 0 {
		t.Fatalf("legacy cache read changed: %#v calls=%v", got, inner.calls)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, old) {
		t.Fatal("cache hit rewrote legacy artifact")
	}
}
