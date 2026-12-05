package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/novalct-linux/novalct/pkg/mars"
	"github.com/novalct-linux/novalct/pkg/transport"
)

func TestRESTAndWebSocketAPI(t *testing.T) {
	sim := mars.NewMSD300Simulator()
	client := mars.NewClient(sim, mars.WithTimeout(500*time.Millisecond), mars.WithRetries(1))
	defer client.Close()

	srv := NewServer("127.0.0.1:0", "0.2.0-test", func() (*mars.Client, transport.Endpoint) {
		return client, transport.DemoEndpoint()
	})
	addr, err := srv.Start()
	if err != nil {
		t.Fatalf("Start server: %v", err)
	}
	defer srv.Stop(context.Background())

	base := "http://" + addr

	mustGET := func(path string) *http.Response {
		t.Helper()
		resp, err := http.Get(base + path)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s failed: err=%v resp=%v", path, err, resp)
		}
		return resp
	}
	mustPOST := func(path, body string) {
		t.Helper()
		resp, err := http.Post(base+path, "application/json", bytes.NewReader([]byte(body)))
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("POST %s failed: err=%v resp=%v", path, err, resp)
		}
		resp.Body.Close()
	}

	resp := mustGET("/api/v1/health")
	var h map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&h)
	resp.Body.Close()
	if h["connected"] != true {
		t.Fatalf("expected connected=true, got %+v", h)
	}

	resp = mustGET("/api/v1/screen/topology")
	var topoResp struct {
		OK       bool                `json:"ok"`
		Topology mars.ScreenTopology `json:"topology"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&topoResp)
	resp.Body.Close()
	if !topoResp.OK || len(topoResp.Topology.Cabinets) != 4 {
		t.Fatalf("unexpected topology response: %+v", topoResp)
	}

	mustPOST("/api/v1/sender/edid", `{"width":1280,"height":720,"refresh_hz":60,"monitor_name":"API WALL","save":true}`)
	resp = mustGET("/api/v1/sender/edid")
	var edResp struct {
		OK   bool          `json:"ok"`
		EDID mars.EDIDInfo `json:"edid"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&edResp)
	resp.Body.Close()
	if !edResp.OK || edResp.EDID.PreferredWidth != 1280 || edResp.EDID.PreferredHeight != 720 {
		t.Fatalf("EDID GET mismatch: %+v", edResp)
	}

	mustGET("/api/v1/rcfgx/readback?port=0&card=0").Body.Close()
	mustGET("/api/v1/funccard/status").Body.Close()
	mustPOST("/api/v1/funccard/relays", `{"channel":5,"on":true}`)
	mustGET("/api/v1/brightness/schedule").Body.Close()
	mustPOST("/api/v1/diagnostics/ber", `{"action":"enable"}`)
	mustGET("/api/v1/diagnostics/cards").Body.Close()
	mustGET("/api/v1/chiplib?q=2153").Body.Close()
	mustPOST("/api/v1/gamma/lut", `{"params":{"gamma":2.6,"low_gray_offset":4},"save":true}`)
	mustPOST("/api/v1/oe/table", `{"params":{"gray_depth":14,"scan_ratio":16,"ref_num_per_vs":64},"save":false}`)
	mustPOST("/api/v1/smartset/apply", `{"config":{"module_width":64,"module_height":64,"cabinet_cols":4,"cabinet_rows":4,"module_groups":2,"scan_ratio":16,"rgb_order":"RGB"},"save":true}`)
	mustPOST("/api/v1/calibration/seam", `{"seam":{"cabinet_width":16,"cabinet_height":16,"module_width":8,"module_height":8,"top_gain":1.08,"edge_width_px":1},"save_target":"spi"}`)
	mustPOST("/api/v1/color/matrix", `{"src_gamut":"srgb","dst_gamut":"native","saturation":1.05,"kelvin":6500,"enable":true,"save":true}`)
	mustPOST("/api/v1/demura", `{"config":{"enabled":true,"low_gray_boost":1.10,"low_gray_compensation":4},"save":true}`)

	// WebSocket upgrade and hello frame check
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

	req := "GET /ws/events HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n" +
		"Sec-WebSocket-Version: 13\r\n\r\n"
	_, _ = conn.Write([]byte(req))

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		t.Fatalf("expected 101 Switching Protocols, got %q err=%v", statusLine, err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil || line == "\r\n" {
			break
		}
	}
	// Read hello WebSocket text frame
	b0, err := br.ReadByte()
	if err != nil || b0 != 0x81 {
		t.Fatalf("expected WS FIN+text frame 0x81, got 0x%02X err=%v", b0, err)
	}
	b1, _ := br.ReadByte()
	payload := make([]byte, int(b1&0x7F))
	_, _ = br.Read(payload)
	if !strings.Contains(string(payload), "novalct-linux") {
		t.Fatalf("unexpected WS hello payload: %s", string(payload))
	}
}
