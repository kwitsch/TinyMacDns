package server

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/miekg/dns"
)

type fakeDirectory struct{}

func (fakeDirectory) Addr(name string) (netip.Addr, bool) {
	return netip.MustParseAddr("192.168.0.10"), name == "examplepc1"
}

func (fakeDirectory) Name(addr netip.Addr) (string, bool) {
	return "examplepc1", addr == netip.MustParseAddr("192.168.0.10")
}

// start serves on free local ports and returns their addresses.
func start(ctx context.Context, t *testing.T) (udpAddr, tcpAddr string, result <-chan error) {
	t.Helper()

	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)

	go func() { done <- New(fakeDirectory{}, 5*time.Minute).Serve(ctx, udp, tcp) }()

	return udp.LocalAddr().String(), tcp.Addr().String(), done
}

func TestAnswers(t *testing.T) {
	t.Parallel()

	udpAddr, tcpAddr, _ := start(t.Context(), t)

	tests := []struct {
		name   string
		qtype  uint16
		rcode  int
		answer string
	}{
		{"examplepc1.", dns.TypeA, dns.RcodeSuccess, "examplepc1.\t300\tIN\tA\t192.168.0.10"},
		{"ExamplePC1.", dns.TypeA, dns.RcodeSuccess, "ExamplePC1.\t300\tIN\tA\t192.168.0.10"},
		{"other.", dns.TypeA, dns.RcodeNameError, ""},
		{"10.0.168.192.in-addr.arpa.", dns.TypePTR, dns.RcodeSuccess, "10.0.168.192.in-addr.arpa.\t300\tIN\tPTR\texamplepc1."},
		{"10.0.168.192.IN-ADDR.ARPA.", dns.TypePTR, dns.RcodeSuccess, "10.0.168.192.IN-ADDR.ARPA.\t300\tIN\tPTR\texamplepc1."},
		{"11.0.168.192.in-addr.arpa.", dns.TypePTR, dns.RcodeNameError, ""},
		{"0.168.192.in-addr.arpa.", dns.TypePTR, dns.RcodeNameError, ""},
		{"examplepc1.", dns.TypePTR, dns.RcodeNameError, ""},
		// The name exists, but not with this type.
		{"examplepc1.", dns.TypeAAAA, dns.RcodeSuccess, ""},
	}

	for network, addr := range map[string]string{"udp": udpAddr, "tcp": tcpAddr} {
		for _, test := range tests {
			t.Run(network+" "+dns.TypeToString[test.qtype]+" "+test.name, func(t *testing.T) {
				t.Parallel()

				client := &dns.Client{Net: network}

				reply, _, err := client.Exchange(new(dns.Msg).SetQuestion(test.name, test.qtype), addr)
				if err != nil {
					t.Fatal(err)
				}

				if reply.Rcode != test.rcode {
					t.Errorf("got rcode %s, want %s", dns.RcodeToString[reply.Rcode], dns.RcodeToString[test.rcode])
				}

				var answer string
				if len(reply.Answer) > 0 {
					answer = reply.Answer[0].String()
				}

				if answer != test.answer {
					t.Errorf("got %q, want %q", answer, test.answer)
				}
			})
		}
	}
}

func TestQueryWithoutQuestion(t *testing.T) {
	t.Parallel()

	reply := New(fakeDirectory{}, time.Minute).reply(new(dns.Msg))
	if reply.Rcode != dns.RcodeFormatError {
		t.Errorf("got rcode %s", dns.RcodeToString[reply.Rcode])
	}
}

func TestServeStopsWithContext(t *testing.T) {
	t.Parallel()

	// Also when it is canceled before the servers have started.
	for _, wait := range []time.Duration{0, 100 * time.Millisecond} {
		ctx, cancel := context.WithCancel(t.Context())
		udpAddr, tcpAddr, result := start(ctx, t)

		time.Sleep(wait)
		cancel()

		select {
		case err := <-result:
			if err != nil {
				t.Errorf("got error %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("still running")
		}

		udp, err := net.ListenPacket("udp", udpAddr)
		if err != nil {
			t.Errorf("UDP port is still in use: %v", err)
		} else {
			_ = udp.Close()
		}

		tcp, err := net.Listen("tcp", tcpAddr)
		if err != nil {
			t.Errorf("TCP port is still in use: %v", err)
		} else {
			_ = tcp.Close()
		}
	}
}

func TestServeReportsFailure(t *testing.T) {
	t.Parallel()

	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	_ = tcp.Close()

	if err := New(fakeDirectory{}, time.Minute).Serve(t.Context(), udp, tcp); err == nil {
		t.Error("got no error although the listener is closed")
	}
}
