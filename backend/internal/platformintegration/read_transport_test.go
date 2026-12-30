package platformintegration

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
)

func readConfig(t *testing.T, product, origin string) platformclient.Config {
	t.Helper()
	conf, err := clientConfigFromEnv(func(k string) string {
		return map[string]string{
			"STUDIO_PLATFORM_ORIGIN":          origin,
			"STUDIO_PLATFORM_PRODUCT":         product,
			"STUDIO_PLATFORM_PRODUCT_KEY":     "fixture.key",
			"STUDIO_PLATFORM_SESSION_HOSTS":   "studio.example.test",
			"STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://studio.example.test",
		}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	return conf
}

func TestSDKReadTransportAssembly(t *testing.T) {
	for _, product := range []string{"studio", "drama", "commerce"} {
		t.Run(product, func(t *testing.T) {
			c := readConfig(t, product, "https://platform.example.test")
			if c.HTTPClient == nil || c.HTTPClient.Transport == nil || c.HTTPClient.Jar != nil {
				t.Fatal("missing isolated empty read transport")
			}
		})
	}
}

type sdkTestRoundTripper func(*http.Request) (*http.Response, error)

func (f sdkTestRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type sdkTestStream struct {
	io.Reader
	closed int
}

func (s *sdkTestStream) Close() error { s.closed++; return nil }

func TestSDKReadTransportBodySafety(t *testing.T) {
	const root = "https://platform.example.test"
	const path = "/api/platform/v1/identity"
	for _, tc := range []struct {
		method, path, text string
		empty              bool
	}{
		{"GET", path, "", true},
		{"GET", path, strings.Repeat("not empty", 60), false},
		{"GET", "/api/platform/v1/me/workspaces?limit=1", "", true},
		{"GET", "/api/platform/v1/me/workspace-selection", "", true},
		{"GET", "/api/platform/v1/account/summary", "", true},
		{"GET", "/api/platform/v1/workspaces/personal/context", "", true},
		{"GET", "/api/platform/v1/workspaces/bad%2Fid/context", "", false},
		{"GET", "/api/platform/v1/workspaces/team/materials/assets", "", true},
		{"GET", "/api/platform/v1/materials/assets", "", true},
		{"GET", "/api/platform/v1/products/studio/model-catalog/summaries?limit=50", "", true},
		{"GET", "/api/platform/v1/products/drama/model-catalog/summaries", "", false},
		{"GET", "/api/platform/v1/products/studio/model-catalog/media-snapshot", "", true},
		{"GET", "/api/platform/v1/sso/callback", "", false},
		{"GET", "/api/platform/v1/unknown", "", false},
		{"GET", "/internal/relay/run-budget", "", false},
		{"POST", path, "", false}, {"POST", path, "write", false}, {"PUT", path, "", false}, {"DELETE", path, "", false},
	} {
		r, _ := http.NewRequest(tc.method, root+tc.path, io.NopCloser(strings.NewReader(tc.text)))
		r.Header.Set("Cookie", "fixture=unchanged")
		r.Header.Set("X-Platform-Product-Key", "fixture.key")
		original := r.Body
		calls := 0
		upstream := errors.New("unavailable")
		rt := sdkReadTransport{origin: root, product: "studio", base: sdkTestRoundTripper(func(got *http.Request) (*http.Response, error) {
			calls++
			if (got.Body == http.NoBody) != tc.empty || got.GetBody != nil || got.Method != tc.method || got.URL.String() != root+tc.path || got.Header.Get("Cookie") != "fixture=unchanged" || got.Header.Get("X-Platform-Product-Key") != "fixture.key" {
				t.Errorf("changed request contract %s %s", tc.method, tc.path)
			}
			b, e := io.ReadAll(got.Body)
			got.Body.Close()
			if e != nil || string(b) != tc.text {
				t.Error("body was consumed")
			}
			return nil, upstream
		})}
		if _, err := rt.RoundTrip(r); err != upstream || calls != 1 || r.Body != original || r.GetBody != nil {
			t.Error("request modified, retried or error swallowed")
		}
	}
}

func TestSDKReadTransportStreamingAndCancellation(t *testing.T) {
	const root = "https://platform.example.test"
	input := &sdkTestStream{Reader: strings.NewReader("stream")}
	r, _ := http.NewRequest("GET", root+"/api/platform/v1/identity", input)
	calls := 0
	rt := sdkReadTransport{origin: root, product: "studio", base: sdkTestRoundTripper(func(got *http.Request) (*http.Response, error) {
		calls++
		if got.Body != input {
			t.Fatal("unknown stream inspected")
		}
		got.Body.Close()
		return &http.Response{StatusCode: 429, Body: http.NoBody}, nil
	})}
	resp, err := rt.RoundTrip(r)
	if err != nil || resp.StatusCode != 429 || calls != 1 || input.closed != 1 {
		t.Fatal("rate limit or close contract changed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	canceled, _ := http.NewRequestWithContext(ctx, "GET", r.URL.String(), io.NopCloser(bytes.NewReader(nil)))
	if _, err = rt.RoundTrip(canceled); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal("canceled read dispatched")
	}
}

func TestSDKReadTransportNoRedirectOrMutationReplay(t *testing.T) {
	for _, status := range []int{307, 308, 429, 503} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			var calls atomic.Int32
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect reached another endpoint") }))
			defer target.Close()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Header.Get("Cookie") != "fixture=1" {
					t.Error("lost authority")
				}
				w.Header().Set("Location", target.URL)
				w.WriteHeader(status)
			}))
			defer server.Close()
			cfg := readConfig(t, "studio", server.URL)
			c, err := platformclient.NewClient(cfg)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			ss := platformclient.SessionContext{Host: "studio.example.test", Origin: "https://studio.example.test", Cookie: "fixture=1"}
			if _, e := c.Identity(ctx, ss); e == nil {
				t.Error("identity error lost")
			}
			if _, e := c.Logout(ctx, ss); e == nil {
				t.Error("logout error lost")
			}
			if got := calls.Load(); got != 2 {
				t.Error("unexpected retry count", got)
			}
		})
	}
}

func TestSDKReadTransportPassThrough(t *testing.T) {
	const origin = "https://platform.example.test"
	for _, scenario := range []string{"empty-native", "length", "chunked", "known-replay", "trailer", "different-origin"} {
		t.Run(scenario, func(t *testing.T) {
			req, err := http.NewRequest("GET", origin+"/api/platform/v1/identity", io.NopCloser(bytes.NewReader(nil)))
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "empty-native":
				req.Body = http.NoBody
			case "length":
				req.Body = io.NopCloser(strings.NewReader("keep"))
				req.ContentLength = 4
			case "chunked":
				req.TransferEncoding = []string{"chunked"}
			case "known-replay":
				req.GetBody = func() (io.ReadCloser, error) { return http.NoBody, nil }
			case "trailer":
				req.Trailer = http.Header{"X-Fixture": []string{"keep"}}
			case "different-origin":
				req.URL.Host = "other.example.test"
			}
			rt := sdkReadTransport{origin: origin, product: "studio", base: sdkTestRoundTripper(func(got *http.Request) (*http.Response, error) {
				if got != req {
					t.Fatal("non-target request changed")
				}
				got.Body.Close()
				return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
			})}
			if _, err = rt.RoundTrip(req); err != nil {
				t.Fatal(err)
			}
		})
	}
}
