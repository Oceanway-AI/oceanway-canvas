package platformintegration

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Sites holds immutable clients for one application. The request path selects
// presentation identity; persisted business objects select execution identity.
type Sites struct {
	gateways map[string]*Gateway
}

func NewSitesFromEnv(getenv func(string) string) (*Sites, error) {
	sites := &Sites{gateways: make(map[string]*Gateway)}
	products := []string{"studio", "drama", "commerce"}
	switch getenv("STUDIO_SITE_MODE") {
	case "", "suite":
	case "studio-only":
		// Isolated Studio installations own a separate database and route.
		// Never infer isolation from missing peer configuration.
		products = []string{"studio"}
	default:
		return nil, errors.New("invalid STUDIO_SITE_MODE")
	}
	for _, product := range products {
		prefix := strings.ToUpper(product) + "_"
		gateway, err := NewGatewayFromEnv(func(key string) string {
			if key == "STUDIO_PLATFORM_PRODUCT" {
				return product
			}
			return getenv(prefix + strings.TrimPrefix(key, "STUDIO_"))
		})
		if err != nil {
			return nil, fmt.Errorf("%s site: %w", product, err)
		}
		for _, existing := range sites.gateways {
			if existing.publicOrigin == gateway.publicOrigin && existing.publicBasePath == gateway.publicBasePath {
				return nil, errors.New("site public URL must be unique")
			}
		}
		sites.gateways[product] = gateway
	}
	return sites, nil
}

func (s *Sites) Gateway(product string) *Gateway { return s.gateways[product] }

func (s *Sites) PublicURLs() map[string]string {
	urls := make(map[string]string, len(s.gateways))
	for product, gateway := range s.gateways {
		urls[product] = gateway.PublicURL()
	}
	return urls
}

type gatewayContextKey struct{}

func WithGateway(ctx context.Context, gateway *Gateway) context.Context {
	return context.WithValue(ctx, gatewayContextKey{}, gateway)
}

func ContextGateway(ctx context.Context) *Gateway {
	gateway, _ := ctx.Value(gatewayContextKey{}).(*Gateway)
	return gateway
}

// Handler trusts only configured host/path pairs. Proxies must preserve Host,
// Origin and the full public prefix; a browser header cannot choose credentials.
func (s *Sites) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Process readiness has no product identity and is used directly by
		// the existing container/host probes, before any site API is selected.
		if r.Method == http.MethodGet {
			switch r.URL.Path {
			case "/api/health", "/api/health/live", "/api/health/startup", "/api/health/ready":
				next.ServeHTTP(w, r)
				return
			}
		}
		var selected *Gateway
		for _, gateway := range s.gateways {
			prefix := gateway.publicBasePath + "/api"
			if r.Host == strings.TrimPrefix(gateway.publicOrigin, "https://") && (r.URL.Path == prefix || strings.HasPrefix(r.URL.Path, prefix+"/")) &&
				(selected == nil || len(gateway.publicBasePath) > len(selected.publicBasePath)) {
				selected = gateway
			}
		}
		if selected == nil {
			http.NotFound(w, r)
			return
		}
		request := r.Clone(WithGateway(r.Context(), selected))
		request.URL.Path = strings.TrimPrefix(request.URL.Path, selected.publicBasePath)
		request.URL.RawPath = ""
		next.ServeHTTP(w, request)
	})
}
