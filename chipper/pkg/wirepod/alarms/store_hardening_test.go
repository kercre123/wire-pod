package alarms

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFailedFireWriteKeepsAlarmRetryable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "store")
	s, e := OpenStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	if e = s.MarkFired("old", now.Add(-time.Hour), now); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(dir, dir+"-saved"); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(dir, []byte("block directory"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = s.MarkFired("new", now.Add(100*time.Hour), now.Add(100*time.Hour)); e == nil {
		t.Fatal("expected failure")
	}
	if s.Fired("new") || !s.Fired("old") {
		t.Fatal("failed write changed in-memory records")
	}
	if e = os.Remove(dir); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(dir+"-saved", dir); e != nil {
		t.Fatal(e)
	}
	if e = s.MarkFired("new", now, now); e != nil || !s.Fired("new") {
		t.Fatalf("retry failed: %v", e)
	}
}
