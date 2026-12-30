package server

import (
	"net/http"
	"net/http/httptest"
	"runtime/debug"
	"strings"
	"testing"
)

func TestDescribeVersion(t *testing.T) {
	revision := debug.BuildSetting{Key: "vcs.revision", Value: "a4be4ea0123456789"}
	tests := []struct {
		name     string
		settings []debug.BuildSetting
		want     string
	}{
		{"clean", []debug.BuildSetting{revision, {Key: "vcs.modified", Value: "false"}}, "a4be4ea"},
		{"modified", []debug.BuildSetting{revision, {Key: "vcs.modified", Value: "true"}}, "a4be4ea + uncommitted changes"},
		{"built without git", nil, "unknown version"},
	}
	for _, tt := range tests {
		if got := describeVersion(tt.settings); got != tt.want {
			t.Errorf("%s: describeVersion() = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestPageShowsVersionAndIsNotCached(t *testing.T) {
	srv, st := newTestServer(t)
	srv.version = "abc1234"
	for _, state := range []string{"waiting", "synced"} {
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if !strings.Contains(rec.Body.String(), `<footer class="version">abc1234</footer>`) {
			t.Errorf("%s page does not show the version", state)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s page Cache-Control = %q, want no-cache", state, got)
		}
		recordSamplePoll(t, st)
	}
}
