package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseEnv(t *testing.T) {
	got, err := ParseEnv(strings.NewReader("# comment\n\nA=1\nexport B = two \nC=\"quoted value\"\nD=\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A": "1", "B": "two", "C": "quoted value", "D": ""}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if _, err := ParseEnv(strings.NewReader("NOEQUALS\n")); err == nil {
		t.Error("expected error for line without =")
	}
}

func valid() map[string]string {
	return map[string]string{"API_ID": "123", "API_HASH": "abc", "BOT_TOKEN": "1:x", "LOG_CHANNEL": "-1001234567890"}
}

func TestFromMapDefaults(t *testing.T) {
	c, err := FromMap(valid())
	if err != nil {
		t.Fatal(err)
	}
	if c.LogChannel != 1234567890 || c.Port != 8080 || c.HashLength != 6 || !c.UseSessionFile ||
		c.StreamConcurrency != 4 || c.StreamBufferCount != 8 || c.StreamTimeout != 30*time.Second || c.StreamMaxRetries != 3 {
		t.Errorf("unexpected defaults: %+v", c)
	}
}

func TestFromMapErrors(t *testing.T) {
	for name, mut := range map[string]func(m map[string]string){
		"template channel": func(m map[string]string) { m["LOG_CHANNEL"] = "-100" },
		"bad channel":      func(m map[string]string) { m["LOG_CHANNEL"] = "abc" },
		"missing token":    func(m map[string]string) { delete(m, "BOT_TOKEN") },
		"bad int":          func(m map[string]string) { m["PORT"] = "x" },
		"bad bool":         func(m map[string]string) { m["DEV"] = "maybe" },
		"zero buffers":     func(m map[string]string) { m["STREAM_BUFFER_COUNT"] = "0" },
	} {
		m := valid()
		mut(m)
		if _, err := FromMap(m); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestLoadEnvOverridesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fsb.env")
	content := "API_ID=1\nAPI_HASH=h\nBOT_TOKEN=t\nLOG_CHANNEL=-1005\nPORT=8082\nHOST=https://a.example/\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PORT", "9000")
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != 9000 || c.Host != "https://a.example" || c.LogChannel != 5 {
		t.Errorf("got %+v", c)
	}
}
