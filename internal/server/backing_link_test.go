package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/audiolibrelab/jamcapture/internal/service"
)

type linkFakeService struct {
	service.Service
	url       string
	err       error
	cancelled bool
}

func (f *linkFakeService) AddBackingtrackFromLink(_ context.Context, url string) error {
	f.url = url
	return f.err
}

func (f *linkFakeService) CancelBackingLink() { f.cancelled = true }

func (f *linkFakeService) BackingLinkStatus() service.BackingLinkStatus {
	return service.BackingLinkStatus{Running: true, Percent: 42}
}

func TestBackingLinkEndpoint(t *testing.T) {
	f := &linkFakeService{}
	s := &Server{service: f, ctx: context.Background()}
	for _, tt := range []struct {
		method, body string
		err          error
		code         int
		want         string
	}{
		{http.MethodPost, `{"url":"https://a/b"}`, nil, http.StatusAccepted, `"success":true`},
		{http.MethodPost, `{"url":"https://a/b"}`, service.ErrLinkBusy, http.StatusConflict, "a download is running"},
		{http.MethodPost, `{"url":"https://a/b"}`, service.ErrLinkSession, http.StatusConflict, "session is active"},
		{http.MethodPost, `{"url":"x"}`, http.ErrNotSupported, http.StatusBadRequest, `"error"`},
		{http.MethodPost, `x`, nil, http.StatusBadRequest, `"error"`},
		{http.MethodGet, "", nil, http.StatusOK, `"percent":42`},
		{http.MethodDelete, "", nil, http.StatusOK, `"success":true`},
		{http.MethodPut, "", nil, http.StatusMethodNotAllowed, `"error"`},
	} {
		f.err = tt.err
		rr := httptest.NewRecorder()
		s.handleBackingLink(rr, httptest.NewRequest(tt.method, "/api/backingtracks/link", strings.NewReader(tt.body)))
		if rr.Code != tt.code || !strings.Contains(rr.Body.String(), tt.want) {
			t.Errorf("%s %s: %d %s, want %d %s", tt.method, tt.body, rr.Code, rr.Body, tt.code, tt.want)
		}
	}
	if f.url == "" || !f.cancelled {
		t.Errorf("service got url %q, cancelled %v", f.url, f.cancelled)
	}
}
