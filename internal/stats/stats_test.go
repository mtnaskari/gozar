package stats

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mtnaskari/gozar/internal/vault"
)

func TestRecordAndSave(t *testing.T) {
	v, _ := vault.New(vault.NewKey())
	dir := t.TempDir()
	r, err := Open(dir, v)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 13, 10, 30, 0, 0, time.UTC)
	r.Record(Event{Time: now, ProxyID: "p", KeyID: "k", Status: 200, Ms: 10})
	r.Record(Event{Time: now, ProxyID: "p", KeyID: "k", Status: 401, Ms: 10})
	r.Record(Event{Time: now.Add(time.Hour), ProxyID: "p", KeyID: "k2", Status: 0, Reason: "connection refused", Ms: 5})
	r.Record(Event{Time: now.Add(time.Hour), ProxyID: "q", Status: 502, Reason: "bad gateway"})

	p := r.Proxy("p", now.Add(time.Hour))
	if p.OK != 1 || p.ClientError != 1 || p.Failure != 1 || len(p.History) != 2 {
		t.Fatalf("proxy stats %+v", p)
	}
	if k := r.Key("k"); k.Count != 2 {
		t.Fatalf("key stats %+v", k)
	}
	fails := r.Failures(func(id string) bool { return id == "p" }, 10)
	if len(fails) != 1 || fails[0].Reason != "connection refused" {
		t.Fatalf("failures %+v", fails)
	}
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, File))
	if bytes.Contains(raw, []byte("connection refused")) {
		t.Fatal("stats are not encrypted")
	}
	r2, err := Open(dir, v)
	if err != nil {
		t.Fatal(err)
	}
	if r2.Key("k").Count != 2 || len(r2.Failures(func(string) bool { return true }, 10)) != 2 {
		t.Fatal("stats were not reloaded")
	}
}

func TestHistoryWindow(t *testing.T) {
	v, _ := vault.New(vault.NewKey())
	r, _ := Open(t.TempDir(), v)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for h := range Hours + 50 {
		r.Record(Event{Time: start.Add(time.Duration(h) * time.Hour), ProxyID: "p", Status: 200})
	}
	end := start.Add((Hours + 49) * time.Hour)
	p := r.Proxy("p", end)
	if len(p.History) != Hours || p.OK != Hours+50 {
		t.Fatalf("history %d, ok %d", len(p.History), p.OK)
	}
	if p2 := r.Proxy("p", end.Add(24*time.Hour)); len(p2.History) != Hours-24 {
		t.Fatalf("old hours not trimmed on read: %d", len(p2.History))
	}
}

func TestFailureCapAndForget(t *testing.T) {
	v, _ := vault.New(vault.NewKey())
	r, _ := Open(t.TempDir(), v)
	for range MaxFailures + 20 {
		r.Record(Event{ProxyID: "p", KeyID: "k", Status: 503})
	}
	if n := len(r.Failures(func(string) bool { return true }, 10000)); n != MaxFailures {
		t.Fatalf("%d failures kept", n)
	}
	r.Forget(func(string) bool { return false }, func(string) bool { return false })
	if r.Key("k").Count != 0 || len(r.Failures(func(string) bool { return true }, 10)) != 0 {
		t.Fatal("forgotten stats remain")
	}
}

func TestClassify(t *testing.T) {
	for status, want := range map[int]Outcome{0: Failure, 200: OK, 302: OK, 404: ClientError, 429: ClientError, 500: Failure, 504: Failure} {
		if got := Classify(status); got != want {
			t.Errorf("Classify(%d) = %v", status, got)
		}
	}
}
