package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfig(t *testing.T) {
	const cmd = `C:\Apps & more\slipstream.exe`
	file := filepath.Join(t.TempDir(), "settings.json")
	for name, c := range map[string]struct{ before, added, removed string }{
		"nothing yet": {"", "{\n  \"mcpServers\": {\n    \"slipstream\": {\n      \"command\": \"C:\\\\Apps & more\\\\slipstream.exe\",\n      \"args\": [\n        \"--mcp\"\n      ]\n    }\n  }\n}\n", "{\n  \"mcpServers\": {}\n}\n"},
		"others": {"\xef\xbb\xbf{\n\t\"z\": 12345678901234567890,\n\t\"mcpServers\": {\n\t\t\"b\": {\n\t\t\t\"url\": \"a&b<\\u00e9>\"\n\t\t}\n\t},\n\t\"a\": null\n}",
			"\xef\xbb\xbf{\n\t\"z\": 12345678901234567890,\n\t\"mcpServers\": {\n\t\t\"b\": {\n\t\t\t\"url\": \"a&b<\\u00e9>\"\n\t\t},\n\t\t\"slipstream\": {\n\t\t\t\"command\": \"C:\\\\Apps & more\\\\slipstream.exe\",\n\t\t\t\"args\": [\n\t\t\t\t\"--mcp\"\n\t\t\t]\n\t\t}\n\t},\n\t\"a\": null\n}", "same"},
	} {
		os.WriteFile(file, []byte(c.before), 0o600)
		for range 2 { // again changes nothing
			if err := Add(file, "mcpServers", cmd); err != nil {
				t.Fatal(name, err)
			}
			if got, _ := os.ReadFile(file); string(got) != c.added {
				t.Errorf("%s: %q", name, got)
			}
		}
		if e, err := Added(file, "mcpServers"); err != nil || !e.Ours() || e.Command != cmd {
			t.Error(name, e, err)
		}
		if c.removed == "same" {
			c.removed = c.before
		}
		if err := Remove(file, "mcpServers"); err != nil {
			t.Error(name, err)
		}
		if got, _ := os.ReadFile(file); string(got) != c.removed {
			t.Errorf("%s: removed: %q", name, got)
		}
	}
	for _, text := range []string{"[]", "{\"a\": 1,}", "{} // hi", "{\"mcpServers\": []}", "{", "{\"mcpServers\": {\"slipstream\": {\"command\": \"other\"}}}"} {
		os.WriteFile(file, []byte(text), 0o600)
		if err := Add(file, "mcpServers", cmd); err == nil {
			t.Error("changed", text)
		}
		Remove(file, "mcpServers")
		if got, _ := os.ReadFile(file); string(got) != text {
			t.Errorf("%s became %s", text, got)
		}
	}
	if err := Remove(filepath.Join(t.TempDir(), "none"), "mcpServers"); err != nil {
		t.Error(err)
	}
}
