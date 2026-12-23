package app

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/vxpzr/slipstream/internal/build"
	"github.com/vxpzr/slipstream/internal/pair"
)

// ComputerService pairs this computer with others of the same person.
type ComputerService struct {
	emit  func(event string, data any)
	heard func(from pair.Peer, what string, body json.RawMessage)
	gone  func(id string)

	mu     sync.Mutex
	node   *pair.Node
	closed bool
}

type ComputerState struct {
	Computers []pair.Peer `json:"computers"`
	Code      *pair.Code  `json:"code"` // that this computer is showing
}

const computersFile = "computers.json"

// pairHere can be set when building, so that tests stay on this computer.
var pairHere string

func savedComputers() (peers []pair.Peer) {
	if data, err := os.ReadFile(configFile(computersFile)); err == nil {
		if err := json.Unmarshal(data, &peers); err != nil {
			log.Printf("ignoring unreadable paired computers: %v", err)
			return nil
		}
	}
	return peers
}

// ServiceStartup connects to paired computers. Without any, it does nothing at all.
func (s *ComputerService) ServiceStartup(context.Context, application.ServiceOptions) error {
	if len(savedComputers()) > 0 {
		go func() {
			if _, err := s.start(); err != nil {
				log.Printf("paired computers: %v", err)
			}
			s.changed()
		}()
	}
	return nil
}

func (s *ComputerService) ServiceShutdown() error {
	s.mu.Lock()
	node := s.node
	s.node, s.closed = nil, true
	s.mu.Unlock()
	if node != nil {
		node.Close()
	}
	return nil
}

func (s *ComputerService) changed() { s.emit("computers", nil) }

func (s *ComputerService) start() (*pair.Node, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("Slipstream is closing.")
	}
	if s.node != nil {
		return s.node, nil
	}
	key, err := computerKey()
	if err != nil {
		log.Printf("this computer's key: %v", err)
		return nil, errors.New("Slipstream couldn't use your system's password store, where it keeps this computer's key.")
	}
	name, _ := os.Hostname()
	s.node, err = pair.Start(pair.Config{
		Name: strings.TrimSuffix(name, ".local"), System: build.Here(), Key: key, Local: pairHere != "",
		Peers: savedComputers(), Save: func(peers []pair.Peer) error { return saveConfig(computersFile, peers) },
		Changed: s.changed, Paired: func(p pair.Peer) { s.emit("computer-paired", p) }, Heard: s.heard, Gone: s.gone,
		Forgotten: func(id string) {
			if err := forgetAllowed(id); err != nil {
				log.Printf("taking back what a computer was allowed: %v", err)
			}
		},
	})
	return s.node, err
}

// State is how things are now. It doesn't start anything.
func (s *ComputerService) State() ComputerState {
	s.mu.Lock()
	node := s.node
	s.mu.Unlock()
	if node == nil {
		return ComputerState{Computers: append([]pair.Peer{}, savedComputers()...)}
	}
	return ComputerState{node.Peers(), node.Showing()}
}

// ShowCode lets one other computer pair with this one, if it is given the code in time.
func (s *ComputerService) ShowCode() (*pair.Code, error) {
	node, err := s.start()
	if err != nil {
		return nil, err
	}
	return node.ShowCode()
}

func (s *ComputerService) HideCode() {
	s.mu.Lock()
	node := s.node
	s.mu.Unlock()
	if node != nil {
		node.HideCode()
	}
}

// Find lists the computers on the network that are showing a code.
func (s *ComputerService) Find(ctx context.Context) ([]pair.Found, error) {
	node, err := s.start()
	if err != nil {
		return nil, err
	}
	return node.Find(ctx)
}

func (s *ComputerService) Pair(ctx context.Context, address, code string) (*pair.Peer, error) {
	node, err := s.start()
	if err != nil {
		return nil, err
	}
	return node.Pair(ctx, address, code)
}

func (s *ComputerService) Unpair(id string) error {
	node, err := s.start()
	if err != nil {
		return err
	}
	if err := node.Unpair(id); err != nil {
		return err
	}
	return forgetAllowed(id)
}

// peers and send are for the builds that computers do for each other.
func (s *ComputerService) peers() []pair.Peer { return s.State().Computers }

func (s *ComputerService) send(id, what string, body any) error {
	s.mu.Lock()
	node := s.node
	s.mu.Unlock()
	if node == nil {
		return pair.ErrGone
	}
	return node.Send(id, what, body)
}
