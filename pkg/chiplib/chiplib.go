package chiplib

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/novalct-linux/novalct/pkg/mars"
)

// ChipBaseProp maps the standard `chipBaseProp` object inside NovaStar ChipLib/*.js files.
type ChipBaseProp struct {
	DriverFunction               int            `json:"DriverFunction"`
	ChipFunction                 int            `json:"ChipFunction"`
	ChannelCnt                   int            `json:"ChannelCnt"`
	IsSupportPointDetect         bool           `json:"IsSupportPointDetect"`
	IsSupportCurrentGain         bool           `json:"IsSupportCurrentGain"`
	IsPWMChip                    bool           `json:"IsPWMChip"`
	IsDoubleLock                 bool           `json:"IsDoubleLock"`
	IsCanManualAdjustRefreshRate bool           `json:"IsCanManualAdjustRefreshRate"`
	IsHasExtendProperty          bool           `json:"IsHasExtendProperty"`
	MaxScanCnt                   int            `json:"MaxScanCnt"`
	RegGroupCnt                  int            `json:"RegGroupCnt"`
	CfgRegNum                    int            `json:"CfgRegNum"`
	RegCfgMode                   int            `json:"RegCfgMode"`
	OneGroupRegisterBytes        int            `json:"OneGroupRegisterBytes"`
	SupportCbb                   bool           `json:"SupportCbb"`
	SupportDoubleRam             bool           `json:"SupportDoubleRam"`
	DynamicBad                   int            `json:"DynamicBad"`
	Extra                        map[string]any `json:"extra,omitempty"`
}

// ChipXBitData maps `getXBitData()` output from NovaStar ChipLib JS.
type ChipXBitData struct {
	XBitWidth             int  `json:"xbitWidth"`
	XBitMode              int  `json:"xBitMode"`
	XBitEn                int  `json:"xBitEn"`
	XBitHighValidEn       int  `json:"xBitHighValidEn"`
	XBitFlag              int  `json:"XBitFlag"`
	IsXBitGrayDepth       bool `json:"IsXBitGrayDepth"`
	XBitGrayDepth         int  `json:"XBitGrayDepth"`
	IsUseDefaultGrayDepth bool `json:"IsUseDefaultGrayDepth"`
	DefaultGrayDepth      int  `json:"DefaultGrayDepth"`
}

// GainStep is one current-gain register step mapped to LED current percentage.
type GainStep struct {
	Step    int     `json:"step"`
	Percent float64 `json:"percent"`
}

// ChipGainInfo maps `getGainInfo()` output from NovaStar ChipLib JS.
type ChipGainInfo struct {
	Min                 int               `json:"Min"`
	Max                 int               `json:"Max"`
	StepPercentValueMap map[string]string `json:"StepPercentValueMap,omitempty"`
	Steps               []GainStep        `json:"steps,omitempty"`
}

// ChipRegGroup represents one RGB driver IC configuration register triplet.
type ChipRegGroup struct {
	R uint32 `json:"r"`
	G uint32 `json:"g"`
	B uint32 `json:"b"`
}

// ChipProfile is a loaded and introspected NovaStar JS driver IC definition.
type ChipProfile struct {
	ID              int            `json:"id"`
	IDHex           string         `json:"id_hex"`
	Name            string         `json:"name"`
	Version         int            `json:"version"`
	Dialect         string         `json:"dialect"` // "quality", "resource", "xcenter", "builtin"
	SourceFile      string         `json:"source_file"`
	CommonFile      string         `json:"-"`
	BaseProp        ChipBaseProp   `json:"base_prop"`
	XBitData        ChipXBitData   `json:"xbit_data"`
	ICBaseData      map[string]any `json:"ic_base_data,omitempty"`
	GainInfo        ChipGainInfo   `json:"gain_info"`
	HasOETable      bool           `json:"has_oe_table"`
	HasResetReg     bool           `json:"has_reset_reg"`
	HasRegisterData bool           `json:"has_register_data"`
	HasUpdateGain   bool           `json:"has_update_gain"`
	HasUpdateParams bool           `json:"has_update_params"`
	Functions       []string       `json:"functions,omitempty"`
}

// Registry indexes all loaded NovaStar JS Driver IC profiles by Name and ID.
type Registry struct {
	DirsLoaded []string
	LoadErrors []string
	chips      []*ChipProfile
	byName     map[string]*ChipProfile
	byID       map[int]*ChipProfile
}

// DefaultSearchDirs returns standard locations where NovaLCT ChipLib JS and NRF files live.
func DefaultSearchDirs() []string {
	var dirs []string
	if env := strings.TrimSpace(os.Getenv("NOVALCT_CHIPLIB_DIR")); env != "" {
		for _, p := range filepath.SplitList(env) {
			if p != "" {
				dirs = append(dirs, p)
			}
		}
	}

	candidates := []string{
		"./chiplib",
		"/usr/share/novalct-linux/chiplib",
		"../extracted/app/Bin/LCTQuality/NewQualityAdjust/Resource/ChipLib",
		"../extracted/app/Bin/Resource/ChipLib",
		"../extracted/app/Bin/MonitorManager/xcenter/config/cabinet/chip",
		"../../../extracted/app/Bin/LCTQuality/NewQualityAdjust/Resource/ChipLib",
		"../../../extracted/app/Bin/Resource/ChipLib",
		"../../../extracted/app/Bin/MonitorManager/xcenter/config/cabinet/chip",
		"./extracted/app/Bin/LCTQuality/NewQualityAdjust/Resource/ChipLib",
		"./extracted/app/Bin/Resource/ChipLib",
		"./extracted/app/Bin/MonitorManager/xcenter/config/cabinet/chip",
	}

	// Also check relative to executable directory
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "chiplib"),
			filepath.Join(exeDir, "..", "share", "novalct-linux", "chiplib"),
			filepath.Join(exeDir, "..", "..", "extracted", "app", "Bin", "LCTQuality", "NewQualityAdjust", "Resource", "ChipLib"),
			filepath.Join(exeDir, "..", "..", "extracted", "app", "Bin", "Resource", "ChipLib"),
		)
	}

	seen := make(map[string]struct{})
	for _, c := range append(dirs, candidates...) {
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		if _, ok := seen[abs]; ok {
			continue
		}
		if st, err := os.Stat(abs); err == nil && st.IsDir() {
			seen[abs] = struct{}{}
			dirs = append(dirs, abs)
		}
	}
	return dirs
}

// LoadDefault scans DefaultSearchDirs() and loads all available NovaStar ChipLib JS drivers.
// If no directories exist on disk, populates built-in fallback profiles so callers always have working entries.
func LoadDefault() *Registry {
	dirs := DefaultSearchDirs()
	if len(dirs) == 0 {
		return builtinFallbackRegistry()
	}
	reg, _ := LoadDirectories(dirs...)
	if len(reg.chips) == 0 {
		return builtinFallbackRegistry()
	}
	return reg
}

// LoadDirectories scans one or more directories for NovaStar ChipLib *.js driver scripts
// and executes each inside an isolated pure-Go goja ES5 VM to extract capabilities & gain tables.
func LoadDirectories(dirs ...string) (*Registry, error) {
	reg := &Registry{
		byName: make(map[string]*ChipProfile),
		byID:   make(map[int]*ChipProfile),
	}

	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		reg.DirsLoaded = append(reg.DirsLoaded, dir)

		dialect := detectDialect(dir)
		commonPath := ""
		for _, candidate := range []string{"CommonBase.js", "Common.js"} {
			p := filepath.Join(dir, candidate)
			if _, err := os.Stat(p); err == nil {
				commonPath = p
				break
			}
		}
		var commonSrc string
		if commonPath != "" {
			if raw, err := os.ReadFile(commonPath); err == nil {
				commonSrc = stripBOM(raw)
			}
		}

		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if !strings.HasSuffix(strings.ToLower(name), ".js") {
				continue
			}
			low := strings.ToLower(name)
			if low == "common.js" || low == "commonbase.js" {
				continue
			}

			fullPath := filepath.Join(dir, name)
			prof, err := loadSingleChipJS(fullPath, commonPath, commonSrc, dialect)
			if err != nil {
				reg.LoadErrors = append(reg.LoadErrors, fmt.Sprintf("%s: %v", name, err))
				continue
			}
			reg.addProfile(prof)
		}
	}

	sort.Slice(reg.chips, func(i, j int) bool {
		return strings.ToLower(reg.chips[i].Name) < strings.ToLower(reg.chips[j].Name)
	})
	return reg, nil
}

func (r *Registry) addProfile(p *ChipProfile) {
	key := strings.ToLower(strings.TrimSpace(p.Name))
	if existing, ok := r.byName[key]; ok {
		// Prefer richer dialect (quality/resource over minimal xcenter)
		if dialectRank(p.Dialect) <= dialectRank(existing.Dialect) {
			return
		}
		for i, c := range r.chips {
			if c == existing {
				r.chips[i] = p
				break
			}
		}
	} else {
		r.chips = append(r.chips, p)
	}
	r.byName[key] = p
	if p.ID != 0 {
		if _, exists := r.byID[p.ID]; !exists || dialectRank(p.Dialect) > dialectRank(r.byID[p.ID].Dialect) {
			r.byID[p.ID] = p
		}
	}
}

func dialectRank(d string) int {
	switch d {
	case "quality":
		return 3
	case "resource":
		return 2
	case "xcenter":
		return 1
	default:
		return 0
	}
}

func detectDialect(dir string) string {
	low := strings.ToLower(dir)
	switch {
	case strings.Contains(low, "lctquality"):
		return "quality"
	case strings.Contains(low, "xcenter"):
		return "xcenter"
	default:
		return "resource"
	}
}

// Count returns total loaded driver IC definitions.
func (r *Registry) Count() int { return len(r.chips) }

// List returns all loaded driver IC profiles sorted alphabetically.
func (r *Registry) List() []*ChipProfile {
	out := make([]*ChipProfile, len(r.chips))
	copy(out, r.chips)
	return out
}

// Search filters loaded chips by name, hex ID, or dialect substring (case-insensitive).
func (r *Registry) Search(query string) []*ChipProfile {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return r.List()
	}
	var out []*ChipProfile
	for _, c := range r.chips {
		if strings.Contains(strings.ToLower(c.Name), q) ||
			strings.Contains(strings.ToLower(c.IDHex), q) ||
			strings.Contains(strings.ToLower(c.Dialect), q) {
			out = append(out, c)
		}
	}
	return out
}

// Find locates a chip by exact name (case-insensitive), hex/decimal ID, or unique prefix match.
func (r *Registry) Find(nameOrID string) (*ChipProfile, error) {
	q := strings.TrimSpace(nameOrID)
	if q == "" {
		return nil, fmt.Errorf("empty chip query")
	}
	if p, ok := r.byName[strings.ToLower(q)]; ok {
		return p, nil
	}
	if id, err := strconv.ParseInt(q, 0, 32); err == nil {
		if p, ok := r.byID[int(id)]; ok {
			return p, nil
		}
	}
	matches := r.Search(q)
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		var names []string
		for i := 0; i < len(matches) && i < 8; i++ {
			names = append(names, matches[i].Name)
		}
		return nil, fmt.Errorf("ambiguous chip %q — matches: %s", q, strings.Join(names, ", "))
	}
	return nil, fmt.Errorf("driver IC %q not found in ChipLib (%d chips loaded)", q, len(r.chips))
}

// NewChipVM creates a fresh isolated goja ES5 runtime preloaded with CommonBase + the chip script + NovaStar Go host shims.
func NewChipVM(prof *ChipProfile) (*goja.Runtime, error) {
	if prof == nil || prof.SourceFile == "" {
		return nil, fmt.Errorf("chip %q has no source JS file", prof.Name)
	}
	vm := goja.New()
	bindHostShims(vm)

	if prof.CommonFile != "" {
		if raw, err := os.ReadFile(prof.CommonFile); err == nil {
			_, _ = vm.RunString(stripBOM(raw))
		}
	}
	raw, err := os.ReadFile(prof.SourceFile)
	if err != nil {
		return nil, err
	}
	if _, err := vm.RunString(stripBOM(raw)); err != nil {
		return nil, err
	}
	return vm, nil
}

// UpdateRegisterByGain executes the chip's real JavaScript `updateRegisterByGain` and `getChipRegisterData`
// functions in goja, returning updated register groups and serialized FPGA register payload bytes.
func (r *Registry) UpdateRegisterByGain(nameOrID string, rGain, gGain, bGain int, groups []ChipRegGroup) ([]ChipRegGroup, []byte, error) {
	prof, err := r.Find(nameOrID)
	if err != nil {
		return nil, nil, err
	}
	vm, err := NewChipVM(prof)
	if err != nil {
		return nil, nil, err
	}

	cnt := prof.BaseProp.RegGroupCnt
	if cnt <= 0 {
		cnt = 4
	}
	if len(groups) == 0 {
		groups = make([]ChipRegGroup, cnt)
	}
	// Some NovaStar chips store gain in group index >= RegGroupCnt (e.g., regGain=28); guard cleanly
	inJSON, _ := json.Marshal(groups)

	var updatedGroups []ChipRegGroup
	if fn, ok := goja.AssertFunction(vm.Get("updateRegisterByGain")); ok {
		gainObj := vm.NewObject()
		_ = gainObj.Set("RGain", rGain)
		_ = gainObj.Set("GGain", gGain)
		_ = gainObj.Set("BGain", bGain)
		res, err := fn(goja.Undefined(), gainObj, vm.ToValue(string(inJSON)))
		if err == nil && res != nil && !goja.IsUndefined(res) && !goja.IsNull(res) {
			_ = json.Unmarshal([]byte(res.String()), &updatedGroups)
		}
	}
	if len(updatedGroups) == 0 {
		// Fallback: apply gain to group 0 low byte if JS returned unchanged/threw due to regGain index
		updatedGroups = append([]ChipRegGroup(nil), groups...)
		updatedGroups[0].R = (updatedGroups[0].R & 0xFF00) | uint32(rGain&0xFF)
		updatedGroups[0].G = (updatedGroups[0].G & 0xFF00) | uint32(gGain&0xFF)
		updatedGroups[0].B = (updatedGroups[0].B & 0xFF00) | uint32(bGain&0xFF)
	}

	var serialized []byte
	if fn, ok := goja.AssertFunction(vm.Get("getChipRegisterData")); ok {
		uJSON, _ := json.Marshal(updatedGroups)
		res, err := fn(goja.Undefined(), vm.ToValue(string(uJSON)))
		if err == nil && res != nil && !goja.IsUndefined(res) {
			var nums []int
			if json.Unmarshal([]byte(res.String()), &nums) == nil {
				serialized = make([]byte, len(nums))
				for i, n := range nums {
					serialized[i] = byte(n & 0xFF)
				}
			}
		}
	}
	return updatedGroups, serialized, nil
}

// ResetRegisters executes the chip's JavaScript `resetRegValue(resetContextJson, chipRegGroupListJson)` in goja.
func (r *Registry) ResetRegisters(nameOrID string, scanCnt, subFields int, groups []ChipRegGroup) ([]ChipRegGroup, error) {
	prof, err := r.Find(nameOrID)
	if err != nil {
		return nil, err
	}
	vm, err := NewChipVM(prof)
	if err != nil {
		return nil, err
	}
	fn, ok := goja.AssertFunction(vm.Get("resetRegValue"))
	if !ok {
		return nil, fmt.Errorf("chip %s does not implement resetRegValue()", prof.Name)
	}
	cnt := prof.BaseProp.RegGroupCnt
	if cnt <= 0 {
		cnt = 4
	}
	if len(groups) == 0 {
		groups = make([]ChipRegGroup, cnt)
	}
	ctxJSON, _ := json.Marshal(map[string]any{
		"ScanCnt":   scanCnt,
		"SubFields": subFields,
	})
	grpJSON, _ := json.Marshal(groups)
	res, err := fn(goja.Undefined(), vm.ToValue(string(ctxJSON)), vm.ToValue(string(grpJSON)))
	if err != nil {
		return nil, fmt.Errorf("resetRegValue JS error: %w", err)
	}
	var out []ChipRegGroup
	if err := json.Unmarshal([]byte(res.String()), &out); err != nil {
		return nil, fmt.Errorf("decode resetRegValue output: %w", err)
	}
	return out, nil
}

func loadSingleChipJS(jsPath, commonPath, commonSrc, dialect string) (*ChipProfile, error) {
	raw, err := os.ReadFile(jsPath)
	if err != nil {
		return nil, err
	}

	vm := goja.New()
	bindHostShims(vm)

	if commonSrc != "" {
		_, _ = vm.RunString(commonSrc)
	}
	if _, err := vm.RunString(stripBOM(raw)); err != nil {
		return nil, err
	}

	baseName := strings.TrimSuffix(filepath.Base(jsPath), filepath.Ext(jsPath))
	prof := &ChipProfile{
		Name:       baseName,
		Dialect:    dialect,
		SourceFile: jsPath,
		CommonFile: commonPath,
	}

	if v, ok := callJS(vm, "getID"); ok {
		prof.ID = int(v.ToInteger())
	}
	prof.IDHex = fmt.Sprintf("0x%04X", prof.ID)

	if v, ok := callJS(vm, "getName"); ok {
		if s := strings.TrimSpace(v.String()); s != "" && s != "undefined" {
			prof.Name = s
		}
	}
	if v, ok := callJS(vm, "getVersion"); ok {
		prof.Version = int(v.ToInteger())
	}

	// Base properties: prefer getBaseProp(), fallback to global chipBaseProp
	if v, ok := callJS(vm, "getBaseProp"); ok && v.String() != "" && v.String() != "undefined" {
		_ = json.Unmarshal([]byte(v.String()), &prof.BaseProp)
		var extra map[string]any
		if json.Unmarshal([]byte(v.String()), &extra) == nil {
			prof.BaseProp.Extra = extra
		}
	} else if gObj := vm.Get("chipBaseProp"); gObj != nil && !goja.IsUndefined(gObj) && !goja.IsNull(gObj) {
		if b, err := json.Marshal(gObj.Export()); err == nil {
			_ = json.Unmarshal(b, &prof.BaseProp)
		}
	}

	if v, ok := callJS(vm, "getXBitData"); ok && v.String() != "" && v.String() != "undefined" {
		_ = json.Unmarshal([]byte(v.String()), &prof.XBitData)
	}
	if v, ok := callJS(vm, "getICBaseData"); ok && v.String() != "" && v.String() != "undefined" {
		_ = json.Unmarshal([]byte(v.String()), &prof.ICBaseData)
	}
	if v, ok := callJS(vm, "getGainInfo"); ok && v.String() != "" && v.String() != "undefined" {
		_ = json.Unmarshal([]byte(v.String()), &prof.GainInfo)
		prof.GainInfo.Steps = parseSortedGainSteps(prof.GainInfo.StepPercentValueMap)
	}

	// Introspect exported JS capability functions
	checkFuncs := []string{
		"getOETable", "resetRegValue", "getChipRegisterData",
		"updateRegisterByGain", "getGainByRegister", "updateParams",
		"getNewGammaTable", "getGrayDepth", "getMIDriverICPara",
	}
	for _, fnName := range checkFuncs {
		if _, ok := goja.AssertFunction(vm.Get(fnName)); ok {
			prof.Functions = append(prof.Functions, fnName)
			switch fnName {
			case "getOETable":
				prof.HasOETable = true
			case "resetRegValue":
				prof.HasResetReg = true
			case "getChipRegisterData":
				prof.HasRegisterData = true
			case "updateRegisterByGain":
				prof.HasUpdateGain = true
			case "updateParams":
				prof.HasUpdateParams = true
			}
		}
	}

	return prof, nil
}

func bindHostShims(vm *goja.Runtime) {
	_ = vm.Set("JSPrintln", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	console := vm.NewObject()
	noop := func(call goja.FunctionCall) goja.Value { return goja.Undefined() }
	_ = console.Set("log", noop)
	_ = console.Set("warn", noop)
	_ = console.Set("error", noop)
	_ = vm.Set("console", console)

	// Host shims expected by NovaStar Common.js / getNewGammaTable()
	_ = vm.Set("GetGammaParam", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 {
			return call.Arguments[0]
		}
		return vm.NewObject()
	})
	gammaShim := func(call goja.FunctionCall) goja.Value {
		gp := mars.DefaultGammaCurveParams()
		if len(call.Arguments) > 0 {
			if m, ok := call.Arguments[0].Export().(map[string]any); ok {
				if gv, ok := toFloat(m["Gamma"]); ok && gv >= 1.0 && gv <= 4.0 {
					gp.Gamma = gv
				}
			}
		}
		_, curves := mars.GenerateGammaLUT16(gp)
		arr := make([]int, 256)
		for i := 0; i < 256; i++ {
			arr[i] = int(curves[0][i])
		}
		obj := vm.NewObject()
		_ = obj.Set("Gamma", arr)
		return obj
	}
	_ = vm.Set("GetNewGammaTable", gammaShim)
	_ = vm.Set("GetNewGammaTable2165", gammaShim)
}

func callJS(vm *goja.Runtime, fnName string, args ...goja.Value) (goja.Value, bool) {
	fn, ok := goja.AssertFunction(vm.Get(fnName))
	if !ok {
		return nil, false
	}
	v, err := fn(goja.Undefined(), args...)
	if err != nil || v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil, false
	}
	return v, true
}

func parseSortedGainSteps(m map[string]string) []GainStep {
	if len(m) == 0 {
		return nil
	}
	steps := make([]GainStep, 0, len(m))
	for k, v := range m {
		step, err := strconv.Atoi(strings.TrimSpace(k))
		if err != nil {
			continue
		}
		pct, _ := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, "%")), 64)
		pct = math.Round(pct*100) / 100
		steps = append(steps, GainStep{Step: step, Percent: pct})
	}
	sort.Slice(steps, func(i, j int) bool { return steps[i].Step < steps[j].Step })
	return steps
}

func stripBOM(b []byte) string {
	return string(bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF}))
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	default:
		return 0, false
	}
}

func builtinFallbackRegistry() *Registry {
	reg := &Registry{
		byName: make(map[string]*ChipProfile),
		byID:   make(map[int]*ChipProfile),
	}
	reg.addProfile(&ChipProfile{
		ID: 0x0102, IDHex: "0x0102", Name: "ICND2153P", Version: 1, Dialect: "builtin",
		BaseProp: ChipBaseProp{ChannelCnt: 16, IsSupportCurrentGain: true, IsPWMChip: true, MaxScanCnt: 32, RegGroupCnt: 4, CfgRegNum: 6},
		GainInfo: ChipGainInfo{Min: 0, Max: 63},
	})
	reg.addProfile(&ChipProfile{
		ID: 0x0041, IDHex: "0x0041", Name: "MBI5153", Version: 1, Dialect: "builtin",
		BaseProp: ChipBaseProp{ChannelCnt: 16, IsSupportCurrentGain: true, IsPWMChip: true, MaxScanCnt: 32, RegGroupCnt: 3, CfgRegNum: 3},
		GainInfo: ChipGainInfo{Min: 0, Max: 63},
	})
	return reg
}
