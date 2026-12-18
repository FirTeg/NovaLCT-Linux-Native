package mars

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// FirmwareCommand matches <CommandConfig> in NovaStar Bin/Config/*_Config.xml.
type FirmwareCommand struct {
	CmdName         string `xml:"CmdName" json:"cmd_name"`
	IsCommonCmd     bool   `xml:"IsCommonCmd" json:"is_common_cmd"`
	DataRaw         string `xml:"Data" json:"data_raw"`
	Address         uint32 `xml:"Address" json:"address"`
	WaitTimeMs      int    `xml:"WaitTime" json:"wait_time_ms"`
	TimeOutMs       int    `xml:"TimeOut" json:"timeout_ms"`
	ExecuteTimes    int    `xml:"ExecuteTimes" json:"execute_times"`
	CmdFromNoneType int    `xml:"CmdFromNoneType" json:"cmd_from_none_type"`
	SpecialPackID   int    `xml:"SpecialPackID" json:"special_pack_id"`
}

// ParseDataBytes converts NovaStar XML <Data> formats ("0", "05", "2-72", "0x5A") to wire bytes.
func (fc FirmwareCommand) ParseDataBytes() ([]byte, error) {
	s := strings.TrimSpace(fc.DataRaw)
	if s == "" {
		return []byte{0x00}, nil
	}
	parts := strings.Split(s, "-")
	out := make([]byte, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		v, err := strconv.ParseUint(p, 0, 8)
		if err != nil {
			// Fallback: try hex without 0x prefix
			v, err = strconv.ParseUint(p, 16, 8)
			if err != nil {
				return nil, fmt.Errorf("invalid command data byte %q in %q: %w", p, fc.DataRaw, err)
			}
		}
		out = append(out, byte(v))
	}
	if len(out) == 0 {
		return []byte{0x00}, nil
	}
	return out, nil
}

// FirmwareFileEntry matches <FileInfo> inside a NovaStar <DataPackage> XML manifest.
type FirmwareFileEntry struct {
	IsSupportBroadcast   bool              `xml:"IsSupportBroadcast" json:"is_support_broadcast"`
	IsMCUFile            bool              `xml:"IsMCUFile" json:"is_mcu_file"`
	FileLabel            string            `xml:"FileLabel" json:"file_label"`
	Version              string            `xml:"Version" json:"version"`
	Remark               string            `xml:"Remark" json:"remark"`
	Address              uint32            `xml:"Address" json:"address"`
	FileName             string            `xml:"FileName" json:"file_name"`
	ExtendNum            int               `xml:"ExtendNum" json:"extend_num"`
	IsFileAddrNoIncrease bool              `xml:"IsFileAddrNoIncrease" json:"is_file_addr_no_increase"`
	Commands             []FirmwareCommand `xml:"CommandConfig" json:"commands"`

	// Runtime-populated payload fields (not serialized in XML)
	Payload       []byte `xml:"-" json:"-"`
	PayloadSize   int    `xml:"-" json:"payload_size"`
	PayloadLoaded bool   `xml:"-" json:"payload_loaded"`
	SHA256        string `xml:"-" json:"sha256,omitempty"`
}

// FirmwarePackage represents a parsed NovaStar DataPackage XML manifest + optional binary payloads.
type FirmwarePackage struct {
	SourcePath        string              `xml:"-" json:"source_path"`
	BigMarker         string              `xml:"BigMarker" json:"big_marker"`
	DeviceTypes       string              `xml:"DeviceTypes" json:"device_types"`
	ModuleID          uint16              `xml:"ModuleID" json:"module_id"`
	ModelName         string              `xml:"-" json:"model_name"`
	Version           string              `xml:"Version" json:"version"`
	CreatePackageTime string              `xml:"CreatePackageTime" json:"create_package_time"`
	BeforeStartCmd    []FirmwareCommand   `xml:"BeforeStartCmd>CommandConfig" json:"before_start_cmd,omitempty"`
	EndSendCmd        []FirmwareCommand   `xml:"EndSendCmd>CommandConfig" json:"end_send_cmd,omitempty"`
	Files             []FirmwareFileEntry `xml:"FileInfo" json:"files"`
}

// TargetDeviceType returns DeviceSender or DeviceScanner based on DeviceTypes.
func (p *FirmwarePackage) TargetDeviceType() DeviceType {
	switch strings.ToLower(strings.TrimSpace(p.DeviceTypes)) {
	case "sender", "sendingcard":
		return DeviceSender
	case "functioncard", "funccard":
		return DeviceFunctionCard
	default:
		return DeviceScanner
	}
}

// TotalPayloadBytes sums the loaded binary payload bytes across all FileInfo entries.
func (p *FirmwarePackage) TotalPayloadBytes() int64 {
	var total int64
	for _, f := range p.Files {
		total += int64(len(f.Payload))
	}
	return total
}

// AllPayloadsLoaded reports whether every referenced FileInfo payload binary is present.
func (p *FirmwarePackage) AllPayloadsLoaded() bool {
	if len(p.Files) == 0 {
		return false
	}
	for _, f := range p.Files {
		if !f.PayloadLoaded {
			return false
		}
	}
	return true
}

// LoadFirmwarePackage loads either a NovaStar *_Config.xml manifest (resolving sibling .dat/.bin files if present)
// or a NovaStar firmware .zip archive containing *_Config.xml and binary payloads.
func LoadFirmwarePackage(path string) (*FirmwarePackage, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".zip" || ext == ".nfw" {
		return LoadFirmwareZip(path)
	}
	return LoadFirmwareXML(path)
}

// LoadFirmwareXML parses a NovaStar <DataPackage> XML manifest and opportunistically loads sibling payload binaries.
func LoadFirmwareXML(xmlPath string) (*FirmwarePackage, error) {
	raw, err := os.ReadFile(xmlPath)
	if err != nil {
		return nil, fmt.Errorf("read firmware xml: %w", err)
	}
	pkg, err := ParseFirmwareXML(raw)
	if err != nil {
		return nil, err
	}
	pkg.SourcePath = xmlPath
	dir := filepath.Dir(xmlPath)
	for i := range pkg.Files {
		fn := strings.TrimSpace(pkg.Files[i].FileName)
		if fn == "" {
			continue
		}
		candidate := filepath.Join(dir, fn)
		if data, err := os.ReadFile(candidate); err == nil {
			attachFirmwarePayload(&pkg.Files[i], data)
		}
	}
	return pkg, nil
}

// LoadFirmwareZip extracts a NovaStar firmware ZIP archive in memory (finds *_Config.xml + payload .dat/.bin files).
func LoadFirmwareZip(zipPath string) (*FirmwarePackage, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("open firmware zip: %w", err)
	}
	defer zr.Close()

	var xmlBytes []byte
	filesByBase := make(map[string][]byte)

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("open zip entry %s: %w", f.Name, err)
		}
		data, rerr := io.ReadAll(rc)
		_ = rc.Close()
		if rerr != nil {
			return nil, fmt.Errorf("read zip entry %s: %w", f.Name, rerr)
		}
		base := filepath.Base(f.Name)
		low := strings.ToLower(base)
		if strings.HasSuffix(low, ".xml") && (strings.Contains(low, "config") || xmlBytes == nil) {
			xmlBytes = data
		}
		filesByBase[low] = data
		filesByBase[base] = data
	}

	if len(xmlBytes) == 0 {
		return nil, fmt.Errorf("no DataPackage XML manifest found inside %s", zipPath)
	}
	pkg, err := ParseFirmwareXML(xmlBytes)
	if err != nil {
		return nil, err
	}
	pkg.SourcePath = zipPath
	for i := range pkg.Files {
		fn := strings.TrimSpace(pkg.Files[i].FileName)
		if data, ok := filesByBase[fn]; ok {
			attachFirmwarePayload(&pkg.Files[i], data)
		} else if data, ok := filesByBase[strings.ToLower(fn)]; ok {
			attachFirmwarePayload(&pkg.Files[i], data)
		}
	}
	return pkg, nil
}

// ParseFirmwareXML parses raw XML bytes of a NovaStar <DataPackage>.
func ParseFirmwareXML(raw []byte) (*FirmwarePackage, error) {
	// Strip UTF-8 BOM if present
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		raw = raw[3:]
	}
	var pkg FirmwarePackage
	if err := xml.Unmarshal(raw, &pkg); err != nil {
		return nil, fmt.Errorf("parse DataPackage XML: %w", err)
	}
	if pkg.ModuleID == 0 && len(pkg.Files) == 0 {
		return nil, fmt.Errorf("invalid NovaStar DataPackage XML: missing ModuleID and FileInfo")
	}
	pkg.ModelName = ModelName(pkg.ModuleID)
	return &pkg, nil
}

func attachFirmwarePayload(entry *FirmwareFileEntry, data []byte) {
	entry.Payload = data
	entry.PayloadSize = len(data)
	entry.PayloadLoaded = true
	sum := sha256.Sum256(data)
	entry.SHA256 = hex.EncodeToString(sum[:])
}

// FlashOptions controls firmware upload behavior and safety checks.
type FlashOptions struct {
	DryRun             bool
	ForceModelMismatch bool
	SkipWaitDelays     bool // Useful for automated tests or simulator
	RebootAfterFlash   bool
	ChunkSize          int
	OnProgress         func(stage string, done, total int64)
}

// FlashResult summarizes a completed or dry-run firmware flashing operation.
type FlashResult struct {
	DryRun         bool          `json:"dry_run"`
	TargetDevice   string        `json:"target_device"`
	TargetModelID  uint16        `json:"target_model_id"`
	PackageModelID uint16        `json:"package_model_id"`
	FilesFlashed   int           `json:"files_flashed"`
	TotalBytes     int64         `json:"total_bytes"`
	Steps          []string      `json:"steps"`
	DurationMs     int64         `json:"duration_ms"`
	Duration       time.Duration `json:"-"`
}

// FlashFirmware verifies hardware ModelID compatibility and flashes a NovaStar DataPackage
// (FPGA / MCU / Table / Font payloads + Save + Reboot commands) over Mars 3G.
func (c *Client) FlashFirmware(
	ctx context.Context,
	pkg *FirmwarePackage,
	senderAddr, portAddr byte,
	scanAddr uint16,
	opts FlashOptions,
) (*FlashResult, error) {
	if pkg == nil {
		return nil, fmt.Errorf("nil firmware package")
	}
	start := time.Now()
	devType := pkg.TargetDeviceType()
	res := &FlashResult{
		DryRun:         opts.DryRun,
		TargetDevice:   devType.String(),
		PackageModelID: pkg.ModuleID,
	}

	report := func(stage string, done, total int64) {
		if opts.OnProgress != nil {
			opts.OnProgress(stage, done, total)
		}
	}

	// Probe target hardware ModelID before flashing to prevent cross-model writes.
	var hwModelID uint16
	switch devType {
	case DeviceSender:
		info, err := c.ProbeSender(ctx, senderAddr)
		if err != nil {
			return nil, fmt.Errorf("probe sender before flash: %w", err)
		}
		hwModelID = info.ModelID
	case DeviceFunctionCard:
		info, err := c.ProbeFunctionCard(ctx, senderAddr, portAddr, scanAddr)
		if err != nil {
			return nil, fmt.Errorf("probe function card before flash: %w", err)
		}
		hwModelID = info.ModelID
	default:
		// If broadcast, probe card 0 on port 0 to verify model
		probePort, probeCard := portAddr, scanAddr
		if probePort == BroadcastPortAddr {
			probePort = 0
		}
		if probeCard == BroadcastScannerAddr {
			probeCard = 0
		}
		info, err := c.ProbeScanner(ctx, senderAddr, probePort, probeCard)
		if err != nil {
			return nil, fmt.Errorf("probe scanner before flash: %w", err)
		}
		hwModelID = info.ModelID
	}
	res.TargetModelID = hwModelID

	if pkg.ModuleID != 0 && hwModelID != pkg.ModuleID && !opts.ForceModelMismatch {
		return res, fmt.Errorf(
			"model ID mismatch safety interlock: hardware is 0x%04X (%s), package is for 0x%04X (%s); pass --force to override",
			hwModelID, ModelName(hwModelID), pkg.ModuleID, ModelName(pkg.ModuleID),
		)
	}
	res.Steps = append(res.Steps, fmt.Sprintf("Model check OK: target=0x%04X (%s), package=0x%04X (%s)",
		hwModelID, ModelName(hwModelID), pkg.ModuleID, pkg.ModelName))

	totalBytes := pkg.TotalPayloadBytes()
	if !opts.DryRun {
		var missing []string
		for _, f := range pkg.Files {
			if !f.PayloadLoaded || len(f.Payload) == 0 {
				missing = append(missing, fmt.Sprintf("%s (%s)", f.FileLabel, f.FileName))
			}
		}
		if len(missing) > 0 {
			return res, fmt.Errorf("cannot flash: missing binary payloads for %s (load a complete .zip or place .dat files beside XML)", strings.Join(missing, ", "))
		}
	}

	chunkSize := opts.ChunkSize
	if chunkSize <= 0 {
		chunkSize = int(c.maxPayload)
		if chunkSize <= 0 {
			chunkSize = DefaultMaxPayload
		}
	}

	execCmd := func(cmd FirmwareCommand) error {
		if !cmd.IsCommonCmd || cmd.Address == 0 {
			return nil
		}
		data, err := cmd.ParseDataBytes()
		if err != nil {
			return err
		}
		times := cmd.ExecuteTimes
		if times <= 0 {
			times = 1
		}
		stepMsg := fmt.Sprintf("CMD %s -> 0x%08X [% X] (wait=%dms)", cmd.CmdName, cmd.Address, data, cmd.WaitTimeMs)
		if opts.DryRun {
			res.Steps = append(res.Steps, "[DRY-RUN] "+stepMsg)
			return nil
		}
		for t := 0; t < times; t++ {
			if err := c.WriteReg(ctx, senderAddr, devType, portAddr, scanAddr, cmd.Address, data); err != nil {
				return fmt.Errorf("cmd %s (0x%08X): %w", cmd.CmdName, cmd.Address, err)
			}
		}
		res.Steps = append(res.Steps, stepMsg)
		if !opts.SkipWaitDelays && cmd.WaitTimeMs > 0 {
			// Cap per-command sleep to 15s and honor ctx cancellation
			waitDur := time.Duration(cmd.WaitTimeMs) * time.Millisecond
			if waitDur > 15*time.Second {
				waitDur = 15 * time.Second
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(waitDur):
			}
		}
		return nil
	}

	for _, cmd := range pkg.BeforeStartCmd {
		if err := execCmd(cmd); err != nil {
			return res, err
		}
	}

	var doneBytes int64
	for _, f := range pkg.Files {
		stageName := fmt.Sprintf("Flash %s (%s)", f.FileLabel, f.FileName)
		report(stageName, doneBytes, totalBytes)

		if opts.DryRun {
			status := "manifest-only (no .dat)"
			if f.PayloadLoaded {
				status = fmt.Sprintf("%d bytes sha256=%s", len(f.Payload), f.SHA256[:12])
			}
			res.Steps = append(res.Steps, fmt.Sprintf("[DRY-RUN] Write %s -> 0x%08X (%s)", f.FileLabel, f.Address, status))
			doneBytes += int64(len(f.Payload))
			res.FilesFlashed++
			res.TotalBytes += int64(len(f.Payload))
			report(stageName, doneBytes, totalBytes)
			for _, cmd := range f.Commands {
				if cmd.IsCommonCmd && cmd.Address != 0 {
					_ = execCmd(cmd)
				}
			}
			continue
		}

		// Execute pre-send common commands if any, then SendFileData, then post-send save commands
		sentData := false
		sendPayload := func(baseAddr uint32) error {
			for off := 0; off < len(f.Payload); off += chunkSize {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				end := off + chunkSize
				if end > len(f.Payload) {
					end = len(f.Payload)
				}
				writeAddr := baseAddr
				if !f.IsFileAddrNoIncrease {
					writeAddr = baseAddr + uint32(off)
				}
				if err := c.WriteReg(ctx, senderAddr, devType, portAddr, scanAddr, writeAddr, f.Payload[off:end]); err != nil {
					return fmt.Errorf("write %s @ 0x%08X: %w", f.FileLabel, writeAddr, err)
				}
				doneBytes += int64(end - off)
				report(stageName, doneBytes, totalBytes)
			}
			res.Steps = append(res.Steps, fmt.Sprintf("Wrote %s (%d bytes) -> 0x%08X sha256=%s", f.FileLabel, len(f.Payload), baseAddr, f.SHA256[:12]))
			res.FilesFlashed++
			res.TotalBytes += int64(len(f.Payload))
			sentData = true
			return nil
		}

		for _, cmd := range f.Commands {
			if strings.EqualFold(cmd.CmdName, "SendFileData") {
				addr := cmd.Address
				if addr == 0 {
					addr = f.Address
				}
				if err := sendPayload(addr); err != nil {
					return res, err
				}
				continue
			}
			if cmd.IsCommonCmd && cmd.Address != 0 {
				if err := execCmd(cmd); err != nil {
					return res, err
				}
			}
		}
		if !sentData {
			if err := sendPayload(f.Address); err != nil {
				return res, err
			}
		}
	}

	if opts.RebootAfterFlash || len(pkg.EndSendCmd) > 0 {
		for _, cmd := range pkg.EndSendCmd {
			if !opts.RebootAfterFlash && strings.Contains(strings.ToLower(cmd.CmdName), "restart") {
				res.Steps = append(res.Steps, fmt.Sprintf("[SKIPPED] %s (reboot disabled)", cmd.CmdName))
				continue
			}
			if err := execCmd(cmd); err != nil {
				return res, err
			}
		}
	}

	res.Duration = time.Since(start)
	res.DurationMs = res.Duration.Milliseconds()
	report("Completed", totalBytes, totalBytes)
	return res, nil
}

// FlashRawImage flashes a standalone FPGA/MCU binary directly to a target register space
// (e.g. Sender FPGA 0x04000000, Scanner FPGA 0x08000000, Scanner MCU 0x09000000).
func (c *Client) FlashRawImage(
	ctx context.Context,
	dev DeviceType,
	senderAddr, portAddr byte,
	scanAddr uint16,
	baseAddr, saveCmdAddr, rebootCmdAddr uint32,
	data []byte,
	opts FlashOptions,
) (*FlashResult, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty firmware image")
	}
	pkg := &FirmwarePackage{
		DeviceTypes: dev.String(),
		Version:     "raw-image",
		Files: []FirmwareFileEntry{
			{
				FileLabel: "RAW",
				FileName:  fmt.Sprintf("raw_0x%08X.bin", baseAddr),
				Address:   baseAddr,
			},
		},
	}
	attachFirmwarePayload(&pkg.Files[0], data)
	if saveCmdAddr != 0 {
		pkg.Files[0].Commands = []FirmwareCommand{
			{CmdName: "SendFileData", Address: baseAddr},
			{CmdName: "SaveFirmware", IsCommonCmd: true, DataRaw: "5", Address: saveCmdAddr, WaitTimeMs: 1000, ExecuteTimes: 1},
		}
	}
	if rebootCmdAddr != 0 {
		pkg.EndSendCmd = []FirmwareCommand{
			{CmdName: "RestartDevice", IsCommonCmd: true, DataRaw: "0", Address: rebootCmdAddr, WaitTimeMs: 1000, ExecuteTimes: 1},
		}
	}
	opts.ForceModelMismatch = true
	return c.FlashFirmware(ctx, pkg, senderAddr, portAddr, scanAddr, opts)
}
