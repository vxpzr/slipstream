package pair

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	maxMessage  = 1 << 20
	beatEvery   = 10 * time.Second
	silentLimit = 3 * beatEvery // then the other one is gone
)

// message is what computers send each other. Ones of a kind that a computer doesn't know
// are left out, so that newer versions can say more.
type message struct {
	Kind   string `json:"kind"`
	Name   string `json:"name,omitempty"`
	System string `json:"system,omitempty"`
	Proof  []byte `json:"proof,omitempty"`
	Text   string `json:"text,omitempty"`
	// Body goes with the kind "work". Its meaning is up to those who use this package.
	Body json.RawMessage `json:"body,omitempty"`
}

var errTooLong = errors.New("that message is too long")

// link is a connection that sends whole messages.
type link struct {
	net.Conn
	writing sync.Mutex
}

func (l *link) send(m message) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(data) > maxMessage {
		return errTooLong
	}
	l.writing.Lock()
	defer l.writing.Unlock()
	l.SetWriteDeadline(time.Now().Add(silentLimit))
	_, err = l.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(data))), data...))
	return err
}

func (l *link) receive(limit time.Duration) (m message, err error) {
	l.SetReadDeadline(time.Now().Add(limit))
	var size [4]byte
	if _, err = io.ReadFull(l, size[:]); err != nil {
		return m, err
	}
	n := binary.BigEndian.Uint32(size[:])
	if n > maxMessage {
		return m, errors.New("that message is too long")
	}
	data := make([]byte, n)
	if _, err = io.ReadFull(l, data); err != nil {
		return m, err
	}
	return m, json.Unmarshal(data, &m)
}

// cleanName makes a name from another computer safe to show.
func cleanName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, name))
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40])
	}
	if name == "" {
		return "A computer"
	}
	return name
}

func cleanSystem(system string) string {
	switch system {
	case "windows", "mac", "linux":
		return system
	}
	return ""
}
