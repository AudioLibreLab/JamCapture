package server

import (
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// guard protects the web UI and API from other web sites, in front of every
// route. JamCapture has no password: it is meant for one user on a private
// network, so the threats are web pages open in that user's browser.
//   - DNS rebinding: a site points its own name to this machine and then talks
//     to JamCapture as a same-origin page. Only local names and IP addresses
//     are accepted in the Host header.
//   - Cross-site requests (CSRF): a page on another site makes the browser
//     send commands to JamCapture. Browsers say where a request comes from
//     (Sec-Fetch-Site, or Origin in older ones); only following a link to
//     JamCapture is allowed from elsewhere.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localHost(r.Host) {
			slog.Warn("Refused request with a foreign host name", "host", r.Host, "path", r.URL.Path)
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if crossSite(r) {
			slog.Warn("Refused cross-site request", "path", r.URL.Path,
				"sec_fetch_site", r.Header.Get("Sec-Fetch-Site"), "origin", r.Header.Get("Origin"))
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// localHost reports whether a Host header names this machine in a way a
// foreign site cannot control: an IP address, localhost or the machine's name.
func localHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if host == "" {
		return false
	}
	if net.ParseIP(host) != nil || host == "localhost" {
		return true
	}
	// The machine's name, alone or with any domain (studio.local, studio.lan,
	// studio.fritz.box...): a foreign site cannot guess it to rebind.
	name, err := hostname()
	if err != nil || name == "" {
		return false
	}
	short := strings.ToLower(strings.SplitN(name, ".", 2)[0])
	return strings.SplitN(host, ".", 2)[0] == short
}

// crossSite reports whether a request was sent by a page of another site.
// Requests without these headers (curl, scripts) are not from a browser page.
func crossSite(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return false
	case "cross-site", "same-site":
		follow := r.Method == http.MethodGet || r.Method == http.MethodHead
		return !(follow && r.Header.Get("Sec-Fetch-Mode") == "navigate")
	}
	// Older browsers: no Sec-Fetch-Site, but they send Origin (or at least
	// Referer) on POST and the like.
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return false
	}
	from := r.Header.Get("Origin")
	if from == "" {
		from = r.Header.Get("Referer")
	}
	if from == "" {
		return false
	}
	u, err := url.Parse(from)
	return err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host)
}

// hostname is the machine's name; tests replace it.
var hostname = os.Hostname

// ApplyLANFlag applies serve's --lan flag over the configuration when it is
// given on the command line, so --lan=false keeps a globals.lan: true server local.
func (s *Server) ApplyLANFlag(on, given bool) {
	if given {
		s.lan = on
	}
}

// listenAddr is the address the web server listens on.
func (s *Server) listenAddr() string {
	if s.lan {
		return ":" + s.port
	}
	return "127.0.0.1:" + s.port
}

// handler is what the web server serves: every route, behind the guard.
func (s *Server) handler() http.Handler { return guard(s.routes()) }
