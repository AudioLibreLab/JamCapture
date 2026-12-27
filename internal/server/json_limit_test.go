package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// countingReader counts what the handler reads of a request.
type countingReader struct {
	r    io.Reader
	read int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += n
	return n, err
}

// A JSON request too big for any real use is refused without being read whole:
// it would fill the memory.
func TestJSONRequestsAreLimited(t *testing.T) {
	const size = 8 << 20
	for _, path := range []string{
		"/api/recordings/delete", "/api/recordings/rename", "/api/backingtracks/trash",
		"/api/config/create", "/api/config/update/studio", "/api/config/clone/studio",
		"/api/backingtracks/select", "/api/backingtracks/settings", "/api/backingtracks/convert",
		"/api/backingtracks/link", "/api/mix/render",
	} {
		t.Run(path, func(t *testing.T) {
			body := &countingReader{r: io.MultiReader(strings.NewReader(`{"name":"`),
				strings.NewReader(strings.Repeat("a", size)), strings.NewReader(`"}`))}
			method := http.MethodPost
			if strings.Contains(path, "/update/") {
				method = http.MethodPut
			}
			req := httptest.NewRequest(method, path, body)
			req.Host = "localhost"
			rr := httptest.NewRecorder()
			newTestServer(t).handler().ServeHTTP(rr, req)
			if body.read == 0 {
				t.Fatalf("status %d before reading the request: the test does not reach the limit", rr.Code)
			}
			if rr.Code != http.StatusBadRequest || body.read > size/8 {
				t.Errorf("status %d after reading %d bytes, want 400 after 64 KiB or so", rr.Code, body.read)
			}
		})
	}
}
