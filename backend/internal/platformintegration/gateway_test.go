package platformintegration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
)

func TestLoopbackGuestPreviewNeverAuthorizesSessionOrMutations(t *testing.T) {
	g := testGateway(t, "https://platform.example.test")
	request := httptest.NewRequest("GET", "http://127.0.0.1:18582/api/public/appearance", nil)
	request.RemoteAddr = "127.0.0.1:39122"
	if g.ValidateInbound(request) == nil {
		t.Fatal("loopback preview must be disabled by default")
	}
	g.previewPort = "18582"
	if err := g.ValidateInbound(request); err != nil {
		t.Fatalf("anonymous appearance: %v", err)
	}
	request.Header.Set("Cookie", "session=not-authority")
	request.Header.Set("X-Forwarded-Host", "studio.example.test")
	for _, path := range []string{"/api/auth/session", "/api/projects", "/api/tasks", "/api/model-catalog", "/api/public/appearance"} {
		request.URL.Path = path
		request.Method = "POST"
		if err := g.ValidateInbound(request); !errors.Is(err, ErrLocalPreviewLoginRequired) {
			t.Fatalf("%s: %v", path, err)
		}
	}
	request.Method = "GET"
	request.URL.Path = "/api/projects"
	if err := g.ValidateInbound(request); !errors.Is(err, ErrLocalPreviewLoginRequired) {
		t.Fatalf("protected read: %v", err)
	}
	request.URL.Path = "/api/public/appearance"
	request.Header.Set("Origin", "https://other.example")
	if g.ValidateInbound(request) == nil {
		t.Fatal("accepted foreign origin")
	}
	request.Header.Del("Origin")
	request.RemoteAddr = "192.0.2.4:39122"
	if g.ValidateInbound(request) == nil {
		t.Fatal("accepted non-loopback peer")
	}
}

func testGateway(t *testing.T, origin string) *Gateway {
	t.Helper()
	env := map[string]string{"STUDIO_PLATFORM_ORIGIN": origin, "STUDIO_PUBLIC_ORIGIN": "https://studio.example.test", "STUDIO_PLATFORM_PRODUCT_KEY": "fixture.secret", "STUDIO_PLATFORM_SESSION_HOSTS": "studio.example.test", "STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://studio.example.test"}
	g, err := NewGatewayFromEnv(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestLoginViaServiceAddressReturnsPublicHTTPSDestination(t *testing.T) {
	const studio = "https://studio.example.test"
	const console = "https://console.example.test"
	callback := studio + "/platform/login/complete"
	hits := 0
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path != "/api/platform/v1/auth/login-return" || r.URL.Query().Get("return_url") != callback || r.Header.Get("X-Platform-Product-Key") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected login preparation")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]string{"return_url": callback, "login_path": "/login?return=" + url.QueryEscape(callback)}})
	}))
	defer local.Close()
	env := map[string]string{"STUDIO_PLATFORM_ORIGIN": local.URL, "STUDIO_PLATFORM_BROWSER_ORIGIN": console, "STUDIO_PUBLIC_ORIGIN": studio, "STUDIO_PLATFORM_PRODUCT_KEY": "test-key", "STUDIO_PLATFORM_SESSION_HOSTS": "studio.example.test", "STUDIO_PLATFORM_ALLOWED_ORIGINS": studio}
	get := func(k string) string { return env[k] }
	g, err := NewGatewayFromEnv(get)
	if err != nil {
		t.Fatal(err)
	}
	got, err := g.LoginURL(context.Background())
	if err != nil || hits != 1 || got != console+"/login?return="+url.QueryEscape(callback) || g.Origin() != local.URL || g.BrowserOrigin() != console {
		t.Fatalf("unexpected prepared login %q, hits=%d, err=%v", got, hits, err)
	}
	env["STUDIO_PUBLIC_BASE_PATH"] = "/studio/"
	callback = studio + "/studio/platform/login/complete"
	g, err = NewGatewayFromEnv(get)
	if err != nil {
		t.Fatal(err)
	}
	got, err = g.LoginURL(context.Background())
	if err != nil || got != console+"/login?return="+url.QueryEscape(callback) {
		t.Fatalf("unexpected prefixed login %q, err=%v", got, err)
	}
	for _, bad := range []string{"studio", "//studio", "/studio//", "/studio/../drama", "/studio%2fdrama", "/studio?next=a", "/studio#fragment", "/studio\\drama"} {
		env["STUDIO_PUBLIC_BASE_PATH"] = bad
		if _, err := NewGatewayFromEnv(get); err == nil {
			t.Errorf("accepted invalid base path %q", bad)
		}
	}
	env["STUDIO_PUBLIC_BASE_PATH"] = "/studio"
	for _, bad := range []string{"http://console.example.test", console + "/path", console + "?next=a", console + "#", "https://trusted@other.test"} {
		env["STUDIO_PLATFORM_BROWSER_ORIGIN"] = bad
		if _, err := NewGatewayFromEnv(get); err == nil {
			t.Errorf("accepted invalid destination %q", bad)
		}
	}
}

func TestStudioLoginPreparationAndInboundAuthority(t *testing.T) {
	callback := "https://studio.example.test/platform/login/complete"
	malicious := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/platform/v1/auth/login-return" || r.URL.Query().Get("return_url") != callback {
			t.Error("wrong login contract")
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("X-Platform-Product-Key") != "" {
			t.Error("login preparation leaked credentials")
		}
		path := "/login?return=" + url.QueryEscape(callback)
		if malicious {
			path = "//evil.test/login?return=" + url.QueryEscape(callback)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]string{"return_url": callback, "login_path": path}})
	}))
	defer server.Close()
	g := testGateway(t, server.URL)
	if target, err := g.LoginURL(context.Background()); err != nil || target != server.URL+"/login?return="+url.QueryEscape(callback) {
		t.Fatalf("login URL: %s %v", target, err)
	}
	malicious = true
	if _, err := g.LoginURL(context.Background()); err == nil {
		t.Fatal("accepted off-origin redirect")
	}
	req := httptest.NewRequest("PATCH", "https://studio.example.test/api/canvas-projects/1", nil)
	if g.ValidateInbound(req) == nil {
		t.Fatal("accepted mutation without Origin")
	}
	req.Header.Set("Origin", "https://studio.example.test")
	if err := g.ValidateInbound(req); err != nil {
		t.Fatal(err)
	}
	req.Host = "attacker.test"
	req.Header.Set("X-Forwarded-Host", "studio.example.test")
	if g.ValidateInbound(req) == nil {
		t.Fatal("forwarded host bypass")
	}
}

func TestStudioWorkerCredentialIsolationAndCancellation(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" || r.Header.Get("Authorization") != "" {
			t.Error("worker sent browser credentials")
		}
		if r.Header.Get("X-Platform-Product-Key") != "fixture.secret" {
			t.Error("missing product credential")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":{"version":"oceanway.text-request.v1","request_id":"request1","status":"pending"}}`))
	}))
	defer server.Close()
	g := testGateway(t, server.URL)
	if _, err := g.Client.RecoverText(context.Background(), platformclient.ExecutionContext{Authorization: "exa1.fixture"}, "request1"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := g.Client.RecoverText(ctx, platformclient.ExecutionContext{Authorization: "exa1.fixture"}, "request1"); err == nil {
		t.Fatal("cancelled request succeeded")
	}
	if calls != 1 {
		t.Fatalf("calls=%d", calls)
	}
}
