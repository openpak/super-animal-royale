package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("SAR_HTTP_ADDR", ":9999")
	t.Setenv("SAR_HEALTH_ADDR", ":9998")
	t.Setenv("PLAYFAB_TITLE_ID", "D36D")
	t.Setenv("SAR_GAME_SERVER_IP", "198.51.100.10")
	t.Setenv("SAR_GAME_SERVER_PORT", "23622")
	t.Setenv("SAR_GAME_SERVERS", "na=198.51.100.20:23623, EU=198.51.100.21:23624, bad=notaport")
	t.Setenv("SAR_MATCHMAKER_URL", "https://mm.example.test/matchmake")
	t.Setenv("SAR_CLIENT_VERSION_KEY", "1.9.2_cvdferdwhluiu32o5")
	t.Setenv("SAR_CLIENT_VERSION", "cvdferdwhluiu32o5")
	t.Setenv("SAR_PRESENCE_COUNT", "42")

	cfg := configFromEnv()
	if cfg.httpAddr != ":9999" || cfg.healthAddr != ":9998" || cfg.titleID != "D36D" {
		t.Fatalf("unexpected basic config: %+v", cfg)
	}
	if cfg.defaultServer == nil || cfg.defaultServer.IP != "198.51.100.10" || cfg.defaultServer.Port != 23622 {
		t.Fatalf("unexpected defaultServer: %+v", cfg.defaultServer)
	}
	if ep, ok := cfg.serverForRegion("na"); !ok || ep.IP != "198.51.100.20" || ep.Port != 23623 {
		t.Fatalf("expected NA region server, got %+v ok=%t", ep, ok)
	}
	if ep, ok := cfg.serverForRegion("AS"); !ok || ep.IP != "198.51.100.10" || ep.Port != 23622 {
		t.Fatalf("expected fallback default server for AS, got %+v ok=%t", ep, ok)
	}
	if cfg.matchmakerURL != "https://mm.example.test/matchmake" || cfg.presenceCount != 42 {
		t.Fatalf("unexpected matchmakerURL/presenceCount: %+v", cfg)
	}
}

func TestConfigDefaults(t *testing.T) {
	for _, k := range []string{
		"SAR_HTTP_ADDR", "SAR_HEALTH_ADDR", "PLAYFAB_TITLE_ID",
		"SAR_GAME_SERVER_IP", "SAR_GAME_SERVER_PORT", "SAR_GAME_SERVERS",
		"SAR_MATCHMAKER_URL", "SAR_CLIENT_VERSION_KEY", "SAR_CLIENT_VERSION",
		"SAR_PRESENCE_COUNT",
	} {
		t.Setenv(k, "")
	}
	cfg := configFromEnv()
	if cfg.httpAddr != ":23620" || cfg.healthAddr != ":23621" || cfg.titleID != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.hasGameServer() {
		t.Fatalf("expected no game server by default")
	}
}

func TestMatchmakerGateCheck(t *testing.T) {
	t.Run("inactive when no server configured", func(t *testing.T) {
		s := newServer(config{})
		req := httptest.NewRequest(http.MethodGet, "/Production/?client_version_key=1.9.2_cvdferdwhluiu32o5&region=NA", nil)
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("status=%d want 200", w.Code)
		}
		var body map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		if body["message"] != "Servers are not active" || body["address"] != "" {
			t.Fatalf("unexpected body: %+v", body)
		}
	})

	t.Run("active derives stage2 address from Host", func(t *testing.T) {
		s := newServer(config{
			defaultServer: &gameServerEndpoint{IP: "198.51.100.10", Port: 23622},
		})
		req := httptest.NewRequest(http.MethodGet, "https://dxeotgbrpj.execute-api.us-east-1.amazonaws.com/Production/?client_version_key=1.9.2_cvdferdwhluiu32o5&region=NA", nil)
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("status=%d want 200", w.Code)
		}
		var body map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		want := "https://dxeotgbrpj.execute-api.us-east-1.amazonaws.com/matchmake"
		if body["address"] != want {
			t.Fatalf("address=%q want %q", body["address"], want)
		}
	})

	t.Run("explicit matchmaker URL and version gate", func(t *testing.T) {
		s := newServer(config{
			matchmakerURL:     "https://mm.openpak.test/matchmake",
			allowedVersionKey: parseCSVSet("1.9.2_cvdferdwhluiu32o5"),
		})

		badReq := httptest.NewRequest(http.MethodGet, "/Production/?client_version_key=1.0.0_old&region=NA", nil)
		wBad := httptest.NewRecorder()
		s.handler().ServeHTTP(wBad, badReq)
		var badBody map[string]string
		_ = json.Unmarshal(wBad.Body.Bytes(), &badBody)
		if !strings.Contains(badBody["message"], "game client is out of date") {
			t.Fatalf("expected out-of-date message, got %+v", badBody)
		}

		okReq := httptest.NewRequest(http.MethodGet, "/Production/?client_version_key=1.9.2_cvdferdwhluiu32o5&region=NA", nil)
		wOk := httptest.NewRecorder()
		s.handler().ServeHTTP(wOk, okReq)
		var okBody map[string]string
		_ = json.Unmarshal(wOk.Body.Bytes(), &okBody)
		if okBody["address"] != "https://mm.openpak.test/matchmake" {
			t.Fatalf("unexpected address: %+v", okBody)
		}
	})

	t.Run("rejects POST", func(t *testing.T) {
		s := newServer(config{})
		req := httptest.NewRequest(http.MethodPost, "/Production/", nil)
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, req)
		if w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status=%d want 405", w.Code)
		}
	})
}

func TestMatchmakeAllocation(t *testing.T) {
	validPayload := `{"ticket":"sess-1","game_mode":"solo","region":"EU","platform":3,"version":"cvdferdwhluiu32o5","players":["ABCD1234"]}`

	t.Run("allocates configured region server", func(t *testing.T) {
		s := newServer(config{
			defaultServer:  &gameServerEndpoint{IP: "198.51.100.10", Port: 23622},
			regionServers:  map[string]gameServerEndpoint{"EU": {IP: "198.51.100.55", Port: 23625}},
			allowedVersion: parseCSVSet("cvdferdwhluiu32o5"),
		})
		req := httptest.NewRequest(http.MethodPost, "/matchmake", strings.NewReader(validPayload))
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("status=%d want 200", w.Code)
		}
		var body struct {
			Success    bool   `json:"success"`
			ServerIP   string `json:"serverIP"`
			ServerPort int    `json:"serverPort"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		if !body.Success || body.ServerIP != "198.51.100.55" || body.ServerPort != 23625 {
			t.Fatalf("unexpected response: %+v", body)
		}
	})

	t.Run("unconfigured returns maintenance message", func(t *testing.T) {
		s := newServer(config{})
		req := httptest.NewRequest(http.MethodPost, "/matchmake", strings.NewReader(validPayload))
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("status=%d want 200", w.Code)
		}
		var body struct {
			Success  bool   `json:"success"`
			FailCode int    `json:"failCode"`
			FailMsg  string `json:"failMsg"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if body.Success || body.FailCode != http.StatusServiceUnavailable || !strings.Contains(body.FailMsg, "beavers are updating the game") {
			t.Fatalf("unexpected response: %+v", body)
		}
	})

	t.Run("private match reports not found", func(t *testing.T) {
		s := newServer(config{defaultServer: &gameServerEndpoint{IP: "198.51.100.10", Port: 23622}})
		payload := `{"ticket":"sess-1","game_mode":"solo","region":"NA","version":"cvdferdwhluiu32o5","server_id":"PRIV1","private":true,"players":["ABCD1234"]}`
		req := httptest.NewRequest(http.MethodPost, "/matchmake", strings.NewReader(payload))
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, req)

		var body struct {
			Success bool   `json:"success"`
			FailMsg string `json:"failMsg"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if body.Success || !strings.Contains(body.FailMsg, "Couldn't find custom match id") {
			t.Fatalf("unexpected response: %+v", body)
		}
	})

	t.Run("version mismatch reports out of date", func(t *testing.T) {
		s := newServer(config{
			defaultServer:  &gameServerEndpoint{IP: "198.51.100.10", Port: 23622},
			allowedVersion: parseCSVSet("cvdferdwhluiu32o5"),
		})
		payload := `{"ticket":"sess-1","game_mode":"solo","region":"NA","version":"oldver","players":["ABCD1234"]}`
		req := httptest.NewRequest(http.MethodPost, "/matchmake", strings.NewReader(payload))
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, req)

		var body struct {
			Success bool   `json:"success"`
			FailMsg string `json:"failMsg"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if body.Success || !strings.Contains(body.FailMsg, "game client is out of date") {
			t.Fatalf("unexpected response: %+v", body)
		}
	})

	t.Run("invalid request returns 400", func(t *testing.T) {
		s := newServer(config{})
		req := httptest.NewRequest(http.MethodPost, "/matchmake", strings.NewReader(`{"game_mode":"solo"}`))
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status=%d want 400", w.Code)
		}
	})

	t.Run("oversized body returns 413", func(t *testing.T) {
		s := newServer(config{})
		big := bytes.Repeat([]byte("a"), maxBody+10)
		req := httptest.NewRequest(http.MethodPost, "/matchmake", bytes.NewReader(big))
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, req)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status=%d want 413", w.Code)
		}
	})
}

func TestRedeemEntitlements(t *testing.T) {
	s := newServer(config{})
	payload := `{"clientClaims":["starterPackToken"],"entityToken":"et-1","platformToken":"nsa-jwt"}`
	req := httptest.NewRequest(http.MethodPost, "/duf16bi3p3y3ymsr?client=1.9.2_cvdferdwhluiu32o5", strings.NewReader(payload))
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status=%d want 200", w.Code)
	}
	var body redeemEntitlementsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if body.Granted == nil || len(body.Granted) != 0 || body.Revoked == nil || len(body.Revoked) != 0 || body.PlatformError != "" {
		t.Fatalf("unexpected redeem response: %+v", body)
	}
}

func TestAcceptEula(t *testing.T) {
	s := newServer(config{})

	okReq := httptest.NewRequest(http.MethodPost, "/acceptEula", strings.NewReader(`{"playfab":"ABCD1234" , "email":"ABCD1234"}`))
	wOk := httptest.NewRecorder()
	s.handler().ServeHTTP(wOk, okReq)
	if wOk.Code != http.StatusOK {
		t.Fatalf("status=%d want 200", wOk.Code)
	}

	badReq := httptest.NewRequest(http.MethodPost, "/acceptEula", strings.NewReader(`{"email":"only@example.com"}`))
	wBad := httptest.NewRecorder()
	s.handler().ServeHTTP(wBad, badReq)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("status=%d want 400", wBad.Code)
	}
}

func TestTelemetryEvent(t *testing.T) {
	s := newServer(config{})
	payload := `{"user_id":"ABCD1234","type":"game_launch","identifiers":{"resolution":"1280x720","language":"English","os":"Switch"}}`
	req := httptest.NewRequest(http.MethodPost, "/game-super-animal-royale/events", strings.NewReader(payload))
	req.Header.Set("X-Api-Version", "1.1.0")
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d want 200", w.Code)
	}
}

func TestDiscordInvite(t *testing.T) {
	s := newServer(config{presenceCount: 17})
	req := httptest.NewRequest(http.MethodGet, "/api/v6/invite/animalroyale?with_counts=true", nil)
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d want 200", w.Code)
	}
	var body struct {
		Count int `json:"approximate_presence_count"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if body.Count != 17 {
		t.Fatalf("count=%d want 17", body.Count)
	}
}

func TestPlayFabHelpersAndHealth(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 123000000, time.UTC)
	s := newServer(config{titleID: "D36D"})
	s.now = func() time.Time { return fixed }

	wTime := httptest.NewRecorder()
	s.handler().ServeHTTP(wTime, httptest.NewRequest(http.MethodPost, "/Client/GetTime", strings.NewReader(`{}`)))
	if wTime.Code != http.StatusOK {
		t.Fatalf("GetTime status=%d want 200", wTime.Code)
	}
	var timeEnv struct {
		Code   int    `json:"code"`
		Status string `json:"status"`
		Data   struct {
			Time string `json:"Time"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wTime.Body.Bytes(), &timeEnv); err != nil {
		t.Fatalf("GetTime invalid json: %v", err)
	}
	if timeEnv.Code != 200 || timeEnv.Status != "OK" || timeEnv.Data.Time != "2026-12-23T10:00:00.123Z" {
		t.Fatalf("unexpected GetTime response: %+v", timeEnv)
	}

	wEvt := httptest.NewRecorder()
	s.handler().ServeHTTP(wEvt, httptest.NewRequest(http.MethodPost, "/Client/WriteTitleEvent", strings.NewReader(`{"EventName":"test_event"}`)))
	if wEvt.Code != http.StatusOK {
		t.Fatalf("WriteTitleEvent status=%d want 200", wEvt.Code)
	}
	var evtEnv struct {
		Code int `json:"code"`
		Data struct {
			EventId string `json:"EventId"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wEvt.Body.Bytes(), &evtEnv); err != nil || evtEnv.Code != 200 || len(evtEnv.Data.EventId) != 32 {
		t.Fatalf("unexpected WriteTitleEvent response: %+v err=%v", evtEnv, err)
	}

	wHealth := httptest.NewRecorder()
	s.healthHandler().ServeHTTP(wHealth, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if wHealth.Code != http.StatusOK || wHealth.Body.String() != "ok\n" {
		t.Fatalf("unexpected healthz: code=%d body=%q", wHealth.Code, wHealth.Body.String())
	}
}
