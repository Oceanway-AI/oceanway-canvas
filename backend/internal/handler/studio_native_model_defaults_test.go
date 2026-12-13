package handler

import (
	"encoding/json"
	"testing"
)

func TestStudioDramaDefaultUsesPlatformFlag(t *testing.T) {
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	f := newStudioFixture(t)
	const alice = "platform_session=alice"
	for _, preferred := range []string{"second", ""} {
		items := []map[string]any{}
		for _, name := range []string{"first", "second"} {
			items = append(items, map[string]any{"model_name": name, "model_type": "text", "invocation_status": "published_text", "is_default": name == preferred, "supported_protocols": []string{"openai-chat"}, "price": map[string]string{"status": "available", "version": "p1"}})
		}
		raw, _ := json.Marshal(map[string]any{"success": true, "data": map[string]any{"items": items}})
		f.catalog = string(raw)
		w := f.request(t, "GET", "/api/dramas/models", alice, "", 200)
		var view struct {
			Data struct {
				Defaults struct{ Text struct{ ModelKey string } }
				Options  struct{ Text []any }
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || len(view.Data.Options.Text) != 2 || view.Data.Defaults.Text.ModelKey != preferred {
			t.Fatalf("wanted %q, got %s (%v)", preferred, w.Body.String(), err)
		}
		full, calls := f.fullCatalogCalls, f.catalogCalls
		f.request(t, "GET", "/api/dramas/models", alice, "", 200)
		if f.fullCatalogCalls != full || f.catalogCalls != calls+1 {
			t.Fatal("warm catalog must validate the revision without fetching full profiles")
		}
	}
	f.request(t, "GET", "/api/dramas/models", "platform_session=bob", "", 200)
	if f.fullCatalogCalls != 3 {
		t.Fatal("changed defaults and a different actor each require their own full catalog")
	}
	f.revoked = true
	f.request(t, "GET", "/api/dramas/models", alice, "", 401)
}
