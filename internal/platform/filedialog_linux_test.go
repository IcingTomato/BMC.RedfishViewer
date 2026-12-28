//go:build linux

package platform

import (
	"reflect"
	"testing"
)

func TestFormatFilterPatterns(t *testing.T) {
	got := formatFilterPatterns([]string{".txt", "csv", "*.pem", "  "})
	want := []string{"*.txt", "*.csv", "*.pem"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("formatFilterPatterns mismatch: got %v, want %v", got, want)
	}
	if res := formatFilterPatterns(nil); res != nil {
		t.Fatalf("expected nil for empty input, got %v", res)
	}
}

func TestParsePortalFileURI(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"file:///home/user/my%20creds.csv\n", "/home/user/my creds.csv"},
		{"/tmp/ca.pem\n", "/tmp/ca.pem"},
		{"  ", ""},
	}
	for _, tc := range cases {
		if got := parsePortalFileURI(tc.in); got != tc.want {
			t.Fatalf("parsePortalFileURI(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestEnsureExt(t *testing.T) {
	if got := ensureExt("/tmp/out", ".json"); got != "/tmp/out.json" {
		t.Fatalf("got %q, want /tmp/out.json", got)
	}
	if got := ensureExt("/tmp/out.JSON", ".json"); got != "/tmp/out.JSON" {
		t.Fatalf("got %q, want /tmp/out.JSON", got)
	}
	if got := ensureExt("", ".json"); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}
