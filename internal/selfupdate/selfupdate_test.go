package selfupdate

import "testing"

func TestNewer(t *testing.T) {
	tests := []struct {
		release, current string
		want             bool
	}{
		{"v0.2.0", "v0.1.0", true},
		{"v0.1.1", "v0.1.0", true},
		{"v1.0.0", "v0.9.9", true},
		{"v0.10.0", "v0.9.0", true}, // by number, not by text
		{"v0.1.0", "v0.1.0", false},
		{"v0.1.0", "v0.2.0", false},
		{"v0.1.0", "v0.1.0-3-gabc1234", false}, // a build after the release is ahead of it
		{"v0.2.0", "v0.1.0-3-gabc1234-dirty", true},
		{"v0.1.0", "dev", true},     // a build that is no release is older than any
		{"v0.1.0", "e885335", true}, // git describe without tags: a bare commit
		{"latest", "v0.1.0", false}, // a release that is no version is never newer
	}
	for _, tt := range tests {
		if got := Newer(tt.release, tt.current); got != tt.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", tt.release, tt.current, got, tt.want)
		}
	}
}

func TestChecksum(t *testing.T) {
	const a = "4a8ba8a5d5bd6cae9a8e3f4a4f87c79b0a1a1ad0a1b2c3d4e5f60718293a4b5c"
	const b = "0000000000000000000000000000000000000000000000000000000000000000"
	sums := []byte(a + "  armcade-linux-aarch64\n" + b + " *armcade-linux-x86_64\n")
	for name, want := range map[string]string{"armcade-linux-aarch64": a, "armcade-linux-x86_64": b, "armcade-linux": ""} {
		if got, ok := Checksum(sums, name); got != want || ok != (want != "") {
			t.Errorf("%s: got %q, %v, want %q", name, got, ok, want)
		}
	}
}
