package platformintegration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
)

func TestConfiguredProductKeepsClientAuthority(t *testing.T) {
	for _, configured := range []string{"", "studio", "drama", "commerce"} {
		t.Run("product_"+configured, func(t *testing.T) {
			product := configured
			if product == "" {
				product = "studio"
			}
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != "/api/platform/v1/products/"+product+"/models" || r.Header.Get("X-Platform-Product-Key") != "fixture-"+product {
					t.Error("request selected a different product or key")
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"models": []any{}}})
			}))
			defer server.Close()
			host := product + ".example.test"
			env := map[string]string{
				"STUDIO_PLATFORM_ORIGIN": server.URL, "STUDIO_PLATFORM_PRODUCT": configured,
				"STUDIO_PLATFORM_PRODUCT_KEY": "fixture-" + product, "STUDIO_PUBLIC_ORIGIN": "https://" + host,
				"STUDIO_PLATFORM_SESSION_HOSTS": host, "STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://" + host,
			}
			gateway, err := NewGatewayFromEnv(func(k string) string { return env[k] })
			if err != nil {
				t.Fatal(err)
			}
			env["STUDIO_PLATFORM_PRODUCT"] = "changed"
			env["STUDIO_PLATFORM_PRODUCT_KEY"] = "changed-key"
			r := httptest.NewRequest(http.MethodGet, "https://"+host+"/api/model-catalog?product=other", nil)
			r.Header.Set("X-Forwarded-Host", "other.example.test")
			r.Header.Set("X-Platform-Product", "other")
			r.Header.Set("Cookie", "session=fixture")
			if gateway.Product() != product || gateway.ValidateInbound(r) != nil {
				t.Fatal("configured authority was changed after startup")
			}
			if _, err := gateway.Client.Models(context.Background(), Session(r)); err != nil {
				t.Fatal(err)
			}
			wrong := platformclient.SessionContext{Host: "other.example.test", Cookie: "session=fixture"}
			if _, err := gateway.Client.Models(context.Background(), wrong); err == nil {
				t.Fatal("unregistered host reached the product catalog")
			}
			if calls != 1 {
				t.Fatalf("catalog calls = %d", calls)
			}
		})
	}
}

func TestConfiguredProductRejectsUnknownIdentity(t *testing.T) {
	for _, product := range []string{"other", "Studio", "../drama", "drama\ncommerce"} {
		t.Run(product, func(t *testing.T) {
			getenv := func(key string) string {
				if key == "STUDIO_PLATFORM_PRODUCT" {
					return product
				}
				return "private-fixture-key"
			}
			_, err := NewFromEnv(getenv)
			if err == nil || strings.Contains(err.Error(), "private-fixture-key") {
				t.Fatalf("invalid identity configuration: %v", err)
			}
		})
	}
}
