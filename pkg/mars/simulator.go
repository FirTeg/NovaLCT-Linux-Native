package mars

import (
	"encoding/binary"
	"io"
	"math"
	"sync"
	"time"
)

// SimScannerState stores the simulated register state of one receiving card.
type SimScannerState struct {
	ModelID               uint16
	FPGAVersion           [4]byte
	Width                 uint16
	Height                uint16
	ModuleWidth           byte
	ModuleHeight          byte
	CabinetCols           byte
	CabinetRows           byte
	ChipType              byte
	ScanRatio             byte
	OEPolarity            byte
	DecodeType            byte
	DataDirection         byte
	ModuleGroups          byte
	PhysDataGroups        byte
	LogicDataGroups       byte
	CascadeDir            byte
	GrayDepth             byte
	GrayMode              byte
	RefNumPerVs           uint16
	LocalStartX           uint16
	LocalStartY           uint16
	Gamma                 byte
	GlobalBright          byte
	RedBright             byte
	GreenBright           byte
	BlueBright            byte
	VRedBright            byte
	KillMode              byte
	SelfTestMode          byte
	LockMode              byte
	BEREnabled            byte
	BERCount              uint16
	BaseTempC             float64
	BaseVoltV             float64
	HumidityPct           float64
	SmokeAlarm            byte
	GeneralStatus         byte
	Voltages9             [9]byte
	ModuleStatus          [16]byte
	RowLineStatus         [16]byte
	SavedFlash            bool
	FirmwareBytesWritten  int
	FirmwareSaves         int
	FirmwareReboots       int
	SmartSetMode          byte
	GenLinearRunLineCount int
	ModuleRunLine         [1664]byte
	ScanBoardRunLine      [2048]byte
	OETable               [512]byte
	NewOETable            [1024]byte
	LowGrayCodeTab        [1024]byte
	GrayScaleR            [2048]byte
	GrayScaleG            [2048]byte
	GrayScaleB            [2048]byte
	MagicGrayLut          [256]byte
	CoefBytesWritten      int
	CoefSavesSPI          int
	CoefSavesIIC          int
	CoefReloads           int
	CoefErases            int
	GammaLUT              []byte
	RawRegs               map[uint32]byte
}

// SimFuncCardState stores the simulated state of an MFN300 Multifunction Card (DeviceFunctionCard = 0x02).
type SimFuncCardState struct {
	ModelID      uint16
	GoldenFPGA   [4]byte
	TempC        float64
	HumidityPct  float64
	VoltageV     float64
	SmokeAlarm   byte
	Relays       [8]byte
	Schedules    [48]byte
	PowerMode    byte
	StepDelaySec byte
	RTC          [7]byte
	ExtLux       uint16
	AudioFreq    byte
	RawRegs      map[uint32]byte
}

// MSD300Simulator simulates a real NovaStar MSD300 USB sending card (ModelID=0x0001)
// with 2 Ethernet ports, 4 receiving cards (2x A5s on Port 0, 2x MRV336 on Port 1),
// and an attached MFN300 multifunction card, speaking authentic Mars 3G binary packets.
type MSD300Simulator struct {
	mu              sync.Mutex
	startAt         time.Time
	ModelID         uint16
	SN              [8]byte
	DVIWidth        uint16
	DVIHeight       uint16
	DVIOffsetX      uint16
	DVIOffsetY      uint16
	DVIFPS          uint16
	DVISig          byte
	EnvLux          uint16
	VideoSource     byte
	VirtualMap      byte
	MirrorDisp      byte
	Enable18Bit     byte
	DeviceRole      byte
	EDID            [256]byte
	Scanners        map[[2]uint16]*SimScannerState // key: [port, scanAddr]
	FuncCard        *SimFuncCardState
	SenderRegs      map[uint32]byte
	SavedSender     bool
	SenderFWBytes   int
	SenderFWReboots int

	// Full-duplex pipe endpoints
	clientR *io.PipeReader
	clientW *io.PipeWriter
	devR    *io.PipeReader
	devW    *io.PipeWriter
	closed  bool
}

// NewMSD300Simulator creates and starts a live wire-level MSD300 Mars 3G simulator.
func NewMSD300Simulator() *MSD300Simulator {
	devR, clientW := io.Pipe()
	clientR, devW := io.Pipe()

	sim := &MSD300Simulator{
		startAt:    time.Now(),
		ModelID:    0x0001, // MSD300 / MCTRL300
		SN:         [8]byte{0x4E, 0x53, 0x33, 0x30, 0x30, 0x00, 0x05, 0x91},
		DVIWidth:   1920,
		DVIHeight:  1080,
		DVIFPS:     6000, // 60.00 Hz
		DVISig:     0x01,
		EnvLux:     420,
		DeviceRole: SenderRoleMaster,
		SenderRegs: make(map[uint32]byte),
		Scanners: map[[2]uint16]*SimScannerState{
			{0, 0}: newSimScanner(0x4508, [4]byte{4, 7, 2, 0}, 256, 256, 0, 0, 64, 64, 16, 36.5, 4.95, 42.0),
			{0, 1}: newSimScanner(0x4508, [4]byte{4, 7, 2, 0}, 256, 256, 256, 0, 64, 64, 16, 37.0, 4.92, 43.0),
			{1, 0}: newSimScanner(0x4301, [4]byte{4, 5, 2, 19}, 256, 256, 0, 256, 64, 64, 16, 35.5, 5.01, 41.5),
			{1, 1}: newSimScanner(0x4301, [4]byte{4, 5, 2, 19}, 256, 256, 256, 256, 64, 64, 16, 36.0, 4.98, 42.5),
		},
		FuncCard: newSimFuncCard(),
		clientR:  clientR,
		clientW:  clientW,
		devR:     devR,
		devW:     devW,
	}

	// Pre-populate valid 256-byte VESA EDID (1920x1080@60Hz)
	if ed, err := GenerateEDID(1920, 1080, 60, "MSD300 LED"); err == nil {
		copy(sim.EDID[:], ed)
	}

	// Default 2x2 screen topology: Port 0 covers top row, Port 1 covers bottom row.
	sim.seedPortArea(0, true, 512, 256, 0, 0, 2, [][2]uint16{{0, 0}, {256, 0}})
	sim.seedPortArea(1, true, 512, 256, 0, 256, 2, [][2]uint16{{0, 256}, {256, 256}})

	// Default 3-point hardware brightness schedule (07:00, 12:00, 21:00).
	sim.SenderRegs[RegSenderBrightMode] = byte(BrightModeManual)
	sim.SenderRegs[RegSenderBrightSegCount] = 3
	sim.SenderRegs[RegSenderBrightEnableGam] = 1
	sim.SenderRegs[RegSenderBrightEnableGain] = 1
	defaultPts := [][3]byte{{7, 0, 180}, {12, 0, 255}, {21, 0, 100}}
	for i, p := range defaultPts {
		idx := uint32(i)
		sim.SenderRegs[RegSenderBrightHours+idx] = p[0]
		sim.SenderRegs[RegSenderBrightMinutes+idx] = p[1]
		sim.SenderRegs[RegSenderBrightGlobalArr+idx] = p[2]
		sim.SenderRegs[RegSenderBrightRedArr+idx] = 255
		sim.SenderRegs[RegSenderBrightGreenArr+idx] = 255
		sim.SenderRegs[RegSenderBrightBlueArr+idx] = 255
		sim.SenderRegs[RegSenderBrightVRedArr+idx] = 255
	}

	go sim.serve()
	return sim
}

func newSimFuncCard() *SimFuncCardState {
	now := time.Now()
	wd := byte(now.Weekday())
	if wd == 0 {
		wd = 7
	}
	fc := &SimFuncCardState{
		ModelID:      0x3101, // MFN300
		GoldenFPGA:   [4]byte{4, 5, 1, 0},
		TempC:        33.5,
		HumidityPct:  40.0,
		VoltageV:     5.0,
		Relays:       [8]byte{1, 1, 1, 1, 0, 0, 0, 0},
		PowerMode:    byte(PowerModeManual),
		StepDelaySec: 2,
		RTC:          [7]byte{byte(now.Year() - 2000), byte(now.Month()), byte(now.Day()), wd, byte(now.Hour()), byte(now.Minute()), byte(now.Second())},
		ExtLux:       420,
		AudioFreq:    48,
		RawRegs:      make(map[uint32]byte),
	}
	// Default schedule: 08:00:00 - 22:00:00 on channels 0..7
	for i := 0; i < 8; i++ {
		off := i * 6
		fc.Schedules[off+0] = 8
		fc.Schedules[off+3] = 22
	}
	return fc
}

func (s *MSD300Simulator) seedPortArea(port int, en bool, w, h, ox, oy, count uint16, coords [][2]uint16) {
	base := portAreaRegAddr(port)
	if en {
		s.SenderRegs[base] = 0x01
	}
	putU16(s.SenderRegs, base+1, w)
	putU16(s.SenderRegs, base+3, h)
	putU16(s.SenderRegs, base+5, ox)
	putU16(s.SenderRegs, base+7, oy)
	putU16(s.SenderRegs, portCardCountRegAddr(port), count)
	cbase := RegSenderScannerCoords + uint32(port)*0x1000
	for i, xy := range coords {
		putU16(s.SenderRegs, cbase+uint32(i)*4, xy[0])
		putU16(s.SenderRegs, cbase+uint32(i)*4+2, xy[1])
	}
}

func newSimScanner(model uint16, fw [4]byte, w, h, lx, ly uint16, mw, mh, scan byte, temp, volt, hum float64) *SimScannerState {
	// Generate default 16-bit gamma 2.8 LUT (R+G+B = 1536B)
	lut := make([]byte, 1536)
	for ch := 0; ch < 3; ch++ {
		for i := 0; i < 256; i++ {
			v := uint16(math.Pow(float64(i)/255.0, 2.8) * 65535.0)
			binary.LittleEndian.PutUint16(lut[ch*512+i*2:], v)
		}
	}
	sc := &SimScannerState{
		ModelID:         model,
		FPGAVersion:     fw,
		Width:           w,
		Height:          h,
		LocalStartX:     lx,
		LocalStartY:     ly,
		ModuleWidth:     mw,
		ModuleHeight:    mh,
		CabinetCols:     byte(w / uint16(mw)),
		CabinetRows:     byte(h / uint16(mh)),
		ChipType:        0x22, // ICN2153-class demo default
		ScanRatio:       scan,
		OEPolarity:      0,
		DecodeType:      1, // 138 decode
		ModuleGroups:    2,
		PhysDataGroups:  16,
		LogicDataGroups: 16,
		GrayDepth:       14,
		RefNumPerVs:     64, // 3840 Hz @ 60 Hz
		Gamma:           28, // 2.8
		GlobalBright:    204,
		RedBright:       255,
		GreenBright:     255,
		BlueBright:      255,
		VRedBright:      255,
		BaseTempC:       temp,
		BaseVoltV:       volt,
		HumidityPct:     hum,
		Voltages9:       [9]byte{byte(volt * 10), byte(volt * 10), 49, 50, 50, 49, 50, 33, 18},
		GammaLUT:        lut,
		RawRegs:         make(map[uint32]byte),
	}
	// Seed identity Q12 3x3 Color Matrix (0x1000 = 4096 = 1.0 on diagonal) at 0x02000063
	putU16(sc.RawRegs, RegScannerColorMatrix+0, 4096)
	putU16(sc.RawRegs, RegScannerColorMatrix+8, 4096)
	putU16(sc.RawRegs, RegScannerColorMatrix+16, 4096)
	// Seed default linear Demura GrayScale tables (step 16, matching Coef_R/G/B.bin)
	dt := GenerateDemuraTables(DefaultDemuraConfig())
	copy(sc.GrayScaleR[:], dt.RedCoef)
	copy(sc.GrayScaleG[:], dt.GreenCoef)
	copy(sc.GrayScaleB[:], dt.BlueCoef)
	copy(sc.LowGrayCodeTab[:], dt.LowGrayCodes)
	return sc
}

func (s *MSD300Simulator) Read(p []byte) (int, error)  { return s.clientR.Read(p) }
func (s *MSD300Simulator) Write(p []byte) (int, error) { return s.clientW.Write(p) }

func (s *MSD300Simulator) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	_ = s.clientW.Close()
	_ = s.clientR.Close()
	_ = s.devW.Close()
	_ = s.devR.Close()
	return nil
}

func (s *MSD300Simulator) serve() {
	parser := NewRequestStreamParser()
	buf := make([]byte, 4096)
	for {
		n, err := s.devR.Read(buf)
		if n > 0 {
			pkts := parser.Feed(buf[:n])
			for _, req := range pkts {
				rep := s.handleRequest(req)
				if rep == nil {
					continue
				}
				raw, encErr := rep.Encode()
				if encErr == nil {
					_, _ = s.devW.Write(raw)
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *MSD300Simulator) handleRequest(req *Packet) *Packet {
	s.mu.Lock()
	defer s.mu.Unlock()

	if req.DstAddr != 0x00 && req.DstAddr != BroadcastSenderAddr {
		return nil
	}

	rep := &Packet{
		IsReply:       true,
		Ack:           AckOK,
		SerialNum:     req.SerialNum,
		SrcAddr:       req.DstAddr,
		DstAddr:       req.SrcAddr,
		DeviceType:    req.DeviceType,
		PortAddr:      req.PortAddr,
		ScanBoardAddr: req.ScanBoardAddr,
		Op:            req.Op,
		Reserved:      req.Reserved,
		RegAddr:       req.RegAddr,
	}

	switch req.DeviceType {
	case DeviceSender:
		if req.Op == OpRead {
			rep.Data = s.readSenderRegs(req.RegAddr, int(req.ReadLen))
		} else {
			s.writeSenderRegs(req.RegAddr, req.Data)
		}
		return rep

	case DeviceScanner:
		targets := s.matchScanners(req.PortAddr, req.ScanBoardAddr)
		if len(targets) == 0 {
			return nil
		}
		if req.Op == OpRead {
			rep.Data = s.readScannerRegs(targets[0], req.RegAddr, int(req.ReadLen))
		} else {
			for _, sc := range targets {
				s.writeScannerRegs(sc, req.RegAddr, req.Data)
			}
		}
		return rep

	case DeviceFunctionCard:
		if s.FuncCard == nil {
			return nil
		}
		if req.Op == OpRead {
			rep.Data = s.readFuncCardRegs(req.RegAddr, int(req.ReadLen))
		} else {
			s.writeFuncCardRegs(req.RegAddr, req.Data)
		}
		return rep

	default:
		rep.Ack = AckUnknownCmd
		return rep
	}
}

func (s *MSD300Simulator) matchScanners(port byte, scanAddr uint16) []*SimScannerState {
	var out []*SimScannerState
	for key, sc := range s.Scanners {
		pMatch := port == BroadcastPortAddr || byte(key[0]) == port
		cMatch := scanAddr == BroadcastScannerAddr || key[1] == scanAddr
		if pMatch && cMatch {
			out = append(out, sc)
		}
	}
	return out
}

func (s *MSD300Simulator) readSenderRegs(addr uint32, length int) []byte {
	// Fast path for EDID space 0x08000000..0x080000FF
	if addr >= RegSenderEDIDSpace && addr+uint32(length) <= RegSenderEDIDSpace+256 {
		off := addr - RegSenderEDIDSpace
		out := make([]byte, length)
		copy(out, s.EDID[off:off+uint32(length)])
		return out
	}

	elapsed := time.Since(s.startAt).Seconds()
	temp := 39.5 + math.Sin(elapsed*0.4)*1.0
	tempBytes := encodeTemp(temp)

	mem := make(map[uint32]byte)
	// Common info
	putU16(mem, RegSenderCompanyID, 0x0101)
	putU16(mem, RegSenderModelID, s.ModelID)
	putU16(mem, RegSenderProtocolVer, 0x0301)
	mem[RegSenderJumboFlag] = 0x00
	for i, b := range s.SN {
		mem[RegSenderSN+uint32(i)] = b
	}
	mem[RegSenderBootMode] = 0x00

	// Status / DVI / Display flags
	putU16(mem, RegSenderPhysicalAddr, 0x0000)
	mem[RegSenderTemp] = tempBytes[0]
	mem[RegSenderTemp+1] = tempBytes[1]
	mem[RegSenderHumidity] = 0x80 | 42
	putU16(mem, RegSenderEnvLux, s.EnvLux)
	mem[RegSenderDVISignal] = s.DVISig
	putU16(mem, RegSenderDVIFieldRate, s.DVIFPS)
	mem[RegSenderPortLinkState] = 0x03
	mem[RegSenderGenlockState] = 0x20
	mem[RegSenderVideoSource] = s.VideoSource
	putU16(mem, RegSenderDVIWidth, s.DVIWidth)
	putU16(mem, RegSenderDVIHeight, s.DVIHeight)
	putU16(mem, RegSenderDVIOffsetX, s.DVIOffsetX)
	putU16(mem, RegSenderDVIOffsetY, s.DVIOffsetY)
	putU16(mem, RegSenderRealDVIWidth, s.DVIWidth)
	mem[RegSenderVirtualMap] = s.VirtualMap
	mem[RegSenderMirrorDisplay] = s.MirrorDisp
	mem[RegSender18BitGammaEn] = s.Enable18Bit
	mem[RegSenderDeviceRole] = s.DeviceRole

	for k, v := range s.SenderRegs {
		mem[k] = v
	}

	out := make([]byte, length)
	for i := 0; i < length; i++ {
		out[i] = mem[addr+uint32(i)]
	}
	return out
}

func (s *MSD300Simulator) writeSenderRegs(addr uint32, data []byte) {
	if addr == RegSenderSaveParams {
		s.SavedSender = true
		return
	}
	if addr == RegSenderReloadFPGA {
		s.SenderFWReboots++
		return
	}
	if addr == RegSenderFactoryReset {
		s.SenderRegs = make(map[uint32]byte)
		return
	}
	// Sender FPGA firmware space (0x04000000..0x04FFFFFF)
	if addr >= RegSenderFPGAProgram && addr < RegSenderSoftwareSpace {
		s.SenderFWBytes += len(data)
		return
	}
	if addr >= RegSenderEDIDSpace && addr < RegSenderEDIDSpace+256 {
		for i, b := range data {
			off := int(addr-RegSenderEDIDSpace) + i
			if off >= 0 && off < len(s.EDID) {
				s.EDID[off] = b
			}
		}
		return
	}
	for i, b := range data {
		a := addr + uint32(i)
		switch a {
		case RegSenderVideoSource:
			s.VideoSource = b
		case RegSenderVirtualMap:
			s.VirtualMap = b
		case RegSenderMirrorDisplay:
			s.MirrorDisp = b
		case RegSender18BitGammaEn:
			s.Enable18Bit = b
		case RegSenderDeviceRole:
			s.DeviceRole = b
		default:
			s.SenderRegs[a] = b
		}
	}
	// Keep live DVI fields in sync when written
	if lo, ok := s.SenderRegs[RegSenderDVIWidth]; ok {
		s.DVIWidth = uint16(lo) | (uint16(s.SenderRegs[RegSenderDVIWidth+1]) << 8)
	}
	if lo, ok := s.SenderRegs[RegSenderDVIHeight]; ok {
		s.DVIHeight = uint16(lo) | (uint16(s.SenderRegs[RegSenderDVIHeight+1]) << 8)
	}
	if lo, ok := s.SenderRegs[RegSenderDVIOffsetX]; ok {
		s.DVIOffsetX = uint16(lo) | (uint16(s.SenderRegs[RegSenderDVIOffsetX+1]) << 8)
	}
	if lo, ok := s.SenderRegs[RegSenderDVIOffsetY]; ok {
		s.DVIOffsetY = uint16(lo) | (uint16(s.SenderRegs[RegSenderDVIOffsetY+1]) << 8)
	}
}

type simTableRegion struct {
	base uint32
	buf  []byte
}

func (sc *SimScannerState) tableRegions() []simTableRegion {
	return []simTableRegion{
		{RegScannerModuleRunLine, sc.ModuleRunLine[:]},
		{RegScannerBoardRunLine, sc.ScanBoardRunLine[:]},
		{RegScannerGammaTable, sc.GammaLUT},
		{RegScannerOETable, sc.OETable[:]},
		{RegScannerNewOETable, sc.NewOETable[:]},
		{RegScannerLowGrayCodeTab, sc.LowGrayCodeTab[:]},
		{RegScannerGrayScaleR, sc.GrayScaleR[:]},
		{RegScannerGrayScaleG, sc.GrayScaleG[:]},
		{RegScannerGrayScaleB, sc.GrayScaleB[:]},
		{RegScannerMagicGrayLut, sc.MagicGrayLut[:]},
	}
}

func (s *MSD300Simulator) readScannerRegs(sc *SimScannerState, addr uint32, length int) []byte {
	for _, r := range sc.tableRegions() {
		if addr >= r.base && addr+uint32(length) <= r.base+uint32(len(r.buf)) {
			off := addr - r.base
			out := make([]byte, length)
			copy(out, r.buf[off:off+uint32(length)])
			return out
		}
	}

	elapsed := time.Since(s.startAt).Seconds()
	temp := sc.BaseTempC + math.Sin(elapsed*0.5+float64(sc.ModelID&0xF))*0.5
	tempBytes := encodeTemp(temp)

	mem := make(map[uint32]byte)
	// Common info
	putU16(mem, RegScannerModelID, sc.ModelID)
	for i, b := range sc.FPGAVersion {
		mem[RegScannerFPGAGoldenVer+uint32(i)] = b
	}
	mem[RegScannerMonCardExist] = 0x01

	// Parameters (0x02000000..0x020001FF)
	mem[RegScannerGamma] = sc.Gamma
	mem[RegScannerGlobalBright] = sc.GlobalBright
	mem[RegScannerRedBright] = sc.RedBright
	mem[RegScannerGreenBright] = sc.GreenBright
	mem[RegScannerBlueBright] = sc.BlueBright
	mem[RegScannerVRedBright] = sc.VRedBright
	mem[RegScannerDataDirection] = sc.DataDirection
	mem[RegScannerModuleWidth] = sc.ModuleWidth
	mem[RegScannerModuleHeight] = sc.ModuleHeight
	mem[RegScannerChipType] = sc.ChipType
	mem[RegScannerScanType] = sc.ScanRatio
	mem[RegScannerOEPolarity] = sc.OEPolarity
	mem[RegScannerDecodeType] = sc.DecodeType
	mem[RegScannerModuleGroups] = sc.ModuleGroups
	mem[RegScannerCabinetCols] = sc.CabinetCols
	mem[RegScannerCabinetRows] = sc.CabinetRows
	putU16(mem, RegScannerControlWidth, sc.Width)
	putU16(mem, RegScannerControlHeight, sc.Height)
	mem[RegScannerPhysDataGroups] = sc.PhysDataGroups
	mem[RegScannerCascadeDir] = sc.CascadeDir
	mem[RegScannerLogicDataGrps] = sc.LogicDataGroups
	mem[RegScannerGrayDepth] = sc.GrayDepth
	mem[RegScannerGrayMode] = sc.GrayMode
	putU16(mem, RegScannerRefNumPerVs, sc.RefNumPerVs)
	putU16(mem, RegScannerLocalStartX, sc.LocalStartX)
	putU16(mem, RegScannerLocalStartY, sc.LocalStartY)

	// Control & Self-test
	mem[RegScannerKillMode] = sc.KillMode
	mem[RegScannerSelfTestMode] = sc.SelfTestMode
	mem[RegScannerLockMode] = sc.LockMode
	mem[RegScannerSmartSetMode] = sc.SmartSetMode
	mem[RegScannerBEREnable] = sc.BEREnabled
	putU16(mem, RegScannerBERCount, sc.BERCount)

	// Monitoring snapshot 0x0A000000 (82B) — authentic NovaStar TGProtocol wire format
	humByte := byte(0x80) | (byte(math.Round(sc.HumidityPct)) & 0x7F)
	voltByte := byte(0x80) | (byte(math.Round(sc.BaseVoltV*10.0)) & 0x7F)
	mem[RegScannerTemp] = tempBytes[0]
	mem[RegScannerTemp+1] = tempBytes[1]
	mem[RegScannerHumidity] = humByte
	mem[RegScannerVoltage] = voltByte
	for i, b := range sc.RowLineStatus {
		mem[RegScannerRowLineStatus+uint32(i)] = b
	}
	mem[RegScannerMonCardFlag] = 0xFF
	mem[RegScannerMonCardTemp] = tempBytes[0]
	mem[RegScannerMonCardTemp+1] = tempBytes[1]
	mem[RegScannerMonCardHumi] = humByte
	mem[RegScannerMonCardSmoke] = 0x80 | (sc.SmokeAlarm & 0x01)
	mem[RegScannerMonCardFans+0] = 0x80 | 45
	mem[RegScannerMonCardFans+1] = 0x80 | 44
	for i, v := range sc.Voltages9 {
		mem[RegScannerMonCardVolts+uint32(i)] = 0x80 | (v & 0x7F)
	}
	mem[RegScannerMonCardGeneral] = sc.GeneralStatus
	for i, b := range sc.ModuleStatus {
		mem[RegScannerMonCardModuleStatus+uint32(i)] = b
	}

	for k, v := range sc.RawRegs {
		mem[k] = v
	}

	out := make([]byte, length)
	for i := 0; i < length; i++ {
		out[i] = mem[addr+uint32(i)]
	}
	return out
}

func (s *MSD300Simulator) writeScannerRegs(sc *SimScannerState, addr uint32, data []byte) {
	switch addr {
	case RegScannerSaveToFlash:
		sc.SavedFlash = true
		return
	case RegScannerRecalcParams:
		return
	case RegScannerGenLinearRunLine:
		sc.GenLinearRunLineCount++
		return
	case RegScannerBERClear:
		sc.BERCount = 0
		return
	case RegScannerSaveFPGAWork, RegScannerSaveFPGAGold, RegScannerSaveMCU:
		sc.FirmwareSaves++
		return
	case RegScannerRebootWork, RegScannerRebootGolden, RegScannerRebootMCU:
		sc.FirmwareReboots++
		return
	case RegScannerCoefSaveSPI, RegScannerCoefSolidify, RegScannerSaveCommonCoef:
		sc.CoefSavesSPI++
		return
	case RegScannerCoefSaveIIC:
		sc.CoefSavesIIC++
		return
	case RegScannerCoefReloadSPI, RegScannerCoefReloadIIC:
		sc.CoefReloads++
		return
	case RegScannerCoefEraseSPI, RegScannerCoefEraseIIC, RegScannerSeamEraseSPI:
		sc.CoefErases++
		return
	case RegScannerCorrectionMode, RegScannerLowLumCorrectOn:
		sc.RawRegs[addr] = data[0]
		return
	}
	// Calibration pixel coefficient 2MB space (0x07000000..0x071FFFFF)
	if addr >= RegScannerCorrectionData && addr < RegScannerFPGAProgram {
		sc.CoefBytesWritten += len(data)
		return
	}
	for _, r := range sc.tableRegions() {
		if addr >= r.base && addr < r.base+uint32(len(r.buf)) {
			off := int(addr - r.base)
			copy(r.buf[off:], data)
			return
		}
	}
	// Firmware staging spaces: FPGA (0x08000000), MCU (0x09000000), Font (0x19000000), Table (0x20000000)
	if (addr >= RegScannerFPGAProgram && addr < RegScannerAllMonitorData) ||
		(addr >= 0x19000000 && addr < RegScannerGrayScaleR) {
		sc.FirmwareBytesWritten += len(data)
		return
	}
	for i, b := range data {
		a := addr + uint32(i)
		switch a {
		case RegScannerGamma:
			sc.Gamma = b
		case RegScannerGlobalBright:
			sc.GlobalBright = b
		case RegScannerRedBright:
			sc.RedBright = b
		case RegScannerGreenBright:
			sc.GreenBright = b
		case RegScannerBlueBright:
			sc.BlueBright = b
		case RegScannerVRedBright:
			sc.VRedBright = b
		case RegScannerDataDirection:
			sc.DataDirection = b
		case RegScannerModuleWidth:
			sc.ModuleWidth = b
		case RegScannerModuleHeight:
			sc.ModuleHeight = b
		case RegScannerChipType:
			sc.ChipType = b
		case RegScannerScanType:
			sc.ScanRatio = b
		case RegScannerOEPolarity:
			sc.OEPolarity = b
		case RegScannerDecodeType:
			sc.DecodeType = b
		case RegScannerModuleGroups:
			sc.ModuleGroups = b
		case RegScannerCabinetCols:
			sc.CabinetCols = b
		case RegScannerCabinetRows:
			sc.CabinetRows = b
		case RegScannerPhysDataGroups:
			sc.PhysDataGroups = b
		case RegScannerCascadeDir:
			sc.CascadeDir = b
		case RegScannerLogicDataGrps:
			sc.LogicDataGroups = b
		case RegScannerGrayDepth:
			sc.GrayDepth = b
		case RegScannerGrayMode:
			sc.GrayMode = b
		case RegScannerKillMode:
			sc.KillMode = b
		case RegScannerSelfTestMode:
			sc.SelfTestMode = b
		case RegScannerLockMode:
			sc.LockMode = b
		case RegScannerSmartSetMode:
			sc.SmartSetMode = b
		case RegScannerBEREnable:
			sc.BEREnabled = b
		default:
			sc.RawRegs[a] = b
		}
	}
	// Sync multi-byte uint16 fields if written via raw blocks
	if lo, ok := sc.RawRegs[RegScannerControlWidth]; ok {
		sc.Width = uint16(lo) | (uint16(sc.RawRegs[RegScannerControlWidth+1]) << 8)
		delete(sc.RawRegs, RegScannerControlWidth)
		delete(sc.RawRegs, RegScannerControlWidth+1)
	}
	if lo, ok := sc.RawRegs[RegScannerControlHeight]; ok {
		sc.Height = uint16(lo) | (uint16(sc.RawRegs[RegScannerControlHeight+1]) << 8)
		delete(sc.RawRegs, RegScannerControlHeight)
		delete(sc.RawRegs, RegScannerControlHeight+1)
	}
	if lo, ok := sc.RawRegs[RegScannerRefNumPerVs]; ok {
		sc.RefNumPerVs = uint16(lo) | (uint16(sc.RawRegs[RegScannerRefNumPerVs+1]) << 8)
		delete(sc.RawRegs, RegScannerRefNumPerVs)
		delete(sc.RawRegs, RegScannerRefNumPerVs+1)
	}
	if lo, ok := sc.RawRegs[RegScannerLocalStartX]; ok {
		sc.LocalStartX = uint16(lo) | (uint16(sc.RawRegs[RegScannerLocalStartX+1]) << 8)
		delete(sc.RawRegs, RegScannerLocalStartX)
		delete(sc.RawRegs, RegScannerLocalStartX+1)
	}
	if lo, ok := sc.RawRegs[RegScannerLocalStartY]; ok {
		sc.LocalStartY = uint16(lo) | (uint16(sc.RawRegs[RegScannerLocalStartY+1]) << 8)
		delete(sc.RawRegs, RegScannerLocalStartY)
		delete(sc.RawRegs, RegScannerLocalStartY+1)
	}
}

func (s *MSD300Simulator) readFuncCardRegs(addr uint32, length int) []byte {
	fc := s.FuncCard
	elapsed := time.Since(s.startAt).Seconds()
	temp := fc.TempC + math.Sin(elapsed*0.3)*0.4
	tempBytes := encodeTemp(temp)
	humByte := byte(0x80) | (byte(math.Round(fc.HumidityPct)) & 0x7F)
	voltByte := byte(0x80) | (byte(math.Round(fc.VoltageV*10.0)) & 0x7F)

	mem := make(map[uint32]byte)
	putU16(mem, RegFuncCardCompanyID, 0x0101)
	putU16(mem, RegFuncCardModelID, fc.ModelID)
	for i, b := range fc.GoldenFPGA {
		mem[RegFuncCardGoldenFPGA+uint32(i)] = b
	}
	mem[RegFuncCardMonCardExist] = 0x01

	// 0x04000000: Temp(2B), Humi(1B), Volt(1B)
	mem[RegFuncCardAllStatus+0] = tempBytes[0]
	mem[RegFuncCardAllStatus+1] = tempBytes[1]
	mem[RegFuncCardAllStatus+2] = humByte
	mem[RegFuncCardAllStatus+3] = voltByte

	// 0x0400000F (14B): Link(1: 0x00=OK), Temp(2), Humi(1), Smoke(1), Fans(4), Volt(5)
	mem[RegFuncCardMonitorData+0] = 0x00
	mem[RegFuncCardMonitorData+1] = tempBytes[0]
	mem[RegFuncCardMonitorData+2] = tempBytes[1]
	mem[RegFuncCardMonitorData+3] = humByte
	mem[RegFuncCardMonitorData+4] = 0x80 | (fc.SmokeAlarm & 0x01)
	mem[RegFuncCardMonitorData+5] = 0x80 | 42
	mem[RegFuncCardMonitorData+6] = 0x80 | 43
	mem[RegFuncCardMonitorData+9] = 0x80 | 50
	mem[RegFuncCardMonitorData+10] = 0x80 | 50
	mem[RegFuncCardMonitorData+11] = 0x80 | 49
	mem[RegFuncCardMonitorData+12] = 0x80 | 50
	mem[RegFuncCardMonitorData+13] = 0x80 | 33

	// 0x05000000: RTC (7B)
	for i, b := range fc.RTC {
		mem[RegFuncCardTime+uint32(i)] = b
	}
	// 0x05000010: 8 relays
	for i, b := range fc.Relays {
		mem[RegFuncCardPowerRelays+uint32(i)] = b
	}
	// 0x05000020: 48B schedules
	for i, b := range fc.Schedules {
		mem[RegFuncCardPowerSchedule+uint32(i)] = b
	}
	mem[RegFuncCardPowerMode] = fc.PowerMode
	mem[RegFuncCardPowerDelay] = fc.StepDelaySec

	// 0x06000000: External light sensor (5B)
	putU16(mem, RegFuncCardOutDevice, fc.ExtLux)
	mem[RegFuncCardOutDevice+2] = 0x01 // valid

	// 0x07000000: Audio freq
	mem[RegFuncCardAudio] = fc.AudioFreq

	for k, v := range fc.RawRegs {
		mem[k] = v
	}
	out := make([]byte, length)
	for i := 0; i < length; i++ {
		out[i] = mem[addr+uint32(i)]
	}
	return out
}

func (s *MSD300Simulator) writeFuncCardRegs(addr uint32, data []byte) {
	fc := s.FuncCard
	if addr == RegFuncCardPowerAll && len(data) > 0 {
		v := byte(0x00)
		if data[0] != 0 {
			v = 0x01
		}
		for i := range fc.Relays {
			fc.Relays[i] = v
		}
		return
	}
	for i, b := range data {
		a := addr + uint32(i)
		switch {
		case a >= RegFuncCardTime && a < RegFuncCardTime+7:
			fc.RTC[a-RegFuncCardTime] = b
		case a >= RegFuncCardPowerRelays && a < RegFuncCardPowerRelays+8:
			fc.Relays[a-RegFuncCardPowerRelays] = b
		case a >= RegFuncCardPowerSchedule && a < RegFuncCardPowerSchedule+48:
			fc.Schedules[a-RegFuncCardPowerSchedule] = b
		case a == RegFuncCardPowerMode:
			fc.PowerMode = b
		case a == RegFuncCardPowerDelay:
			fc.StepDelaySec = b
		case a == RegFuncCardAudio:
			fc.AudioFreq = b
		default:
			fc.RawRegs[a] = b
		}
	}
}

func putU16(m map[uint32]byte, addr uint32, v uint16) {
	var b [2]byte
	binary.LittleEndian.PutUint16(b[:], v)
	m[addr] = b[0]
	m[addr+1] = b[1]
}
