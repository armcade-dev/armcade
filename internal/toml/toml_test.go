package toml

import "testing"

func TestSetReplacesInPlaceAndKeepsEverythingElse(t *testing.T) {
	in := "# melonDS\nPauseLostFocus = true\n\n[Screen]\nUseGL = false\nVSync = true\n\n[Instance0.Joystick]\nA = -1\n"
	f := Parse([]byte(in))
	if got := string(f.Bytes()); got != in {
		t.Fatalf("unchanged bytes differ: %q", got)
	}
	f.Set("Screen", "UseGL", "true")
	f.Set("", "PauseLostFocus", "false")
	f.Set("Instance0.Joystick", "A", "1")
	want := "# melonDS\nPauseLostFocus = false\n\n[Screen]\nUseGL = true\nVSync = true\n\n[Instance0.Joystick]\nA = 1\n"
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSetAddsKeysAndTables(t *testing.T) {
	f := Parse([]byte("[Instance0]\nJoystickID = 2\n"))
	f.Set("Instance0", "EnableCheats", "false")
	f.Set("Instance0.Joystick", "B", "0")
	f.Set("", "LimitFPS", "true")
	want := "LimitFPS = true\n[Instance0]\nJoystickID = 2\nEnableCheats = false\n\n[Instance0.Joystick]\nB = 0\n"
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTablesAreMatchedWhole(t *testing.T) {
	f := Parse([]byte("[Instance0]\nA = 1\n[Instance0.Joystick]\nA = 2\n"))
	if v, _ := f.Get("Instance0", "A"); v != "1" {
		t.Errorf("Instance0 A = %q", v)
	}
	if v, _ := f.Get("Instance0.Joystick", "A"); v != "2" {
		t.Errorf("joystick A = %q", v)
	}
	f.Set("Instance0", "A", "9")
	if v, _ := f.Get("Instance0.Joystick", "A"); v != "2" {
		t.Errorf("joystick A changed to %q", v)
	}
	if v, _ := f.Get("Instance0", "A"); v != "9" {
		t.Errorf("Instance0 A = %q", v)
	}
}

func TestGetDeleteAndOpaqueLines(t *testing.T) {
	f := Parse([]byte("RecentROM = []\nUsername = \"melonDS\"\n"))
	if v, ok := f.Get("", "RecentROM"); !ok || v != "[]" {
		t.Errorf("RecentROM = %q, %v", v, ok)
	}
	if v, ok := f.Get("", "Username"); !ok || v != `"melonDS"` {
		t.Errorf("Username = %q, %v", v, ok)
	}
	f.Delete("", "Username")
	if got := string(f.Bytes()); got != "RecentROM = []\n" {
		t.Errorf("after delete: %q", got)
	}
	e := Parse(nil)
	e.Set("Screen", "UseGL", "true")
	if got := string(e.Bytes()); got != "[Screen]\nUseGL = true\n" {
		t.Errorf("empty: %q", got)
	}
}

func TestQuote(t *testing.T) {
	if got := Quote(`a"b\c`); got != `"a\"b\\c"` {
		t.Errorf("got %s", got)
	}
	for raw, want := range map[string]string{
		Quote(`a"b\c`): `a"b\c`, `'C:\x'`: `C:\x`, `""`: "", "12": "12", `"`: `"`,
	} {
		if got := Unquote(raw); got != want {
			t.Errorf("Unquote(%s): got %q, want %q", raw, got, want)
		}
	}
}

func TestSetAddsAfterAMultiLineValue(t *testing.T) {
	in := "RecentROM = [\n    \"/r/a.nds\",\n]\n\n" +
		"[Instance0.DLDI]\nRecentROM = [\n    \"/r/b.nds\",\n]\n\n[Screen]\nUseGL = true\n"
	f := Parse([]byte(in))
	f.Set("", "LimitFPS", "true")
	f.Set("Instance0.DLDI", "Enable", "false")
	want := "RecentROM = [\n    \"/r/a.nds\",\n]\nLimitFPS = true\n\n" +
		"[Instance0.DLDI]\nRecentROM = [\n    \"/r/b.nds\",\n]\nEnable = false\n\n[Screen]\nUseGL = true\n"
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// Xenia writes each key's description after its value, as a comment on the same line.
func TestGetLeavesOutATrailingComment(t *testing.T) {
	f := Parse([]byte("[GPU]\n" +
		"gpu = \"vulkan\"                                      \t# Graphics system. Use: [any, vulkan, null]\n" +
		"draw_resolution_scale_x = 2 # wider\n" +
		"path = \"a # b\" # a hash in a string is no comment\n" +
		"raw = 'c # d'\n" +
		"escaped = \"e \\\" # f\" # after an escaped quote\n"))
	for key, want := range map[string]string{
		"gpu": `"vulkan"`, "draw_resolution_scale_x": "2", "path": `"a # b"`, "raw": `'c # d'`,
		"escaped": `"e \" # f"`,
	} {
		if got, ok := f.Get("GPU", key); !ok || got != want {
			t.Errorf("%s: got %q, %v; want %q", key, got, ok, want)
		}
	}
}
