package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// talk runs a server, and returns how to send it a line and read one back.
func talk(t *testing.T, call func(context.Context, Request) (string, error)) (send func(string), read func() map[string]any, hangUp func()) {
	t.Helper()
	in, toServer := io.Pipe()
	fromServer, out := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- Serve(context.Background(), in, out, "1.2.3", call); out.Close() }()
	lines := bufio.NewReader(fromServer)
	send = func(s string) { io.WriteString(toServer, s+"\n") }
	read = func() map[string]any {
		t.Helper()
		line, err := lines.ReadString('\n')
		var m map[string]any
		if err != nil || json.Unmarshal([]byte(line), &m) != nil {
			t.Fatalf("got %q: %v", line, err)
		}
		return m
	}
	hangUp = func() {
		toServer.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("still running after the AI app hung up")
		}
	}
	return
}

const meta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"claude-code"},"io.modelcontextprotocol/clientCapabilities":{}}`

func code(m map[string]any) float64 {
	e, _ := m["error"].(map[string]any)
	n, _ := e["code"].(float64)
	return n
}

func TestModernProtocol(t *testing.T) {
	var got Request
	send, read, hangUp := talk(t, func(_ context.Context, r Request) (string, error) {
		got = r
		if r.Tool == "push" {
			return "", errors.New("they said no")
		}
		return "<fine>", nil
	})
	send(`{"jsonrpc":"2.0","id":"a","method":"server/discover","params":{` + meta + `}}`)
	if r := read()["result"].(map[string]any); r["resultType"] != "complete" || r["supportedVersions"].([]any)[0] != modern {
		t.Errorf("discover gave %v", r)
	}
	send(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{` + meta + `}}`)
	if r := read()["result"].(map[string]any); len(r["tools"].([]any)) != len(Tools) || r["cacheScope"] != "public" {
		t.Errorf("list gave %v", r)
	}
	send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"status","arguments":{"repository":"shop"},` + meta + `}}`)
	r := read()["result"].(map[string]any)
	if r["isError"] != false || r["content"].([]any)[0].(map[string]any)["text"] != "<fine>" {
		t.Errorf("call gave %v", r)
	}
	if got.Client != "Claude Code" || got.Tool != "status" || string(got.Arguments) != `{"repository":"shop"}` {
		t.Errorf("passed on %+v", got)
	}
	send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"push",` + meta + `}}`)
	if r := read()["result"].(map[string]any); r["isError"] != true {
		t.Errorf("a refusal gave %v", r)
	}
	for line, want := range map[string]float64{
		`{"jsonrpc":"2.0","id":4,"method":"tools/list"}`: invalidParams,
		`{"jsonrpc":"2.0","id":4,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"1900-01-01"}}}`: unsupportedVersion,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"format_disk",` + meta + `}}`:                                invalidParams,
		`{"jsonrpc":"2.0","id":4,"method":"prompts/list","params":{` + meta + `}}`:                                                   unknownMethod,
		`nonsense`: parseError, `[]`: invalidRequest,
	} {
		if send(line); code(read()) != want {
			t.Errorf("%s did not give %v", line, want)
		}
	}
	hangUp()
}

func TestOlderProtocol(t *testing.T) {
	var client string
	send, read, hangUp := talk(t, func(_ context.Context, r Request) (string, error) { client = r.Client; return "", nil })
	send(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"claude-ai","version":"1"}}}`)
	if r := read()["result"].(map[string]any); r["protocolVersion"] != "2025-06-18" || r["instructions"] == "" {
		t.Errorf("handshake gave %v", r)
	}
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	send(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if r := read()["result"].(map[string]any); len(r["tools"].([]any)) != len(Tools) {
		t.Errorf("list gave %v", r)
	}
	send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"status"}}`)
	if read(); client != "Claude" {
		t.Errorf("the client is %q", client)
	}
	hangUp()
}

func TestCancelling(t *testing.T) {
	started, stopped := make(chan bool, 2), make(chan bool, 2)
	send, read, hangUp := talk(t, func(ctx context.Context, r Request) (string, error) {
		started <- true
		<-ctx.Done()
		stopped <- true
		return "", ctx.Err()
	})
	ask := `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"push",` + meta + `}}`
	send(ask)
	<-started
	send(`{"jsonrpc":"2.0","id":8,"method":"ping"}`)
	if read()["id"] != float64(8) {
		t.Error("a waiting call held up another request")
	}
	send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":7}}`)
	<-stopped
	send(ask)
	<-started
	hangUp() // must cancel it as well
	<-stopped
}

func TestLink(t *testing.T) {
	dir, err := os.MkdirTemp("", "link") // a socket's path has to be short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "sub", "a.sock")
	ctx := context.Background()
	if _, err := Call(ctx, path, Request{Tool: "status"}); err != ErrNotOpen {
		t.Errorf("with nothing open: %v", err)
	}
	gone := make(chan bool, 1)
	handle := func(ctx context.Context, r Request) (string, error) {
		switch r.Tool {
		case "wait":
			<-ctx.Done()
			gone <- true
		case "fail":
			return "", errors.New("no")
		}
		return r.Client + string(r.Arguments), nil
	}
	l, err := Listen(path, handle)
	if err != nil {
		t.Fatal(err)
	}
	if text, err := Call(ctx, path, Request{Client: "Bob\n\u202e", Tool: "status"}); text != "Bob{}" || err != nil {
		t.Errorf("got %q %v", text, err)
	}
	if _, err := Call(ctx, path, Request{Tool: "fail"}); err == nil || err.Error() != "no" {
		t.Errorf("got %v", err)
	}
	if _, err := Listen(path, handle); err != ErrTaken {
		t.Errorf("a second one gave %v", err)
	}
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	Call(short, path, Request{Tool: "wait"})
	select {
	case <-gone:
	case <-time.After(3 * time.Second):
		t.Error("hanging up did not stop the work")
	}
	l.Close()
	if _, err := Call(ctx, path, Request{Tool: "status"}); err != ErrNotOpen {
		t.Errorf("after closing: %v", err)
	}
	os.WriteFile(path, nil, 0o600) // what a crash can leave behind
	again, err := Listen(path, handle)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{"": "An AI app", " \n": "An AI app", "Cursor": "Cursor", "a\n\nb": "a b"} {
		if got := CleanName(in); got != want {
			t.Errorf("%q became %q", in, got)
		}
	}
	if got := CleanName(strings.Repeat("x", 500)); len([]rune(got)) != 41 {
		t.Errorf("a long name became %q", got)
	}
}
