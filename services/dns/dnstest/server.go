// Package dnstest is a nameserver on this computer, so that tests never ask
// the internet.
package dnstest

import (
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
	"github.com/newclarity/valjean/services/dns"
)

// Server answers from a zone file.
type Server struct {
	// Zone gives the text to answer from, which may change between questions.
	Zone func() string
	addr string
}

// New starts a server that answers over UDP and TCP.
func New(t testing.TB, zone func() string) *Server {
	t.Helper()
	s := &Server{Zone: zone}
	packets, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.addr = packets.LocalAddr().String()
	listener, err := net.Listen("tcp", s.addr)
	if err != nil {
		t.Fatal(err)
	}
	for _, srv := range []*mdns.Server{
		{PacketConn: packets, Handler: mdns.HandlerFunc(s.serve)},
		{Listener: listener, Handler: mdns.HandlerFunc(s.serve)},
	} {
		started := make(chan struct{})
		srv.NotifyStartedFunc = func() { close(started) }
		go func() {
			err := srv.ActivateAndServe()
			if err != nil {
				t.Log(err)
			}
		}()
		<-started
		t.Cleanup(func() {
			err := srv.Shutdown()
			if err != nil {
				t.Log(err)
			}
		})
	}
	return s
}

// Client asks only this server.
func (s *Server) Client() *dns.Client {
	return &dns.Client{Servers: []string{s.addr}, Timeout: 2 * time.Second, Tries: 2, Wait: time.Microsecond}
}

// Use makes the server answer every question that Valjean's commands ask.
func (s *Server) Use(t testing.TB) {
	real := dns.Default
	dns.Default = s.Client()
	t.Cleanup(func() { dns.Default = real })
}

func (s *Server) serve(w mdns.ResponseWriter, req *mdns.Msg) {
	reply := new(mdns.Msg)
	reply.SetReply(req)
	q := req.Question[0]
	name := strings.ToLower(q.Name)
	exists := false
	parser := mdns.NewZoneParser(strings.NewReader("$TTL 300\n"+s.Zone()), ".", "")
	var all []mdns.RR
	for rr, ok := parser.Next(); ok; rr, ok = parser.Next() {
		all = append(all, rr)
	}
	if parser.Err() != nil {
		reply.Rcode = mdns.RcodeServerFailure
	}
	match := func(owner string) {
		for _, rr := range all {
			h := rr.Header()
			exists = exists || strings.HasSuffix("."+strings.ToLower(h.Name), "."+owner)
			if strings.ToLower(h.Name) != owner || h.Rrtype != q.Qtype && h.Rrtype != mdns.TypeCNAME {
				continue
			}
			out := mdns.Copy(rr)
			out.Header().Name = q.Name
			reply.Answer = append(reply.Answer, out)
		}
	}
	match(name)
	if !exists {
		_, above, _ := strings.Cut(name, ".")
		if slices.ContainsFunc(all, func(rr mdns.RR) bool { return rr.Header().Name == "*."+above }) {
			match("*." + above)
			exists = true
		}
	}
	if !exists && reply.Rcode == mdns.RcodeSuccess {
		reply.Rcode = mdns.RcodeNameError
	}
	if _, udp := w.RemoteAddr().(*net.UDPAddr); udp {
		reply.Truncate(512)
	}
	err := w.WriteMsg(reply)
	if err != nil {
		panic(err)
	}
}
