package erede

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	hclog "github.com/hashicorp/go-hclog"
)

type ctxKey struct{}

type recordingTransport struct {
	req *http.Request
}

func (t *recordingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.req = r
	return http.DefaultTransport.RoundTrip(r)
}

func TestSendUsesTheInjectedClientAndTheContextValuesWithoutItsCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	rec := &recordingTransport{}
	c := NewClient(Config{Version: "v1"}, hclog.NewNullLogger())
	c.HTTPClient = &http.Client{Transport: rec}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), ctxKey{}, "trace"))
	cancel()
	c.SetContext(ctx)

	resp := c.Get(srv.URL + "/transactions")

	if resp.Error != nil {
		t.Fatalf("a cancelled request context must not abort the call: %v", resp.Error)
	}
	if rec.req == nil {
		t.Fatal("the injected client was not used")
	}
	if rec.req.Context().Value(ctxKey{}) != "trace" {
		t.Error("the request does not carry the context values")
	}
}

func TestTransportFailureReturnsCodeZero(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()

	resp := NewClient(Config{Version: "v1"}, hclog.NewNullLogger()).Get(url)

	if resp.Error == nil || resp.Code != 0 {
		t.Errorf("error %v, code %d; want an error with code 0", resp.Error, resp.Code)
	}
}
