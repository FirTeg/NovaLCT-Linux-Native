package api

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/novalct-linux/novalct/pkg/chiplib"
	"github.com/novalct-linux/novalct/pkg/mars"
	"github.com/novalct-linux/novalct/pkg/transport"
)

const DefaultListenAddr = "127.0.0.1:19180"

// ClientProvider returns the active Mars 3G client and its endpoint metadata.
type ClientProvider func() (*mars.Client, transport.Endpoint)

// Server exposes a local XCenter-compatible REST + WebSocket API for external automation,
// Bitfocus Companion, monitoring dashboards, and remote screen control.
type Server struct {
	addr     string
	provider ClientProvider
	version  string
	alerts   *mars.AlertManager
	chipOnce sync.Once
	chips    *chiplib.Registry
	httpSrv  *http.Server
	ln       net.Listener

	wsMu    sync.Mutex
	wsConns map[*wsClient]struct{}
	stopCh  chan struct{}
	once    sync.Once
}

type wsClient struct {
	conn net.Conn
	bw   *bufio.Writer
	mu   sync.Mutex
}

// NewServer constructs an HTTP/WebSocket API server bound to listenAddr (default 127.0.0.1:19180).
func NewServer(listenAddr, version string, provider ClientProvider) *Server {
	if listenAddr == "" {
		listenAddr = DefaultListenAddr
	}
	s := &Server{
		addr:     listenAddr,
		provider: provider,
		version:  version,
		alerts:   mars.NewAlertManager(mars.DefaultAlertConfig()),
		wsConns:  make(map[*wsClient]struct{}),
		stopCh:   make(chan struct{}),
	}
	s.alerts.SetOnAlert(func(ev mars.AlertEvent) {
		s.BroadcastEvent("alarm", ev)
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/health", s.handleHealth)
	mux.HandleFunc("/api/v1/scan", s.handleScan)
	mux.HandleFunc("/api/v1/device/info", s.handleDeviceInfo)
	mux.HandleFunc("/api/v1/screen/topology", s.handleTopology)
	mux.HandleFunc("/api/v1/screen/brightness", s.handleBrightness)
	mux.HandleFunc("/api/v1/screen/gamma", s.handleGamma)
	mux.HandleFunc("/api/v1/screen/mode", s.handleMode)
	mux.HandleFunc("/api/v1/screen/test", s.handleTest)
	mux.HandleFunc("/api/v1/screen/save", s.handleSave)
	mux.HandleFunc("/api/v1/sender/dvi", s.handleDVI)
	mux.HandleFunc("/api/v1/sender/edid", s.handleEDID)
	mux.HandleFunc("/api/v1/rcfgx/readback", s.handleRcfgxReadback)
	mux.HandleFunc("/api/v1/rcfgx/send", s.handleRcfgxSend)
	mux.HandleFunc("/api/v1/monitor", s.handleMonitor)
	mux.HandleFunc("/api/v1/funccard/status", s.handleFuncCardStatus)
	mux.HandleFunc("/api/v1/funccard/relays", s.handleFuncCardRelays)
	mux.HandleFunc("/api/v1/funccard/schedule", s.handleFuncCardSchedule)
	mux.HandleFunc("/api/v1/brightness/schedule", s.handleBrightnessSchedule)
	mux.HandleFunc("/api/v1/diagnostics/cards", s.handleDiagnosticsCards)
	mux.HandleFunc("/api/v1/diagnostics/ber", s.handleDiagnosticsBER)
	mux.HandleFunc("/api/v1/diagnostics/alerts", s.handleDiagnosticsAlerts)
	mux.HandleFunc("/api/v1/diagnostics/alerts/config", s.handleDiagnosticsAlertsConfig)
	mux.HandleFunc("/api/v1/firmware/inspect", s.handleFirmwareInspect)
	mux.HandleFunc("/api/v1/chiplib", s.handleChipLibList)
	mux.HandleFunc("/api/v1/chiplib/info", s.handleChipLibInfo)
	mux.HandleFunc("/api/v1/chiplib/gain", s.handleChipLibGain)
	mux.HandleFunc("/api/v1/nrf", s.handleNRFList)
	mux.HandleFunc("/api/v1/nrf/inspect", s.handleNRFInspect)
	mux.HandleFunc("/api/v1/nrf/apply", s.handleNRFApply)
	mux.HandleFunc("/api/v1/gamma/lut", s.handleGammaLUT)
	mux.HandleFunc("/api/v1/oe/table", s.handleOETable)
	mux.HandleFunc("/api/v1/smartset/apply", s.handleSmartSetApply)
	mux.HandleFunc("/api/v1/calibration/mode", s.handleCalibrationMode)
	mux.HandleFunc("/api/v1/calibration/seam", s.handleCalibrationSeam)
	mux.HandleFunc("/api/v1/calibration/flash", s.handleCalibrationFlash)
	mux.HandleFunc("/api/v1/color/matrix", s.handleColorMatrix)
	mux.HandleFunc("/api/v1/demura", s.handleDemura)
	mux.HandleFunc("/ws/events", s.handleWebSocket)

	s.httpSrv = &http.Server{
		Addr:              listenAddr,
		Handler:           withCORS(mux),
		ReadHeaderTimeout: 5 * time.Second,
	}
	return s
}

// Start begins listening in the background and returns the actual bound address.
func (s *Server) Start() (string, error) {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return "", err
	}
	s.ln = ln
	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	go s.broadcastTelemetryLoop()
	return ln.Addr().String(), nil
}

// Stop gracefully shuts down the HTTP server and closes all WebSocket clients.
func (s *Server) Stop(ctx context.Context) error {
	var err error
	s.once.Do(func() {
		close(s.stopCh)
		s.wsMu.Lock()
		for c := range s.wsConns {
			_ = c.conn.Close()
		}
		s.wsConns = make(map[*wsClient]struct{})
		s.wsMu.Unlock()
		err = s.httpSrv.Shutdown(ctx)
	})
	return err
}

// BroadcastEvent pushes an arbitrary JSON event to all connected WebSocket clients.
func (s *Server) BroadcastEvent(eventType string, payload any) {
	msg, err := json.Marshal(map[string]any{
		"type":      eventType,
		"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"data":      payload,
	})
	if err != nil {
		return
	}
	s.wsMu.Lock()
	clients := make([]*wsClient, 0, len(s.wsConns))
	for c := range s.wsConns {
		clients = append(clients, c)
	}
	s.wsMu.Unlock()

	for _, c := range clients {
		if err := c.writeText(msg); err != nil {
			s.removeWS(c)
		}
	}
}

func (s *Server) broadcastTelemetryLoop() {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-t.C:
			s.wsMu.Lock()
			hasClients := len(s.wsConns) > 0
			s.wsMu.Unlock()
			if !hasClients {
				continue
			}
			client, ep := s.provider()
			if client == nil {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			sender, err := client.ProbeSender(ctx, 0)
			if err == nil {
				scanners := client.DiscoverScanners(ctx, 0, sender.PortCount, 16)
				s.BroadcastEvent("telemetry", map[string]any{
					"endpoint": ep.URI,
					"sender":   sender,
					"scanners": scanners,
				})
			}
			cancel()
		}
	}
}

const maxRequestBodyBytes = 4 << 20

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]any{"ok": false, "error": err.Error()})
}

func resolvePortCard(p, c *int) (byte, uint16) {
	port := mars.BroadcastPortAddr
	card := mars.BroadcastScannerAddr
	if p != nil {
		port = byte(*p)
	}
	if c != nil {
		card = uint16(*c)
	}
	return port, card
}

func queryPortCard(r *http.Request) (byte, uint16) {
	port, _ := strconv.Atoi(r.URL.Query().Get("port"))
	card, _ := strconv.Atoi(r.URL.Query().Get("card"))
	return byte(port), uint16(card)
}

func (s *Server) requireClient(w http.ResponseWriter) (*mars.Client, transport.Endpoint, bool) {
	c, ep := s.provider()
	if c == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("no controller connected"))
		return nil, transport.Endpoint{}, false
	}
	return c, ep, true
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	c, ep := s.provider()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"service":   "novalct-linux",
		"version":   s.version,
		"connected": c != nil,
		"endpoint":  ep.URI,
	})
}

func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 1200*time.Millisecond)
	defer cancel()
	eps := transport.DiscoverAll(ctx, transport.DiscoverOptions{
		IncludeDemo:       true,
		IncludeEthernetL2: true,
		LANTimeout:        700 * time.Millisecond,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "endpoints": eps})
}

func (s *Server) handleDeviceInfo(w http.ResponseWriter, r *http.Request) {
	c, ep, ok := s.requireClient(w)
	if !ok {
		return
	}
	sender, err := c.ProbeSender(r.Context(), 0)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	scanners := c.DiscoverScanners(r.Context(), 0, sender.PortCount, 32)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"endpoint": ep,
		"sender":   sender,
		"scanners": scanners,
	})
}

func (s *Server) handleTopology(w http.ResponseWriter, r *http.Request) {
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		topo, err := c.ReadScreenTopology(r.Context(), 0)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "topology": topo})

	case http.MethodPost, http.MethodPut:
		var req struct {
			Topology mars.ScreenTopology `json:"topology"`
			Save     bool                `json:"save"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := c.SendScreenTopology(r.Context(), &req.Topology, req.Save); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		s.BroadcastEvent("topology_updated", req.Topology)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "topology": req.Topology})

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleBrightness(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	var req struct {
		Port   *int  `json:"port"`
		Card   *int  `json:"card"`
		Global byte  `json:"global"`
		Red    *byte `json:"red"`
		Green  *byte `json:"green"`
		Blue   *byte `json:"blue"`
		VRed   *byte `json:"vred"`
		Save   bool  `json:"save"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	port, card := resolvePortCard(req.Port, req.Card)

	var err error
	if req.Red != nil || req.Green != nil || req.Blue != nil || req.VRed != nil {
		bi := mars.BrightnessInfo{Global: req.Global, Red: 255, Green: 255, Blue: 255, VRed: 255}
		if req.Red != nil {
			bi.Red = *req.Red
		}
		if req.Green != nil {
			bi.Green = *req.Green
		}
		if req.Blue != nil {
			bi.Blue = *req.Blue
		}
		if req.VRed != nil {
			bi.VRed = *req.VRed
		}
		err = c.SetBrightness(r.Context(), 0, port, card, bi)
	} else {
		err = c.SetGlobalBrightness(r.Context(), 0, port, card, req.Global)
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if req.Save {
		if err := c.SaveScannerParams(r.Context(), 0, port, card); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "global": req.Global})
}

func (s *Server) handleGamma(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	var req struct {
		Gamma float64 `json:"gamma"`
		Save  bool    `json:"save"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := c.SetGamma(r.Context(), 0, mars.BroadcastPortAddr, mars.BroadcastScannerAddr, req.Gamma); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if req.Save {
		if err := c.SaveScannerParams(r.Context(), 0, mars.BroadcastPortAddr, mars.BroadcastScannerAddr); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "gamma": req.Gamma})
}

func (s *Server) handleMode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	var req struct {
		Mode string `json:"mode"` // normal | blackout | freeze
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var m mars.ControlMode
	switch strings.ToLower(req.Mode) {
	case "normal":
		m = mars.ControlNormal
	case "blackout":
		m = mars.ControlBlackout
	case "freeze":
		m = mars.ControlFreeze
	default:
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid mode %q", req.Mode))
		return
	}
	if err := c.SetControlMode(r.Context(), 0, mars.BroadcastPortAddr, mars.BroadcastScannerAddr, m); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mode": m.String()})
}

func (s *Server) handleTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	var req struct {
		Pattern string `json:"pattern"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	tm, err := mars.ParseTestMode(strings.ToLower(req.Pattern))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := c.SetTestMode(r.Context(), 0, mars.BroadcastPortAddr, mars.BroadcastScannerAddr, tm); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pattern": tm.String()})
}

func (s *Server) handleSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	saveSender, saveScanner := true, true
	var req struct {
		Sender  *bool `json:"sender"`
		Scanner *bool `json:"scanner"`
		Port    *int  `json:"port"`
		Card    *int  `json:"card"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Sender != nil {
		saveSender = *req.Sender
	}
	if req.Scanner != nil {
		saveScanner = *req.Scanner
	}
	if saveSender {
		if err := c.SaveSenderParams(r.Context(), 0); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
	}
	if saveScanner {
		port, card := resolvePortCard(req.Port, req.Card)
		if err := c.SaveScannerParams(r.Context(), 0, port, card); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sender": saveSender, "scanner": saveScanner})
}

func (s *Server) handleDVI(w http.ResponseWriter, r *http.Request) {
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		cfg, err := c.ReadDVIConfig(r.Context(), 0)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dvi": cfg})
	case http.MethodPost, http.MethodPut:
		var req struct {
			DVI  mars.DVIConfig `json:"dvi"`
			Save bool           `json:"save"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := c.WriteDVIConfig(r.Context(), 0, req.DVI, req.Save); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dvi": req.DVI})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleEDID(w http.ResponseWriter, r *http.Request) {
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		raw, info, err := c.ReadEDID(r.Context(), 0)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"edid":    info,
			"raw_b64": base64.StdEncoding.EncodeToString(raw),
		})
	case http.MethodPost, http.MethodPut:
		var req struct {
			RawB64      string  `json:"raw_b64"`
			Width       int     `json:"width"`
			Height      int     `json:"height"`
			RefreshHz   float64 `json:"refresh_hz"`
			MonitorName string  `json:"monitor_name"`
			Save        bool    `json:"save"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		var raw []byte
		var err error
		if req.RawB64 != "" {
			raw, err = base64.StdEncoding.DecodeString(req.RawB64)
		} else {
			if req.RefreshHz == 0 {
				req.RefreshHz = 60.0
			}
			raw, err = mars.GenerateEDID(req.Width, req.Height, req.RefreshHz, req.MonitorName)
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := c.WriteEDID(r.Context(), 0, raw, req.Save); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		info, _ := mars.ParseEDID(raw)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "edid": info})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleRcfgxReadback(w http.ResponseWriter, r *http.Request) {
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	port, card := queryPortCard(r)
	cfg, err := c.ReadReceivingCardConfig(r.Context(), 0, port, card)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"config":          cfg,
		"param_block_b64": base64.StdEncoding.EncodeToString(cfg.ParamBlock512),
		"gamma_len":       len(cfg.GammaTable),
	})
}

func (s *Server) handleRcfgxSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	var req struct {
		Port   *int                     `json:"port"`
		Card   *int                     `json:"card"`
		Config mars.ReceivingCardConfig `json:"config"`
		Save   bool                     `json:"save"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	port, card := resolvePortCard(req.Port, req.Card)
	if err := c.SendReceivingCardConfig(r.Context(), 0, port, card, &req.Config, req.Save); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMonitor(w http.ResponseWriter, r *http.Request) {
	c, ep, ok := s.requireClient(w)
	if !ok {
		return
	}
	sender, err := c.ProbeSender(r.Context(), 0)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	scanners := c.DiscoverScanners(r.Context(), 0, sender.PortCount, 32)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"endpoint":  ep.URI,
		"sender":    sender,
		"scanners":  scanners,
	})
}

// Alerts returns the server's AlertManager instance.
func (s *Server) Alerts() *mars.AlertManager {
	return s.alerts
}

func (s *Server) handleFuncCardStatus(w http.ResponseWriter, r *http.Request) {
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	port, card := queryPortCard(r)
	fc, err := c.ProbeFunctionCard(r.Context(), 0, port, card)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "funccard": fc})
}

func (s *Server) handleFuncCardRelays(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	var req struct {
		Port     int    `json:"port"`
		Card     int    `json:"card"`
		All      bool   `json:"all"`
		Channel  *int   `json:"channel"`
		On       bool   `json:"on"`
		Mode     string `json:"mode"` // manual | auto
		DelaySec *byte  `json:"delay_sec"`
		SyncTime bool   `json:"sync_time"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.SyncTime {
		if err := c.SyncFunctionCardTime(r.Context(), 0, byte(req.Port), uint16(req.Card), time.Now()); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
	}
	if req.Mode != "" || req.DelaySec != nil {
		m := mars.PowerModeManual
		if strings.EqualFold(req.Mode, "auto") {
			m = mars.PowerModeAuto
		}
		delay := byte(2)
		if req.DelaySec != nil {
			delay = *req.DelaySec
		}
		if err := c.SetPowerModeAndDelay(r.Context(), 0, byte(req.Port), uint16(req.Card), m, delay); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
	}
	if req.All {
		if err := c.SetAllRelays(r.Context(), 0, byte(req.Port), uint16(req.Card), req.On); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
	} else if req.Channel != nil {
		if err := c.SetRelayChannel(r.Context(), 0, byte(req.Port), uint16(req.Card), *req.Channel, req.On); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	fc, _ := c.ProbeFunctionCard(r.Context(), 0, byte(req.Port), uint16(req.Card))
	s.BroadcastEvent("funccard_updated", fc)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "funccard": fc})
}

func (s *Server) handleFuncCardSchedule(w http.ResponseWriter, r *http.Request) {
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	port, card := queryPortCard(r)
	switch r.Method {
	case http.MethodGet:
		sched, err := c.ReadPowerSchedules(r.Context(), 0, port, card)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "schedules": sched})
	case http.MethodPost, http.MethodPut:
		var req struct {
			Schedules [8]mars.RelaySchedule `json:"schedules"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := c.WritePowerSchedules(r.Context(), 0, port, card, req.Schedules); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "schedules": req.Schedules})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleBrightnessSchedule(w http.ResponseWriter, r *http.Request) {
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		bs, err := c.ReadBrightnessSchedule(r.Context(), 0)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "schedule": bs})
	case http.MethodPost, http.MethodPut:
		var req struct {
			Schedule mars.BrightnessSchedule `json:"schedule"`
			Save     bool                    `json:"save"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := c.WriteBrightnessSchedule(r.Context(), 0, &req.Schedule, req.Save); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "schedule": req.Schedule})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleDiagnosticsCards(w http.ResponseWriter, r *http.Request) {
	c, ep, ok := s.requireClient(w)
	if !ok {
		return
	}
	sender, err := c.ProbeSender(r.Context(), 0)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	scanners := c.DiscoverScanners(r.Context(), 0, sender.PortCount, 32)
	diags := make([]*mars.ScannerDiagnostics, 0, len(scanners))
	for _, sc := range scanners {
		if d, err := c.ReadScannerDiagnostics(r.Context(), 0, sc.PortAddr, sc.ScanBoardAddr); err == nil {
			d.ModelName = sc.ModelName
			diags = append(diags, d)
		}
	}
	fc, _ := c.ProbeFunctionCard(r.Context(), 0, 0, 0)
	s.alerts.Evaluate(sender, diags, fc)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"endpoint":    ep.URI,
		"sender":      sender,
		"diagnostics": diags,
		"alerts":      s.alerts.ActiveAlerts(),
	})
}

func (s *Server) handleDiagnosticsBER(w http.ResponseWriter, r *http.Request) {
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		sender, err := c.ProbeSender(r.Context(), 0)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		scanners := c.DiscoverScanners(r.Context(), 0, sender.PortCount, 32)
		type berRow struct {
			Port    byte   `json:"port"`
			Card    uint16 `json:"card"`
			Enabled bool   `json:"enabled"`
			Count   uint16 `json:"count"`
		}
		rows := make([]berRow, 0, len(scanners))
		for _, sc := range scanners {
			en, cnt, _ := c.ReadBERCount(r.Context(), 0, sc.PortAddr, sc.ScanBoardAddr)
			rows = append(rows, berRow{Port: sc.PortAddr, Card: sc.ScanBoardAddr, Enabled: en, Count: cnt})
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ber": rows})

	case http.MethodPost:
		var req struct {
			Action string `json:"action"` // enable | disable | clear
			Port   *int   `json:"port"`
			Card   *int   `json:"card"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		port, card := resolvePortCard(req.Port, req.Card)
		var err error
		switch strings.ToLower(req.Action) {
		case "enable", "start":
			err = c.SetBERDetection(r.Context(), 0, port, card, true)
		case "disable", "stop":
			err = c.SetBERDetection(r.Context(), 0, port, card, false)
		case "clear", "reset":
			err = c.ClearBERCount(r.Context(), 0, port, card)
		default:
			writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid BER action %q (use enable, disable, clear)", req.Action))
			return
		}
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": req.Action})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleDiagnosticsAlerts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"config":  s.alerts.Config(),
		"active":  s.alerts.ActiveAlerts(),
		"history": s.alerts.History(),
	})
}

func (s *Server) handleDiagnosticsAlertsConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var cfg mars.AlertConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.alerts.UpdateConfig(cfg)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": s.alerts.Config()})
}

func (s *Server) handleFirmwareInspect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Path == "" {
		writeErr(w, http.StatusBadRequest, errors.New("path is required"))
		return
	}
	pkg, err := mars.LoadFirmwarePackage(req.Path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                  true,
		"package":             pkg,
		"all_payloads_loaded": pkg.AllPayloadsLoaded(),
		"total_payload_bytes": pkg.TotalPayloadBytes(),
	})
}

func (s *Server) chipRegistry() *chiplib.Registry {
	s.chipOnce.Do(func() {
		s.chips = chiplib.LoadDefault()
	})
	return s.chips
}

func (s *Server) handleChipLibList(w http.ResponseWriter, r *http.Request) {
	reg := s.chipRegistry()
	q := r.URL.Query().Get("q")
	chips := reg.Search(q)
	type summary struct {
		ID      int    `json:"id"`
		IDHex   string `json:"id_hex"`
		Name    string `json:"name"`
		Dialect string `json:"dialect"`
		MaxScan int    `json:"max_scan"`
		PWM     bool   `json:"pwm"`
		Gain    bool   `json:"support_gain"`
	}
	out := make([]summary, 0, len(chips))
	for _, c := range chips {
		out = append(out, summary{
			ID: c.ID, IDHex: c.IDHex, Name: c.Name, Dialect: c.Dialect,
			MaxScan: c.BaseProp.MaxScanCnt, PWM: c.BaseProp.IsPWMChip, Gain: c.BaseProp.IsSupportCurrentGain,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(out), "chips": out})
}

func (s *Server) handleChipLibInfo(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" {
		writeErr(w, http.StatusBadRequest, errors.New("query param 'name' is required"))
		return
	}
	prof, err := s.chipRegistry().Find(name)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "chip": prof})
}

func (s *Server) handleChipLibGain(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Name   string                 `json:"name"`
		RGain  int                    `json:"r_gain"`
		GGain  int                    `json:"g_gain"`
		BGain  int                    `json:"b_gain"`
		Groups []chiplib.ChipRegGroup `json:"groups"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" {
		writeErr(w, http.StatusBadRequest, errors.New("valid JSON with 'name' required"))
		return
	}
	groups, rawBytes, err := s.chipRegistry().UpdateRegisterByGain(req.Name, req.RGain, req.GGain, req.BGain, req.Groups)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"groups":         groups,
		"register_bytes": base64.StdEncoding.EncodeToString(rawBytes),
	})
}

func (s *Server) handleNRFList(w http.ResponseWriter, r *http.Request) {
	files := chiplib.DiscoverNRFFiles()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(files), "files": files})
}

func (s *Server) handleNRFInspect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Path == "" {
		writeErr(w, http.StatusBadRequest, errors.New("path is required"))
		return
	}
	prof, err := chiplib.LoadNRF(req.Path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "nrf": prof})
}

func (s *Server) handleNRFApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	var req struct {
		Path   string `json:"path"`
		ChipID byte   `json:"chip_id"`
		Port   *int   `json:"port"`
		Card   *int   `json:"card"`
		Save   bool   `json:"save"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Path == "" {
		writeErr(w, http.StatusBadRequest, errors.New("path is required"))
		return
	}
	prof, err := chiplib.LoadNRF(req.Path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	port, card := resolvePortCard(req.Port, req.Card)
	rc := prof.ToReceivingCardConfig(req.ChipID)
	if err := c.SendReceivingCardConfig(r.Context(), 0, port, card, rc, req.Save); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "nrf": prof.Name, "config": rc})
}

func (s *Server) handleGammaLUT(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	var req struct {
		Params mars.GammaCurveParams `json:"params"`
		Port   *int                  `json:"port"`
		Card   *int                  `json:"card"`
		Save   bool                  `json:"save"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	lut, _ := mars.GenerateGammaLUT16(req.Params)
	port, card := resolvePortCard(req.Port, req.Card)
	if err := c.WriteGammaLUT(r.Context(), 0, port, card, lut, req.Save); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bytes": len(lut)})
}

func (s *Server) handleOETable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	var req struct {
		Params mars.OEParams `json:"params"`
		Port   *int          `json:"port"`
		Card   *int          `json:"card"`
		Save   bool          `json:"save"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	raw, pulses := mars.GenerateOETable(req.Params)
	port, card := resolvePortCard(req.Port, req.Card)
	if err := c.WriteOETable(r.Context(), 0, port, card, raw, req.Params.Extended1024, req.Save); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bytes": len(raw), "entries": len(pulses)})
}

func (s *Server) handleSmartSetApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	var req struct {
		Config mars.SmartSettingConfig `json:"config"`
		Port   *int                    `json:"port"`
		Card   *int                    `json:"card"`
		Save   bool                    `json:"save"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	port, card := resolvePortCard(req.Port, req.Card)
	rc, err := c.ApplySmartSetting(r.Context(), 0, port, card, req.Config, req.Save)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": rc})
}

func (s *Server) handleCalibrationMode(w http.ResponseWriter, r *http.Request) {
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		port, card := queryPortCard(r)
		mode, src, err := c.ReadCalibrationState(r.Context(), 0, port, card)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mode": mode.String(), "mode_raw": mode, "source": src})
	case http.MethodPost:
		var req struct {
			Mode string `json:"mode"`
			Port *int   `json:"port"`
			Card *int   `json:"card"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		m, err := mars.ParseCalibrationMode(req.Mode)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		port, card := resolvePortCard(req.Port, req.Card)
		if err := c.SetCalibrationMode(r.Context(), 0, port, card, m); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mode": m.String()})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleCalibrationSeam(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	var req struct {
		Seam       mars.SeamConfig `json:"seam"`
		Port       *int            `json:"port"`
		Card       *int            `json:"card"`
		SaveTarget string          `json:"save_target"` // "" | "spi" | "iic" | "both"
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Seam.CabinetWidth <= 0 {
		req.Seam.CabinetWidth = 64
	}
	if req.Seam.CabinetHeight <= 0 {
		req.Seam.CabinetHeight = 64
	}
	cm := mars.NewUniformCalibrationMap(req.Seam.CabinetWidth, req.Seam.CabinetHeight, mars.CalibSeamOnly)
	mars.ApplySeamCorrection(cm, req.Seam)
	port, card := resolvePortCard(req.Port, req.Card)
	n, err := c.UploadCalibrationMap(r.Context(), 0, port, card, cm, req.SaveTarget, nil)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bytes_written": n})
}

func (s *Server) handleCalibrationFlash(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	var req struct {
		Action string `json:"action"` // reload | erase
		Target string `json:"target"` // spi | iic | seam
		Port   *int   `json:"port"`
		Card   *int   `json:"card"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	port, card := resolvePortCard(req.Port, req.Card)
	var err error
	switch strings.ToLower(req.Action) {
	case "reload":
		err = c.ReloadCalibrationFlash(r.Context(), 0, port, card, strings.EqualFold(req.Target, "iic"))
	case "erase":
		err = c.EraseCalibrationFlash(r.Context(), 0, port, card, req.Target)
	default:
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid action %q (use reload or erase)", req.Action))
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": req.Action, "target": req.Target})
}

func (s *Server) handleColorMatrix(w http.ResponseWriter, r *http.Request) {
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		port, card := queryPortCard(r)
		mat, en, err := c.ReadColorMatrix(r.Context(), 0, port, card)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": en, "matrix": mat})

	case http.MethodPost:
		var req struct {
			SrcGamut   string               `json:"src_gamut"`
			DstGamut   string               `json:"dst_gamut"`
			Saturation float64              `json:"saturation"`
			Kelvin     float64              `json:"kelvin"`
			Matrix     *mars.ColorMatrix3x3 `json:"matrix"`
			Enable     bool                 `json:"enable"`
			Save       bool                 `json:"save"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		var mat mars.ColorMatrix3x3
		if req.Matrix != nil {
			mat = *req.Matrix
		} else {
			src, ok1 := mars.StandardGamuts[strings.ToLower(req.SrcGamut)]
			if !ok1 {
				src = mars.StandardGamuts["srgb"]
			}
			dst, ok2 := mars.StandardGamuts[strings.ToLower(req.DstGamut)]
			if !ok2 {
				dst = mars.StandardGamuts["native"]
			}
			var err error
			mat, err = mars.ComputeGamutMatrix(src, dst)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err)
				return
			}
			mat = mars.ApplySaturationAndTemp(mat, req.Saturation, req.Kelvin)
		}
		if err := c.WriteColorMatrix(r.Context(), 0, mars.BroadcastPortAddr, mars.BroadcastScannerAddr, mat, req.Enable, req.Save); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": req.Enable, "matrix": mat})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleDemura(w http.ResponseWriter, r *http.Request) {
	c, _, ok := s.requireClient(w)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		port, card := queryPortCard(r)
		en, comp, sample, err := c.ReadDemuraStatus(r.Context(), 0, port, card)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": en, "compensation": comp, "sample_r": sample})
	case http.MethodPost:
		var req struct {
			Config mars.DemuraConfig `json:"config"`
			Save   bool              `json:"save"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := c.WriteDemuraCalibration(r.Context(), 0, mars.BroadcastPortAddr, mars.BroadcastScannerAddr, req.Config, nil, req.Save); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": req.Config})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// RFC 6455 WebSocket handler (/ws/events).

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		http.Error(w, "WebSocket upgrade required", http.StatusUpgradeRequired)
		return
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		http.Error(w, "missing Sec-WebSocket-Key", http.StatusBadRequest)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking not supported", http.StatusInternalServerError)
		return
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return
	}

	h := sha1.Sum([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(h[:])
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := rw.WriteString(resp); err != nil {
		_ = conn.Close()
		return
	}
	_ = rw.Flush()

	wc := &wsClient{conn: conn, bw: rw.Writer}
	s.wsMu.Lock()
	s.wsConns[wc] = struct{}{}
	s.wsMu.Unlock()

	// Send immediate hello frame
	hello, _ := json.Marshal(map[string]any{"type": "connected", "service": "novalct-linux", "version": s.version})
	_ = wc.writeText(hello)

	// Drain client frames until disconnect
	go func() {
		defer s.removeWS(wc)
		buf := make([]byte, 512)
		for {
			n, err := conn.Read(buf)
			if err != nil || n == 0 {
				return
			}
			op := buf[0] & 0x0F
			// Handle client Close (0x8) and Ping (0x9) frames
			if op == 0x08 {
				return
			}
			if op == 0x09 {
				_ = wc.writePong()
			}
		}
	}()
}

func (s *Server) removeWS(c *wsClient) {
	s.wsMu.Lock()
	delete(s.wsConns, c)
	s.wsMu.Unlock()
	_ = c.conn.Close()
}

func (c *wsClient) writePong() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, err := c.bw.Write([]byte{0x8A, 0x00}); err != nil {
		return err
	}
	return c.bw.Flush()
}

func (c *wsClient) writeText(payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	var hdr [10]byte
	hdr[0] = 0x81 // FIN + text frame
	hlen := 2
	n := len(payload)
	switch {
	case n < 126:
		hdr[1] = byte(n)
	case n <= 65535:
		hdr[1] = 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		hlen = 4
	default:
		hdr[1] = 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		hlen = 10
	}
	if _, err := c.bw.Write(hdr[:hlen]); err != nil {
		return err
	}
	if _, err := c.bw.Write(payload); err != nil {
		return err
	}
	return c.bw.Flush()
}
