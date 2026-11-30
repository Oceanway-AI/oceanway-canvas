package handler

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestStudioPersonalPickerUsesOnlyAuthenticatedProduct(t *testing.T) {
	f := newStudioFixture(t)
	studioWorkspaceFixture(f, "unset")
	calls := 0
	base := strings.Repeat("a", 64)
	f.picker = func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "GET" || r.Header.Get("X-Platform-Product-Key") != "fixture.secret" || r.Header.Get("Cookie") == "" || r.URL.Query().Get("base_revision") != base {
			t.Error("lost signed caller, session or version")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Add("Set-Cookie", "picker_nonce=next; Secure; HttpOnly")
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"version": "picker-media.v2", "revision": base, "scope_revision": base, "base": base, "unchanged": true, "item_count": 0, "form_count": 0}})
	}
	const path = "/api/model-catalog/media-snapshot"
	f.request(t, "GET", path, "", "", 401)
	f.request(t, "GET", path+"?workspace_id=team_alpha", "platform_session=alice", "", 400)
	got := f.request(t, "GET", path+"?base_revision="+base, "platform_session=alice", "", 200)
	if calls != 1 || !strings.Contains(got.Body.String(), `"unchanged":true`) || got.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(strings.Join(got.Header().Values("Set-Cookie"), ";"), "picker_nonce=") {
		t.Fatal("lost private scoped snapshot response")
	}
	studioWorkspaceFixture(f, "available")
	f.request(t, "GET", path, "platform_session=alice", "", 403)
	if calls != 1 {
		t.Fatal("unsupported workspace reached picker")
	}
}

func TestStudioSummaryAndDetailUseAuthenticatedHTTP(t *testing.T) {
	f := newStudioFixture(t)
	f.catalog = `{"success":true,"data":{"items":[{"model_name":"text-model","model_type":"text","invocation_status":"published_text","supported_protocols":["openai-chat"],"price":{"status":"available","version":"p1","rates":{"input":"0.00000000123456789"}},"media_generation_profile":{"extension":9007199254740993}}]}}`
	page := f.request(t, "GET", "/api/model-catalog/summaries?limit=20", "platform_session=alice", "", 200)
	if strings.Contains(page.Body.String(), "media_generation_profile") || !strings.Contains(page.Body.String(), `"state":"summary"`) || page.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("summary leaked profile or lost cache isolation: cache=%q body=%s", page.Header().Get("Cache-Control"), page.Body.String())
	}
	if !strings.Contains(page.Header().Get("Set-Cookie"), "catalog_nonce=") {
		t.Fatal("catalog cookie rotation was lost")
	}
	detail := f.request(t, "GET", "/api/model-catalog/detail?model_name=text-model&expected_price_version=p1", "platform_session=alice", "", 200)
	if !strings.Contains(detail.Body.String(), "9007199254740993") || !strings.Contains(detail.Body.String(), "0.00000000123456789") || !strings.Contains(detail.Body.String(), `"state":"detail"`) {
		t.Fatal("detail lost exact extensions, prices or detail state")
	}
	f.request(t, "GET", "/api/model-catalog/detail?model_name=text-model&expected_price_version=old", "platform_session=alice", "", 409)
	reads := f.catalogCalls
	f.request(t, "GET", "/api/model-catalog/summaries", "", "", 401)
	f.request(t, "GET", "/api/model-catalog/detail?model_name=text-model&expected_price_version=p1", "", "", 401)
	if f.catalogCalls != reads {
		t.Fatal("anonymous read reached platform")
	}
	f.request(t, "GET", "/api/model-catalog/summaries?limit=51", "platform_session=alice", "", 400)
	f.request(t, "GET", "/api/model-catalog/detail?model_name=text-model", "platform_session=alice", "", 400)
}
