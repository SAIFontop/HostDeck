package server

import (
	"net"
	"strconv"
	"testing"

	"github.com/hostdeck/hostdeck/internal/blueprint"
)

func TestAllocatePortsSkipsTakenAndBusy(t *testing.T) {
	specs := []blueprint.PortSpec{
		{Name: "game", Default: 25565, Protocol: "tcp"},
		{Name: "query", Default: 25565, Protocol: "udp"}, // same default: must get the next one
		{Name: "rcon", Default: 25575, Protocol: ""},
	}
	taken := map[int]bool{25565: true}
	busy := map[int]bool{25566: true, 25575: true}
	got, err := AllocatePorts(specs, taken, func(p int, proto string) bool { return !busy[p] })
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		port  int
		proto string
	}{{25567, "tcp"}, {25568, "udp"}, {25576, "tcp"}}
	for i, w := range want {
		if got[i].Port != w.port || got[i].Protocol != w.proto || got[i].Name != specs[i].Name {
			t.Errorf("port %d: got %+v want %+v", i, got[i], w)
		}
	}
	if taken[25567] {
		t.Error("input map must not be modified")
	}
}

func TestAllocatePortsExhausted(t *testing.T) {
	_, err := AllocatePorts([]blueprint.PortSpec{{Name: "x", Default: 65535}}, map[int]bool{65535: true}, nil)
	if err == nil {
		t.Fatal("expected error when no port is free")
	}
}

func TestAllocatePortsNoDefault(t *testing.T) {
	got, err := AllocatePorts([]blueprint.PortSpec{{Name: "x"}}, nil, nil)
	if err != nil || got[0].Port != 30000 {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestHostPortFree(t *testing.T) {
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	if HostPortFree(port, "tcp") {
		t.Fatalf("port %s is in use but reported free", strconv.Itoa(port))
	}
}
