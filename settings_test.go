package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SLIPSTREAM_CONFIG_DIR", dir)
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if s := loadSettings(); s.CodeSize != 12 || !s.Ligatures || s.Keys == nil {
		t.Errorf("defaults: %+v", s)
	}
	write(`{"theme":"light","ligatures":false,"codeSize":900}`)
	if s := loadSettings(); s.Theme != "light" || s.Ligatures || s.CodeSize != 20 || s.TabSize != 4 || !s.ReopenLast || !s.AutoUpdate {
		t.Errorf("partial file: %+v", s)
	}
	write(`{"theme":"light","codeSize":"big"}`)
	if s := loadSettings(); s.Theme != "system" {
		t.Errorf("broken file: %+v", s)
	}
	service := NewSettingsService()
	next := service.Get()
	next.Keys = map[string]string{"push": "Alt+P"}
	if err := service.Save(next); err != nil {
		t.Fatal(err)
	}
	if s := loadSettings(); s.Keys["push"] != "Alt+P" {
		t.Errorf("saved: %+v", s)
	}
}
