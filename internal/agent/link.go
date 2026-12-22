package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"
)

// Request is one use of a tool.
type Request struct {
	Client    string          `json:"client"` // what the AI app calls itself
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
}

type response struct {
	Text  string `json:"text"`
	Error string `json:"error"`
}

// Call asks the Slipstream that is open to do something, and waits for its answer. The
// link is a socket in a folder that only this user can open, not a network port, so no
// web page or other computer can reach it.
func Call(ctx context.Context, path string, r Request) (string, error) {
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		return "", ErrNotOpen
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })() // Slipstream sees this and stops too
	if len(r.Arguments) == 0 {
		r.Arguments = json.RawMessage("{}")
	}
	if err := json.NewEncoder(conn).Encode(r); err != nil {
		return "", ErrNotOpen
	}
	var answer response
	if err := json.NewDecoder(conn).Decode(&answer); err != nil {
		return "", errors.New("Slipstream closed before it answered. Check what was done before you try again.")
	}
	if answer.Error != "" {
		return "", errors.New(answer.Error)
	}
	return answer.Text, nil
}

// Open is whether a Slipstream answers.
func Open(path string) bool {
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// ErrTaken is when another open Slipstream already answers AI apps.
var ErrTaken = errors.New("another Slipstream window is already connected to AI apps")

// Listen answers requests until it is closed. Work that is under way is cancelled then.
func Listen(path string, handle func(context.Context, Request) (string, error)) (io.Closer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if Open(path) {
		return nil, ErrTaken
	}
	os.Remove(path) // left behind by a crash, because nothing answers there
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		listener.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serve(ctx, conn, handle)
		}
	}()
	return closer(func() error {
		cancel()
		return listener.Close()
	}), nil
}

type closer func() error

func (c closer) Close() error { return c() }

func serve(ctx context.Context, conn net.Conn, handle func(context.Context, Request) (string, error)) {
	defer conn.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	in := bufio.NewReader(io.LimitReader(conn, maxMessage))
	line, err := in.ReadBytes('\n')
	if err != nil {
		return
	}
	conn.SetReadDeadline(time.Time{})
	var r Request
	if json.Unmarshal(line, &r) != nil {
		return
	}
	r.Client = CleanName(r.Client)
	go func() { // nothing more is sent, so this ends when the other side hangs up
		in.ReadByte()
		cancel()
	}()
	text, err := handle(ctx, r)
	answer := response{Text: text}
	if err != nil {
		answer = response{Error: err.Error()}
	}
	json.NewEncoder(conn).Encode(answer)
}
