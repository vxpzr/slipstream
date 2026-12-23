package pair

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"time"
)

// Port is where a computer that shows a code, or has shown one, can be reached.
const Port = 47815

// ask is sent to every computer on the network. It is as long as an answer can get, so
// nobody can use an answer to flood somebody else.
type ask struct {
	Slipstream int    `json:"slipstream"`
	Nonce      string `json:"nonce"`
	Want       string `json:"want"` // a computer that is paired, or nothing for any that shows a code
	Room       string `json:"room"`
}

type reply struct {
	Nonce  string `json:"nonce"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	System string `json:"system"`
}

const askLength = 512

// Found is a computer that is showing a code. Its name is only what it says.
type Found struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	System  string `json:"system"`
	Address string `json:"address"`
}

// nearby is whether an address is on a network of one's own, and not on the internet.
func nearby(a net.Addr) bool {
	at, err := netip.ParseAddrPort(a.String())
	if err != nil {
		return false
	}
	ip := at.Addr().Unmap()
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || privateTunnel.Contains(ip)
}

var privateTunnel = netip.MustParsePrefix("100.64.0.0/10") // Tailscale and the like

// answer tells whoever asks that this computer is here, but only while it shows a code, or
// if they know its name already because they are paired.
func (n *Node) answer(socket net.PacketConn) {
	data := make([]byte, 2048)
	for {
		size, from, err := socket.ReadFrom(data)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		var q ask
		if err != nil || size < askLength || !nearby(from) || json.Unmarshal(data[:size], &q) != nil || q.Slipstream != 1 || len(q.Nonce) > 32 {
			continue
		}
		n.mu.Lock()
		here := q.Want == n.id || q.Want == "" && n.showing() != nil
		n.mu.Unlock()
		if here {
			out, _ := json.Marshal(reply{q.Nonce, n.id, n.about.Name, n.about.System})
			socket.WriteTo(out, from)
		}
	}
}

// search asks the network, and gives each answer to found until it returns false.
func (n *Node) search(ctx context.Context, want string, limit time.Duration, found func(Found) bool) error {
	socket, err := net.ListenPacket("udp4", n.bind(0))
	if err != nil {
		return err
	}
	defer socket.Close()
	defer context.AfterFunc(ctx, func() { socket.Close() })()
	raw := make([]byte, 8)
	rand.Read(raw)
	q := ask{Slipstream: 1, Nonce: hex.EncodeToString(raw), Want: want}
	data, _ := json.Marshal(q)
	q.Room = string(bytes.Repeat([]byte("."), askLength-len(data)))
	data, _ = json.Marshal(q)
	sent := false
	for _, ip := range n.everybody() {
		_, err := socket.WriteTo(data, &net.UDPAddr{IP: ip.AsSlice(), Port: n.port})
		sent = sent || err == nil
	}
	if !sent {
		return errors.New("This computer isn't on a network.")
	}
	socket.SetReadDeadline(time.Now().Add(limit))
	in := make([]byte, 2048)
	for {
		size, from, err := socket.ReadFrom(in)
		if err != nil {
			var late net.Error
			if errors.As(err, &late) && late.Timeout() {
				return ctx.Err()
			}
			return err
		}
		var r reply
		if json.Unmarshal(in[:size], &r) != nil || r.Nonce != q.Nonce || !nearby(from) || want != "" && r.ID != want {
			continue
		}
		host, _, _ := net.SplitHostPort(from.String())
		if !found(Found{r.ID, cleanName(r.Name), cleanSystem(r.System), host}) {
			return nil
		}
	}
}

// Find lists the computers on the network that are showing a code.
func (n *Node) Find(ctx context.Context) ([]Found, error) {
	list := []Found{}
	err := n.search(ctx, "", 1200*time.Millisecond, func(f Found) bool {
		if f.ID != n.id && len(list) < 20 && !slices.ContainsFunc(list, func(o Found) bool { return o.ID == f.ID }) {
			list = append(list, f)
		}
		return true
	})
	return list, err
}

// everybody lists the addresses that reach all of a network, for each one there is.
func (n *Node) everybody() []netip.Addr {
	if n.local {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}
	}
	var out []netip.Addr
	interfaces, _ := net.Interfaces()
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addresses, _ := i.Addrs()
		for _, a := range addresses {
			prefix, err := netip.ParsePrefix(a.String())
			if err != nil || !prefix.Addr().Is4() || !prefix.Addr().IsPrivate() {
				continue
			}
			last := prefix.Addr().As4()
			for bit := prefix.Bits(); bit < 32; bit++ {
				last[bit/8] |= 1 << (7 - bit%8)
			}
			out = append(out, netip.AddrFrom4(last))
		}
	}
	return out
}

// Address is this computer's own on the network, for when the other one can't find it.
func (n *Node) Address() string {
	if n.local {
		return "127.0.0.1"
	}
	// This picks a way out of here without sending anything.
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer c.Close()
	host, _, _ := net.SplitHostPort(c.LocalAddr().String())
	return host
}

func (n *Node) bind(port int) string {
	if n.local {
		return "127.0.0.1:" + strconv.Itoa(port)
	}
	return "0.0.0.0:" + strconv.Itoa(port)
}
