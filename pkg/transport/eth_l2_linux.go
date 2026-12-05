//go:build linux

package transport

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

const (
	// Verified from Nova.IO.EthernetController.dll
	NovaL2Sign0 byte   = 0x09
	NovaL2Sign1 byte   = 0x5A
	ethPAll     uint16 = 0x0003
)

// EthernetL2 implements raw Layer-2 Ethernet Mars communication via Linux AF_PACKET
// (replaces WinPcap/SharpPcap on Windows; requires CAP_NET_RAW or root).
type EthernetL2 struct {
	fd      int
	ifIndex int
	srcMAC  [6]byte
	dstMAC  [6]byte
	closed  atomic.Bool
	wmu     sync.Mutex
}

// OpenEthernetL2 opens a raw AF_PACKET socket bound to the named Linux network interface.
func OpenEthernetL2(ifaceName string) (*EthernetL2, error) {
	iface, err := net.InterfaceByName(ifaceName)
	if err != nil {
		return nil, fmt.Errorf("ethernet interface %q: %w", ifaceName, err)
	}
	if len(iface.HardwareAddr) < 6 {
		return nil, fmt.Errorf("interface %q has no 6-byte MAC address", ifaceName)
	}

	protoBE := htons(ethPAll)
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW, int(protoBE))
	if err != nil {
		if errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) {
			return nil, fmt.Errorf("CAP_NET_RAW required for raw Ethernet L2 on %s (run: sudo setcap cap_net_raw+ep $(which novalct)): %w", ifaceName, err)
		}
		return nil, fmt.Errorf("AF_PACKET socket: %w", err)
	}

	sll := &unix.SockaddrLinklayer{
		Protocol: protoBE,
		Ifindex:  iface.Index,
	}
	if err := unix.Bind(fd, sll); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("bind AF_PACKET to %s: %w", ifaceName, err)
	}

	e := &EthernetL2{
		fd:      fd,
		ifIndex: iface.Index,
		dstMAC:  [6]byte{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}, // Broadcast to directly connected receiving cards
	}
	copy(e.srcMAC[:], iface.HardwareAddr[:6])
	return e, nil
}

func (e *EthernetL2) Write(p []byte) (int, error) {
	e.wmu.Lock()
	defer e.wmu.Unlock()
	if e.closed.Load() {
		return 0, io.ErrClosedPipe
	}

	// Build raw Ethernet II frame: DstMAC(6) + SrcMAC(6) + EtherType(2: 0x09 0x5A) + Mars payload (min 60B)
	frameLen := 14 + len(p)
	if frameLen < 60 {
		frameLen = 60
	}
	frame := make([]byte, frameLen)
	copy(frame[0:6], e.dstMAC[:])
	copy(frame[6:12], e.srcMAC[:])
	frame[12] = NovaL2Sign0
	frame[13] = NovaL2Sign1
	copy(frame[14:], p)

	addr := &unix.SockaddrLinklayer{
		Protocol: htons(uint16(NovaL2Sign0)<<8 | uint16(NovaL2Sign1)),
		Ifindex:  e.ifIndex,
		Halen:    6,
	}
	copy(addr.Addr[:6], e.dstMAC[:])

	if err := unix.Sendto(e.fd, frame, 0, addr); err != nil {
		return 0, fmt.Errorf("eth L2 send: %w", err)
	}
	return len(p), nil
}

func (e *EthernetL2) Read(p []byte) (int, error) {
	raw := make([]byte, 2048)
	for {
		if e.closed.Load() {
			return 0, io.EOF
		}
		fds := []unix.PollFd{{Fd: int32(e.fd), Events: unix.POLLIN}}
		ready, err := unix.Poll(fds, 100)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return 0, err
		}
		if ready == 0 {
			continue
		}
		n, _, err := unix.Recvfrom(e.fd, raw, 0)
		if err != nil {
			if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) {
				continue
			}
			return 0, err
		}
		if n <= 14 {
			continue
		}
		// Match NovaStar L2 marker (0x09 0x5A) or Mars reply preamble in payload
		if (raw[12] == NovaL2Sign0 && raw[13] == NovaL2Sign1) || (n > 16 && raw[14] == 0xAA && raw[15] == 0x55) {
			copied := copy(p, raw[14:n])
			return copied, nil
		}
	}
}

func (e *EthernetL2) Close() error {
	if e.closed.Swap(true) {
		return nil
	}
	return unix.Close(e.fd)
}

func htons(v uint16) uint16 {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], v)
	return binary.LittleEndian.Uint16(b[:])
}

// DiscoverEthernetL2 lists active physical Linux Ethernet interfaces usable for direct L2 Mars links.
func DiscoverEthernetL2() []Endpoint {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var eps []Endpoint
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 || len(iface.HardwareAddr) < 6 {
			continue
		}
		status := "down"
		if iface.Flags&net.FlagUp != 0 {
			status = "up"
		}
		eps = append(eps, Endpoint{
			Kind:        KindEthernetL2,
			Address:     iface.Name,
			URI:         "eth://" + iface.Name,
			Description: fmt.Sprintf("Raw Ethernet L2 (%s, MAC %s)", status, iface.HardwareAddr.String()),
		})
	}
	return eps
}
