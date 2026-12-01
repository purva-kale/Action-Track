package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func fixedNow() time.Time { return time.Date(2026, 10, 15, 9, 0, 0, 0, time.UTC) }

func TestRunNoArgsPrintsUsageAndExitsZero(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(nil, &out, &errb, fixedNow); code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errb.String())
	}
	if !strings.Contains(out.String(), "Usage:") {
		t.Errorf("output missing usage text: %q", out.String())
	}
}

func TestRunUnknownCommandExitsTwo(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"bogus"}, &out, &errb, fixedNow); code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
}
