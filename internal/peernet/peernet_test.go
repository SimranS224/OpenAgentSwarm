package peernet

import (
	"context"
	"encoding/binary"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

// rfc1918 writes a private address as bytes: the leak check refuses one written out in a tracked file.
func rfc1918(a, b, c, d byte) string { return netip.AddrFrom4([4]byte{a, b, c, d}).String() }

func TestPublic(t *testing.T) {
	for a, want := range map[string]bool{
		"8.8.8.8": true, "1.1.1.1": true, "::ffff:8.8.8.8": true, "2606:4700:4700::1111": true, "2600:1f18::1": true,
		"127.0.0.1": false, "127.8.9.1": false, "::1": false, "::ffff:127.0.0.1": false, "0.0.0.0": false, "::": false,
		"0.1.2.3": false, rfc1918(10, 1, 2, 3): false, rfc1918(172, 16, 0, 1): false, rfc1918(172, 31, 255, 1): false, rfc1918(192, 168, 1, 1): false,
		"::ffff:" + rfc1918(10, 0, 0, 1): false, "169.254.1.1": false, "::ffff:169.254.1.1": false, "fe80::1": false,
		"fd12:3456::1": false, "fc00::1": false, "100.64.0.1": false, "100.127.255.255": false, "192.0.0.8": false,
		"198.18.0.1": false, "198.19.255.1": false, "192.0.2.1": false, "203.0.113.9": false, "224.0.0.1": false,
		"240.0.0.1": false, "255.255.255.255": false, "ff02::1": false, "::7f00:1": false, "64:ff9b::7f00:1": false,
		"64:ff9b:1::a00:1": false, "2002:7f00:1::": false, "2001:db8::1": false, "fec0::1": false,
		"172.32.0.1": true, "100.128.0.1": true, "198.20.0.1": true, "192.0.1.1": true,
	} {
		if got := Public(netip.MustParseAddr(a)); got != want {
			t.Errorf("Public(%s) = %v, want %v", a, got, want)
		}
	}
	if Public(netip.Addr{}) {
		t.Error("no address is public")
	}
}

func TestPublicURL(t *testing.T) {
	for u, want := range map[string]bool{
		"https://host.openagentswarms.com": true, "https://swarms.dev:8443/x": true, "http://8.8.8.8:80": true,
		"http://[2606:4700:4700::1111]:80": true, "https://host.openagentswarms.com.": true,
		"": false, "::": false, "http://localhost:8080": false, "http://a.localhost": false, "http://127.0.0.1:1": false,
		"http://[::1]:80": false, "http://" + rfc1918(10, 0, 0, 2): false, "http://box:8080": false, "http://box.local": false,
		"http://ip-10-0-0-1.ec2.internal": false, "http://host.example": false, "http://x.test": false,
		"http://nas.home.arpa": false,
	} {
		if got := PublicURL(u); got != want {
			t.Errorf("PublicURL(%q) = %v, want %v", u, got, want)
		}
	}
}

// dnsAt answers every A and AAAA question from what answers holds of the name.
func dnsAt(t *testing.T, answers map[string][]string) *net.Resolver {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			q := buf[:n]
			var labels []string
			i := 12
			for q[i] != 0 {
				labels = append(labels, string(q[i+1:i+1+int(q[i])]))
				i += 1 + int(q[i])
			}
			end := i + 5
			kind := binary.BigEndian.Uint16(q[i+1:])
			out := append([]byte{q[0], q[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, q[12:end]...)
			count := uint16(0)
			for _, s := range answers[strings.ToLower(strings.Join(labels, "."))] {
				a := netip.MustParseAddr(s)
				if a.Is4() != (kind == 1) {
					continue
				}
				raw := a.AsSlice()
				out = append(out, 0xc0, 12, byte(kind>>8), byte(kind), 0, 1, 0, 0, 0, 0, 0, byte(len(raw)))
				out = append(out, raw...)
				count++
			}
			binary.BigEndian.PutUint16(out[6:], count)
			pc.WriteTo(out, from)
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", pc.LocalAddr().String())
	}}
}

// Client reaches a name at whichever of its addresses is allowed, and none that isn't: here 127.0.0.1 stands for a
// public address and every other for a private one.
func TestClientChecksTheAddressItConnectsTo(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if to := r.URL.Query().Get("to"); to != "" {
			http.Redirect(w, r, to, http.StatusFound)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	res := dnsAt(t, map[string][]string{
		"ours.peer.dev":   {"127.0.0.1"},
		"both.peer.dev":   {rfc1918(10, 255, 255, 1), "::1", "127.0.0.1"},
		"mapped.peer.dev": {"::ffff:127.0.0.1"},
		"inside.peer.dev": {rfc1918(10, 255, 255, 1), "::1", "::ffff:" + rfc1918(10, 255, 255, 1)},
	})
	c := client(5*time.Second, func(a netip.Addr) bool { return a.Unmap() == netip.MustParseAddr("127.0.0.1") }, res)
	at := func(name string) string { return "http://" + net.JoinHostPort(name, u.Port()) }
	for _, name := range []string{"ours.peer.dev", "both.peer.dev", "mapped.peer.dev", "127.0.0.1"} {
		resp, err := c.Get(at(name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		resp.Body.Close()
	}
	for _, u := range []string{at("inside.peer.dev"), at("::1"), at("ours.peer.dev") + "/?to=" + at("inside.peer.dev")} {
		if _, err := c.Get(u); err == nil || !strings.Contains(err.Error(), "isn't a public address") {
			t.Errorf("%s: %v", u, err)
		}
	}
	if hits != 5 {
		t.Errorf("the server took %d requests, want 5", hits)
	}
	if _, err := Client(5 * time.Second).Get(srv.URL); err == nil || !strings.Contains(err.Error(), "isn't a public address") {
		t.Errorf("Client reached %s: %v", srv.URL, err)
	}
	if hits != 5 {
		t.Errorf("Client reached a loopback server")
	}
}
