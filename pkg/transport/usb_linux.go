//go:build linux

package transport

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	// NovaStar Raw USB VID/PID verified from Nova_ProHD.inf & UsbController.dll
	NovaUSBVendorID  = "0483"
	NovaUSBProductID = "5720"

	// Linux usbdevice_fs.h ioctl numbers (64-bit Linux ABI)
	usbdevfsBulk             uintptr = 0xC0185502
	usbdevfsClaimInterface   uintptr = 0x8004550F
	usbdevfsReleaseInterface uintptr = 0x80045510
	usbdevfsIoctl            uintptr = 0xC0105512
	usbdevfsDisconnect       uint32  = 0x00005516

	// NovaStar USB BOT (UDiskMode) constants verified from UsbController.dll (UsbCmdMaker)
	usbCBWSize      = 31
	usbCSWSize      = 13
	usbCmdWriteCDB  = 0xA2
	usbCmdReadCDB   = 0xA3
	usbDefaultEPIn  = 0x81
	usbDefaultEPOut = 0x01
)

type usbdevfsBulkTransfer struct {
	ep      uint32
	len     uint32
	timeout uint32
	_pad    uint32
	data    uintptr
}

type usbdevfsIoctlReq struct {
	ifno      int32
	ioctlCode uint32
	data      uintptr
}

// USBDevice implements NovaStar's USB Bulk-Only Transport (UDiskMode / SCSI 0xA2 & 0xA3)
// directly over Linux usbfs (/dev/bus/usb/BBB/DDD) in pure Go with zero CGO or libusb.so.
type USBDevice struct {
	fd     int
	path   string
	ifNum  uint32
	epIn   uint32
	epOut  uint32
	tag    uint32
	mu     sync.Mutex
	closed atomic.Bool

	rxCh   chan []byte
	stopCh chan struct{}
}

// OpenUSB opens a NovaStar 0483:5720 USB controller by /dev/bus/usb/BBB/DDD path or "0483:5720".
func OpenUSB(target string) (*USBDevice, error) {
	devPath := target
	if devPath == "" || strings.EqualFold(devPath, "0483:5720") || devPath == "auto" {
		eps := DiscoverUSB()
		if len(eps) == 0 {
			return nil, fmt.Errorf("no NovaStar USB device (%s:%s) found in /sys/bus/usb/devices", NovaUSBVendorID, NovaUSBProductID)
		}
		devPath = eps[0].Address
	}

	fd, err := unix.Open(devPath, unix.O_RDWR, 0)
	if err != nil {
		if errors.Is(err, unix.EACCES) {
			return nil, fmt.Errorf("permission denied opening %s (install 60-novastar.rules udev rule): %w", devPath, err)
		}
		return nil, fmt.Errorf("open usbfs %s: %w", devPath, err)
	}

	ifNum := uint32(0)
	// Detach Linux usb-storage kernel driver if bound (critical for 0483:5720 UDiskMode!)
	disc := usbdevfsIoctlReq{
		ifno:      int32(ifNum),
		ioctlCode: usbdevfsDisconnect,
		data:      0,
	}
	_, _, _ = unix.Syscall(unix.SYS_IOCTL, uintptr(fd), usbdevfsIoctl, uintptr(unsafe.Pointer(&disc)))

	// Claim interface 0
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), usbdevfsClaimInterface, uintptr(unsafe.Pointer(&ifNum))); errno != 0 {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("usbfs claim interface %d on %s: %w", ifNum, devPath, errno)
	}

	epIn, epOut := detectUSBEndpoints(devPath)
	u := &USBDevice{
		fd:     fd,
		path:   devPath,
		ifNum:  ifNum,
		epIn:   epIn,
		epOut:  epOut,
		rxCh:   make(chan []byte, 32),
		stopCh: make(chan struct{}),
	}
	return u, nil
}

// buildCBW builds a 31-byte USB Mass Storage Bulk-Only Command Block Wrapper
// matching Nova.IO.Communication.UsbCmdMaker.MakeWritePackCmd / MakeReadPackCmd.
func (u *USBDevice) buildCBW(isRead bool, dataLen uint32) []byte {
	tag := atomic.AddUint32(&u.tag, 1)
	cbw := make([]byte, usbCBWSize)
	cbw[0], cbw[1], cbw[2], cbw[3] = 'U', 'S', 'B', 'C' // 0x55 0x53 0x42 0x43
	binary.LittleEndian.PutUint32(cbw[4:8], tag)
	binary.LittleEndian.PutUint32(cbw[8:12], dataLen)
	if isRead {
		cbw[12] = 0x80 // Device-to-Host
		cbw[15] = usbCmdReadCDB
	} else {
		cbw[12] = 0x00 // Host-to-Device
		cbw[15] = usbCmdWriteCDB
	}
	cbw[13] = 0x00 // LUN
	cbw[14] = 0x10 // CDB length = 16
	return cbw
}

func (u *USBDevice) bulkTransfer(ep uint32, buf []byte, timeoutMs uint32) (int, error) {
	if len(buf) == 0 {
		return 0, nil
	}
	xfer := usbdevfsBulkTransfer{
		ep:      ep,
		len:     uint32(len(buf)),
		timeout: timeoutMs,
		data:    uintptr(unsafe.Pointer(&buf[0])),
	}
	r1, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(u.fd), usbdevfsBulk, uintptr(unsafe.Pointer(&xfer)))
	if errno != 0 {
		return 0, errno
	}
	return int(r1), nil
}

// Write wraps a Mars 3G request packet into a NovaStar BOT 0xA2 write transaction,
// then polls for the controller reply via BOT 0xA3 and queues it for Read().
func (u *USBDevice) Write(p []byte) (int, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed.Load() {
		return 0, io.ErrClosedPipe
	}

	// BOT Write sequence: 31B CBW (0xA2) -> Mars payload -> 13B CSW, then async 0xA3 reply poll.
	cbw := u.buildCBW(false, uint32(len(p)))
	if _, err := u.bulkTransfer(u.epOut, cbw, 1000); err != nil {
		return 0, fmt.Errorf("usb write CBW: %w", err)
	}
	if _, err := u.bulkTransfer(u.epOut, p, 1000); err != nil {
		return 0, fmt.Errorf("usb write payload: %w", err)
	}
	csw := make([]byte, usbCSWSize)
	_, _ = u.bulkTransfer(u.epIn, csw, 1000)

	go u.pollReply()
	return len(p), nil
}

func (u *USBDevice) pollReply() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed.Load() {
		return
	}
	time.Sleep(5 * time.Millisecond)

	const readBufSize = 512
	cbw := u.buildCBW(true, readBufSize)
	if _, err := u.bulkTransfer(u.epOut, cbw, 1000); err != nil {
		return
	}
	resp := make([]byte, readBufSize)
	n, err := u.bulkTransfer(u.epIn, resp, 1000)
	csw := make([]byte, usbCSWSize)
	_, _ = u.bulkTransfer(u.epIn, csw, 500)

	if err == nil && n > 0 {
		select {
		case u.rxCh <- resp[:n]:
		case <-u.stopCh:
		}
	}
}

func (u *USBDevice) Read(p []byte) (int, error) {
	select {
	case <-u.stopCh:
		return 0, io.EOF
	case data := <-u.rxCh:
		n := copy(p, data)
		return n, nil
	}
}

func (u *USBDevice) Close() error {
	if u.closed.Swap(true) {
		return nil
	}
	close(u.stopCh)
	ifNum := u.ifNum
	_, _, _ = unix.Syscall(unix.SYS_IOCTL, uintptr(u.fd), usbdevfsReleaseInterface, uintptr(unsafe.Pointer(&ifNum)))
	return unix.Close(u.fd)
}

// DiscoverUSB scans /sys/bus/usb/devices for NovaStar 0483:5720 Raw USB controllers.
func DiscoverUSB() []Endpoint {
	var eps []Endpoint
	entries, err := os.ReadDir("/sys/bus/usb/devices")
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		dir := filepath.Join("/sys/bus/usb/devices", entry.Name())
		vid := strings.ToLower(readTrimmed(filepath.Join(dir, "idVendor")))
		pid := strings.ToLower(readTrimmed(filepath.Join(dir, "idProduct")))
		if vid != NovaUSBVendorID || pid != NovaUSBProductID {
			continue
		}
		busNum, err1 := strconv.Atoi(readTrimmed(filepath.Join(dir, "busnum")))
		devNum, err2 := strconv.Atoi(readTrimmed(filepath.Join(dir, "devnum")))
		if err1 != nil || err2 != nil {
			continue
		}
		devPath := fmt.Sprintf("/dev/bus/usb/%03d/%03d", busNum, devNum)
		prod := readTrimmed(filepath.Join(dir, "product"))
		if prod == "" {
			prod = "NovaStar Raw USB Controller (NovaPro HD / VX)"
		}
		eps = append(eps, Endpoint{
			Kind:        KindUSB,
			Address:     devPath,
			URI:         "usb://" + devPath,
			Description: fmt.Sprintf("%s [%s:%s]", prod, vid, pid),
			VendorID:    vid,
			ProductID:   pid,
			Serial:      readTrimmed(filepath.Join(dir, "serial")),
			NovaLikely:  true,
		})
	}
	return eps
}

func detectUSBEndpoints(devPath string) (epIn, epOut uint32) {
	// Default NovaStar STM32 BOT endpoints; inspect sysfs if available.
	epIn, epOut = usbDefaultEPIn, usbDefaultEPOut
	parts := strings.Split(strings.TrimPrefix(devPath, "/dev/bus/usb/"), "/")
	if len(parts) != 2 {
		return
	}
	wantBus, err1 := strconv.Atoi(parts[0])
	wantDev, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return
	}
	entries, _ := os.ReadDir("/sys/bus/usb/devices")
	for _, e := range entries {
		dir := filepath.Join("/sys/bus/usb/devices", e.Name())
		b, _ := strconv.Atoi(readTrimmed(filepath.Join(dir, "busnum")))
		d, _ := strconv.Atoi(readTrimmed(filepath.Join(dir, "devnum")))
		if b != wantBus || d != wantDev {
			continue
		}
		eps, _ := filepath.Glob(filepath.Join(dir, "*:*.0", "ep_*"))
		for _, epDir := range eps {
			typ := strings.ToLower(readTrimmed(filepath.Join(epDir, "type")))
			if typ != "bulk" {
				continue
			}
			addrHex := strings.TrimPrefix(strings.ToLower(readTrimmed(filepath.Join(epDir, "bEndpointAddress"))), "0x")
			val, err := strconv.ParseUint(addrHex, 16, 8)
			if err != nil {
				continue
			}
			if val&0x80 != 0 {
				epIn = uint32(val)
			} else {
				epOut = uint32(val)
			}
		}
	}
	return
}
