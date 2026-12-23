// Command super-animal-royaled answers the title-specific HTTP endpoints that
// Super Animal Royale's Switch build (0100DB3011E8C000) calls outside of
// PlayFab (d36d.playfabapi.com, served by platforms/switch/games/playfab) and
// Photon PUN v2 (cross-platform party lobbies).
//
// Verified endpoints served on SAR_HTTP_ADDR (default :23620):
//   - GET  /Production/                         (dxeotgbrpj.execute-api.us-east-1.amazonaws.com — stage-1 matchmaker gate check)
//   - POST /matchmake                           (stage-2 matchmaker allocation returning Lidgren serverIP/serverPort)
//   - POST /duf16bi3p3y3ymsr                    (8p56dvts8k.execute-api.us-east-2.amazonaws.com — Modus Switch entitlement redemption)
//   - POST /acceptEula                          (us-central1-sar-drops.cloudfunctions.net — EULA acceptance)
//   - POST /game-super-animal-royale/events     (by697wi0bc.execute-api.us-west-2.amazonaws.com — launch telemetry)
//   - GET  /api/v6/invite/animalroyale          (discordapp.com — menu presence count widget)
//   - POST /Client/GetTime                      (PlayFab UTC server time helper)
//   - POST /Client/WriteTitleEvent              (PlayFab title event helper)
//
// See docs/protocol.md for the verified wire contracts and remaining
// playfabd / dedicated Lidgren game server requirements.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const maxBody = 64 << 10

type gameServerEndpoint struct {
	IP   string
	Port int
}

type config struct {
	httpAddr          string
	healthAddr        string
	titleID           string
	matchmakerURL     string
	defaultServer     *gameServerEndpoint
	regionServers     map[string]gameServerEndpoint
	allowedVersionKey map[string]struct{}
	allowedVersion    map[string]struct{}
	presenceCount     int
}

func configFromEnv() config {
	cfg := config{
		httpAddr:          envOr("SAR_HTTP_ADDR", ":23620"),
		healthAddr:        envOr("SAR_HEALTH_ADDR", ":23621"),
		titleID:           os.Getenv("PLAYFAB_TITLE_ID"),
		matchmakerURL:     strings.TrimSpace(os.Getenv("SAR_MATCHMAKER_URL")),
		regionServers:     parseRegionServers(os.Getenv("SAR_GAME_SERVERS")),
		allowedVersionKey: parseCSVSet(os.Getenv("SAR_CLIENT_VERSION_KEY")),
		allowedVersion:    parseCSVSet(os.Getenv("SAR_CLIENT_VERSION")),
	}
	if ip := strings.TrimSpace(os.Getenv("SAR_GAME_SERVER_IP")); ip != "" {
		if port, err := strconv.Atoi(strings.TrimSpace(os.Getenv("SAR_GAME_SERVER_PORT"))); err == nil && port > 0 && port <= 65535 {
			cfg.defaultServer = &gameServerEndpoint{IP: ip, Port: port}
		}
	}
	if raw := strings.TrimSpace(os.Getenv("SAR_PRESENCE_COUNT")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			cfg.presenceCount = n
		}
	}
	return cfg
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parseCSVSet(raw string) map[string]struct{} {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	out := make(map[string]struct{})
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out[part] = struct{}{}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parseRegionServers(raw string) map[string]gameServerEndpoint {
	out := make(map[string]gameServerEndpoint)
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		region, addr, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		region = strings.ToUpper(strings.TrimSpace(region))
		host, portStr, err := net.SplitHostPort(strings.TrimSpace(addr))
		if err != nil || region == "" || host == "" {
			continue
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 || port > 65535 {
			continue
		}
		out[region] = gameServerEndpoint{IP: host, Port: port}
	}
	return out
}

func (c config) hasGameServer() bool {
	return c.defaultServer != nil || len(c.regionServers) > 0
}

func (c config) serverForRegion(region string) (gameServerEndpoint, bool) {
	if ep, ok := c.regionServers[strings.ToUpper(strings.TrimSpace(region))]; ok {
		return ep, true
	}
	if c.defaultServer != nil {
		return *c.defaultServer, true
	}
	return gameServerEndpoint{}, false
}

type server struct {
	cfg config
	now func() time.Time
}

func newServer(cfg config) *server {
	return &server{
		cfg: cfg,
		now: time.Now,
	}
}

func (s *server) healthHandler() http.Handler {
	h := http.NewServeMux()
	h.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok\n"))
	})
	return h
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/Production/", s.handleMatchmakerGate)
	mux.HandleFunc("/Production", s.handleMatchmakerGate)
	mux.HandleFunc("/matchmake", s.handleMatchmake)
	mux.HandleFunc("/duf16bi3p3y3ymsr", s.handleRedeemEntitlements)
	mux.HandleFunc("/acceptEula", s.handleAcceptEula)
	mux.HandleFunc("/game-super-animal-royale/events", s.handleTelemetryEvent)
	mux.HandleFunc("/api/v6/invite/animalroyale", s.handleDiscordInvite)
	mux.HandleFunc("/Client/GetTime", s.handlePlayFabGetTime)
	mux.HandleFunc("/Client/WriteTitleEvent", s.handlePlayFabWriteTitleEvent)
	mux.HandleFunc("/", s.handleNotFound)
	return mux
}

func main() {
	cfg := configFromEnv()
	s := newServer(cfg)

	healthSrv := &http.Server{
		Addr:              cfg.healthAddr,
		Handler:           s.healthHandler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	go func() {
		log.Printf("[super-animal-royale] health on %s", cfg.healthAddr)
		log.Fatal(healthSrv.ListenAndServe())
	}()

	apiSrv := &http.Server{
		Addr:              cfg.httpAddr,
		Handler:           s.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("[super-animal-royale] serving HTTP on %s (title=%q matchmaker_active=%t)", cfg.httpAddr, cfg.titleID, cfg.hasGameServer() || cfg.matchmakerURL != "")
	log.Fatal(apiSrv.ListenAndServe())
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		code = http.StatusInternalServerError
		body = []byte(`{"error":"internal encoding error"}`)
	}
	body = append(body, '\n')
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(code)
	_, _ = w.Write(body)
}

func decodeJSONObject(w http.ResponseWriter, r *http.Request, dst any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "request body too large"})
		} else {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "failed to read request body"})
		}
		return false
	}
	body = bytes.TrimSpace(body)
	if len(body) == 0 || body[0] != '{' || json.Unmarshal(body, dst) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "expected a JSON object"})
		return false
	}
	return true
}

func requireMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method == method {
		return true
	}
	w.Header().Set("Allow", method)
	writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	return false
}

// handleMatchmakerGate implements Stage 1 of SAR's matchmaker flow:
//
//	GET /Production/?client_version_key=<ver>&region=<region>
//
// The client parses "address" as the Stage 2 POST URL; when "address" is absent
// it reads "message" (or falls back to "Servers are not active").
func (s *server) handleMatchmakerGate(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	versionKey := strings.TrimSpace(r.URL.Query().Get("client_version_key"))
	region := strings.TrimSpace(r.URL.Query().Get("region"))
	log.Printf("[super-animal-royale] GET %s region=%q", r.URL.Path, region)

	if len(s.cfg.allowedVersionKey) > 0 {
		if _, ok := s.cfg.allowedVersionKey[versionKey]; !ok {
			writeJSON(w, http.StatusOK, map[string]string{
				"message": "game client is out of date",
			})
			return
		}
	}

	if s.cfg.matchmakerURL != "" {
		writeJSON(w, http.StatusOK, map[string]string{
			"address": s.cfg.matchmakerURL,
		})
		return
	}

	if !s.cfg.hasGameServer() {
		writeJSON(w, http.StatusOK, map[string]string{
			"message": "Servers are not active",
		})
		return
	}

	scheme := "https"
	if proto := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))); proto == "http" || proto == "https" {
		scheme = proto
	}
	host := r.Host
	if host == "" {
		host = "dxeotgbrpj.execute-api.us-east-1.amazonaws.com"
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"address": scheme + "://" + host + "/matchmake",
	})
}

type matchmakeRequest struct {
	Ticket   string   `json:"ticket"`
	GameMode string   `json:"game_mode"`
	Region   string   `json:"region"`
	Platform *int     `json:"platform"`
	ServerID string   `json:"server_id"`
	Version  string   `json:"version"`
	Private  bool     `json:"private"`
	Players  []string `json:"players"`
}

// handleMatchmake implements Stage 2 of SAR's matchmaker flow:
//
//	POST /matchmake
//
// Returns either {"success":true,"serverIP":"...","serverPort":...} or
// {"success":false,"failCode":...,"failMsg":"..."} using the exact failure
// substrings matched by the client UI.
func (s *server) handleMatchmake(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req matchmakeRequest
	if !decodeJSONObject(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.GameMode) == "" || strings.TrimSpace(req.Region) == "" || strings.TrimSpace(req.Version) == "" || len(req.Players) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success":  false,
			"failCode": http.StatusBadRequest,
			"failMsg":  "Invalid matchmaking request.",
		})
		return
	}

	log.Printf("[super-animal-royale] POST /matchmake mode=%q region=%q players=%d private=%t", req.GameMode, req.Region, len(req.Players), req.Private)

	if len(s.cfg.allowedVersion) > 0 {
		if _, ok := s.cfg.allowedVersion[strings.TrimSpace(req.Version)]; !ok {
			writeJSON(w, http.StatusOK, map[string]any{
				"success":  false,
				"failCode": http.StatusUpgradeRequired,
				"failMsg":  "game client is out of date",
			})
			return
		}
	}

	if req.Private || strings.TrimSpace(req.ServerID) != "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"success":  false,
			"failCode": http.StatusNotFound,
			"failMsg":  "Couldn't find custom match id",
		})
		return
	}

	ep, ok := s.cfg.serverForRegion(req.Region)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"success":  false,
			"failCode": http.StatusServiceUnavailable,
			"failMsg":  "beavers are updating the game",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"serverIP":   ep.IP,
		"serverPort": ep.Port,
	})
}

type redeemEntitlementsRequest struct {
	ClientClaims  []string `json:"clientClaims"`
	EntityToken   string   `json:"entityToken"`
	PlatformToken string   `json:"platformToken"`
}

type redeemEntitlementsResponse struct {
	Granted       []string `json:"granted"`
	Revoked       []string `json:"revoked"`
	PlatformError string   `json:"platformError"`
}

// handleRedeemEntitlements answers Modus.EntitlementManager's Switch eShop
// entitlement redemption POST to:
//
//	POST /duf16bi3p3y3ymsr?client=<client_version_key>
func (s *server) handleRedeemEntitlements(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req redeemEntitlementsRequest
	if !decodeJSONObject(w, r, &req) {
		return
	}
	log.Printf("[super-animal-royale] POST /duf16bi3p3y3ymsr claims=%d", len(req.ClientClaims))
	writeJSON(w, http.StatusOK, redeemEntitlementsResponse{
		Granted:       []string{},
		Revoked:       []string{},
		PlatformError: "",
	})
}

type acceptEulaRequest struct {
	PlayFab string `json:"playfab"`
	Email   string `json:"email"`
}

// handleAcceptEula answers Modus.Eula.Eula_Window's POST to /acceptEula.
func (s *server) handleAcceptEula(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req acceptEulaRequest
	if !decodeJSONObject(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.PlayFab) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "playfab is required"})
		return
	}
	log.Printf("[super-animal-royale] POST /acceptEula -> 200")
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type telemetryEventRequest struct {
	UserID      string         `json:"user_id"`
	Type        string         `json:"type"`
	Identifiers map[string]any `json:"identifiers"`
}

// handleTelemetryEvent answers the launch telemetry POST to
// /game-super-animal-royale/events without storing or logging PII/tokens.
func (s *server) handleTelemetryEvent(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req telemetryEventRequest
	if !decodeJSONObject(w, r, &req) {
		return
	}
	log.Printf("[super-animal-royale] POST /game-super-animal-royale/events type=%q", req.Type)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleDiscordInvite answers the main menu presence widget GET to
// /api/v6/invite/animalroyale?with_counts=true.
func (s *server) handleDiscordInvite(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{
		"approximate_presence_count": s.cfg.presenceCount,
	})
}

// handlePlayFabGetTime answers /Client/GetTime in the PlayFab SDK envelope.
func (s *server) handlePlayFabGetTime(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code":   http.StatusOK,
		"status": "OK",
		"data": map[string]string{
			"Time": s.now().UTC().Format("2006-01-02T15:04:05.000Z"),
		},
	})
}

// handlePlayFabWriteTitleEvent answers /Client/WriteTitleEvent in the PlayFab
// SDK envelope so title events do not fail if routed directly to this service.
func (s *server) handlePlayFabWriteTitleEvent(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req map[string]any
	if !decodeJSONObject(w, r, &req) {
		return
	}
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	writeJSON(w, http.StatusOK, map[string]any{
		"code":   http.StatusOK,
		"status": "OK",
		"data": map[string]string{
			"EventId": hex.EncodeToString(buf[:]),
		},
	})
}

func (s *server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	log.Printf("[super-animal-royale] %s %s -> 404", r.Method, r.URL.Path)
	writeJSON(w, http.StatusNotFound, map[string]any{
		"code":   http.StatusNotFound,
		"status": "NotFound",
		"error":  "route not found",
		"data":   nil,
	})
}
