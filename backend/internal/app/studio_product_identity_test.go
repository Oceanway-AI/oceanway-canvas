package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"yingce/backend/internal/platformintegration"
)

func TestStudioProductAdminRoleUsesConfiguredIdentity(t *testing.T) {
	for _, product := range []string{"studio", "drama", "commerce"} {
		t.Run(product, func(t *testing.T) {
			role := "other:admin"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{
					"user": map[string]any{"id": 101, "status": 1}, "session": map[string]any{"sid": "fixture"}, "product_roles": []string{role},
				}})
			}))
			defer server.Close()
			host := product + ".example.test"
			env := map[string]string{
				"STUDIO_PLATFORM_ORIGIN": server.URL, "STUDIO_PLATFORM_PRODUCT": product,
				"STUDIO_PLATFORM_PRODUCT_KEY": "fixture-key", "STUDIO_PUBLIC_ORIGIN": "https://" + host,
				"STUDIO_PLATFORM_SESSION_HOSTS": host, "STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://" + host,
			}
			gateway, err := platformintegration.NewGatewayFromEnv(func(k string) string { return env[k] })
			if err != nil {
				t.Fatal(err)
			}
			s := &Service{studioPlatform: gateway}
			r := httptest.NewRequest(http.MethodGet, "https://"+host+"/api/auth/session", nil)
			r.Header.Set("Cookie", "session=fixture")
			for _, candidate := range []string{"studio:admin", "drama:admin", "commerce:admin", "other:admin"} {
				role = candidate
				user, _, err := s.StudioCurrentUser(context.Background(), platformintegration.Session(r))
				if err != nil {
					t.Fatal(err)
				}
				if (len(user.StudioPermissions) > 0) != (role == product+":admin") {
					t.Fatalf("%s permissions granted to %s", product, role)
				}
			}
		})
	}
}
