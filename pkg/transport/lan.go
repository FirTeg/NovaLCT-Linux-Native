package transport

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

const (
	// Verified from Nova.LCT.Message.Server.ControllerProcessor.dll (WanLanDeviceFinder)
	MarsUDPMulticastAddr = "239.168.168.168"
	MarsUDPDiscoveryPort = 3800
	MarsTCPControlPort   = 5200
	MarsDiscoveryRequest = "rqProMI:"
	MarsDiscoveryReply   = "rpProMI:"

	// Verified from xcenter/config/server/ncp.toml
	XCenterDiscoveryPort = 54622
)

// OpenLAN opens a TCP connection to a NovaStar controller (default port 5200).
func OpenLAN(addr string) (io.ReadWriteCloser, error) {
	if !strings.Contains(addr, ":") {
		addr = fmt.Sprintf("%s:%d", addr, MarsTCPControlPort)
	}
	d := net.Dialer{
		Timeout:   3 * time.Second,
		KeepAlive: 15 * time.Second,
	}
	conn, err := d.Dial("tcp4", addr)
	if err != nil {
		return nil, fmt.Errorf("connect LAN %s: %w", addr, err)
	}
	return conn, nil
}

// DiscoverLAN broadcasts/multicasts the Mars UDP discovery probe (`rqProMI:` -> `rpProMI:`)
// on UDP port 3800 to find networked NovaStar controllers (VX, MCTRL660Pro, H-Series, etc.).
func DiscoverLAN(ctx context.Context, wait time.Duration) []Endpoint {
	if wait <= 0 {
		wait = 1200 * time.Millisecond
	}
	pc, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil
	}
	defer pc.Close()

	targets := []string{
		fmt.Sprintf("%s:%d", MarsUDPMulticastAddr, MarsUDPDiscoveryPort),
		fmt.Sprintf("255.255.255.255:%d", MarsUDPDiscoveryPort),
	}
	probe := []byte(MarsDiscoveryRequest)
	for _, tgt := range targets {
		if raddr, err := net.ResolveUDPAddr("udp4", tgt); err == nil {
			_, _ = pc.WriteTo(probe, raddr)
		}
	}

	deadline := time.Now().Add(wait)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	_ = pc.SetReadDeadline(deadline)

	seen := make(map[string]bool)
	var eps []Endpoint
	buf := make([]byte, 2048)

	for {
		if ctx.Err() != nil {
			break
		}
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			break
		}
		payload := string(buf[:n])
		if !strings.HasPrefix(payload, MarsDiscoveryReply) {
			continue
		}
		udpAddr, ok := addr.(*net.UDPAddr)
		if !ok {
			continue
		}
		ip := udpAddr.IP.String()
		if seen[ip] {
			continue
		}
		seen[ip] = true

		info := strings.TrimSpace(strings.TrimPrefix(payload, MarsDiscoveryReply))
		desc := "NovaStar LAN Controller"
		if info != "" {
			desc = fmt.Sprintf("NovaStar LAN (%s)", info)
		}
		tcpAddr := fmt.Sprintf("%s:%d", ip, MarsTCPControlPort)
		eps = append(eps, Endpoint{
			Kind:        KindLAN,
			Address:     tcpAddr,
			URI:         "tcp://" + tcpAddr,
			Description: desc,
			NovaLikely:  true,
		})
	}
	return eps
}
