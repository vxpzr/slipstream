package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"unicode"
)

// modern is the version where each request stands alone. The older ones open with a
// handshake, and many AI apps still use them.
const modern = "2026-07-28"

var legacy = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

const (
	maxMessage = 8 << 20

	parseError         = -32700
	invalidRequest     = -32600
	unknownMethod      = -32601
	invalidParams      = -32602
	unsupportedVersion = -32022
)

type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type person struct {
	Name  string `json:"name"`
	Title string `json:"title"`
}

func (p person) label() string {
	if p.Title != "" {
		return p.Title
	}
	return p.Name
}

type params struct {
	Name            string          `json:"name"`
	Arguments       json.RawMessage `json:"arguments"`
	ProtocolVersion string          `json:"protocolVersion"`
	ClientInfo      person          `json:"clientInfo"`
	RequestID       json.RawMessage `json:"requestId"`
	Meta            struct {
		Version string `json:"io.modelcontextprotocol/protocolVersion"`
		Client  person `json:"io.modelcontextprotocol/clientInfo"`
	} `json:"_meta"`
}

type object = map[string]any

type fault struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type server struct {
	version string
	call    func(context.Context, Request) (string, error)

	out sync.Mutex
	enc *json.Encoder

	mu      sync.Mutex
	client  string // from the handshake; empty until then
	greeted bool
	running map[string]context.CancelFunc
}

// Serve speaks the protocol until the AI app hangs up. Each use of a tool goes to call.
func Serve(ctx context.Context, in io.Reader, out io.Writer, version string, call func(context.Context, Request) (string, error)) error {
	ctx, cancel := context.WithCancel(ctx)
	s := &server{version: version, call: call, enc: json.NewEncoder(out), running: map[string]context.CancelFunc{}}
	s.enc.SetEscapeHTML(false)
	var busy sync.WaitGroup
	defer busy.Wait()
	defer cancel()

	lines := bufio.NewScanner(in)
	lines.Buffer(make([]byte, 64<<10), maxMessage)
	for lines.Scan() {
		if strings.TrimSpace(lines.Text()) == "" {
			continue
		}
		var m message
		if err := json.Unmarshal(lines.Bytes(), &m); err != nil {
			code := parseError
			if json.Valid(lines.Bytes()) {
				code = invalidRequest
			}
			s.reply(json.RawMessage("null"), nil, &fault{Code: code, Message: "That is not a request."})
			continue
		}
		var p params
		if len(m.Params) > 0 {
			if err := json.Unmarshal(m.Params, &p); err != nil {
				if m.ID != nil {
					s.reply(m.ID, nil, &fault{Code: invalidParams, Message: "The parameters can't be read."})
				}
				continue
			}
		}
		if m.ID == nil {
			if m.Method == "notifications/cancelled" {
				s.stop(p.RequestID)
			}
			continue
		}
		if m.Method != "tools/call" {
			result, problem := s.answer(m.Method, &p)
			s.reply(m.ID, result, problem)
			continue
		}
		// Waiting for the user must not hold up anything else.
		one, done := context.WithCancel(ctx)
		id := string(m.ID)
		s.mu.Lock()
		s.running[id] = done
		s.mu.Unlock()
		busy.Go(func() {
			defer s.stop(m.ID)
			result, problem := s.use(one, &p)
			if one.Err() == nil { // a cancelled request gets no answer
				s.reply(m.ID, result, problem)
			}
		})
	}
	return lines.Err()
}

func (s *server) stop(id json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cancel := s.running[string(id)]; cancel != nil {
		cancel()
		delete(s.running, string(id))
	}
}

func (s *server) reply(id json.RawMessage, result object, problem *fault) {
	answer := object{"jsonrpc": "2.0", "id": id}
	if problem != nil {
		answer["error"] = problem
	} else {
		answer["result"] = result
	}
	s.out.Lock()
	defer s.out.Unlock()
	s.enc.Encode(answer) // if this fails the AI app is gone, and reading will end too
}

// check makes sure that a request says which version it uses, in one way or the other.
func (s *server) check(p *params) *fault {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.Meta.Version == "" {
		if s.greeted {
			return nil
		}
		return &fault{Code: invalidParams, Message: "The request doesn't say which protocol version it uses."}
	}
	if p.Meta.Version != modern && !(s.greeted && slices.Contains(legacy, p.Meta.Version)) {
		return &fault{Code: unsupportedVersion, Message: "Unsupported protocol version",
			Data: object{"supported": append([]string{modern}, legacy...), "requested": p.Meta.Version}}
	}
	return nil
}

// complete adds what the modern version wants in every result. Older ones ignore it.
func (s *server) complete(result object) object {
	result["resultType"] = "complete"
	result["_meta"] = object{"io.modelcontextprotocol/serverInfo": s.about()}
	return result
}

func (s *server) about() object {
	return object{"name": "slipstream", "title": "Slipstream", "version": s.version}
}

func (s *server) answer(method string, p *params) (object, *fault) {
	tools := object{"tools": object{}}
	switch method {
	case "initialize":
		s.mu.Lock()
		s.greeted, s.client = true, p.ClientInfo.label()
		s.mu.Unlock()
		version := p.ProtocolVersion
		if !slices.Contains(legacy, version) {
			version = legacy[0]
		}
		return object{"protocolVersion": version, "capabilities": tools, "serverInfo": s.about(), "instructions": instructions}, nil
	case "ping":
		return object{}, nil
	case "server/discover":
		if problem := s.check(p); problem != nil {
			return nil, problem
		}
		return s.complete(object{"supportedVersions": append([]string{modern}, legacy...), "capabilities": tools,
			"instructions": instructions, "ttlMs": 3_600_000, "cacheScope": "public"}), nil
	case "tools/list":
		if problem := s.check(p); problem != nil {
			return nil, problem
		}
		return s.complete(object{"tools": Tools, "ttlMs": 3_600_000, "cacheScope": "public"}), nil
	}
	return nil, &fault{Code: unknownMethod, Message: "Slipstream doesn't have " + method + "."}
}

func (s *server) use(ctx context.Context, p *params) (object, *fault) {
	if problem := s.check(p); problem != nil {
		return nil, problem
	}
	if Find(p.Name) == nil {
		return nil, &fault{Code: invalidParams, Message: "Unknown tool: " + p.Name}
	}
	client := p.Meta.Client.label()
	if client == "" {
		s.mu.Lock()
		client = s.client
		s.mu.Unlock()
	}
	text, err := s.call(ctx, Request{Client: CleanName(client), Tool: p.Name, Arguments: p.Arguments})
	if err != nil {
		text = err.Error()
	}
	return s.complete(object{"content": []object{{"type": "text", "text": text}}, "isError": err != nil}), nil
}

// CleanName makes the name an AI app gives itself fit to show. Nothing proves that it is
// true, so it must not be able to pass for any other part of the window.
func CleanName(name string) string {
	name = strings.Join(strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) || unicode.IsSpace(r) }), " ")
	switch strings.ToLower(name) {
	case "":
		return "An AI app"
	case "claude-code":
		return "Claude Code"
	case "claude-ai":
		return "Claude"
	}
	if short := []rune(name); len(short) > 40 {
		name = string(short[:40]) + "…"
	}
	return name
}

// ErrNotOpen is when there is no Slipstream to ask.
var ErrNotOpen = errors.New("Slipstream isn't open, or its AI connector is turned off. Ask the user to open Slipstream and turn it on in Settings, under AI apps.")
