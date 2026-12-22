package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Entry is how an AI app starts a connector.
type Entry struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// Ours is whether an entry starts Slipstream, wherever that copy is.
func (e Entry) Ours() bool {
	name := strings.ToLower(e.Command[strings.LastIndexAny(e.Command, `/\`)+1:])
	return strings.HasPrefix(name, "slipstream") && len(e.Args) == 1 && e.Args[0] == "--mcp"
}

const entryName = "slipstream"

// ErrOther is when something else already goes by Slipstream's name.
var ErrOther = errors.New("It already has something else called slipstream. Remove that first.")

var errUnreadable = errors.New("Its settings file isn't written in a way Slipstream can change safely.")

// The parts of an object, in the order they were written. An AI app's settings hold
// much more than connectors, so everything else has to stay exactly as it was.
type member struct {
	name  string
	value json.RawMessage
}

func members(data []byte) ([]member, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, errUnreadable
	}
	var out []member
	for d.More() {
		t, err := d.Token()
		name, ok := t.(string)
		if err != nil || !ok {
			return nil, errUnreadable
		}
		m := member{name: name}
		if d.Decode(&m.value) != nil {
			return nil, errUnreadable
		}
		out = append(out, m)
	}
	if !json.Valid(data) {
		return nil, errUnreadable
	}
	return out, nil
}

func join(all []member) json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range all {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(plain(m.name))
		b.WriteByte(':')
		b.Write(m.value)
	}
	b.WriteByte('}')
	return b.Bytes()
}

// plain writes JSON without turning characters such as & into codes.
func plain(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(v)
	return bytes.TrimSpace(b.Bytes())
}

func find(all []member, name string) int {
	for i := len(all) - 1; i >= 0; i-- { // the last one counts
		if all[i].name == name {
			return i
		}
	}
	return -1
}

var bom = []byte("\xef\xbb\xbf")

// read returns the whole file and the list of connectors that it keeps under key.
func read(file, key string) (whole, list []member, raw []byte, err error) {
	raw, err = os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil, err
	}
	text := bytes.TrimPrefix(raw, bom)
	if len(bytes.TrimSpace(text)) == 0 {
		return nil, nil, raw, nil
	}
	if whole, err = members(text); err != nil {
		return nil, nil, nil, err
	}
	if i := find(whole, key); i >= 0 && string(whole[i].value) != "null" {
		list, err = members(whole[i].value)
	}
	return whole, list, raw, err
}

// Added returns the entry for Slipstream in an AI app's settings, or nil without one.
func Added(file, key string) (*Entry, error) {
	_, list, _, err := read(file, key)
	if err != nil {
		return nil, err
	}
	i := find(list, entryName)
	if i < 0 {
		return nil, nil
	}
	var e Entry
	if json.Unmarshal(list[i].value, &e) != nil {
		return &Entry{}, nil
	}
	return &e, nil
}

// Add puts Slipstream in an AI app's settings, or corrects the entry that is there.
func Add(file, key, command string) error {
	return change(file, key, plain(Entry{command, []string{"--mcp"}}))
}

// Remove takes Slipstream out again.
func Remove(file, key string) error { return change(file, key, nil) }

func change(file, key string, value json.RawMessage) error {
	whole, list, raw, err := read(file, key)
	if err != nil {
		return err
	}
	if i := find(list, entryName); i >= 0 {
		var e Entry
		if json.Unmarshal(list[i].value, &e) != nil || !e.Ours() {
			if value == nil {
				return nil // not Slipstream's to remove
			}
			return ErrOther
		}
		if value == nil {
			list = append(list[:i], list[i+1:]...)
		} else {
			list[i].value = value
		}
	} else if value == nil {
		return nil
	} else {
		list = append(list, member{entryName, value})
	}
	if i := find(whole, key); i >= 0 {
		whole[i].value = join(list)
	} else {
		whole = append(whole, member{key, join(list)})
	}
	indent := "  "
	if at := bytes.IndexByte(raw, '\n'); at >= 0 {
		line := raw[at+1:]
		if n := len(line) - len(bytes.TrimLeft(line, " \t")); n > 0 {
			indent = string(line[:n])
		}
	}
	var out bytes.Buffer
	if bytes.HasPrefix(raw, bom) {
		out.Write(bom)
	}
	if err := json.Indent(&out, join(whole), "", indent); err != nil {
		return errUnreadable
	}
	if len(raw) == 0 || bytes.HasSuffix(raw, []byte("\n")) {
		out.WriteByte('\n')
	}
	return swap(file, out.Bytes())
}

// swap writes to the side first, so a crash can't leave half a file.
func swap(file string, data []byte) error {
	if real, err := filepath.EvalSymlinks(file); err == nil {
		file = real // someone's settings may be a link to where they really keep them
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(file); err == nil {
		mode = info.Mode().Perm()
	}
	temp, err := os.CreateTemp(filepath.Dir(file), ".slipstream-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(data)
	err = errors.Join(err, temp.Chmod(mode), temp.Close())
	if err != nil {
		return err
	}
	return os.Rename(temp.Name(), file)
}
