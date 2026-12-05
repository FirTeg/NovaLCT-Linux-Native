package mars

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	// Preamble bytes verified from Nova.Equipment.Protocol.TGProtocolFramework.dll
	ReqPreamble0 byte = 0x55
	ReqPreamble1 byte = 0xAA
	RepPreamble0 byte = 0xAA
	RepPreamble1 byte = 0x55

	// HeaderSize is 18 bytes (2-byte preamble + 16-byte Mars 3G header).
	HeaderSize   = 18
	ChecksumSize = 2
	MinFrameSize = HeaderSize + ChecksumSize

	// ChecksumSeed is added to the sum of bytes [2 : len-2] in CacuRevise().
	ChecksumSeed uint16 = 0x5555

	// DefaultMaxPayload is the standard Mars 3G payload cap when jumbo frames are disabled.
	DefaultMaxPayload = 256

	// SourcePCAddr is the standard host PC source address (0xFE).
	SourcePCAddr byte = 0xFE

	// Broadcast addresses
	BroadcastSenderAddr  byte   = 0xFF
	BroadcastPortAddr    byte   = 0xFF
	BroadcastScannerAddr uint16 = 0xFFFF
)

// OpCode matches Nova.Equipment.Protocol.TGProtocolFramework.OpCodeTypes.
type OpCode byte

const (
	OpRead  OpCode = 0x00
	OpWrite OpCode = 0x01
)

func (o OpCode) String() string {
	switch o {
	case OpRead:
		return "READ"
	case OpWrite:
		return "WRITE"
	default:
		return fmt.Sprintf("OP(0x%02X)", byte(o))
	}
}

// AckCode matches Nova.LCT.GigabitSystem.Common.AckResults.
type AckCode byte

const (
	AckOK            AckCode = 0x00
	AckTimeout       AckCode = 0x01
	AckRequestCRCErr AckCode = 0x02
	AckReplyCRCErr   AckCode = 0x03
	AckUnknownCmd    AckCode = 0x04
	AckInvalid       AckCode = 0xFF
)

func (a AckCode) String() string {
	switch a {
	case AckOK:
		return "OK"
	case AckTimeout:
		return "TIMEOUT"
	case AckRequestCRCErr:
		return "REQ_CRC_ERR"
	case AckReplyCRCErr:
		return "REP_CRC_ERR"
	case AckUnknownCmd:
		return "UNKNOWN_CMD"
	case AckInvalid:
		return "INVALID"
	default:
		return fmt.Sprintf("ACK(0x%02X)", byte(a))
	}
}

// DeviceType matches Nova.LCT.GigabitSystem.Common.DeviceTypes.
type DeviceType byte

const (
	DeviceSender       DeviceType = 0x00 // FirstScaleDevice (MSD300/MCTRL/VX)
	DeviceScanner      DeviceType = 0x01 // Receiving / Scanning card
	DeviceFunctionCard DeviceType = 0x02 // Multifunction card (MFN300)
	DeviceDistributor  DeviceType = 0x03 // Distributor card
	DeviceSender3D     DeviceType = 0x04 // 3D emitter / sender
)

func (d DeviceType) String() string {
	switch d {
	case DeviceSender:
		return "Sender"
	case DeviceScanner:
		return "Scanner"
	case DeviceFunctionCard:
		return "FunctionCard"
	case DeviceDistributor:
		return "Distributor"
	case DeviceSender3D:
		return "Sender3D"
	default:
		return fmt.Sprintf("Device(0x%02X)", byte(d))
	}
}

// Packet represents a single Mars 3rd-Generation request or reply datagram.
//
// Wire layout (verified from TGProtocolFramework.dll MakePackage):
//
//	[0..1]   Preamble (0x55 0xAA request / 0xAA 0x55 reply)
//	[2]      AckCode
//	[3]      SerialNum
//	[4]      SrcAddr (0xFE for PC)
//	[5]      DstAddr (Sender card address, 0x00..0xFE, 0xFF broadcast)
//	[6]      DeviceType (0=Sender, 1=Scanner, 2=FunctionCard, 3=Distributor)
//	[7]      PortAddr (Ethernet port index on sender)
//	[8..9]   ScanBoardAddr (uint16 LE, receiving card index, 0xFFFF broadcast)
//	[10]     OpCode (0=Read, 1=Write)
//	[11]     Reserved2
//	[12..15] RegAddr (uint32 LE: LowAddr[12..13], HighAddr[14..15])
//	[16..17] Length (uint16 LE: ReplyDataLen for Read req, len(Data) otherwise)
//	[18..18+N-1] Data (Write request or Read reply payload)
//	[len-2..len-1] Checksum (uint16 LE: (sum(frame[2:len-2]) + 0x5555) & 0xFFFF)
type Packet struct {
	IsReply       bool
	Ack           AckCode
	SerialNum     byte
	SrcAddr       byte
	DstAddr       byte
	DeviceType    DeviceType
	PortAddr      byte
	ScanBoardAddr uint16
	Op            OpCode
	Reserved      byte
	RegAddr       uint32
	ReadLen       uint16 // Requested reply length when !IsReply && Op == OpRead
	Data          []byte
}

var (
	ErrFrameTooShort   = errors.New("mars: frame too short")
	ErrBadPreamble     = errors.New("mars: invalid preamble")
	ErrBadChecksum     = errors.New("mars: checksum mismatch")
	ErrPayloadTooLarge = errors.New("mars: payload exceeds uint16")
)

// ComputeChecksum calculates the Mars 3G additive checksum over frame[2 : len-2].
func ComputeChecksum(body []byte) uint16 {
	var sum uint32 = uint32(ChecksumSeed)
	for _, b := range body {
		sum += uint32(b)
	}
	return uint16(sum & 0xFFFF)
}

// Encode serializes the Packet into wire bytes ready for transmission.
func (p *Packet) Encode() ([]byte, error) {
	if len(p.Data) > 0xFFFF {
		return nil, ErrPayloadTooLarge
	}

	var payload []byte
	var lengthField uint16
	if !p.IsReply && p.Op == OpRead {
		// Read request carries no data bytes; [16..17] holds expected reply byte count.
		lengthField = p.ReadLen
	} else if p.IsReply && p.Op == OpWrite {
		// Write reply carries no data bytes; [16..17] holds 0 (or len(Data) if echo).
		payload = p.Data
		lengthField = uint16(len(payload))
	} else {
		payload = p.Data
		lengthField = uint16(len(payload))
	}

	frame := make([]byte, HeaderSize+len(payload)+ChecksumSize)
	if p.IsReply {
		frame[0] = RepPreamble0
		frame[1] = RepPreamble1
	} else {
		frame[0] = ReqPreamble0
		frame[1] = ReqPreamble1
	}

	frame[2] = byte(p.Ack)
	frame[3] = p.SerialNum
	frame[4] = p.SrcAddr
	frame[5] = p.DstAddr
	frame[6] = byte(p.DeviceType)
	frame[7] = p.PortAddr
	binary.LittleEndian.PutUint16(frame[8:10], p.ScanBoardAddr)
	frame[10] = byte(p.Op)
	frame[11] = p.Reserved
	binary.LittleEndian.PutUint32(frame[12:16], p.RegAddr)
	binary.LittleEndian.PutUint16(frame[16:18], lengthField)

	if len(payload) > 0 {
		copy(frame[HeaderSize:], payload)
	}

	csum := ComputeChecksum(frame[2 : len(frame)-ChecksumSize])
	binary.LittleEndian.PutUint16(frame[len(frame)-ChecksumSize:], csum)
	return frame, nil
}

// Decode parses a complete Mars 3G frame and validates preamble and checksum.
func Decode(frame []byte) (*Packet, error) {
	if len(frame) < MinFrameSize {
		return nil, ErrFrameTooShort
	}

	var isReply bool
	switch {
	case frame[0] == ReqPreamble0 && frame[1] == ReqPreamble1:
		isReply = false
	case frame[0] == RepPreamble0 && frame[1] == RepPreamble1:
		isReply = true
	default:
		return nil, fmt.Errorf("%w: %02X %02X", ErrBadPreamble, frame[0], frame[1])
	}

	op := OpCode(frame[10])
	lengthField := binary.LittleEndian.Uint16(frame[16:18])

	var payloadLen int
	if !isReply && op == OpRead {
		payloadLen = 0
	} else if isReply && op == OpWrite {
		// Write replies typically have 0 payload bytes (lengthField may be 0 or echoed count).
		if len(frame) == MinFrameSize {
			payloadLen = 0
		} else {
			payloadLen = int(lengthField)
		}
	} else {
		payloadLen = int(lengthField)
	}

	expectedTotal := HeaderSize + payloadLen + ChecksumSize
	if len(frame) < expectedTotal {
		return nil, fmt.Errorf("%w: have %d, need %d", ErrFrameTooShort, len(frame), expectedTotal)
	}

	wantCS := binary.LittleEndian.Uint16(frame[expectedTotal-ChecksumSize : expectedTotal])
	gotCS := ComputeChecksum(frame[2 : expectedTotal-ChecksumSize])
	if wantCS != gotCS {
		return nil, fmt.Errorf("%w: want 0x%04X, got 0x%04X", ErrBadChecksum, wantCS, gotCS)
	}

	pkt := &Packet{
		IsReply:       isReply,
		Ack:           AckCode(frame[2]),
		SerialNum:     frame[3],
		SrcAddr:       frame[4],
		DstAddr:       frame[5],
		DeviceType:    DeviceType(frame[6]),
		PortAddr:      frame[7],
		ScanBoardAddr: binary.LittleEndian.Uint16(frame[8:10]),
		Op:            op,
		Reserved:      frame[11],
		RegAddr:       binary.LittleEndian.Uint32(frame[12:16]),
	}
	if !isReply && op == OpRead {
		pkt.ReadLen = lengthField
	} else if payloadLen > 0 {
		pkt.Data = make([]byte, payloadLen)
		copy(pkt.Data, frame[HeaderSize:HeaderSize+payloadLen])
	}
	return pkt, nil
}

// StreamParser incrementally extracts valid Mars 3G frames from an arbitrary byte stream.
type StreamParser struct {
	buf          []byte
	expectReply  bool
	acceptEither bool
}

// NewReplyStreamParser creates a stream parser expecting 0xAA 0x55 replies.
func NewReplyStreamParser() *StreamParser {
	return &StreamParser{expectReply: true}
}

// NewRequestStreamParser creates a stream parser expecting 0x55 0xAA requests.
func NewRequestStreamParser() *StreamParser {
	return &StreamParser{expectReply: false}
}

// NewAnyStreamParser creates a stream parser accepting both requests and replies.
func NewAnyStreamParser() *StreamParser {
	return &StreamParser{acceptEither: true}
}

// Feed appends newly read bytes and returns all complete valid packets decoded so far.
func (sp *StreamParser) Feed(chunk []byte) []*Packet {
	if len(chunk) > 0 {
		sp.buf = append(sp.buf, chunk...)
	}
	var out []*Packet

	for len(sp.buf) >= 2 {
		// Sync to preamble
		idx := sp.findPreamble()
		if idx < 0 {
			// Keep last byte in case it's the first byte of a split preamble
			sp.buf = sp.buf[len(sp.buf)-1:]
			break
		}
		if idx > 0 {
			sp.buf = sp.buf[idx:]
		}
		if len(sp.buf) < MinFrameSize {
			break
		}

		isReply := sp.buf[0] == RepPreamble0 && sp.buf[1] == RepPreamble1
		op := OpCode(sp.buf[10])
		lengthField := binary.LittleEndian.Uint16(sp.buf[16:18])

		// Determine candidate frame size(s)
		var frameLen int
		if !isReply && op == OpRead {
			frameLen = MinFrameSize
		} else if isReply && op == OpWrite {
			// Try 0-byte payload reply first (standard Mars 3G write ACK)
			if pkt, err := Decode(sp.buf[:MinFrameSize]); err == nil {
				out = append(out, pkt)
				sp.buf = sp.buf[MinFrameSize:]
				continue
			}
			frameLen = HeaderSize + int(lengthField) + ChecksumSize
		} else {
			frameLen = HeaderSize + int(lengthField) + ChecksumSize
		}

		// Sanity guard against corrupted length causing unbounded buffering (max jumbo ~64KB)
		if frameLen > 65535+MinFrameSize {
			sp.buf = sp.buf[2:]
			continue
		}
		if len(sp.buf) < frameLen {
			break
		}

		pkt, err := Decode(sp.buf[:frameLen])
		if err != nil {
			// False preamble sync; advance by 2 bytes and resync
			sp.buf = sp.buf[2:]
			continue
		}

		out = append(out, pkt)
		sp.buf = sp.buf[frameLen:]
	}

	return out
}

func (sp *StreamParser) findPreamble() int {
	for i := 0; i < len(sp.buf)-1; i++ {
		b0, b1 := sp.buf[i], sp.buf[i+1]
		isReq := b0 == ReqPreamble0 && b1 == ReqPreamble1
		isRep := b0 == RepPreamble0 && b1 == RepPreamble1
		if sp.acceptEither && (isReq || isRep) {
			return i
		}
		if sp.expectReply && isRep {
			return i
		}
		if !sp.expectReply && isReq {
			return i
		}
	}
	return -1
}

// Reset discards any buffered partial data.
func (sp *StreamParser) Reset() {
	sp.buf = sp.buf[:0]
}
