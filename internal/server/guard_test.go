package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

var okHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })

func guardStatus(t *testing.T, req *http.Request) int {
	t.Helper()
	rr := httptest.NewRecorder()
	guard(okHandler).ServeHTTP(rr, req)
	return rr.Code
}

// A web page can make its own domain point to 127.0.0.1 (DNS rebinding) and then
// talk to JamCapture as a same-origin page: only local names and IP addresses pass.
func TestGuardRejectsForeignHostNames(t *testing.T) {
	old := hostname
	hostname = func() (string, error) { return "Studio", nil }
	defer func() { hostname = old }()
	tests := []struct {
		host string
		want int
	}{
		{"localhost:8080", http.StatusOK},
		{"LocalHost:8080", http.StatusOK},
		{"127.0.0.1:8080", http.StatusOK},
		{"[::1]:8080", http.StatusOK},
		{"192.168.1.14:8080", http.StatusOK},
		{"studio:8080", http.StatusOK},
		{"studio.local:8080", http.StatusOK},
		{"studio.lan:8080", http.StatusOK},
		{"studio.fritz.box:8080", http.StatusOK},
		{"evil.local:8080", http.StatusForbidden},
		{"studioevil.example.com:8080", http.StatusForbidden},
		{"evil.example.com:8080", http.StatusForbidden},
		{"evil.example.com", http.StatusForbidden},
		{"localhost.evil.example.com:8080", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.host, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/status", nil)
			req.Host = tt.host
			if got := guardStatus(t, req); got != tt.want {
				t.Errorf("Host %q: status %d, want %d", tt.host, got, tt.want)
			}
		})
	}
}

// A page on another site must not drive JamCapture through the user's browser
// (CSRF), but following a link to JamCapture and the curl examples still work.
func TestGuardRejectsCrossSiteRequests(t *testing.T) {
	tests := []struct {
		name    string
		method  string
		headers map[string]string
		want    int
	}{
		{"own page posts", http.MethodPost, map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://localhost:8080"}, http.StatusOK},
		{"address typed in the browser", http.MethodGet, map[string]string{"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate"}, http.StatusOK},
		{"link from another site", http.MethodGet, map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate"}, http.StatusOK},
		{"other site posts", http.MethodPost, map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "http://evil.example.com"}, http.StatusForbidden},
		{"other site fetches", http.MethodGet, map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors"}, http.StatusForbidden},
		{"sibling site posts", http.MethodPost, map[string]string{"Sec-Fetch-Site": "same-site"}, http.StatusForbidden},
		{"form posted from another site", http.MethodPost, map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate"}, http.StatusForbidden},
		{"old browser, foreign origin", http.MethodPost, map[string]string{"Origin": "http://evil.example.com"}, http.StatusForbidden},
		{"old browser, null origin", http.MethodPost, map[string]string{"Origin": "null"}, http.StatusForbidden},
		{"old browser, own origin", http.MethodPost, map[string]string{"Origin": "http://localhost:8080"}, http.StatusOK},
		{"old browser, foreign referer", http.MethodPost, map[string]string{"Referer": "http://evil.example.com/page"}, http.StatusForbidden},
		{"old browser, own referer", http.MethodPost, map[string]string{"Referer": "http://localhost:8080/"}, http.StatusOK},
		{"curl", http.MethodPost, nil, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/stop", nil)
			req.Host = "localhost:8080"
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			if got := guardStatus(t, req); got != tt.want {
				t.Errorf("status %d, want %d", got, tt.want)
			}
		})
	}
}

func TestListenAddressIsLocalUnlessLAN(t *testing.T) {
	s := &Server{port: "8080"}
	if got := s.listenAddr(); got != "127.0.0.1:8080" {
		t.Errorf("default listen address = %q, want 127.0.0.1:8080", got)
	}
	s.ApplyLANFlag(true, true)
	if got := s.listenAddr(); got != ":8080" {
		t.Errorf("LAN listen address = %q, want :8080", got)
	}
}

// The handler the server really serves must be the guarded one.
func TestServedHandlerIsGuarded(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/status", nil)
	req.Host = "evil.example.com"
	rr := httptest.NewRecorder()
	s.handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Errorf("status %d, want %d", rr.Code, http.StatusForbidden)
	}
}

// The command line wins over the configuration, both ways.
func TestLANFlagOverridesConfig(t *testing.T) {
	s := &Server{port: "8080", lan: true}
	s.ApplyLANFlag(false, true)
	if got := s.listenAddr(); got != "127.0.0.1:8080" {
		t.Errorf("--lan=false over lan: true listens on %q, want 127.0.0.1:8080", got)
	}
	s = &Server{port: "8080", lan: true}
	s.ApplyLANFlag(false, false)
	if got := s.listenAddr(); got != ":8080" {
		t.Errorf("no --lan flag over lan: true listens on %q, want :8080", got)
	}
}
