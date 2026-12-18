package chiplib

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/dop251/goja"
	"github.com/novalct-linux/novalct/pkg/mars"
)

// NRFLampBoard maps one entry of `varData.scanBoardData.lampBoardInfoOfCabinet` in a NovaStar `.nrf` file.
type NRFLampBoard struct {
	Version                  int    `json:"version"`
	ModuleName               string `json:"moduleName"`
	ScanCount                int    `json:"scanCount"`
	OEType                   int    `json:"oeType"`
	ScreenDriveType          int    `json:"screenDriveType"`
	DataGroupSequence        []int  `json:"dataGroupSequence"`
	StartPositionOfDataGroup []int  `json:"startPositionOfDataGroup"`
	RowsCtrlByDataGroup      []int  `json:"rowsCtrlByDataGroup"`
	SerialColorNum           int    `json:"serialColorNum"`
	TotalPointInTable        int    `json:"totalPointInTable"`
	IsRegularType            bool   `json:"isRegularType"`
}

// NRFCapabilityParam maps `varData.capabilityParam` inside a NovaStar `.nrf` profile.
type NRFCapabilityParam struct {
	RefNumPerVs         int     `json:"refNumPerVs"`
	GrayDepth           int     `json:"grayDepth"`
	GrayMode            int     `json:"grayMode"`
	GrayRealize         int     `json:"grayRealize"`
	BlankTime           int     `json:"blankTime"`
	RowChangePoint      int     `json:"rowChangePoint"`
	LightTimeRatio      float64 `json:"lightTimeRation"` // Authentic NovaStar typo in .nrf files
	LightTime           int     `json:"lightTime"`
	ShiftUnitCount      int     `json:"shiftUnitCount"`
	PointCountPerDriver int     `json:"pointCountPerDriver"`
	TotalUnitCount      int     `json:"totalUnitCount"`
	DclkUnitCycle       int     `json:"dclkUnitCycle"`
	DclkPhase           int     `json:"dclkPhase"`
	DclkHighRatio       int     `json:"dclkHighRatio"`
	GclkRate            int     `json:"gclkRate"`
	GclkPhase           int     `json:"gclkPhase"`
	MinOE               int     `json:"minOE"`
	MaxGamma            int     `json:"maxGamma"`
	AutoRefNumPerVs     int     `json:"autoRefNumPerVs"`
}

// NRFDisplayParam maps `varData.displayParam` inside `.nrf`.
type NRFDisplayParam struct {
	EightBitEnable bool `json:"eightBitEnable"`
	Brightness     int  `json:"brightness"`
	BrightnessMode int  `json:"brightnessmode"`
	RGBBrightness  struct {
		R int `json:"r"`
		G int `json:"g"`
		B int `json:"b"`
	} `json:"rGBBrightness"`
	Gamma struct {
		IsCustomGamma bool    `json:"isCustomGamma"`
		GammaValue    float64 `json:"gammaValue"`
	} `json:"gamma"`
}

// NRFProfile represents a parsed NovaStar `.nrf` (JSON5/JS-literal) receiving-card & driver-IC preset.
type NRFProfile struct {
	FilePath               string             `json:"file_path"`
	Name                   string             `json:"name"`
	Version                int                `json:"version"`
	Width                  int                `json:"width"`
	Height                 int                `json:"height"`
	ModuleCols             int                `json:"module_cols"`
	ModuleRows             int                `json:"module_rows"`
	PhysicalDataGroupCount int                `json:"physical_data_group_count"`
	LogicalDataGroupCount  int                `json:"logical_data_group_count"`
	DisplayParam           NRFDisplayParam    `json:"display_param"`
	CapabilityParam        NRFCapabilityParam `json:"capability_param"`
	LampBoards             []NRFLampBoard     `json:"lamp_boards"`
	RegValueGroups         []ChipRegGroup     `json:"reg_value_groups"`
}

type nrfWireRoot struct {
	VarData struct {
		Version                int             `json:"version"`
		Width                  int             `json:"width"`
		Height                 int             `json:"height"`
		ModuleCols             int             `json:"moduleCols"`
		ModuleRows             int             `json:"moduleRows"`
		PhysicalDataGroupCount int             `json:"physicalDataGroupCount"`
		LogicalDataGroupCount  int             `json:"logicalDataGroupCount"`
		DisplayParam           NRFDisplayParam `json:"displayParam"`
	} `json:"varData"`
	ConstData struct {
		CreateCabinetInfo struct {
			Width                  int            `json:"width"`
			Height                 int            `json:"height"`
			PhysicalDataGroupCount int            `json:"physicalDataGroupCount"`
			LogicalDataGroupCount  int            `json:"logicalDataGroupCount"`
			LampBoardInfoOfCabinet []NRFLampBoard `json:"lampBoardInfoOfCabinet"`
		} `json:"createCabinetInfo"`
		CapabilityParam NRFCapabilityParam `json:"capabilityParam"`
		RegValueGroups  []ChipRegGroup     `json:"regValueGroups"`
	} `json:"constData"`
}

// LoadNRF parses a NovaStar `.nrf` file (which uses JS-object/JSON5 syntax with `0x...` hex literals,
// `//` comments, and trailing commas) via our pure-Go goja VM and decodes it into an NRFProfile.
func LoadNRF(path string) (*NRFProfile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read nrf: %w", err)
	}
	src := strings.TrimSpace(stripBOM(raw))
	if src == "" {
		return nil, fmt.Errorf("empty .nrf file: %s", path)
	}

	vm := goja.New()
	// Evaluate JS object literal cleanly and serialize to strict JSON
	val, err := vm.RunString("JSON.stringify((" + src + "))")
	if err != nil {
		return nil, fmt.Errorf("parse .nrf JS/JSON5 syntax in %s: %w", filepath.Base(path), err)
	}

	var root nrfWireRoot
	if err := json.Unmarshal([]byte(val.String()), &root); err != nil {
		return nil, fmt.Errorf("unmarshal .nrf %s: %w", filepath.Base(path), err)
	}

	vd := root.VarData
	cd := root.ConstData
	w, h := vd.Width, vd.Height
	if w == 0 {
		w = cd.CreateCabinetInfo.Width
	}
	if h == 0 {
		h = cd.CreateCabinetInfo.Height
	}
	physGrp := vd.PhysicalDataGroupCount
	if physGrp == 0 {
		physGrp = cd.CreateCabinetInfo.PhysicalDataGroupCount
	}
	logGrp := vd.LogicalDataGroupCount
	if logGrp == 0 {
		logGrp = cd.CreateCabinetInfo.LogicalDataGroupCount
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	prof := &NRFProfile{
		FilePath:               path,
		Name:                   name,
		Version:                vd.Version,
		Width:                  w,
		Height:                 h,
		ModuleCols:             vd.ModuleCols,
		ModuleRows:             vd.ModuleRows,
		PhysicalDataGroupCount: physGrp,
		LogicalDataGroupCount:  logGrp,
		DisplayParam:           vd.DisplayParam,
		CapabilityParam:        cd.CapabilityParam,
		LampBoards:             cd.CreateCabinetInfo.LampBoardInfoOfCabinet,
		RegValueGroups:         cd.RegValueGroups,
	}
	return prof, nil
}

// DiscoverNRFFiles finds all `.nrf` receiving-card profiles in the given (or default) ChipLib directories.
func DiscoverNRFFiles(dirs ...string) []string {
	if len(dirs) == 0 {
		dirs = DefaultSearchDirs()
	}
	seen := make(map[string]struct{})
	var files []string
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".nrf") {
				continue
			}
			full := filepath.Join(d, e.Name())
			if _, ok := seen[full]; !ok {
				seen[full] = struct{}{}
				files = append(files, full)
			}
		}
	}
	sort.Strings(files)
	return files
}

// ToReceivingCardConfig converts an NRFProfile into a sendable Mars 3G ReceivingCardConfig
// (512-byte parameter block + synthesized 1536-byte Gamma LUT) ready for SendReceivingCardConfig.
func (p *NRFProfile) ToReceivingCardConfig(chipID byte) *mars.ReceivingCardConfig {
	cols := p.ModuleCols
	if cols <= 0 {
		cols = 1
	}
	rows := p.ModuleRows
	if rows <= 0 {
		rows = 1
	}
	cabW := p.Width
	if cabW <= 0 {
		cabW = 256
	}
	cabH := p.Height
	if cabH <= 0 {
		cabH = 256
	}
	modW := cabW / cols
	modH := cabH / rows
	if modW > 255 {
		modW = 255
	}
	if modH > 255 {
		modH = 255
	}

	scan := 16
	oePol := byte(0)
	if len(p.LampBoards) > 0 {
		if p.LampBoards[0].ScanCount > 0 {
			scan = p.LampBoards[0].ScanCount
		}
		oePol = byte(p.LampBoards[0].OEType & 0x01)
	}
	grayDepth := p.CapabilityParam.GrayDepth
	if grayDepth <= 0 {
		grayDepth = 14
	}
	refNum := p.CapabilityParam.RefNumPerVs
	if refNum <= 0 {
		refNum = 64
	}
	gammaVal := p.DisplayParam.Gamma.GammaValue
	if gammaVal < 1.0 || gammaVal > 4.0 {
		gammaVal = 2.8
	}

	gp := mars.DefaultGammaCurveParams()
	gp.Gamma = gammaVal
	lut, _ := mars.GenerateGammaLUT16(gp)

	physGrp := p.PhysicalDataGroupCount
	if physGrp <= 0 {
		physGrp = 8
	}
	logGrp := p.LogicalDataGroupCount
	if logGrp <= 0 {
		logGrp = physGrp
	}
	modGrp := physGrp / rows
	if modGrp <= 0 {
		modGrp = 2
	}

	rc := &mars.ReceivingCardConfig{
		Gamma:            gammaVal,
		GlobalBrightness: 204,
		RedBrightness:    255,
		GreenBrightness:  255,
		BlueBrightness:   255,
		VRedBrightness:   255,
		ModuleWidth:      byte(modW),
		ModuleHeight:     byte(modH),
		ChipType:         chipID,
		ScanType:         byte(scan),
		OEPolarity:       oePol,
		DecodeType:       1,
		ModuleGroups:     byte(modGrp),
		CabinetCols:      byte(cols),
		CabinetRows:      byte(rows),
		CabinetWidth:     uint16(cabW),
		CabinetHeight:    uint16(cabH),
		PhysDataGroups:   byte(physGrp),
		LogicDataGroups:  byte(logGrp),
		GrayDepth:        byte(grayDepth),
		GrayMode:         byte((p.CapabilityParam.GrayRealize&0x0F)<<4 | (p.CapabilityParam.GrayMode & 0x0F)),
		RefNumPerVs:      uint16(refNum),
		ParamBlock512:    make([]byte, 512),
		GammaTable:       lut,
	}
	rc.ParamBlock512 = rc.BuildParamBlock512()
	return rc
}
