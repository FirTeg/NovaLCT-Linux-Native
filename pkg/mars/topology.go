package mars

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"sort"
)

// RoutePattern defines standard NovaLCT daisy-chain wiring orders for LED cabinets.
type RoutePattern string

const (
	RouteTopLeftHorizSnake     RoutePattern = "tl-h-snake" // Top-Left -> Right, snake down
	RouteTopRightHorizSnake    RoutePattern = "tr-h-snake" // Top-Right -> Left, snake down
	RouteBottomLeftHorizSnake  RoutePattern = "bl-h-snake" // Bottom-Left -> Right, snake up
	RouteBottomRightHorizSnake RoutePattern = "br-h-snake" // Bottom-Right -> Left, snake up
	RouteTopLeftVertSnake      RoutePattern = "tl-v-snake" // Top-Left -> Down, snake right
	RouteTopRightVertSnake     RoutePattern = "tr-v-snake" // Top-Right -> Down, snake left
	RouteBottomLeftVertSnake   RoutePattern = "bl-v-snake" // Bottom-Left -> Up, snake right
	RouteBottomRightVertSnake  RoutePattern = "br-v-snake" // Bottom-Right -> Up, snake left
)

// AllRoutePatterns lists all supported auto-routing modes for GUI dropdowns & CLI help.
var AllRoutePatterns = []RoutePattern{
	RouteTopLeftHorizSnake,
	RouteTopRightHorizSnake,
	RouteBottomLeftHorizSnake,
	RouteBottomRightHorizSnake,
	RouteTopLeftVertSnake,
	RouteTopRightVertSnake,
	RouteBottomLeftVertSnake,
	RouteBottomRightVertSnake,
}

// CabinetNode describes one receiving card / cabinet placement on the LED screen canvas.
type CabinetNode struct {
	SenderAddr    byte   `json:"sender_addr"`
	PortAddr      byte   `json:"port_addr"`
	ScanBoardAddr uint16 `json:"scan_board_addr"`
	X             uint16 `json:"x"`
	Y             uint16 `json:"y"`
	Width         uint16 `json:"width"`
	Height        uint16 `json:"height"`
	ModelName     string `json:"model_name,omitempty"`
}

// PortArea represents one sending card Ethernet port's loaded pixel bounding box (9B register block).
type PortArea struct {
	PortAddr  byte   `json:"port_addr"`
	Enabled   bool   `json:"enabled"`
	Width     uint16 `json:"width"`
	Height    uint16 `json:"height"`
	OffsetX   uint16 `json:"offset_x"`
	OffsetY   uint16 `json:"offset_y"`
	CardCount uint16 `json:"card_count"`
	IsSlave   bool   `json:"is_slave"` // True => Redundancy backup/slave port
}

// ScreenTopology captures the complete screen mapping & redundancy setup for a sending card.
type ScreenTopology struct {
	Name        string        `json:"name"`
	SenderAddr  byte          `json:"sender_addr"`
	PortCount   int           `json:"port_count"`
	DeviceSlave bool          `json:"device_slave"` // 0x0200009D: false=Master (0x5A), true=Slave (0xA5)
	Cabinets    []CabinetNode `json:"cabinets"`
	Ports       []PortArea    `json:"ports"`
}

// TotalBounds returns the overall bounding width and height in pixels across all cabinets.
func (t *ScreenTopology) TotalBounds() (width, height uint16) {
	for _, c := range t.Cabinets {
		if r := c.X + c.Width; r > width {
			width = r
		}
		if b := c.Y + c.Height; b > height {
			height = b
		}
	}
	return width, height
}

// RecomputePortAreas recalculates PortArea bounding boxes and card counts from Cabinets while preserving IsSlave flags.
func (t *ScreenTopology) RecomputePortAreas() {
	numPorts := t.PortCount
	if numPorts <= 0 {
		numPorts = 2
	}
	for _, c := range t.Cabinets {
		if int(c.PortAddr)+1 > numPorts {
			numPorts = int(c.PortAddr) + 1
		}
	}
	t.PortCount = numPorts

	slaveMap := make(map[byte]bool)
	for _, p := range t.Ports {
		slaveMap[p.PortAddr] = p.IsSlave
	}

	ports := make([]PortArea, numPorts)
	for i := 0; i < numPorts; i++ {
		ports[i] = PortArea{
			PortAddr: byte(i),
			IsSlave:  slaveMap[byte(i)],
		}
	}

	type bbox struct {
		seen                   bool
		minX, minY, maxX, maxY uint16
		count                  uint16
	}
	boxes := make([]bbox, numPorts)
	for _, c := range t.Cabinets {
		idx := int(c.PortAddr)
		if idx < 0 || idx >= numPorts {
			continue
		}
		b := &boxes[idx]
		if !b.seen {
			b.seen = true
			b.minX = c.X
			b.minY = c.Y
			b.maxX = c.X + c.Width
			b.maxY = c.Y + c.Height
		} else {
			if c.X < b.minX {
				b.minX = c.X
			}
			if c.Y < b.minY {
				b.minY = c.Y
			}
			if c.X+c.Width > b.maxX {
				b.maxX = c.X + c.Width
			}
			if c.Y+c.Height > b.maxY {
				b.maxY = c.Y + c.Height
			}
		}
		b.count++
	}

	for i := 0; i < numPorts; i++ {
		if boxes[i].seen {
			ports[i].Enabled = true
			ports[i].OffsetX = boxes[i].minX
			ports[i].OffsetY = boxes[i].minY
			ports[i].Width = boxes[i].maxX - boxes[i].minX
			ports[i].Height = boxes[i].maxY - boxes[i].minY
			ports[i].CardCount = boxes[i].count
		}
	}
	t.Ports = ports
}

// GenerateRegularTopology builds an evenly distributed regular cabinet grid across numPorts using the chosen wiring pattern.
func GenerateRegularTopology(senderAddr byte, rows, cols int, cabW, cabH uint16, numPorts int, pattern RoutePattern) *ScreenTopology {
	if rows < 1 {
		rows = 1
	}
	if cols < 1 {
		cols = 1
	}
	if numPorts < 1 {
		numPorts = 1
	}

	// Build ordered grid coordinates according to snake pattern
	type cell struct{ r, c int }
	var ordered []cell

	switch pattern {
	case RouteTopRightHorizSnake:
		for r := 0; r < rows; r++ {
			if r%2 == 0 {
				for c := cols - 1; c >= 0; c-- {
					ordered = append(ordered, cell{r, c})
				}
			} else {
				for c := 0; c < cols; c++ {
					ordered = append(ordered, cell{r, c})
				}
			}
		}
	case RouteBottomLeftHorizSnake:
		for i, r := 0, rows-1; r >= 0; i, r = i+1, r-1 {
			if i%2 == 0 {
				for c := 0; c < cols; c++ {
					ordered = append(ordered, cell{r, c})
				}
			} else {
				for c := cols - 1; c >= 0; c-- {
					ordered = append(ordered, cell{r, c})
				}
			}
		}
	case RouteBottomRightHorizSnake:
		for i, r := 0, rows-1; r >= 0; i, r = i+1, r-1 {
			if i%2 == 0 {
				for c := cols - 1; c >= 0; c-- {
					ordered = append(ordered, cell{r, c})
				}
			} else {
				for c := 0; c < cols; c++ {
					ordered = append(ordered, cell{r, c})
				}
			}
		}
	case RouteTopLeftVertSnake:
		for c := 0; c < cols; c++ {
			if c%2 == 0 {
				for r := 0; r < rows; r++ {
					ordered = append(ordered, cell{r, c})
				}
			} else {
				for r := rows - 1; r >= 0; r-- {
					ordered = append(ordered, cell{r, c})
				}
			}
		}
	case RouteTopRightVertSnake:
		for i, c := 0, cols-1; c >= 0; i, c = i+1, c-1 {
			if i%2 == 0 {
				for r := 0; r < rows; r++ {
					ordered = append(ordered, cell{r, c})
				}
			} else {
				for r := rows - 1; r >= 0; r-- {
					ordered = append(ordered, cell{r, c})
				}
			}
		}
	case RouteBottomLeftVertSnake:
		for c := 0; c < cols; c++ {
			if c%2 == 0 {
				for r := rows - 1; r >= 0; r-- {
					ordered = append(ordered, cell{r, c})
				}
			} else {
				for r := 0; r < rows; r++ {
					ordered = append(ordered, cell{r, c})
				}
			}
		}
	case RouteBottomRightVertSnake:
		for i, c := 0, cols-1; c >= 0; i, c = i+1, c-1 {
			if i%2 == 0 {
				for r := rows - 1; r >= 0; r-- {
					ordered = append(ordered, cell{r, c})
				}
			} else {
				for r := 0; r < rows; r++ {
					ordered = append(ordered, cell{r, c})
				}
			}
		}
	default: // RouteTopLeftHorizSnake
		for r := 0; r < rows; r++ {
			if r%2 == 0 {
				for c := 0; c < cols; c++ {
					ordered = append(ordered, cell{r, c})
				}
			} else {
				for c := cols - 1; c >= 0; c-- {
					ordered = append(ordered, cell{r, c})
				}
			}
		}
	}

	total := len(ordered)
	usedPorts := numPorts
	if usedPorts > total {
		usedPorts = total
	}
	perPort := (total + usedPorts - 1) / usedPorts

	topo := &ScreenTopology{
		Name:       fmt.Sprintf("%dx%d (%dx%d px)", cols, rows, cols*int(cabW), rows*int(cabH)),
		SenderAddr: senderAddr,
		PortCount:  numPorts,
	}

	portCardIdx := make(map[byte]uint16)
	for idx, pos := range ordered {
		p := byte(idx / perPort)
		if int(p) >= usedPorts {
			p = byte(usedPorts - 1)
		}
		cardIdx := portCardIdx[p]
		portCardIdx[p] = cardIdx + 1
		topo.Cabinets = append(topo.Cabinets, CabinetNode{
			SenderAddr:    senderAddr,
			PortAddr:      p,
			ScanBoardAddr: cardIdx,
			X:             uint16(pos.c) * cabW,
			Y:             uint16(pos.r) * cabH,
			Width:         cabW,
			Height:        cabH,
		})
	}
	topo.RecomputePortAreas()
	return topo
}

// portAreaRegAddr returns the verified Mars 3G register base for Ethernet port p (9-byte block).
func portAreaRegAddr(port int) uint32 {
	switch {
	case port < 4:
		return RegSenderPort0Enable + uint32(port)*9
	case port < 8:
		return RegSenderPort4Enable + uint32(port-4)*9
	case port < 16:
		return RegSenderPort8Enable + uint32(port-8)*9
	default:
		return RegSenderPort16Enable + uint32(port-16)*9
	}
}

// portCardCountRegAddr returns the verified Mars 3G register for card count on port p.
func portCardCountRegAddr(port int) uint32 {
	if port < 8 {
		return RegSenderPortCardCount + uint32(port)*0x20
	}
	return RegSenderPortCardCnt16 + uint32(port-8)*0x20
}

// portMasterSlaveRegAddr returns the verified Mars 3G redundancy Master/Slave register for port p.
func portMasterSlaveRegAddr(port int) uint32 {
	switch {
	case port < 4:
		return RegSenderMasterSlave0 + uint32(port)
	case port < 8:
		return RegSenderMasterSlave4 + uint32(port-4)
	default:
		return RegSenderMasterSlave8 + uint32(port-8)
	}
}

// ReadScreenTopology reads the live Screen Configuration (Port Areas, Card Counts, Cabinet XY Coordinates,
// Redundancy, and Receiving Card pixel sizes) directly from the sending & receiving cards.
func (c *Client) ReadScreenTopology(ctx context.Context, senderAddr byte) (*ScreenTopology, error) {
	sender, err := c.ProbeSender(ctx, senderAddr)
	if err != nil {
		return nil, err
	}

	topo := &ScreenTopology{
		Name:       sender.ModelName,
		SenderAddr: senderAddr,
		PortCount:  sender.PortCount,
		Ports:      make([]PortArea, sender.PortCount),
	}

	// Read device Master/Slave role (0x0200009D)
	if role, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderDeviceRole, 1); err == nil && len(role) == 1 {
		topo.DeviceSlave = role[0] == SenderRoleSlave
	}

	// Discover live receiving cards to know their pixel WxH and model names
	scanners := c.DiscoverScanners(ctx, senderAddr, sender.PortCount, 32)
	scanMap := make(map[[2]uint16]*ScannerInfo)
	for _, sc := range scanners {
		scanMap[[2]uint16{uint16(sc.PortAddr), sc.ScanBoardAddr}] = sc
	}

	for p := 0; p < sender.PortCount; p++ {
		pa := PortArea{PortAddr: byte(p)}

		// Port load area (9B: Enable, W, H, OffsetX, OffsetY)
		if raw, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, portAreaRegAddr(p), 9); err == nil && len(raw) == 9 {
			pa.Enabled = raw[0] != 0
			pa.Width = binary.LittleEndian.Uint16(raw[1:3])
			pa.Height = binary.LittleEndian.Uint16(raw[3:5])
			pa.OffsetX = binary.LittleEndian.Uint16(raw[5:7])
			pa.OffsetY = binary.LittleEndian.Uint16(raw[7:9])
		}

		// Redundancy role per port
		if ms, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, portMasterSlaveRegAddr(p), 1); err == nil && len(ms) == 1 {
			pa.IsSlave = ms[0] != 0
		}

		// Card count on port
		if cntRaw, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, portCardCountRegAddr(p), 2); err == nil && len(cntRaw) == 2 {
			pa.CardCount = binary.LittleEndian.Uint16(cntRaw)
		}

		// Determine how many cabinets to read coordinates for
		cardCount := int(pa.CardCount)
		for _, sc := range scanners {
			if int(sc.PortAddr) == p && int(sc.ScanBoardAddr)+1 > cardCount {
				cardCount = int(sc.ScanBoardAddr) + 1
			}
		}
		if cardCount > 64 {
			cardCount = 64
		}

		if cardCount > 0 {
			coordAddr := RegSenderScannerCoords + uint32(p)*0x1000
			coordRaw, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, coordAddr, uint32(cardCount*4))
			for idx := 0; idx < cardCount; idx++ {
				var x, y uint16
				if err == nil && len(coordRaw) >= (idx+1)*4 {
					x = binary.LittleEndian.Uint16(coordRaw[idx*4 : idx*4+2])
					y = binary.LittleEndian.Uint16(coordRaw[idx*4+2 : idx*4+4])
				}
				w, h := uint16(256), uint16(256)
				mname := ""
				if sc, ok := scanMap[[2]uint16{uint16(p), uint16(idx)}]; ok {
					if sc.Width > 0 {
						w = sc.Width
					}
					if sc.Height > 0 {
						h = sc.Height
					}
					mname = sc.ModelName
				}
				topo.Cabinets = append(topo.Cabinets, CabinetNode{
					SenderAddr:    senderAddr,
					PortAddr:      byte(p),
					ScanBoardAddr: uint16(idx),
					X:             x,
					Y:             y,
					Width:         w,
					Height:        h,
					ModelName:     mname,
				})
			}
		}
		topo.Ports[p] = pa
	}

	sort.Slice(topo.Cabinets, func(i, j int) bool {
		if topo.Cabinets[i].PortAddr != topo.Cabinets[j].PortAddr {
			return topo.Cabinets[i].PortAddr < topo.Cabinets[j].PortAddr
		}
		return topo.Cabinets[i].ScanBoardAddr < topo.Cabinets[j].ScanBoardAddr
	})
	return topo, nil
}

// SendScreenTopology writes the complete Screen Configuration to the sending card and receiving cards:
//   - Port Load Areas (0x02000050+, 9B per port)
//   - Port Redundancy Master/Slave (0x02000018+) & Device Role (0x0200009D)
//   - Card Count per Port (0x03100000+)
//   - Receiving Card XY Coordinates (0x03000000 + port*0x1000 + card*4)
//   - Per-Scanner LocalStartX/Y (0x020000AF) & ControlWidth/Height (0x02000017)
//   - Optional Flash Save (Sender 0x01000001 + Scanners 0x01000011)
func (c *Client) SendScreenTopology(ctx context.Context, topo *ScreenTopology, saveToFlash bool) error {
	topo.RecomputePortAreas()
	sa := topo.SenderAddr

	role := SenderRoleMaster
	if topo.DeviceSlave {
		role = SenderRoleSlave
	}
	if err := c.WriteReg(ctx, sa, DeviceSender, 0, 0, RegSenderDeviceRole, []byte{role}); err != nil {
		return fmt.Errorf("write sender role: %w", err)
	}

	for _, pa := range topo.Ports {
		var block [9]byte
		if pa.Enabled {
			block[0] = 0x01
		}
		binary.LittleEndian.PutUint16(block[1:3], pa.Width)
		binary.LittleEndian.PutUint16(block[3:5], pa.Height)
		binary.LittleEndian.PutUint16(block[5:7], pa.OffsetX)
		binary.LittleEndian.PutUint16(block[7:9], pa.OffsetY)
		if err := c.WriteReg(ctx, sa, DeviceSender, 0, 0, portAreaRegAddr(int(pa.PortAddr)), block[:]); err != nil {
			return fmt.Errorf("write port %d load area: %w", pa.PortAddr, err)
		}

		var ms byte
		if pa.IsSlave {
			ms = 0x01
		}
		if err := c.WriteReg(ctx, sa, DeviceSender, 0, 0, portMasterSlaveRegAddr(int(pa.PortAddr)), []byte{ms}); err != nil {
			return fmt.Errorf("write port %d redundancy: %w", pa.PortAddr, err)
		}

		var cnt [2]byte
		binary.LittleEndian.PutUint16(cnt[:], pa.CardCount)
		if err := c.WriteReg(ctx, sa, DeviceSender, 0, 0, portCardCountRegAddr(int(pa.PortAddr)), cnt[:]); err != nil {
			return fmt.Errorf("write port %d card count: %w", pa.PortAddr, err)
		}
	}

	byPort := make(map[byte][]CabinetNode)
	for _, cab := range topo.Cabinets {
		byPort[cab.PortAddr] = append(byPort[cab.PortAddr], cab)
	}
	for port, cabs := range byPort {
		sort.Slice(cabs, func(i, j int) bool { return cabs[i].ScanBoardAddr < cabs[j].ScanBoardAddr })
		maxIdx := uint16(0)
		for _, cab := range cabs {
			if cab.ScanBoardAddr > maxIdx {
				maxIdx = cab.ScanBoardAddr
			}
		}
		buf := make([]byte, int(maxIdx+1)*4)
		for _, cab := range cabs {
			off := int(cab.ScanBoardAddr) * 4
			binary.LittleEndian.PutUint16(buf[off:off+2], cab.X)
			binary.LittleEndian.PutUint16(buf[off+2:off+4], cab.Y)
		}
		coordAddr := RegSenderScannerCoords + uint32(port)*0x1000
		if err := c.WriteReg(ctx, sa, DeviceSender, 0, 0, coordAddr, buf); err != nil {
			return fmt.Errorf("write port %d scanner coordinates: %w", port, err)
		}

		// Best-effort update per-scanner local X/Y and W/H (ignore offline cards during partial setups)
		for _, cab := range cabs {
			var xy [4]byte
			binary.LittleEndian.PutUint16(xy[0:2], cab.X)
			binary.LittleEndian.PutUint16(xy[2:4], cab.Y)
			_ = c.WriteReg(ctx, sa, DeviceScanner, cab.PortAddr, cab.ScanBoardAddr, RegScannerLocalStartX, xy[:])
			if cab.Width > 0 && cab.Height > 0 {
				var wh [4]byte
				binary.LittleEndian.PutUint16(wh[0:2], cab.Width)
				binary.LittleEndian.PutUint16(wh[2:4], cab.Height)
				_ = c.WriteReg(ctx, sa, DeviceScanner, cab.PortAddr, cab.ScanBoardAddr, RegScannerControlWidth, wh[:])
			}
		}
	}

	if saveToFlash {
		if err := c.SaveSenderParams(ctx, sa); err != nil {
			return fmt.Errorf("save sender flash: %w", err)
		}
		_ = c.SaveScannerParams(ctx, sa, BroadcastPortAddr, BroadcastScannerAddr)
	}
	return nil
}

// SaveTopologyFile saves a ScreenTopology as a formatted JSON (.scr.json / .scr) project file.
func SaveTopologyFile(path string, topo *ScreenTopology) error {
	topo.RecomputePortAreas()
	data, err := json.MarshalIndent(topo, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

// LoadTopologyFile loads a ScreenTopology from a JSON / .scr file.
func LoadTopologyFile(path string) (*ScreenTopology, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var topo ScreenTopology
	if err := json.Unmarshal(data, &topo); err != nil {
		return nil, fmt.Errorf("parse topology %q: %w", path, err)
	}
	topo.RecomputePortAreas()
	return &topo, nil
}
