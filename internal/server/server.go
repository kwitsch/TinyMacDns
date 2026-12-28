// Package server answers DNS queries for the names and addresses of the known hosts.
package server

import (
	"context"
	"log/slog"
	"math"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

const (
	reverseSuffix   = ".in-addr.arpa"
	shutdownTimeout = 2 * time.Second
)

// Directory knows the hosts. Names are in lower case and have no trailing dot.
type Directory interface {
	Addr(name string) (netip.Addr, bool)
	Name(addr netip.Addr) (string, bool)
}

// Server is a DNS server for A and PTR queries.
type Server struct {
	directory Directory
	ttl       uint32
}

// New returns a server whose answers are valid for ttl.
func New(directory Directory, ttl time.Duration) *Server {
	return &Server{
		directory: directory,
		ttl:       uint32(min(max(ttl/time.Second, 0), math.MaxInt32)),
	}
}

// Serve answers queries on both sockets until ctx is done or one of them fails. It closes both.
func (s *Server) Serve(ctx context.Context, udp net.PacketConn, tcp net.Listener) error {
	servers := []*dns.Server{
		{PacketConn: udp, Handler: s, UDPSize: dns.MaxMsgSize},
		{Listener: tcp, Handler: s},
	}
	results := make(chan error, len(servers))

	var running sync.WaitGroup

	for _, srv := range servers {
		running.Go(func() { results <- srv.ActivateAndServe() })
	}

	var err error

	select {
	case <-ctx.Done():
	case err = <-results:
	}

	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()

	for _, srv := range servers {
		// It fails for a server that did not start yet or has already ended. Closing the sockets stops those.
		_ = srv.ShutdownContext(stopCtx)
	}

	_ = udp.Close()
	_ = tcp.Close()

	running.Wait()

	return err
}

// ServeDNS answers one query.
func (s *Server) ServeDNS(w dns.ResponseWriter, request *dns.Msg) {
	if err := w.WriteMsg(s.reply(request)); err != nil {
		slog.Debug("reply not sent", "client", w.RemoteAddr().String(), "error", err)
	}
}

func (s *Server) reply(request *dns.Msg) *dns.Msg {
	reply := new(dns.Msg)

	if len(request.Question) != 1 {
		return reply.SetRcodeFormatError(request)
	}

	reply.SetReply(request)

	question := request.Question[0]
	name := strings.TrimSuffix(strings.ToLower(question.Name), ".")
	header := dns.RR_Header{Name: question.Name, Rrtype: question.Qtype, Class: dns.ClassINET, Ttl: s.ttl}

	switch question.Qtype {
	case dns.TypeA:
		if addr, ok := s.directory.Addr(name); ok {
			reply.Answer = []dns.RR{&dns.A{Hdr: header, A: addr.AsSlice()}}
		} else {
			reply.Rcode = dns.RcodeNameError
		}
	case dns.TypePTR:
		if host, ok := s.reverse(name); ok {
			reply.Answer = []dns.RR{&dns.PTR{Hdr: header, Ptr: dns.Fqdn(host)}}
		} else {
			reply.Rcode = dns.RcodeNameError
		}
	}

	slog.Debug("query", "name", question.Name, "type", dns.TypeToString[question.Qtype],
		"answers", len(reply.Answer), "rcode", dns.RcodeToString[reply.Rcode])

	return reply
}

// reverse returns the host of a name such as 10.0.168.192.in-addr.arpa.
func (s *Server) reverse(name string) (string, bool) {
	reversed, ok := strings.CutSuffix(name, reverseSuffix)
	if !ok {
		return "", false
	}

	labels := strings.Split(reversed, ".")
	slices.Reverse(labels)

	addr, err := netip.ParseAddr(strings.Join(labels, "."))
	if err != nil {
		return "", false
	}

	return s.directory.Name(addr)
}
