//go:build suite_live

package platformintegration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
)

// This opt-in provider probe cannot submit models or write business objects.
// Product instances and source-domain authorization still need separate tests.
type suiteReadOnlyTransport struct{}

// The second explicit live probe may bind only this batch's fixed test original.
// It has no execution, delegation, upload, deletion or project writer surface.
type suiteBindingTransport struct{ assetID string }

func (transport suiteBindingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme == "https" && r.URL.Host == "test.oceanway.tech" {
		path := r.URL.Path
		if (r.Method == http.MethodGet && path == "/api/platform/v1/materials/bindings") ||
			(r.Method == http.MethodPost && (path == "/api/platform/v1/materials/assets/"+transport.assetID+"/bindings" ||
				(strings.HasPrefix(path, "/api/platform/v1/materials/bindings/") && strings.HasSuffix(path, "/confirm")))) {
			return http.DefaultTransport.RoundTrip(r)
		}
	}
	return suiteReadOnlyTransport{}.RoundTrip(r)
}

func (suiteReadOnlyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	path := r.URL.Path
	productCatalog := path == "/api/platform/v1/products/studio/models" ||
		path == "/api/platform/v1/products/drama/models" || path == "/api/platform/v1/products/commerce/models"
	allowed := r.URL.Scheme == "https" && r.URL.Host == "test.oceanway.tech" &&
		((r.Method == http.MethodGet && (path == "/api/platform/v1/identity" ||
			path == "/api/platform/v1/materials/storage" ||
			strings.HasPrefix(path, "/api/platform/v1/materials/assets/") || productCatalog)) ||
			(r.Method == http.MethodPost && path == "/api/platform/v1/materials/access"))
	if !allowed {
		return nil, errors.New("suite probe blocked a non-read operation")
	}
	return http.DefaultTransport.RoundTrip(r)
}

type suiteLiveConfig struct {
	Products     map[string]string `json:"products"`
	OriginalHost string            `json:"original_host"`
	Users        []struct {
		ID     int    `json:"id"`
		Cookie string `json:"cookie"`
	} `json:"users"`
	Material struct {
		AssetID   string `json:"asset_id"`
		VersionID string `json:"version_id"`
		FileID    string `json:"file_id"`
		SHA256    string `json:"sha256"`
	} `json:"material"`
}

func suiteLiveInput(t *testing.T) suiteLiveConfig {
	t.Helper()
	path := os.Getenv("CANVAS_SUITE_LIVE_CONFIG")
	if path == "" {
		t.Fatal("CANVAS_SUITE_LIVE_CONFIG is required; missing live evidence is not a pass")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		t.Fatal("live configuration must be a private regular file (0600)")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal("cannot open private live configuration")
	}
	defer f.Close()
	decoder := json.NewDecoder(io.LimitReader(f, 128*1024))
	decoder.DisallowUnknownFields()
	var config suiteLiveConfig
	if decoder.Decode(&config) != nil {
		t.Fatal("invalid private live configuration")
	}
	if len(config.Products) != 3 || len(config.Users) != 2 || config.Users[0].ID <= 0 ||
		config.Users[1].ID <= 0 || config.Users[0].ID == config.Users[1].ID {
		t.Fatal("requires three product keys and two distinct real users")
	}
	for _, product := range []string{"studio", "drama", "commerce"} {
		if config.Products[product] == "" {
			t.Fatal("missing product credential")
		}
	}
	if config.Material.AssetID == "" || config.Material.VersionID == "" || config.Material.FileID == "" {
		t.Fatal("requires a fixed personal test material owned by the first user")
	}
	if config.OriginalHost == "" || strings.ContainsAny(config.OriginalHost, "/:@?#") {
		t.Fatal("requires the exact test object-store host verified from provider configuration")
	}
	digest, err := hex.DecodeString(config.Material.SHA256)
	if err != nil || len(digest) != sha256.Size {
		t.Fatal("requires the known original test material SHA256")
	}
	return config
}

func TestSuiteLiveIdentityAndFixedMaterial(t *testing.T) {
	config := suiteLiveInput(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for _, product := range []string{"studio", "drama", "commerce"} {
		t.Run(product, func(t *testing.T) {
			client, err := platformclient.NewClient(platformclient.Config{
				Origin: "https://test.oceanway.tech", Product: product, ProductKey: config.Products[product],
				AllowedSessionHosts: []string{"test.oceanway.tech"}, AllowedOrigins: []string{"https://test.oceanway.tech"},
				HTTPClient: &http.Client{Transport: suiteReadOnlyTransport{}, Timeout: 20 * time.Second},
			})
			if err != nil {
				t.Fatal("invalid SDK configuration")
			}
			for index, user := range config.Users {
				session := platformclient.SessionContext{Host: "test.oceanway.tech", Origin: "https://test.oceanway.tech", Cookie: user.Cookie}
				identity, err := client.Identity(ctx, session)
				if err != nil || identity.Data.User.ID != user.ID || identity.Data.User.Role != 1 ||
					identity.Data.Session.SID == "" || len(identity.Data.AdminActions) != 0 || len(identity.Data.PlatformRoles) != 0 {
					t.Fatal("ordinary real session was not verified; response and credentials withheld")
				}
				materials := client.CurrentMaterials(session)
				if _, err := client.Models(ctx, session); err != nil {
					t.Fatal("product-scoped read did not accept this instance credential and real session")
				}
				storage, err := materials.Storage(ctx)
				if err != nil || storage.Data.Owner.ID != strconv.Itoa(user.ID) || storage.Data.Owner.Kind != "account" {
					t.Fatal("material authority did not match the expected personal account")
				}
				asset, err := materials.Asset(ctx, config.Material.AssetID, config.Material.VersionID)
				if index == 1 {
					var denied *platformclient.Error
					if !errors.As(err, &denied) || (denied.StatusCode != 403 && denied.StatusCode != 404) {
						t.Fatal("the second account must be denied the first account's fixed private material")
					}
					continue
				}
				if err != nil || asset.Data.AssetID != config.Material.AssetID ||
					asset.Data.Version.VersionID != config.Material.VersionID || asset.Data.File.FileID != config.Material.FileID ||
					asset.Data.File.SHA256 != config.Material.SHA256 || asset.Data.State != "ready" {
					t.Fatal("fixed personal material was not preserved across product identity")
				}
				access, err := materials.Access(ctx, platformclient.AccessRequest{Items: []platformclient.AccessItem{{
					ItemID: "m2-original", AssetID: config.Material.AssetID, VersionID: config.Material.VersionID,
					Variant: "original", Purpose: "download",
				}}})
				if err != nil || len(access.Data.Results) != 1 || access.Data.Results[0].Status != "ready" {
					t.Fatal("original test material is not readable")
				}
				suiteVerifyOriginal(t, ctx, access.Data.Results[0].URL, config.OriginalHost, config.Material.SHA256)
			}
			t.Log("two ordinary identities, product-bound material authority, fixed original and cross-account denial verified")
		})
	}
}

func suiteVerifyOriginal(t *testing.T, ctx context.Context, signedURL, expectedHost, expected string) {
	t.Helper()
	u, err := url.Parse(signedURL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host != expectedHost {
		t.Fatal("unexpected original access destination; signed URL withheld")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, signedURL, nil)
	if err != nil {
		t.Fatal("cannot create credential-free original read")
	}
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal("original read failed; transport error withheld to protect signed URL")
	}
	defer response.Body.Close()
	bytes, err := io.ReadAll(io.LimitReader(response.Body, 1024*1024+1))
	actual := sha256.Sum256(bytes)
	if err != nil || response.StatusCode != http.StatusOK || len(bytes) > 1024*1024 || hex.EncodeToString(actual[:]) != expected {
		t.Fatal("original download status, size or SHA256 mismatch")
	}
}

func TestSuiteLiveProductBindings(t *testing.T) {
	config := suiteLiveInput(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	bindings := map[string]platformclient.Binding{}
	clients := map[string]*platformclient.Client{}
	for _, product := range []string{"studio", "drama", "commerce"} {
		client, err := platformclient.NewClient(platformclient.Config{
			Origin: "https://test.oceanway.tech", Product: product, ProductKey: config.Products[product],
			AllowedSessionHosts: []string{"test.oceanway.tech"}, AllowedOrigins: []string{"https://test.oceanway.tech"},
			HTTPClient: &http.Client{Transport: suiteBindingTransport{assetID: config.Material.AssetID}, Timeout: 20 * time.Second},
		})
		if err != nil {
			t.Fatal("invalid live SDK configuration")
		}
		clients[product] = client
		session := platformclient.SessionContext{Host: "test.oceanway.tech", Origin: "https://test.oceanway.tech", Cookie: config.Users[0].Cookie}
		materials := client.CurrentMaterials(session)
		command := "suite-m2-g2-20261206-" + product
		input := platformclient.BindingRequest{CommandID: command, VersionID: config.Material.VersionID,
			TargetType: "verification", TargetID: "suite-m2-g2-20261206", Slot: "fixed-original"}
		bound, err := materials.Bind(ctx, config.Material.AssetID, input)
		if err != nil || bound.Data.TargetApp != product || bound.Data.AssetID != config.Material.AssetID || bound.Data.VersionID != config.Material.VersionID {
			t.Fatalf("%s independent product binding failed; private response withheld", product)
		}
		confirmed, err := materials.ConfirmBinding(ctx, bound.Data.BindingID)
		if err != nil || confirmed.Data.BindingID != bound.Data.BindingID || confirmed.Data.State != "active" {
			t.Fatalf("%s binding confirmation failed", product)
		}
		replay, err := materials.Bind(ctx, config.Material.AssetID, input)
		if err != nil || replay.Data.BindingID != bound.Data.BindingID || replay.Data.State != confirmed.Data.State {
			t.Fatalf("%s same-command binding was not idempotent", product)
		}
		lookup, err := materials.Binding(ctx, command)
		if err != nil || lookup.Data.BindingID != bound.Data.BindingID {
			t.Fatalf("%s original command lookup failed", product)
		}
		bindings[product] = confirmed.Data
		session.Cookie = config.Users[1].Cookie
		input.CommandID += "-other-account"
		_, err = client.CurrentMaterials(session).Bind(ctx, config.Material.AssetID, input)
		var denied *platformclient.Error
		if !errors.As(err, &denied) || (denied.StatusCode != 403 && denied.StatusCode != 404) {
			t.Fatalf("%s second-account bind was not denied", product)
		}
	}
	for _, product := range []string{"drama", "commerce"} {
		if bindings[product].BindingID == bindings["studio"].BindingID {
			t.Fatal("products shared a binding identity")
		}
		session := platformclient.SessionContext{Host: "test.oceanway.tech", Origin: "https://test.oceanway.tech", Cookie: config.Users[0].Cookie}
		_, err := clients[product].CurrentMaterials(session).ConfirmBinding(ctx, bindings["studio"].BindingID)
		var denied *platformclient.Error
		if !errors.As(err, &denied) || (denied.StatusCode != 403 && denied.StatusCode != 404) {
			t.Fatalf("%s could confirm another product's binding", product)
		}
	}
	if bindings["drama"].BindingID == bindings["commerce"].BindingID {
		t.Fatal("source products shared a binding identity")
	}
	t.Log("three independent fixed-version bindings confirmed; replay/lookup stable, other account and other product rejected")
}
