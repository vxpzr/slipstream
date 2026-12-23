package pair

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type computer struct {
	*Node
	about Config
	mu    sync.Mutex
	saved []Peer
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func start(t *testing.T, name string, port int) *computer {
	t.Helper()
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	c := &computer{}
	c.about = Config{Name: name, System: "mac", Key: key, Local: true, Port: port, Changed: func() {}, Paired: func(Peer) {}, Save: func(p []Peer) error {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.saved = p
		return nil
	}}
	c.restart(t)
	t.Cleanup(func() { c.Close() })
	return c
}

func (c *computer) restart(t *testing.T) {
	t.Helper()
	if c.Node != nil {
		c.Close()
	}
	c.mu.Lock()
	c.about.Peers = c.saved
	c.mu.Unlock()
	n, err := Start(c.about)
	if err != nil {
		t.Fatal(err)
	}
	c.Node = n
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("never:", what)
}

func online(a, b *computer) func() bool {
	return func() bool {
		x, y := a.Peers(), b.Peers()
		return len(x) == 1 && len(y) == 1 && x[0].Online && y[0].Online
	}
}

func paired(t *testing.T) (host, guest *computer) {
	t.Helper()
	port := freePort(t)
	host, guest = start(t, "Studio\x1b[2J Mac", port), start(t, "Desk", port)
	code, err := host.ShowCode()
	if err != nil {
		t.Fatal(err)
	}
	typed := strings.ToLower(code.Text[:5] + "-" + code.Text[5:])
	if _, err := guest.Pair(t.Context(), "127.0.0.1", typed); err != nil {
		t.Fatal(err)
	}
	until(t, "online", online(host, guest))
	return host, guest
}

func refused(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("wanted %q, got %v", want, err)
	}
}

func TestPairing(t *testing.T) {
	host, guest := paired(t)
	if h, g := host.Peers()[0], guest.Peers()[0]; h.Name != "Desk" || !h.Calls || g.Name != "Studio[2J Mac" || g.Calls || g.Address != "127.0.0.1" {
		t.Errorf("%+v %+v", h, g)
	}
	if host.Showing() != nil {
		t.Error("the code can be used again")
	}
	// Both know each other the next time.
	guest.restart(t)
	host.restart(t)
	until(t, "online again", online(host, guest))
	// Unpairing on one side reaches the other, and closes the door.
	if err := guest.Unpair(guest.Peers()[0].ID); err != nil {
		t.Fatal(err)
	}
	until(t, "forgotten", func() bool { return len(host.Peers()) == 0 && len(host.saved) == 0 })
	until(t, "closed", func() bool {
		c, err := net.Dial("tcp4", host.bind(host.port))
		if err == nil {
			c.Close()
		}
		return err != nil
	})
}

func TestUnpairedWhileAway(t *testing.T) {
	host, guest := paired(t)
	other := start(t, "Other", guest.port)
	guest.Close()
	if err := host.Unpair(host.Peers()[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := host.ShowCode(); err != nil { // so that it listens, for somebody else
		t.Fatal(err)
	}
	guest.restart(t)
	until(t, "told", func() bool { return strings.Contains(guest.Peers()[0].Problem, "doesn't know") })
	if guest.Peers()[0].Online || len(host.Peers()) != 0 {
		t.Error("it got in")
	}
	if found, err := other.Find(t.Context()); err != nil || len(found) != 1 || found[0].ID != host.id || found[0].Address != "127.0.0.1" {
		t.Error(found, err)
	}
	host.HideCode()
	if found, _ := other.Find(t.Context()); len(found) != 0 {
		t.Error("it answers strangers without showing a code:", found)
	}
}

func TestWrongCodes(t *testing.T) {
	port := freePort(t)
	host, guest := start(t, "Host", port), start(t, "Guest", port)
	_, err := guest.Pair(t.Context(), "127.0.0.1", "0000000000")
	refused(t, err, "Nothing answered") // it isn't even listening
	code, err := host.ShowCode()
	if err != nil {
		t.Fatal(err)
	}
	_, err = guest.Pair(t.Context(), "127.0.0.1", "123")
	refused(t, err, "10 letters")
	for _, address := range []string{"8.8.8.8", "example.com", "", "::1"} {
		_, err = guest.Pair(t.Context(), address, code.Text)
		refused(t, err, "Enter the address")
	}
	_, err = host.Pair(t.Context(), "127.0.0.1", code.Text)
	if err == nil {
		t.Error("paired with itself")
	}
	wrong := strings.Map(func(r rune) rune { return rune(letters[(strings.IndexRune(letters, r)+1)%32]) }, code.Text)
	// All at once, so that none can slip past the count.
	var all sync.WaitGroup
	for range 12 {
		all.Go(func() {
			if _, err := guest.Pair(t.Context(), "127.0.0.1", wrong); err == nil {
				t.Error("a wrong code worked")
			}
		})
	}
	all.Wait()
	if host.Showing() != nil {
		t.Error("it can still be guessed")
	}
	_, err = guest.Pair(t.Context(), "127.0.0.1", code.Text)
	if err == nil || len(host.Peers()) != 0 || len(guest.Peers()) != 0 {
		t.Error("the right code still works after too many wrong ones", err)
	}
	// One that is too old doesn't work either.
	code, _ = host.ShowCode()
	host.mu.Lock()
	host.offer.Until = time.Now().Add(-time.Second)
	host.mu.Unlock()
	if _, err = guest.Pair(t.Context(), "127.0.0.1", code.Text); err == nil {
		t.Error("an old code worked")
	}
}

// Somebody in between has a connection to each side, and passes on all that is said.
func TestInBetween(t *testing.T) {
	host := start(t, "Host", freePort(t))
	guest := start(t, "Guest", freePort(t))
	code, err := host.ShowCode()
	if err != nil {
		t.Fatal(err)
	}
	key, _ := NewKey()
	own, _ := certificate(key)
	anyone := func(string, string) error { return nil }
	door, err := net.Listen("tcp4", guest.bind(guest.port))
	if err != nil {
		t.Fatal(err)
	}
	defer door.Close()
	heard := make(chan string, 1)
	go func() {
		c, err := door.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		a := &link{Conn: tls.Server(c, settings(own, anyone, pairProtocol))}
		raw, err := net.Dial("tcp4", host.bind(host.port))
		if err != nil {
			return
		}
		defer raw.Close()
		b := &link{Conn: tls.Client(raw, settings(own, anyone, pairProtocol))}
		m, _ := a.receive(hurry)
		b.send(m)
		m, _ = b.receive(hurry)
		heard <- m.Kind + " " + m.Text
		m.Kind, m.Text = "yes", "" // the best that it can do
		a.send(m)
		a.receive(time.Second)
	}()
	_, err = guest.Pair(t.Context(), "127.0.0.1", code.Text)
	refused(t, err, "couldn't prove")
	if got := <-heard; got != "no wrong" {
		t.Error("the host said", got)
	}
	if len(host.Peers()) != 0 || len(guest.Peers()) != 0 {
		t.Error("they were paired")
	}
}

func TestSend(t *testing.T) {
	host, guest := paired(t)
	heard, gone := make(chan string, 100), make(chan string, 4)
	host.about.Heard = func(from Peer, what string, body json.RawMessage) {
		heard <- from.Name + " " + what + " " + string(body)
	}
	host.about.Gone = func(id string) { gone <- id }
	host.restart(t)
	until(t, "online", online(host, guest))
	to := guest.Peers()[0].ID
	var all sync.WaitGroup
	for range 20 { // at once, and none of them mixed up
		all.Go(func() {
			if err := guest.Send(to, "build", strings.Repeat("x", 200_000)); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	for range 20 {
		if got := <-heard; got != `Desk build "`+strings.Repeat("x", 200_000)+`"` {
			t.Fatal(got[:40])
		}
	}
	if err := guest.Send(to, "build", strings.Repeat("x", maxMessage)); err == nil {
		t.Error("sent something too long")
	}
	guest.Close()
	if id := <-gone; id != guest.id {
		t.Error(id)
	}
	if err := host.Send(guest.id, "x", 1); err != ErrGone {
		t.Error(err)
	}
}

// A computer that isn't paired, and one that takes the place of one that is.
func TestStrangers(t *testing.T) {
	host, guest := paired(t)
	stranger, _ := NewKey()
	own, _ := certificate(stranger)
	anyone := func(string, string) error { return nil }
	for _, protocol := range []string{linkProtocol, pairProtocol, "http/1.1", ""} {
		c, err := net.Dial("tcp4", host.bind(host.port))
		if err != nil {
			t.Fatal(err)
		}
		config := settings(own, anyone, protocol)
		if protocol == "" {
			config.NextProtos = nil
		}
		l := &link{Conn: tls.Client(c, config)}
		l.send(message{Kind: "hello"})
		if m, err := l.receive(2 * time.Second); err == nil {
			t.Errorf("%q was let in: %+v", protocol, m)
		}
		l.Close()
	}
	// Without any key, or with an older TLS.
	for name, config := range map[string]*tls.Config{
		"no key":  {InsecureSkipVerify: true, NextProtos: []string{linkProtocol}},
		"old TLS": {InsecureSkipVerify: true, NextProtos: []string{linkProtocol}, MaxVersion: tls.VersionTLS12, Certificates: []tls.Certificate{own}},
	} {
		c, err := tls.Dial("tcp4", host.bind(host.port), config)
		if err == nil {
			c.SetReadDeadline(time.Now().Add(2 * time.Second))
			if _, err = c.Read(make([]byte, 1)); err == nil {
				t.Error(name, "was let in")
			}
			c.Close()
		}
	}
	host.Close()
	fake := start(t, "Studio", host.port)
	if _, err := fake.ShowCode(); err != nil {
		t.Fatal(err)
	}
	_, err := guest.dial(t.Context(), "127.0.0.1", linkProtocol, func(id, _ string) error {
		if id != host.id {
			return errors.New("another computer")
		}
		return nil
	})
	if err == nil {
		t.Error("it trusts another computer with the same name")
	}
	time.Sleep(1500 * time.Millisecond)
	if guest.Peers()[0].Online {
		t.Error("it is connected to another computer")
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{" a\nb\u202e ": "ab", "": "A computer", strings.Repeat("é", 60): strings.Repeat("é", 40)} {
		if got := cleanName(in); got != want {
			t.Errorf("%q gave %q", in, got)
		}
	}
	if code, err := cleanCode(" ulive-1234x "); err == nil {
		t.Error(code)
	}
	if code, err := cleanCode("oi l23-45678"); err != nil || code != "0112345678" {
		t.Error(code, err)
	}
	for address, want := range map[string]bool{"192.168.1.4:1": true, "100.100.1.1:1": true, "169.254.1.1:1": true, "8.8.8.8:1": false, "100.1.1.1:1": false} {
		a, _ := net.ResolveTCPAddr("tcp4", address)
		if nearby(a) != want {
			t.Error(address)
		}
	}
}

// Whoever ends it, both have to hear, so that nothing stays allowed.
func TestForgotten(t *testing.T) {
	host, guest := paired(t)
	forgotten := make(chan string, 4)
	host.about.Forget = func(id string) error { forgotten <- id; return nil }
	host.restart(t)
	until(t, "online", online(host, guest))
	guest.restart(t) // going away isn't the same
	until(t, "online", online(host, guest))
	if len(forgotten) != 0 {
		t.Fatal("forgot a computer that only closed")
	}
	if err := guest.Unpair(guest.Peers()[0].ID); err != nil {
		t.Fatal(err)
	}
	select {
	case id := <-forgotten:
		if id != guest.id {
			t.Error(id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("never heard")
	}
}

// A computer that was away doesn't hear that it was unpaired, so a new pairing has to start
// with nothing allowed on both sides.
func TestPairedAgain(t *testing.T) {
	host, guest := paired(t)
	guest.Close()
	if err := host.Unpair(host.Peers()[0].ID); err != nil {
		t.Fatal(err)
	}
	var forgot []string
	fail := error(nil)
	forget := func(id string) error { forgot = append(forgot, id); return fail }
	host.about.Forget, guest.about.Forget = forget, forget
	host.restart(t)
	guest.restart(t)
	again := func() error {
		code, err := host.ShowCode()
		if err != nil {
			t.Fatal(err)
		}
		_, err = guest.Pair(t.Context(), "127.0.0.1", code.Text)
		return err
	}
	fail = errors.New("the disk is full")
	if again() == nil || len(host.Peers()) != 0 {
		t.Error("paired, though it couldn't take back what was allowed")
	}
	forgot, fail = nil, nil
	if err := again(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(forgot, []string{guest.id, host.id}) {
		t.Error("still allowed:", forgot)
	}
	until(t, "online", online(host, guest))
}
