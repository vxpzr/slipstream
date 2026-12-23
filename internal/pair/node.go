package pair

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/tls"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	codeLasts = 5 * time.Minute
	codeTries = 5
	hurry     = 10 * time.Second // for everything before two computers know each other
	maxGuests = 16
)

// Peer is a computer that this one is paired with.
type Peer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	System  string `json:"system"`
	Address string `json:"address,omitempty"` // where it was last, if this one connects to it
	Calls   bool   `json:"calls"`             // it connects to this one, and not the other way
	Online  bool   `json:"online"`
	Problem string `json:"problem,omitempty"`
}

// Code is what the other computer has to be given.
type Code struct {
	Text    string    `json:"text"`
	Address string    `json:"address"`
	Until   time.Time `json:"until"`
}

type offer struct {
	Code
	tries int
}

// Config is what a Node needs to know.
type Config struct {
	Name, System string
	Key          ed25519.PrivateKey
	Peers        []Peer
	Save         func([]Peer) error
	Changed      func()     // something that Peers or Showing return is different
	Paired       func(Peer) // somebody used the code
	// Heard is given what a paired computer sends, one after the other. The next message
	// waits until it returns.
	Heard func(from Peer, what string, body json.RawMessage)
	Gone  func(id string) // the connection to a paired computer ended
	// Forget takes back everything that a computer was allowed. It is asked to when the other
	// computer ends the pairing, and before every new one: whoever was away when the last one
	// ended never heard of it.
	Forget func(id string) error
	Local  bool // stay on this computer, for tests
	Port   int
}

// Node is this computer, as the others see it.
type Node struct {
	id     string
	about  Config
	own    tls.Certificate
	port   int
	local  bool
	ctx    context.Context
	cancel context.CancelFunc
	busy   sync.WaitGroup

	mu      sync.Mutex
	peers   []Peer
	links   map[string]*link
	callers map[string]context.CancelFunc
	offer   *offer
	tcp     net.Listener
	udp     net.PacketConn
}

// Start connects to the computers this one is paired with, and waits for those that
// connect to it. If there are none, it doesn't listen for anything.
func Start(about Config) (*Node, error) {
	own, err := certificate(about.Key)
	if err != nil {
		return nil, err
	}
	n := &Node{id: idOf(about.Key.Public().(ed25519.PublicKey)), about: about, own: own, port: about.Port, local: about.Local, links: map[string]*link{}, callers: map[string]context.CancelFunc{}}
	if n.port == 0 {
		n.port = Port
	}
	n.about.Name = cleanName(about.Name)
	for _, p := range about.Peers {
		p.Online, p.Problem = false, ""
		n.peers = append(n.peers, p)
	}
	n.ctx, n.cancel = context.WithCancel(context.Background())
	n.mu.Lock()
	for _, p := range n.peers {
		if !p.Calls {
			n.call(p.ID)
		}
	}
	n.mu.Unlock()
	n.busy.Go(func() { // another copy of Slipstream may have the port, and close later
		for {
			n.mu.Lock()
			_ = n.listen()
			n.mu.Unlock()
			if !pause(n.ctx, 10*time.Second) {
				return
			}
		}
	})
	return n, nil
}

func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// Close ends every connection.
func (n *Node) Close() {
	n.cancel()
	n.mu.Lock()
	n.offer = nil
	n.peers = nil // so that listen stops
	_ = n.listen()
	for _, l := range n.links {
		l.Close()
	}
	n.mu.Unlock()
	n.busy.Wait()
}

func (n *Node) Peers() []Peer {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.list()
}

func (n *Node) list() []Peer {
	out := append([]Peer{}, n.peers...)
	for i := range out {
		out[i].Online = n.links[out[i].ID] != nil
	}
	return out
}

func (n *Node) find(id string) *Peer {
	for i := range n.peers {
		if n.peers[i].ID == id {
			return &n.peers[i]
		}
	}
	return nil
}

func (n *Node) save() error {
	kept := append([]Peer{}, n.peers...)
	for i := range kept {
		kept[i].Online, kept[i].Problem = false, ""
	}
	return n.about.Save(kept)
}

// listen opens the port if there is a code to use or somebody who may connect, and closes
// it otherwise. n.mu is held.
func (n *Node) listen() error {
	needed := n.showing() != nil || slices.ContainsFunc(n.peers, func(p Peer) bool { return p.Calls })
	if !needed && n.tcp != nil {
		n.tcp.Close()
		n.udp.Close()
		n.tcp, n.udp = nil, nil
	}
	if !needed || n.tcp != nil || n.ctx.Err() != nil {
		return nil
	}
	tcp, err := net.Listen("tcp4", n.bind(n.port))
	if err != nil {
		return errors.New("Something else on this computer has the connection that Slipstream needs. It may be another Slipstream window.")
	}
	udp, err := net.ListenPacket("udp4", n.bind(n.port))
	if err != nil {
		tcp.Close()
		return err
	}
	n.tcp, n.udp = tcp, udp
	n.busy.Go(func() { n.accept(tcp) })
	n.busy.Go(func() { n.answer(udp) })
	return nil
}

// showing is the code that can be used now. n.mu is held.
func (n *Node) showing() *offer {
	if n.offer != nil && (n.offer.tries <= 0 || time.Now().After(n.offer.Until)) {
		n.offer = nil
	}
	return n.offer
}

// Showing is the code that can be used now, if there is one.
func (n *Node) Showing() *Code {
	n.mu.Lock()
	defer n.mu.Unlock()
	if o := n.showing(); o != nil {
		code := o.Code
		return &code
	}
	return nil
}

// ShowCode makes a code that another computer can use once, for a few minutes.
func (n *Node) ShowCode() (*Code, error) {
	address := n.Address()
	n.mu.Lock()
	defer n.mu.Unlock()
	made := &offer{Code{newCode(), address, time.Now().Add(codeLasts)}, codeTries}
	n.offer = made
	if err := n.listen(); err != nil {
		n.offer = nil
		return nil, err
	}
	time.AfterFunc(codeLasts+time.Second, func() { n.withdraw(made) })
	code := made.Code
	return &code, nil
}

// HideCode takes the code back.
func (n *Node) HideCode() {
	n.mu.Lock()
	made := n.offer
	n.mu.Unlock()
	n.withdraw(made)
}

func (n *Node) withdraw(made *offer) {
	n.mu.Lock()
	mine := made != nil && n.offer == made
	if mine {
		n.offer = nil
	}
	_ = n.listen()
	n.mu.Unlock()
	if mine {
		n.about.Changed()
	}
}

func (n *Node) accept(listener net.Listener) {
	guests := make(chan struct{}, maxGuests)
	for {
		c, err := listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			if !pause(n.ctx, 100*time.Millisecond) {
				return
			}
			continue
		}
		if !nearby(c.RemoteAddr()) {
			c.Close()
			continue
		}
		select {
		case guests <- struct{}{}:
			n.busy.Go(func() { n.welcome(c, sync.OnceFunc(func() { <-guests })) })
		default:
			c.Close()
		}
	}
}

// allowed is whether a computer may connect at all. It is asked before the other side can
// say anything.
func (n *Node) allowed(id, protocol string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	switch protocol {
	case linkProtocol:
		if p := n.find(id); p != nil && p.Calls {
			return nil
		}
	case pairProtocol:
		if id != n.id && n.showing() != nil {
			return nil
		}
	}
	return errors.New("not paired")
}

// welcome handles a computer that connects to this one. known is called when it is no
// longer a stranger, who can only take up one of a few places.
func (n *Node) welcome(c net.Conn, known func()) {
	defer known()
	defer c.Close()
	defer context.AfterFunc(n.ctx, func() { c.Close() })()
	c.SetDeadline(time.Now().Add(hurry))
	secure := tls.Server(c, settings(n.own, n.allowed, linkProtocol, pairProtocol))
	if secure.HandshakeContext(n.ctx) != nil {
		return
	}
	state := secure.ConnectionState()
	id, err := peerOf(state)
	if err != nil {
		return
	}
	l := &link{Conn: secure}
	if state.NegotiatedProtocol == pairProtocol {
		n.pairAsHost(l, state, id)
		return
	}
	known()
	n.talk(l, id)
}

func (n *Node) hello(kind string) message {
	return message{Kind: kind, Name: n.about.Name, System: n.about.System}
}

func (n *Node) pairAsHost(l *link, state tls.ConnectionState, id string) {
	first, err := l.receive(hurry)
	if err != nil || first.Kind != "pair" {
		return
	}
	n.mu.Lock()
	made := n.showing()
	if made == nil {
		n.mu.Unlock()
		l.send(message{Kind: "no", Text: "expired"})
		return
	}
	made.tries-- // before looking, so that trying many at once doesn't give more tries
	last := made.tries == 0
	n.mu.Unlock()

	want, own, err := proofs(made.Text, state, id, n.id)
	if err != nil {
		return
	}
	if !hmac.Equal(want, first.Proof) {
		if last {
			n.withdraw(made)
		}
		l.send(message{Kind: "no", Text: "wrong"})
		return
	}
	n.mu.Lock()
	good := n.offer == made && time.Now().Before(made.Until)
	if good {
		n.offer = nil // it has been used, whatever comes next
	}
	n.mu.Unlock()
	if !good {
		l.send(message{Kind: "no", Text: "expired"})
		return
	}
	answer := n.hello("yes")
	answer.Proof = own
	if err = l.send(answer); err == nil {
		var done message
		if done, err = l.receive(hurry); err == nil && done.Kind != "done" {
			err = errors.New("it stopped")
		}
	}
	peer := Peer{ID: id, Name: cleanName(first.Name), System: cleanSystem(first.System), Calls: true}
	if err == nil {
		err = n.add(peer)
	}
	n.mu.Lock()
	_ = n.listen()
	n.mu.Unlock()
	n.about.Changed()
	if err == nil {
		l.send(message{Kind: "saved"})
		n.about.Paired(peer)
	}
}

func (n *Node) add(peer Peer) error {
	if n.about.Forget != nil { // without the lock, because it may ask who is paired
		if err := n.about.Forget(peer.ID); err != nil {
			return err
		}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	before := n.peers
	n.peers = append(slices.DeleteFunc(slices.Clone(before), func(p Peer) bool { return p.ID == peer.ID }), peer)
	if err := n.save(); err != nil {
		n.peers = before
		return err
	}
	if stop := n.callers[peer.ID]; stop != nil {
		stop()
		delete(n.callers, peer.ID)
	}
	if !peer.Calls {
		n.call(peer.ID)
	}
	return nil
}

// Pair connects to a computer that is showing a code.
func (n *Node) Pair(ctx context.Context, address, code string) (*Peer, error) {
	code, err := cleanCode(code)
	if err != nil {
		return nil, err
	}
	address = strings.TrimSpace(address)
	if ip, err := netip.ParseAddr(address); err != nil || !ip.Is4() || !nearby(net.TCPAddrFromAddrPort(netip.AddrPortFrom(ip, 1))) {
		return nil, errors.New("Enter the address that the other computer shows, such as 192.168.1.20.")
	}
	var id string
	l, err := n.dial(ctx, address, pairProtocol, func(other, _ string) error {
		if other == n.id {
			return errors.New("itself")
		}
		id = other
		return nil
	})
	if id == "" && err != nil {
		return nil, errors.New("Nothing answered there. Check that the other computer is showing a code, and that both are on the same network. Its firewall may also be in the way.")
	}
	if err != nil {
		return nil, errOther
	}
	defer l.Close()
	defer context.AfterFunc(ctx, func() { l.Close() })()
	mine, theirs, err := proofs(code, l.Conn.(*tls.Conn).ConnectionState(), n.id, id)
	if err != nil {
		return nil, err
	}
	first := n.hello("pair")
	first.Proof = mine
	if err := l.send(first); err != nil {
		return nil, errOther
	}
	answer, err := l.receive(hurry)
	switch {
	case err != nil:
		return nil, errOther
	case answer.Kind == "no" && answer.Text == "wrong":
		return nil, errors.New("That isn't the code. Check it, then try again. After a few wrong tries it stops working.")
	case answer.Kind == "no":
		return nil, errors.New("That code doesn't work any more. Show a new one on the other computer.")
	case answer.Kind != "yes" || !hmac.Equal(theirs, answer.Proof):
		return nil, errors.New("The other computer couldn't prove that it knows the code, so they weren't paired. Somebody on your network may be pretending to be it.")
	}
	if err := l.send(message{Kind: "done"}); err != nil {
		return nil, errOther
	}
	if saved, err := l.receive(hurry); err != nil || saved.Kind != "saved" {
		return nil, errOther
	}
	peer := Peer{ID: id, Name: cleanName(answer.Name), System: cleanSystem(answer.System), Address: address}
	if err := n.add(peer); err != nil {
		return nil, err
	}
	n.about.Changed()
	return &peer, nil
}

var errOther = errors.New("The other computer stopped answering. Show a new code there, then try again.")

func (n *Node) dial(ctx context.Context, address, protocol string, check func(id, protocol string) error) (*link, error) {
	ctx, cancel := context.WithTimeout(ctx, hurry)
	defer cancel()
	c, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp4", net.JoinHostPort(address, strconv.Itoa(n.port)))
	if err != nil {
		return nil, err
	}
	secure := tls.Client(c, settings(n.own, func(id, got string) error {
		if got != protocol {
			return errors.New("another protocol")
		}
		return check(id, got)
	}, protocol))
	if err := secure.HandshakeContext(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return &link{Conn: secure}, nil
}

// ErrGone is for a computer that there is no connection to.
var ErrGone = errors.New("The other computer isn't connected.")

// Send gives a paired computer something to do or to know.
func (n *Node) Send(id, what string, body any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	n.mu.Lock()
	l := n.links[id]
	n.mu.Unlock()
	if l == nil {
		return ErrGone
	}
	if err := l.send(message{Kind: "work", Text: what, Body: data}); err == errTooLong {
		return err
	} else if err != nil {
		l.Close() // half a message may be on its way, so nothing more can follow
		return ErrGone
	}
	return nil
}

// Unpair forgets a computer. It takes effect here at once, and there as soon as it hears.
func (n *Node) Unpair(id string) error {
	n.mu.Lock()
	l := n.links[id]
	stop, err := n.remove(id)
	n.mu.Unlock()
	if err != nil {
		return err
	}
	if l != nil {
		l.send(message{Kind: "bye"}) // before stop, which ends the connection
		l.Close()
	}
	stop()
	n.about.Changed()
	return nil
}

// remove takes a computer off the list. stop ends the connection to it. n.mu is held.
func (n *Node) remove(id string) (stop func(), err error) {
	before := n.peers
	n.peers = slices.DeleteFunc(slices.Clone(before), func(p Peer) bool { return p.ID == id })
	if err := n.save(); err != nil {
		n.peers = before
		return nil, err
	}
	stop = func() {}
	if cancel := n.callers[id]; cancel != nil {
		stop = cancel
		delete(n.callers, id)
	}
	delete(n.links, id)
	return stop, n.listen()
}

// call stays connected to a computer for as long as they are paired. n.mu is held.
func (n *Node) call(id string) {
	ctx, cancel := context.WithCancel(n.ctx)
	n.callers[id] = cancel
	n.busy.Go(func() {
		defer cancel()
		wait := time.Second
		for ctx.Err() == nil {
			if n.reach(ctx, id) {
				wait = time.Second
			}
			if !pause(ctx, wait) {
				return
			}
			wait = min(2*wait, 30*time.Second)
		}
	})
}

// reach connects to a computer where it was last, or else looks for it. It returns once
// the connection has ended, and whether there was one.
func (n *Node) reach(ctx context.Context, id string) bool {
	n.mu.Lock()
	p := n.find(id)
	if p == nil {
		n.mu.Unlock()
		return false
	}
	address := p.Address
	n.mu.Unlock()
	check := func(other, _ string) error {
		if other != id {
			return errors.New("another computer")
		}
		return nil
	}
	l, err := n.dial(ctx, address, linkProtocol, check)
	if err != nil && ctx.Err() == nil {
		found := ""
		_ = n.search(ctx, id, 1200*time.Millisecond, func(f Found) bool { found = f.Address; return false })
		if found == "" || found == address {
			return false
		}
		address = found
		if l, err = n.dial(ctx, address, linkProtocol, check); err != nil {
			return false
		}
	}
	if err != nil {
		return false
	}
	defer l.Close()
	defer context.AfterFunc(ctx, func() { l.Close() })()
	n.mu.Lock()
	if p := n.find(id); p != nil && p.Address != address {
		p.Address = address
		_ = n.save()
	}
	n.mu.Unlock()
	return n.talk(l, id)
}

// talk is the conversation of two computers that are paired. It returns when it is over,
// and whether they got to speak.
func (n *Node) talk(l *link, id string) bool {
	if l.send(n.hello("hello")) != nil {
		return false
	}
	first, err := l.receive(hurry)
	if err != nil || first.Kind != "hello" {
		// TLS only tells the one who connects that it was refused once it listens.
		refused := err != nil && strings.Contains(err.Error(), "remote error: tls")
		n.trouble(id, refused)
		return false
	}
	n.mu.Lock()
	p := n.find(id)
	if p == nil || n.ctx.Err() != nil { // unpaired in the meantime
		n.mu.Unlock()
		return false
	}
	p.Problem = ""
	if name, system := cleanName(first.Name), cleanSystem(first.System); p.Name != name || p.System != system {
		p.Name, p.System = name, system
		_ = n.save()
	}
	old := n.links[id]
	n.links[id] = l
	n.mu.Unlock()
	if old != nil {
		old.Close()
	}
	n.about.Changed()

	stop := make(chan struct{})
	defer close(stop)
	n.busy.Go(func() {
		tick := time.NewTicker(beatEvery)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				if l.send(message{Kind: "beat"}) != nil {
					l.Close()
					return
				}
			}
		}
	})
	forgotten := false
	for {
		m, err := l.receive(silentLimit)
		if err != nil {
			break
		}
		if m.Kind == "work" && n.about.Heard != nil {
			n.mu.Lock()
			p := n.find(id)
			ok := p != nil && n.links[id] == l // and not unpaired since
			var from Peer
			if ok {
				from = *p
			}
			n.mu.Unlock()
			if !ok {
				break
			}
			n.about.Heard(from, m.Text, m.Body)
		}
		if m.Kind == "bye" {
			n.mu.Lock()
			if n.links[id] == l {
				if stop, err := n.remove(id); err == nil {
					defer stop()
					forgotten = true
				}
			}
			n.mu.Unlock()
			break
		}
	}
	n.mu.Lock()
	replaced := n.links[id] != nil && n.links[id] != l
	if !replaced {
		delete(n.links, id)
	}
	n.mu.Unlock()
	if forgotten && n.about.Forget != nil {
		if err := n.about.Forget(id); err != nil {
			log.Printf("taking back what a computer was allowed: %v", err)
		}
	}
	if n.about.Gone != nil {
		n.about.Gone(id) // even if there is a new connection: what was going on is lost
	}
	n.about.Changed()
	return true
}

func (n *Node) trouble(id string, refused bool) {
	if !refused {
		return
	}
	n.mu.Lock()
	p := n.find(id)
	change := p != nil && p.Problem == ""
	if change {
		p.Problem = "It doesn't know this computer any more. Unpair it, then pair them again."
	}
	n.mu.Unlock()
	if change {
		n.about.Changed()
	}
}
