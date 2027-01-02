package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/service"
)

type fileFakeService struct {
	service.Service
	name, body string
	err        error
}

func (f *fileFakeService) AddBackingtrackFile(_ context.Context, r io.Reader, name string) (string, error) {
	body, _ := io.ReadAll(r)
	f.name, f.body = name, string(body)
	return "Song_2.mp3", f.err
}

func TestBackingFileEndpoint(t *testing.T) {
	f := &fileFakeService{}
	s := &Server{service: f}
	for _, tt := range []struct {
		method string
		err    error
		code   int
		want   string
	}{
		{http.MethodPost, nil, http.StatusOK, `"file":"Song_2.mp3"`},
		{http.MethodPost, service.ErrLinkSession, http.StatusConflict, "session is active"},
		{http.MethodPost, errors.New("not audio"), http.StatusBadRequest, "not audio"},
		{http.MethodGet, nil, http.StatusMethodNotAllowed, `"error"`},
	} {
		f.err = tt.err
		rr := httptest.NewRecorder()
		s.handleBackingFile(rr, httptest.NewRequest(tt.method, "/api/backingtracks/file?name=L%27%C3%A9t%C3%A9%20%231.mp3", strings.NewReader("sound")))
		if rr.Code != tt.code || !strings.Contains(rr.Body.String(), tt.want) {
			t.Errorf("%s: %d %s, want %d %s", tt.method, rr.Code, rr.Body, tt.code, tt.want)
		}
	}
	if f.name != "L'été #1.mp3" || f.body != "sound" {
		t.Errorf("service got %q %q", f.name, f.body)
	}
}
