package main

import (
	"testing"

	pkglogging "github.com/mrpoundsign/TownCrier/pkg/logging"
)

func TestParseLogCWDFlagEarly(t *testing.T) {
	if pkglogging.ParseLogCWDFlag([]string{"hearsay"}) {
		t.Error("expected false when -log-cwd is absent")
	}
	if !pkglogging.ParseLogCWDFlag([]string{"hearsay", "-log-cwd"}) {
		t.Error("expected true for -log-cwd")
	}
	if !pkglogging.ParseLogCWDFlag([]string{"hearsay", "--log-cwd"}) {
		t.Error("expected true for --log-cwd")
	}
	if pkglogging.ParseLogCWDFlag([]string{"hearsay", "-log-cwd=false"}) {
		t.Error("expected false for -log-cwd=false")
	}
}
