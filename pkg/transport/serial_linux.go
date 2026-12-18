//go:build linux

package transport

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

// Known USB-to-Serial VID:PIDs used by NovaStar controllers (MSD300/MSD600/MCTRL300/MCTRL600/etc.)
// Extracted from NovaLCT V5.9.1 Source/MSD600Driver/ftdibus.inf and Source/Driver/slabvcp.inf.
var knownSerialDevices = map[string]string{
	"0403:6001": "FTDI FT232R (MSD300 / MCTRL300 / MCTRL600)",
	"0403:6010": "FTDI FT2232 Dual USB-Serial",
	"0403:6011": "FTDI FT4232 Quad USB-Serial",
	"0403:6014": "FTDI FT232H USB-Serial",
	"0403:6015": "FTDI FT-X USB-Serial",
	"10c4:ea60": "Silicon Labs CP210x (NovaStar Controller)",
	"10c4:ea70": "Silicon Labs Dual CP210x",
	"1a86:7523": "WCH CH340 USB-Serial",
}

// SerialPort is a pure-Go Linux termios serial transport (zero CGO).
type SerialPort struct {
	fd     int
	path   string
	closed atomic.Bool
	wmu    sync.Mutex
}

// OpenSerial opens a Linux TTY device (e.g. /dev/ttyUSB0) in raw 8N1 mode at the given baud rate (default 115200).
func OpenSerial(devPath string, baud int) (*SerialPort, error) {
	if baud == 0 {
		baud = 115200
	}
	baudConst, ok := baudToTermios(baud)
	if !ok {
		return nil, fmt.Errorf("unsupported serial baud rate: %d", baud)
	}

	fd, err := unix.Open(devPath, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, unix.EACCES) {
			return nil, fmt.Errorf("permission denied opening %s (install 60-novastar.rules or add user to dialout/uucp group): %w", devPath, err)
		}
		return nil, fmt.Errorf("open serial %s: %w", devPath, err)
	}

	t, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("tcgets %s: %w", devPath, err)
	}

	// Configure raw 8N1 mode (no echo, no canonical processing, no software/hardware flow control)
	t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON | unix.IXOFF | unix.IXANY
	t.Oflag &^= unix.OPOST
	t.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	t.Cflag &^= unix.CSIZE | unix.PARENB | unix.PARODD | unix.CSTOPB | unix.CRTSCTS
	t.Cflag |= unix.CS8 | unix.CREAD | unix.CLOCAL
	t.Cflag &^= unix.CBAUD
	t.Cflag |= baudConst
	t.Ispeed = baudConst
	t.Ospeed = baudConst
	t.Cc[unix.VMIN] = 0
	t.Cc[unix.VTIME] = 1

	if err := unix.IoctlSetTermios(fd, unix.TCSETS, t); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("tcsets %s: %w", devPath, err)
	}

	// Flush stale RX/TX buffers
	_, _, _ = unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(unix.TCFLSH), uintptr(unix.TCIOFLUSH))

	return &SerialPort{fd: fd, path: devPath}, nil
}

func baudToTermios(baud int) (uint32, bool) {
	switch baud {
	case 9600:
		return unix.B9600, true
	case 19200:
		return unix.B19200, true
	case 38400:
		return unix.B38400, true
	case 57600:
		return unix.B57600, true
	case 115200:
		return unix.B115200, true
	case 230400:
		return unix.B230400, true
	case 460800:
		return unix.B460800, true
	default:
		return 0, false
	}
}

func (s *SerialPort) Read(p []byte) (int, error) {
	for {
		if s.closed.Load() {
			return 0, io.EOF
		}
		fds := []unix.PollFd{{Fd: int32(s.fd), Events: unix.POLLIN}}
		nReady, err := unix.Poll(fds, 100) // 100ms poll so Close() unblocks cleanly
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return 0, err
		}
		if nReady == 0 {
			continue
		}
		if fds[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
			return 0, io.EOF
		}
		n, err := unix.Read(s.fd, p)
		if err != nil {
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EINTR) {
				continue
			}
			return 0, err
		}
		if n > 0 {
			return n, nil
		}
	}
}

func (s *SerialPort) Write(p []byte) (int, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if s.closed.Load() {
		return 0, io.ErrClosedPipe
	}
	total := 0
	for total < len(p) {
		n, err := unix.Write(s.fd, p[total:])
		if err != nil {
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EINTR) {
				fds := []unix.PollFd{{Fd: int32(s.fd), Events: unix.POLLOUT}}
				_, _ = unix.Poll(fds, 100)
				continue
			}
			return total, err
		}
		total += n
	}
	return total, nil
}

func (s *SerialPort) Close() error {
	if s.closed.Swap(true) {
		return nil
	}
	return unix.Close(s.fd)
}

// DiscoverSerial scans Linux /sys/class/tty for USB-Serial adapters (FTDI/CP210x/CDC).
func DiscoverSerial() []Endpoint {
	var eps []Endpoint
	patterns := []string{"/sys/class/tty/ttyUSB*", "/sys/class/tty/ttyACM*"}
	var sysPaths []string
	for _, pat := range patterns {
		matches, _ := filepath.Glob(pat)
		sysPaths = append(sysPaths, matches...)
	}
	sort.Strings(sysPaths)

	for _, sp := range sysPaths {
		name := filepath.Base(sp)
		devNode := "/dev/" + name
		if _, err := os.Stat(devNode); err != nil {
			continue
		}

		vid, pid, mfg, prod, ser := readUSBTTYMeta(sp)
		key := strings.ToLower(vid + ":" + pid)
		desc := ""
		novaLikely := false
		if known, ok := knownSerialDevices[key]; ok {
			desc = known
			novaLikely = vid == "0403" || vid == "10c4"
		} else {
			parts := []string{}
			if mfg != "" {
				parts = append(parts, mfg)
			}
			if prod != "" {
				parts = append(parts, prod)
			}
			if len(parts) > 0 {
				desc = strings.Join(parts, " ")
			} else {
				desc = "USB Serial Port"
			}
		}
		if vid != "" && pid != "" {
			desc = fmt.Sprintf("%s [%s:%s]", desc, vid, pid)
		}
		eps = append(eps, Endpoint{
			Kind:        KindSerial,
			Address:     devNode,
			URI:         "serial://" + devNode,
			Description: desc,
			VendorID:    vid,
			ProductID:   pid,
			Serial:      ser,
			NovaLikely:  novaLikely,
		})
	}
	return eps
}

func readUSBTTYMeta(ttySysPath string) (vid, pid, mfg, prod, serial string) {
	resolved, err := filepath.EvalSymlinks(filepath.Join(ttySysPath, "device"))
	if err != nil {
		return
	}
	// Walk up parent directories until idVendor/idProduct are found
	dir := resolved
	for i := 0; i < 6; i++ {
		v := readTrimmed(filepath.Join(dir, "idVendor"))
		p := readTrimmed(filepath.Join(dir, "idProduct"))
		if v != "" && p != "" {
			return v, p,
				readTrimmed(filepath.Join(dir, "manufacturer")),
				readTrimmed(filepath.Join(dir, "product")),
				readTrimmed(filepath.Join(dir, "serial"))
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return
}

func readTrimmed(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
