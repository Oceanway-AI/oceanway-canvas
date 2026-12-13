//go:build studio_estimate_live

package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/platformintegration"
)

type dramaEstimateReadOnlyTransport struct{ base http.RoundTripper }

func (tr dramaEstimateReadOnlyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != "test.oceanway.tech" ||
		(r.Method != http.MethodGet && !(r.Method == http.MethodPost && r.URL.Path == "/api/platform/v1/products/studio/media/price-preview")) {
		return nil, errors.New("live estimate probe rejected non-read operation")
	}
	return tr.base.RoundTrip(r)
}

// This opt-in probe has no repository, worker or execution authority. The ordinary
// account session is provided through stdin and is never written to the receipt.
func TestStudioDramaEstimateSharedReadOnly(t *testing.T) {
	if os.Getenv("STUDIO_ESTIMATE_LIVE") != "1" {
		t.Skip("requires explicit read-only test environment")
	}
	if os.Getenv("STUDIO_PLATFORM_ORIGIN") != "https://test.oceanway.tech" {
		t.Fatal("requires shared test origin")
	}
	var input struct {
		Cookie string `json:"cookie"`
	}
	if json.NewDecoder(io.LimitReader(os.Stdin, 16384)).Decode(&input) != nil || input.Cookie == "" {
		t.Fatal("requires ordinary account session via stdin")
	}
	original := http.DefaultTransport
	http.DefaultTransport = dramaEstimateReadOnlyTransport{original}
	t.Cleanup(func() { http.DefaultTransport = original })
	gateway, err := platformintegration.NewGatewayFromEnv(os.Getenv)
	if err != nil {
		t.Fatal("invalid scoped Platform configuration")
	}
	session := platformclient.SessionContext{Cookie: input.Cookie, Host: "test.oceanway.tech", Origin: "https://test.oceanway.tech"}
	identity, err := gateway.Client.Identity(t.Context(), session)
	if err != nil || identity.Data.User.Username != "w7sample" {
		t.Fatal("requires the ordinary fixture identity")
	}
	user := strconv.Itoa(identity.Data.User.ID)
	s := &Service{studioPlatform: gateway}
	catalog, _, _, err := s.StudioDramaModels(t.Context(), session, user)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Defaults.Text.ModelKey != "gpt-6.2-sol" || catalog.Defaults.Image.ModelKey != "gpt-image-2.6-flare" || catalog.Defaults.Video.ModelKey != "doubao-seedance-2-0-260128" {
		t.Fatal("fixture defaults changed; review the intended model combination")
	}
	var receipts []map[string]any
	for _, ratio := range []string{"9:16", "16:9"} {
		req := DramaEstimateRequest{ChapterCount: 2, WordCount: 2000, EpisodeMode: DramaEpisodeModeChapter, Settings: DramaSettings{Models: catalog.Defaults}}
		req.Settings.AspectRatio, req.Settings.EpisodeSeconds, req.Settings.VideoResolution = ratio, 60, "720p"
		before, _ := json.Marshal(req)
		quote, _, err := s.StudioDramaEstimate(t.Context(), session, user, req)
		if err != nil {
			t.Fatal(err)
		}
		if !quote.Priced || quote.MinMicrocredits <= 0 || quote.MaxMicrocredits <= quote.MinMicrocredits || !strings.Contains(quote.Note, "无参考") {
			t.Fatalf("incomplete planning estimate: %+v", quote)
		}
		after, _ := json.Marshal(req)
		if string(before) != string(after) {
			t.Fatal("estimate modified production settings")
		}
		receipts = append(receipts, map[string]any{"aspectRatio": ratio, "estimate": quote, "budgetCredits": (quote.MaxMicrocredits + 999999) / 1000000})
	}
	raw, _ := json.Marshal(map[string]any{"stage": "passed", "models": catalog.Defaults, "scenarios": receipts, "modelSubmissions": 0, "executionGrants": 0, "repository": false})
	fmt.Printf("ESTIMATE_RECEIPT %s\n", raw)
}
