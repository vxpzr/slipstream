package app

import (
	"os"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/zalando/go-keyring"
)

func TestComputers(t *testing.T) {
	keyring.MockInit()
	t.Setenv("SLIPSTREAM_CONFIG_DIR", t.TempDir())
	pairHere = "yes"
	defer func() { pairHere = "" }()
	s := &ComputerService{emit: func(string, any) {}}
	defer s.ServiceShutdown()
	if state := s.State(); s.node != nil || state.Computers == nil || state.Code != nil {
		t.Errorf("%+v", state)
	}
	s.ServiceStartup(t.Context(), application.ServiceOptions{})
	if _, err := keyring.Get(keyringService, computerKeyUser); err == nil || s.node != nil {
		t.Error("it started without anything to do")
	}
	a, err := computerKey()
	if err != nil {
		t.Fatal(err)
	}
	if b, err := computerKey(); err != nil || !a.Equal(b) {
		t.Error("this computer became another one", err)
	}
	os.WriteFile(configFile(computersFile), []byte(`[{"id":"x","name":"Mac","calls":true}]`), 0o600)
	if state := s.State(); len(state.Computers) != 1 {
		t.Errorf("%+v", state)
	}
	if err := s.Unpair("x"); err != nil || len(s.State().Computers) != 0 {
		t.Error(err)
	}
	if data, _ := os.ReadFile(configFile(computersFile)); strings.Contains(string(data), "Mac") {
		t.Error("it is still in the file")
	}
}
