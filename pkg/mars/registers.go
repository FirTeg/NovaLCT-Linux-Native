package mars

import "fmt"

// Verified Mars 3G Sending Card (DeviceSender = 0x00) register addresses
// from Nova.Equipment.Protocol.TGProtocol.dll (AddressMapping) & Bin/protocol/sender.txt.
const (
	// Common Info (0x00000000)
	RegSenderCompanyID   uint32 = 0x00000000 // 2B LE: Vendor/Company ID
	RegSenderModelID     uint32 = 0x00000002 // 2B LE: Controller ModelID (e.g. 0x0001 MSD300/MCTRL300)
	RegSenderProtocolVer uint32 = 0x00000004 // 2B: Communication protocol version
	RegSenderJumboFlag   uint32 = 0x00000006 // 1B: 0xA8 => jumbo frames supported, else 256B
	RegSenderJumboMaxLen uint32 = 0x00000007 // 2B LE: Max payload length when jumbo enabled
	RegSenderSN          uint32 = 0x00000016 // 8B..16B: Controller Serial Number
	RegSenderBootMode    uint32 = 0x0000001E // 1B: 0x55 => Boot mode, else APP mode
	RegSenderSTM32HWID   uint32 = 0x00000020 // 12B: STM32 96-bit hardware ID

	// Commands (0x01000000)
	RegSenderSortOrder    uint32 = 0x01000000 // 1B: Arrange/Sort sender cards
	RegSenderSaveParams   uint32 = 0x01000001 // 1B: Save sender card parameters to flash
	RegSenderFactoryReset uint32 = 0x01000002 // 1B: Return sender card to factory defaults
	RegSenderTestPoint    uint32 = 0x01000003 // 1B: Test point command
	RegSenderReloadFPGA   uint32 = 0x01000004 // 1B: Reload sender FPGA program

	// Speciality / Status / DVI / Ports (0x02000000)
	RegSenderPhysicalAddr  uint32 = 0x02000000 // 2B: Controller physical address
	RegSenderTemp          uint32 = 0x02000002 // 2B: Sender temperature (0.5 C units or raw)
	RegSenderHumidity      uint32 = 0x02000004 // 2B: Sender humidity
	RegSenderFan           uint32 = 0x02000006 // 2B: Sender fan status
	RegSenderAudioControl  uint32 = 0x0200000B // 1B: 0=HDMI, 1=External
	RegSenderEnvLux        uint32 = 0x0200000F // 2B: Environment light sensor (Lux)
	RegSenderRTC           uint32 = 0x02000011 // 6B: Y-M-D-H-M-S
	RegSenderDVISignal     uint32 = 0x02000017 // 1B: 0x01 = DVI signal present, 0x00 = no signal
	RegSenderPort0Master   uint32 = 0x02000018 // 1B: Redundancy master(0)/slave(1)
	RegSenderPort1Master   uint32 = 0x02000019
	RegSenderPort2Master   uint32 = 0x0200001A
	RegSenderPort3Master   uint32 = 0x0200001B
	RegSenderDVIFieldRate  uint32 = 0x0200001C // 2B LE: DVI0 frame rate (0.01 Hz or Hz*100)
	RegSenderRedundStatus  uint32 = 0x0200001E // 1B: Port redundancy status bits
	RegSenderPortLinkState uint32 = 0x0200001F // 1B: Port link bitmap (sync sender)
	RegSenderGenlockState  uint32 = 0x02000020 // 1B: 0x20 = VS Genlock valid
	RegSenderVideoSource   uint32 = 0x02000023 // 1B: DVI/HDMI video source select
	RegSenderDVIWidth      uint32 = 0x02000024 // 2B LE: DVI0 active width
	RegSenderDVIHeight     uint32 = 0x02000026 // 2B LE: DVI0 active height
	RegSenderDVIOffsetX    uint32 = 0x02000028 // 2B LE: DVI0 X offset
	RegSenderDVIOffsetY    uint32 = 0x0200002A // 2B LE: DVI0 Y offset
	RegSenderRealDVIWidth  uint32 = 0x0200002C // 2B LE: Real DVI0 width
	RegSenderVirtualMap    uint32 = 0x02000038 // 1B: Virtual pixel mapping
	RegSenderMirrorDisplay uint32 = 0x0200003A // 1B: Mirror display mode
	RegSender18BitGammaEn  uint32 = 0x0200003B // 1B: 18-bit gamma enable
	RegSenderPort0Enable   uint32 = 0x02000050 // 1B: Port 0 enable, followed by W/H/X/Y (9B per port, ports 0..3)
	RegSenderPort1Enable   uint32 = 0x02000059 // 1B: Port 1 enable
	RegSenderPort4Enable   uint32 = 0x020000B0 // Ports 4..7 (9B stride)
	RegSenderPort8Enable   uint32 = 0x02000130 // Ports 8..15 (9B stride)
	RegSenderPort16Enable  uint32 = 0x02010240 // Ports 16..31 (9B stride)

	// Redundancy Master/Slave
	RegSenderMasterSlave0 uint32 = 0x02000018 // Ports 0..3 (1B each: 0=Master, 1=Slave)
	RegSenderMasterSlave4 uint32 = 0x02000098 // Ports 4..7 (1B each)
	RegSenderMasterSlave8 uint32 = 0x02000100 // Ports 8..15 (1B each)
	RegSenderDeviceRole   uint32 = 0x0200009D // 1B: 0x5A = Master, 0xA5 = Slave
	RegSenderHWBackupInfo uint32 = 0x02300000 // Hardware backup info space (4096B)

	// Larger address spaces on Sender
	RegSenderScannerCoords uint32 = 0x03000000 // Receiving card XY coordinates (stride 0x1000 per port, 4B per card: X u16 LE, Y u16 LE)
	RegSenderPortCardCount uint32 = 0x03100000 // Receiving card count per port (stride 0x20 per port, 2B LE; ports 8..15 at 0x03100200)
	RegSenderPortCardCnt16 uint32 = 0x03100200
	RegSenderFPGAProgram   uint32 = 0x04000000 // Sender FPGA program space
	RegSenderSoftwareSpace uint32 = 0x05000000 // Software persistence space (screen config)
	RegSenderEDIDSpace     uint32 = 0x08000000 // 256B VESA EDID space
	RegSenderHWBrightSpace uint32 = 0x0A000000 // Hardware scheduled brightness space
)

// Sender role constants verified from TGProtocolParser.ParseSender_MasterOrSlaveState.
const (
	SenderRoleMaster byte = 0x5A
	SenderRoleSlave  byte = 0xA5
)

// Verified Mars 3G Receiving / Scanning Card (DeviceScanner = 0x01) register addresses
// from Nova.Equipment.Protocol.TGProtocol.dll & Bin/protocol/scanner.txt.
const (
	// Common Info (0x00000000)
	RegScannerModelID       uint32 = 0x00000000 // 2B LE: Receiving card ModelID (e.g. 0x4508 A5S)
	RegScannerFPGAGoldenVer uint32 = 0x00000002 // 4B: Golden FPGA program version
	RegScannerMonCardExist  uint32 = 0x00000006 // 1B: Attached monitoring card present
	RegScannerMonCardModel  uint32 = 0x00000007 // 2B LE: Monitoring card model
	RegScannerMonCardVer    uint32 = 0x00000009 // 4B: Monitoring card version

	// Commands (0x01000000)
	RegScannerOpCmd           uint32 = 0x01000000 // 1B: Scanner general op command
	RegScannerEncryptLock     uint32 = 0x01000002 // 1B: Write 0x05 to hardware-encrypt/lock
	RegScannerCoefSaveSPI     uint32 = 0x01000004 // 1B: Save calibration coefficients to SPI flash
	RegScannerCoefSaveIIC     uint32 = 0x01000005 // 1B: Save calibration coefficients to module IIC
	RegScannerReloadFromFlash uint32 = 0x01000010 // 1B: Reload parameters from SPI flash
	RegScannerSaveToFlash     uint32 = 0x01000011 // 1B: Solidify/Save parameters to SPI flash (write 0x05/0x00)
	RegScannerRecalcParams    uint32 = 0x01000012 // 1B: Recalculate derived parameters

	// Parameters (0x02000000)
	RegScannerGamma          uint32 = 0x02000000 // 1B: Gamma * 10 (e.g. 28 => 2.8)
	RegScannerGlobalBright   uint32 = 0x02000001 // 1B: Global brightness (0..255)
	RegScannerRedBright      uint32 = 0x02000002 // 1B: Red gain/brightness (0..255)
	RegScannerGreenBright    uint32 = 0x02000003 // 1B: Green gain/brightness (0..255)
	RegScannerBlueBright     uint32 = 0x02000004 // 1B: Blue gain/brightness (0..255)
	RegScannerVRedBright     uint32 = 0x02000005 // 1B: Virtual Red brightness (0..255)
	RegScannerDataDirection  uint32 = 0x02000009 // 1B: 0=Horizontal, 1=Vertical
	RegScannerModuleWidth    uint32 = 0x0200000A // 1B: Module width
	RegScannerModuleHeight   uint32 = 0x0200000B // 1B: Module height
	RegScannerChipType       uint32 = 0x0200000C // 1B: Driver IC type
	RegScannerScanType       uint32 = 0x0200000D // 1B: Scan ratio (1/N)
	RegScannerOEPolarity     uint32 = 0x0200000E // 1B: 0=HighEnable, 1=LowEnable
	RegScannerDecodeType     uint32 = 0x0200000F // 1B: Row decoder chip type
	RegScannerModuleGroups   uint32 = 0x02000010 // 1B: Data groups per module
	RegScannerCabinetCols    uint32 = 0x02000015 // 1B: Module columns per cabinet
	RegScannerCabinetRows    uint32 = 0x02000016 // 1B: Module rows per cabinet
	RegScannerControlWidth   uint32 = 0x02000017 // 2B LE: Cabinet width in pixels
	RegScannerControlHeight  uint32 = 0x02000019 // 2B LE: Cabinet height in pixels
	RegScannerPhysDataGroups uint32 = 0x0200001B // 1B: Physical total data groups
	RegScannerCascadeDir     uint32 = 0x0200001C // 1B: Module cascade direction
	RegScannerLogicDataGrps  uint32 = 0x02000022 // 1B: Logical total data groups
	RegScannerGrayDepth      uint32 = 0x02000025 // 1B: Grayscale bit depth
	RegScannerGrayMode       uint32 = 0x02000026 // 1B: Low nibble=bright mode, high nibble=gray realize
	RegScannerRefNumPerVs    uint32 = 0x02000027 // 2B LE: Refresh count per VSync
	RegScannerLocalStartX    uint32 = 0x020000AF // 2B LE: Local start X coordinate
	RegScannerLocalStartY    uint32 = 0x020000B1 // 2B LE: Local start Y coordinate
	RegScannerKillMode       uint32 = 0x02000100 // 1B: 0xFF=Blackout, 0x00=Normal
	RegScannerSelfTestMode   uint32 = 0x02000101 // 1B: TestMode enum (0x00=Normal)
	RegScannerLockMode       uint32 = 0x02000102 // 1B: 0xFF=Freeze/Lock, 0x00=Normal
	RegScannerEncryptedState uint32 = 0x02000103 // 1B: R/O hardware authorization lock state
	RegScannerSmartSetMode   uint32 = 0x02000104 // 1B: 0x01=SmartSetting, 0x00=Normal
	RegScannerColorAdjEnable uint32 = 0x02000130 // 1B: 0x02=Color adjust enabled
	RegScannerBEREnable      uint32 = 0x0200014A // 1B: 0x05=Enable BER detection
	RegScannerBERCount       uint32 = 0x0200014B // 2B LE: Communication bit error packet count
	RegScannerGray18BitEn    uint32 = 0x0200019C // 1B: Low nibble 0x05 => 18bit+ enabled
	RegScannerClearViewEn    uint32 = 0x0200019D // 1B: Low nibble 0x05 => ClearView enabled

	// Larger Spaces & Monitoring (0x03000000..0x0A000000)
	RegScannerModuleRunLine  uint32 = 0x03000000 // Module alignment/runline table
	RegScannerBoardRunLine   uint32 = 0x04000000 // ScanBoard alignment/runline table
	RegScannerGammaTable     uint32 = 0x05000000 // 16-bit Gamma LUT space (R=0x05000000, G=+0x200, B=+0x400)
	RegScannerGammaTableR    uint32 = 0x05000000 // 512B Red Gamma LUT
	RegScannerGammaTableG    uint32 = 0x05000200 // 512B Green Gamma LUT
	RegScannerGammaTableB    uint32 = 0x05000400 // 512B Blue Gamma LUT
	RegScannerOETable        uint32 = 0x06000000 // OE table space
	RegScannerCorrectionData uint32 = 0x07000000 // Pixel calibration data space
	RegScannerFPGAProgram    uint32 = 0x08000000 // FPGA firmware space
	RegScannerMCUProgram     uint32 = 0x09000000 // MCU firmware space
	RegScannerAllMonitorData uint32 = 0x0A000000 // 82B (0x52): Full monitoring snapshot
	RegScannerTemp           uint32 = 0x0A000000 // 2B: Scan card temperature
	RegScannerHumidity       uint32 = 0x0A000002 // 1B: Scan card humidity
	RegScannerVoltage        uint32 = 0x0A000003 // 1B: Scan card voltage (raw * 0.1V)
	RegScannerMonCardFlag    uint32 = 0x0A000020 // 1B: Monitoring card attached flag
	RegScannerMonCardTemp    uint32 = 0x0A000027 // 2B: Monitoring card temperature
	RegScannerMonCardHumi    uint32 = 0x0A000029 // 1B: Monitoring card humidity
	RegScannerMonCardSmoke   uint32 = 0x0A00002A // 1B: Smoke alarm flag
	RegScannerMonCardFans    uint32 = 0x0A00002B // 4B: 4 fan speeds
	RegScannerMonCardVolts   uint32 = 0x0A00002F // 9B: 9 voltage channels
)

// FunctionCard registers (DeviceFunctionCard = 0x02) — verified from TGProtocol.dll (AddressMapping)
const (
	RegFuncCardCompanyID     uint32 = 0x00000000 // 2B LE
	RegFuncCardModelID       uint32 = 0x00000002 // 2B LE
	RegFuncCardGoldenFPGA    uint32 = 0x00000004 // 4B
	RegFuncCardMonCardExist  uint32 = 0x00000008 // 1B
	RegFuncCardAllStatus     uint32 = 0x04000000 // 4B: Temp(2B), Humi(1B), Volt(1B)
	RegFuncCardMonitorData   uint32 = 0x0400000F // 14B: Link(1), Temp(2), Humi(1), Smoke(1), Fans(4), Volt(5)
	RegFuncCardTime          uint32 = 0x05000000 // 7B: Y,M,D,W,H,Min,Sec
	RegFuncCardPowerRelays   uint32 = 0x05000010 // 8B: 8 relay channels (0=OFF, 1=ON)
	RegFuncCardPowerSchedule uint32 = 0x05000020 // 48B: 8x6B (Open H/M/S, Close H/M/S)
	RegFuncCardPowerMode     uint32 = 0x05000060 // 1B: 0=Manual, 1=Auto
	RegFuncCardPowerDelay    uint32 = 0x05000061 // 1B: Step delay seconds
	RegFuncCardPowerAll      uint32 = 0x05000062 // 1B: Master switch all relays
	RegFuncCardOutDevice     uint32 = 0x06000000 // 5B: External light/temp/humidity sensor
	RegFuncCardSaveOutDevice uint32 = 0x06100000
	RegFuncCardAudio         uint32 = 0x07000000 // 1B: Audio frequency
)

// Sender Hardware Scheduled Brightness registers (0x0A000000)
const (
	RegSenderBrightMode       uint32 = 0x0A000000 // 1B: 0=Manual, 1=Schedule, 2=AutoLux, 3=Smart
	RegSenderBrightSegCount   uint32 = 0x0A000001 // 1B: Number of schedule entries (0..32)
	RegSenderBrightEnableGam  uint32 = 0x0A000003 // 1B
	RegSenderBrightEnableGain uint32 = 0x0A000004 // 1B
	RegSenderBrightHours      uint32 = 0x0A000020 // 32B
	RegSenderBrightMinutes    uint32 = 0x0A000040 // 32B
	RegSenderBrightGlobalArr  uint32 = 0x0A0000A0 // 32B
	RegSenderBrightRedArr     uint32 = 0x0A0000C0 // 32B
	RegSenderBrightGreenArr   uint32 = 0x0A0000E0 // 32B
	RegSenderBrightBlueArr    uint32 = 0x0A000100 // 32B
	RegSenderBrightVRedArr    uint32 = 0x0A000120 // 32B
)

// Firmware Update & Reboot command addresses (verified from A10SPro_Config.xml & AddressMapping)
const (
	RegScannerRebootGolden        uint32 = 0x0100000A // Reboot Golden FPGA
	RegScannerRebootWork          uint32 = 0x0100000B // Reboot Work FPGA (16777227)
	RegScannerSaveFPGAWork        uint32 = 0x0100000C // Store Work FPGA program
	RegScannerSaveFPGAGold        uint32 = 0x0100000E // Store Golden FPGA program
	RegScannerBERClear            uint32 = 0x01000076 // Clear BER counter (1B)
	RegScannerRebootMCU           uint32 = 0x01000080 // ScannerMCURestart (16777344)
	RegScannerSaveMCU             uint32 = 0x01000082 // ScannerMCUSave (16777346)
	RegScannerRowLineStatus       uint32 = 0x0A00000B // 16B: Row/line flat cable status
	RegScannerMonCardGeneral      uint32 = 0x0A000041 // 1B: Cabinet door / general status
	RegScannerMonCardModuleStatus uint32 = 0x0A000042 // 16B: Module / flat-cable status (bytes 0x42..0x51 of 82B snapshot)

	// Smart Setting, RunLine, Custom Gamma & Extended OE Tables
	RegScannerGenLinearRunLine uint32 = 0x01000013 // 1B: Generate linear scanboard runline table cmd
	RegScannerGammaMax2053     uint32 = 0x0200005D // 2B LE: Max gamma value for PWM ICs
	RegScannerCustomGammaCfg   uint32 = 0x02000178 // 1B: Custom gamma config info
	RegScannerNewOETable       uint32 = 0x11000000 // 1024B: Extended OE table space
	RegScannerScanBoardRunNew  uint32 = 0x1D000000 // 2048B: Extended scanboard runline table
	RegScannerGamma18BitBase   uint32 = 0x2A000000 // 18-bit / 22-bit gamma table space

	// Calibration Coefficients, Seam/Edge Correction, 3x3 Color Matrix & Demura
	RegScannerCoefReloadSPI   uint32 = 0x01000006 // 1B: Reload calibration coefs from SPI flash
	RegScannerCoefReloadIIC   uint32 = 0x01000007 // 1B: Reload calibration coefs from Module IIC flash
	RegScannerCoefEraseSPI    uint32 = 0x01000008 // 1B: Erase calibration coefs in SPI flash
	RegScannerCoefEraseIIC    uint32 = 0x01000009 // 1B: Erase calibration coefs in Module IIC flash
	RegScannerLowLumCorrectOn uint32 = 0x01000018 // 1B: Low-luminance / Demura calibration enable cmd
	RegScannerAreaCoefsOp     uint32 = 0x01000024 // 41B: Area coefficients operation descriptor
	RegScannerCorrectionMode  uint32 = 0x01000084 // 1B: Scanner correction mode command
	RegScannerCoefSolidify    uint32 = 0x01000097 // 1B: Solidify calibration coefficients
	RegScannerCoefFactory     uint32 = 0x01000098 // 1B: Restore factory calibration coefficients
	RegScannerSeamEraseSPI    uint32 = 0x0100009F // 1B: Erase Bright/Dark Line seam coefs in SPI flash
	RegScannerSaveCommonCoef  uint32 = 0x010000A4 // 1B: Save common/seam coefficients
	RegScannerColorMatrixType uint32 = 0x010000A6 // 1B: Color adjust matrix type
	RegScannerSeamFixStateEx  uint32 = 0x010000AF // 1B: Extended Bright/Dark Line fix state
	RegScannerCorrectionOnEx  uint32 = 0x010000B3 // 1B: Extended correction enable
	RegScannerCorrectionOn    uint32 = 0x02000051 // 1B: Correction / BrightDarkLine enable flags
	RegScannerCoefSource      uint32 = 0x02000052 // 1B: Coefficient source (0=SPI, 1=IIC)
	RegScannerColorMatrix     uint32 = 0x02000063 // 32B: 16x uint16 LE 3x3 Color Matrix (Q12)
	RegScannerNoCorrThresh    uint32 = 0x0200009D // 8B: Low-gray no-correction threshold
	RegScannerNoCorrAtten     uint32 = 0x020000A5 // 8B: Low-gray no-correction attenuation
	RegScannerLowGrayComp     uint32 = 0x020000B4 // 1B: Low-gray compensation level
	RegScannerColorAdjMatrix  uint32 = 0x02000130 // 10B: Enable(1B) + 3x3 8-bit color matrix(9B)
	RegScannerGrayCoefEnable  uint32 = 0x02000172 // 1B: Grayscale / Demura coefficient enable
	RegScannerCabCorrectRect  uint32 = 0x030006E0 // 20B: Cabinet correction location & size
	RegScannerColorManageInfo uint32 = 0x12000000 // 256B: Color management / CIE gamut metadata
	RegScannerColorRestore    uint32 = 0x12009000 // 256B: Color restore parameters
	RegScannerLowGrayCodeTab  uint32 = 0x13000000 // 1024B: Low-gray code mapping table
	RegScannerGrayScaleR      uint32 = 0x21000000 // 2048B: 1024x u16 LE Red GrayScale Demura LUT (Coef_R.bin)
	RegScannerGrayScaleG      uint32 = 0x22000000 // 2048B: 1024x u16 LE Green GrayScale Demura LUT (Coef_G.bin)
	RegScannerGrayScaleB      uint32 = 0x23000000 // 2048B: 1024x u16 LE Blue GrayScale Demura LUT (Coef_B.bin)
	RegScannerMagicGrayLut    uint32 = 0x34000000 // 256B: MagicGray / 3D LUT auxiliary table
)

// ControlMode matches Nova.LCT.GigabitSystem.Common.ControlModeType.
type ControlMode byte

const (
	ControlNormal   ControlMode = 0x00
	ControlBlackout ControlMode = 0x01
	ControlFreeze   ControlMode = 0x02
)

func (c ControlMode) String() string {
	switch c {
	case ControlNormal:
		return "Normal"
	case ControlBlackout:
		return "Blackout"
	case ControlFreeze:
		return "Freeze"
	default:
		return fmt.Sprintf("Unknown(0x%02X)", byte(c))
	}
}

// TestMode matches Nova.LCT.GigabitSystem.Common.TestMode (register 0x02000101).
type TestMode byte

const (
	TestModeNormal       TestMode = 0x00
	TestModeRed          TestMode = 0x02
	TestModeGreen        TestMode = 0x03
	TestModeBlue         TestMode = 0x04
	TestModeWhite        TestMode = 0x05
	TestModeHorizonLine  TestMode = 0x06
	TestModeVerticalLine TestMode = 0x07
	TestModeInclineLine  TestMode = 0x08
	TestModeGrayIncrease TestMode = 0x09
	TestModeAge          TestMode = 0x0A
	TestModeHardwareScr  TestMode = 0x0B
	TestModeLogo         TestMode = 0x10
	TestModeParaFreeze   TestMode = 0x20
	TestModeOEFreeze     TestMode = 0x40
)

func (t TestMode) String() string {
	switch t {
	case TestModeNormal:
		return "Normal (Off)"
	case TestModeRed:
		return "Red"
	case TestModeGreen:
		return "Green"
	case TestModeBlue:
		return "Blue"
	case TestModeWhite:
		return "White"
	case TestModeHorizonLine:
		return "Horizontal Line"
	case TestModeVerticalLine:
		return "Vertical Line"
	case TestModeInclineLine:
		return "Diagonal Line"
	case TestModeGrayIncrease:
		return "Grayscale Gradient"
	case TestModeAge:
		return "Aging"
	case TestModeHardwareScr:
		return "Hardware Screen"
	case TestModeLogo:
		return "Logo"
	default:
		return fmt.Sprintf("TestMode(0x%02X)", byte(t))
	}
}

// ParseTestMode converts a CLI name into a TestMode constant.
func ParseTestMode(s string) (TestMode, error) {
	switch s {
	case "off", "normal", "none", "0":
		return TestModeNormal, nil
	case "red", "r":
		return TestModeRed, nil
	case "green", "g":
		return TestModeGreen, nil
	case "blue", "b":
		return TestModeBlue, nil
	case "white", "w":
		return TestModeWhite, nil
	case "hline", "horizontal", "h":
		return TestModeHorizonLine, nil
	case "vline", "vertical", "v":
		return TestModeVerticalLine, nil
	case "diag", "incline", "slash":
		return TestModeInclineLine, nil
	case "gray", "gradient":
		return TestModeGrayIncrease, nil
	case "age", "aging":
		return TestModeAge, nil
	default:
		return TestModeNormal, fmt.Errorf("unknown test pattern %q (valid: off, red, green, blue, white, hline, vline, diag, gray, age)", s)
	}
}

// ModelInfo describes a known NovaStar controller or receiving card ModelID.
type ModelInfo struct {
	ID       uint16
	Name     string
	Category string // "Sender" or "Scanner"
	Ports    int    // Typical Ethernet port count for senders
}

// KnownModels is extracted directly from NovaLCT V5.9.1 Bin/Config/*.xml and xcenter/config/firmwareconfig.
var KnownModels = map[uint16]ModelInfo{
	// Sending cards / All-in-one controllers
	0x0001: {0x0001, "MSD300 / MCTRL300", "Sender", 2},
	0x0002: {0x0002, "MSD600", "Sender", 4},
	0x0101: {0x0101, "MCTRL500", "Sender", 4},
	0x1101: {0x1101, "MCTRL600 / MCTRL660", "Sender", 4},
	0x1103: {0x1103, "MCTRL4K", "Sender", 16},
	0x1104: {0x1104, "MCTRL R5", "Sender", 8},
	0x1105: {0x1105, "MCTRL1600", "Sender", 16},
	0x1107: {0x1107, "MCTRL660 Pro", "Sender", 6},
	0x1108: {0x1108, "MCTRL660 ROE", "Sender", 6},
	0x1115: {0x1115, "MCTRL2000", "Sender", 16},
	0x1116: {0x1116, "MCTRL700 Pro", "Sender", 6},
	0x1303: {0x1303, "MCTRL600-A", "Sender", 4},
	0x1309: {0x1309, "MSD700", "Sender", 6},
	0x6101: {0x6101, "NovaPro HD", "Sender", 4},
	0x6105: {0x6105, "VX2", "Sender", 2},
	0x6106: {0x6106, "VX4", "Sender", 4},
	0x6107: {0x6107, "VX4S", "Sender", 4},
	0x6109: {0x6109, "VX5", "Sender", 4},
	0x6110: {0x6110, "Nova3DHD", "Sender", 4},
	0x6116: {0x6116, "VX2U", "Sender", 2},
	0x6117: {0x6117, "VX4U", "Sender", 4},
	0x6120: {0x6120, "VX2S", "Sender", 2},
	0x6121: {0x6121, "NovaPro HD II", "Sender", 4},
	0x6127: {0x6127, "VX1", "Sender", 2},
	0x6128: {0x6128, "VX400s", "Sender", 4},
	0x612A: {0x612A, "VX4S-N", "Sender", 4},
	0x6201: {0x6201, "VX6", "Sender", 6},
	0x6202: {0x6202, "VX5s", "Sender", 4},
	0x6203: {0x6203, "VX6s", "Sender", 6},
	0x6205: {0x6205, "NovaPro UHD Jr", "Sender", 16},
	0x620B: {0x620B, "VX16s", "Sender", 16},
	0x620C: {0x620C, "VX1000", "Sender", 10},
	0x620E: {0x620E, "VX600", "Sender", 6},
	0x6211: {0x6211, "VX400", "Sender", 4},
	0x6213: {0x6213, "VX400s-N", "Sender", 4},
	0x6229: {0x6229, "VX400 Pro", "Sender", 4},
	0x622A: {0x622A, "VX600 Pro", "Sender", 6},
	0x622B: {0x622B, "VX1000 Pro", "Sender", 10},
	0x622C: {0x622C, "VX2000 Pro", "Sender", 20},
	0x6236: {0x6236, "VX2000 Plus", "Sender", 20},
	0x7109: {0x7109, "MCTRL4K ViewPro", "Sender", 16},
	0x9101: {0x9101, "MCTRL700", "Sender", 6},
	0x9108: {0x9108, "MT300", "Sender", 2},

	// Receiving / Scanning cards
	0x4101: {0x4101, "MRV500 / NoSender", "Scanner", 0},
	0x4102: {0x4102, "MRV560", "Scanner", 0},
	0x4103: {0x4103, "MRV481", "Scanner", 0},
	0x4105: {0x4105, "MRV520", "Scanner", 0},
	0x4187: {0x4187, "A10s", "Scanner", 0},
	0x4301: {0x4301, "MRV336", "Scanner", 0},
	0x4506: {0x4506, "A4s", "Scanner", 0},
	0x4508: {0x4508, "A5s", "Scanner", 0},
	0x4509: {0x4509, "A8s", "Scanner", 0},
	0x450A: {0x450A, "A7s", "Scanner", 0},
	0x450E: {0x450E, "MRV308", "Scanner", 0},
	0x450F: {0x450F, "MRV316", "Scanner", 0},
	0x4510: {0x4510, "MRV328", "Scanner", 0},
	0x4515: {0x4515, "DH320", "Scanner", 0},
	0x4516: {0x4516, "A10s Plus", "Scanner", 0},
	0x4517: {0x4517, "MRV206", "Scanner", 0},
	0x4519: {0x4519, "MRV266", "Scanner", 0},
	0x451E: {0x451E, "DH418", "Scanner", 0},
	0x4521: {0x4521, "DH426", "Scanner", 0},
	0x4528: {0x4528, "A8s-N", "Scanner", 0},
	0x452A: {0x452A, "A10s Plus-B", "Scanner", 0},
	0x4584: {0x4584, "A7", "Scanner", 0},
	0x4585: {0x4585, "A8", "Scanner", 0},
	0x4586: {0x4586, "A4", "Scanner", 0},
	0x4587: {0x4587, "A5", "Scanner", 0},
	0x4621: {0x4621, "A5s Plus", "Scanner", 0},
	0x4622: {0x4622, "A7s Plus", "Scanner", 0},
	0x4623: {0x4623, "A10s Plus-N", "Scanner", 0},
	0x4624: {0x4624, "A5s Plus-N", "Scanner", 0},
	0x4650: {0x4650, "DH7512", "Scanner", 0},
	0x4651: {0x4651, "DH3208", "Scanner", 0},
	0x4652: {0x4652, "DH7516", "Scanner", 0},
	0x4654: {0x4654, "DH7508", "Scanner", 0},
	0x4659: {0x4659, "MRV570", "Scanner", 0},
	0x4802: {0x4802, "A10s Pro", "Scanner", 0},
	0x4803: {0x4803, "A8s Pro", "Scanner", 0},
	0x4850: {0x4850, "MA50", "Scanner", 0},

	// Multifunction Cards
	0x3101: {0x3101, "MFN300", "FunctionCard", 0},
	0x3102: {0x3102, "MFN300-B", "FunctionCard", 0},
}

// ModelName returns the human-readable name for a ModelID.
func ModelName(id uint16) string {
	if m, ok := KnownModels[id]; ok {
		return m.Name
	}
	return fmt.Sprintf("Unknown (0x%04X)", id)
}

// ModelPorts returns the expected Ethernet port count for a Sender ModelID.
func ModelPorts(id uint16) int {
	if m, ok := KnownModels[id]; ok && m.Ports > 0 {
		return m.Ports
	}
	return 4
}
