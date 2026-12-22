package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// Settings are the user's choices. Anything missing from the file keeps its default.
type Settings struct {
	Theme       string            `json:"theme"`     // system, dark or light
	Motion      string            `json:"motion"`    // system or reduced
	CodeSize    int               `json:"codeSize"`  // pixels
	TabSize     int               `json:"tabSize"`   // spaces
	Ligatures   bool              `json:"ligatures"` // join symbols such as =>
	ReopenLast  bool              `json:"reopenLast"`
	AutoUpdate  bool              `json:"autoUpdate"`
	CheckCommit bool              `json:"checkCommit"` // look for secrets and large files first
	AutoFetch   int               `json:"autoFetch"`   // minutes, 0 for never
	AllBranches bool              `json:"allBranches"` // whether History shows every branch
	MergeMethod string            `json:"mergeMethod"` // repo, merge, squash or rebase
	Agents      string            `json:"agents"`      // what AI apps may do: off, read or ask
	Keys        map[string]string `json:"keys"`        // changed shortcuts only; empty means none
}

func loadSettings() Settings {
	s := Settings{
		Theme: "system", Motion: "system", CodeSize: 12, TabSize: 4, Ligatures: true,
		ReopenLast: true, AutoUpdate: true, CheckCommit: true, MergeMethod: "repo", Agents: "off",
	}
	if data, err := os.ReadFile(configFile("settings.json")); err == nil {
		saved := s
		if err := json.Unmarshal(data, &saved); err != nil {
			log.Printf("ignoring unreadable settings: %v", err)
		} else {
			s = saved
		}
	}
	s.CodeSize = min(max(s.CodeSize, 10), 20)
	s.TabSize = min(max(s.TabSize, 1), 8)
	s.AutoFetch = max(s.AutoFetch, 0)
	if s.Agents != "read" && s.Agents != "ask" {
		s.Agents = "off"
	}
	if s.Keys == nil {
		s.Keys = map[string]string{}
	}
	return s
}

// SettingsService keeps the user's settings in a file.
type SettingsService struct {
	mu      sync.Mutex
	current Settings
	changed func() // told after every save
}

func NewSettingsService() *SettingsService { return &SettingsService{current: loadSettings()} }

func (s *SettingsService) Get() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

func (s *SettingsService) Save(next Settings) error {
	s.mu.Lock()
	err := saveConfig("settings.json", next)
	if err == nil {
		s.current = next
	}
	s.mu.Unlock()
	if err == nil && s.changed != nil {
		s.changed()
	}
	return err
}

// configFile is where Slipstream keeps a file of its own.
func configFile(name string) string {
	dir := os.Getenv("SLIPSTREAM_CONFIG_DIR")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			base = os.TempDir()
		}
		dir = filepath.Join(base, "Slipstream")
	}
	return filepath.Join(dir, name)
}

// saveConfig writes to the side and then swaps, so a crash cannot leave half a file.
func saveConfig(name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	file := configFile(name)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	temp := file + ".new"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, file)
}
