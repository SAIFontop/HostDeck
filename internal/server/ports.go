package server

import (
	"fmt"
	"net"
	"strconv"

	"github.com/hostdeck/hostdeck/internal/blueprint"
	"github.com/hostdeck/hostdeck/internal/db"
)

// PortProbe reports whether a port is free on the host for the protocol (tcp|udp|both).
type PortProbe func(port int, protocol string) bool

// AllocatePorts assigns one port per spec, starting at the spec default and counting up,
// skipping ports in taken (allocated to other servers), ports already chosen for this server,
// and ports the probe reports busy.
func AllocatePorts(specs []blueprint.PortSpec, taken map[int]bool, probe PortProbe) ([]db.Allocation, error) {
	used := make(map[int]bool, len(taken))
	for p := range taken {
		used[p] = true
	}
	out := make([]db.Allocation, 0, len(specs))
	for _, s := range specs {
		proto := s.Protocol
		if proto == "" {
			proto = "tcp"
		}
		start := s.Default
		if start <= 0 || start > 65535 {
			start = 30000
		}
		found := 0
		for p := start; p <= 65535; p++ {
			if used[p] {
				continue
			}
			if probe != nil && !probe(p, proto) {
				continue
			}
			found = p
			break
		}
		if found == 0 {
			return nil, fmt.Errorf("no free port for %q from %d", s.Name, start)
		}
		used[found] = true
		out = append(out, db.Allocation{Name: s.Name, Port: found, Protocol: proto})
	}
	return out, nil
}

// HostPortFree tries to bind the port on all interfaces.
func HostPortFree(port int, protocol string) bool {
	addr := ":" + strconv.Itoa(port)
	if protocol == "tcp" || protocol == "both" {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			return false
		}
		l.Close()
	}
	if protocol == "udp" || protocol == "both" {
		c, err := net.ListenPacket("udp", addr)
		if err != nil {
			return false
		}
		c.Close()
	}
	return true
}
