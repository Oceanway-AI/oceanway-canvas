package platformintegration

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestThreeSitePathsSelectRegisteredIdentity(t *testing.T) {
	env := map[string]string{}
	for _, product := range []string{"studio", "drama", "commerce"} {
		prefix := strings.ToUpper(product) + "_"
		env[prefix+"PUBLIC_ORIGIN"] = "https://test.example"
		env[prefix+"PUBLIC_BASE_PATH"] = "/dev/" + product + "/local"
		env[prefix+"PLATFORM_ORIGIN"] = "https://platform.example"
		env[prefix+"PLATFORM_PRODUCT_KEY"] = product + "-fixture"
		env[prefix+"PLATFORM_SESSION_HOSTS"] = "test.example,other.example"
		env[prefix+"PLATFORM_ALLOWED_ORIGINS"] = "https://test.example,https://other.example"
	}
	sites, err := NewSitesFromEnv(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	application := sites.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gateway := ContextGateway(r.Context())
		if gateway == nil && r.URL.Path == "/api/health/live" {
			fmt.Fprint(w, "healthy")
			return
		}
		if err := gateway.ValidateInbound(r); err != nil {
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
		fmt.Fprint(w, gateway.Product()+" "+r.URL.Path)
	}))
	for _, product := range []string{"studio", "drama", "commerce"} {
		request := httptest.NewRequest(http.MethodPost, "https://test.example/dev/"+product+"/local/api/tasks", nil)
		request.Header.Set("Origin", "https://test.example")
		request.Header.Set("X-Platform-Product", "spoofed")
		response := httptest.NewRecorder()
		application.ServeHTTP(response, request)
		if response.Code != 200 || response.Body.String() != product+" /api/tasks" {
			t.Fatalf("%s routed as %d %q", product, response.Code, response.Body.String())
		}
		if sites.PublicURLs()[product] != "https://test.example/dev/"+product+"/local" {
			t.Fatal("navigation base changed")
		}
	}
	for _, address := range []string{"https://test.example/api/tasks", "https://test.example/dev/drama/local-other/api/tasks", "https://other.example/dev/drama/local/api/tasks"} {
		response := httptest.NewRecorder()
		application.ServeHTTP(response, httptest.NewRequest(http.MethodGet, address, nil))
		if response.Code != http.StatusNotFound {
			t.Fatalf("unregistered site address accepted: %s", address)
		}
	}
	request := httptest.NewRequest(http.MethodPost, "https://test.example/dev/drama/local/api/tasks", nil)
	request.Header.Set("Origin", "https://unregistered.example")
	response := httptest.NewRecorder()
	application.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatal("unregistered origin accepted")
	}
	health := httptest.NewRecorder()
	application.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/health/live", nil))
	if health.Code != http.StatusOK || health.Body.String() != "healthy" {
		t.Fatal("process health probe requires a product route")
	}
}
