package store

import "testing"

func TestParseVersion(t *testing.T) {
	got, err := ParseVersion("2.3000.1024")
	if err != nil {
		t.Fatalf("ParseVersion returned error: %v", err)
	}
	want := WAVersionContainer{2, 3000, 1024}
	if got != want {
		t.Fatalf("ParseVersion = %v, want %v", got, want)
	}
}

func TestParseVersionRejectsOutOfRangeParts(t *testing.T) {
	for _, version := range []string{"-1.2.3", "1.-2.3", "1.2.-3", "4294967296.0.0", "0.4294967296.0", "0.0.4294967296"} {
		got, err := ParseVersion(version)
		if err == nil {
			t.Errorf("ParseVersion(%q) = %v, want error", version, got)
		}
	}
}
