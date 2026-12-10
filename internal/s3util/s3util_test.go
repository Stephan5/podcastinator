package s3util

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A host that takes the connection and never answers mustn't hang a run.
func TestHTTPGivesUpOnSilentHost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // never answers
	}))
	defer srv.Close()

	defer func(old time.Duration) { headClient.Timeout = old }(headClient.Timeout)
	headClient.Timeout = 100 * time.Millisecond
	transport := DownloadClient.Transport.(*http.Transport)
	defer func(old time.Duration) { transport.ResponseHeaderTimeout = old }(transport.ResponseHeaderTimeout)
	transport.ResponseHeaderTimeout = 100 * time.Millisecond

	for name, call := range map[string]func() error{
		"HeadSize": func() error { _, err := HeadSize(srv.URL); return err },
		"DownloadClient": func() error {
			resp, err := DownloadClient.Get(srv.URL)
			if err == nil {
				resp.Body.Close()
			}
			return err
		},
	} {
		done := make(chan error, 1)
		go func() { done <- call() }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s: no error from a host that never answered", name)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: still waiting on a host that never answers", name)
		}
	}
}
