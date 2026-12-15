package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"github.com/gin-gonic/gin"
)

func TestStudioNativeSurfaceInventory(t *testing.T) {
	path := os.Getenv("STUDIO_SURFACE_INVENTORY")
	if path == "" {
		t.Skip("explicit audit output path required")
	}
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "true")
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "true")
	f := newStudioFixture(t)
	type route struct {
		Method  string
		Path    string
		Handler string
	}
	rows := []route{}
	for _, entry := range f.router.Routes() {
		rows = append(rows, route{entry.Method, entry.Path, entry.Handler})
	}
	raw, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestStudioRegistersOriginalDramaOperations(t *testing.T) {
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "true")
	f := newStudioFixture(t)
	original := gin.New()
	registerDramaEditRoutes(original.Group("/api"), f.svc)
	registerDramaExecutionRoutes(original.Group("/api"), f.svc)
	registered := make(map[string]bool)
	for _, route := range f.router.Routes() {
		registered[route.Method+" "+route.Path] = true
	}
	for _, route := range original.Routes() {
		if !registered[route.Method+" "+route.Path] {
			t.Errorf("original operation not registered: %s %s", route.Method, route.Path)
			continue
		}
		parts := strings.Split(route.Path, "/")
		for i, part := range parts {
			if strings.HasPrefix(part, ":") {
				parts[i] = "missing"
			}
		}
		f.request(t, route.Method, strings.Join(parts, "/"), "", "{}", 401)
	}
	f.request(t, "GET", "/api/voice-profiles", "", "", 401)
	f.request(t, "GET", "/api/voice-profiles", "platform_session=alice", "", 200)
}

func TestStudioNativeDraftMaterialsAndPresets(t *testing.T) {
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "true")
	f := newStudioFixture(t)
	const alice, bob = "platform_session=alice", "platform_session=bob"
	create := func(name string) string {
		w := f.request(t, "POST", "/api/dramas", alice, `{"name":"`+name+`","sourceFormat":"script","start":false,"chapters":[{"text":"合成文本"}]}`, 200)
		var result struct {
			Data struct{ Project struct{ ID string } }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data.Project.ID
	}
	source, target := create("source"), create("target")
	castPath := "/api/dramas/" + source + "/cast"
	body := `{"kind":"character","name":"合成角色","appearance":"蓝色衣服","category":"主角"}`
	f.request(t, "POST", castPath, bob, body, 404)
	w := f.request(t, "POST", castPath, alice, body, 200)
	var created struct {
		Data struct{ Cast struct{ ID string } }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	f.request(t, "POST", castPath+"/"+created.Data.Cast.ID+"/image-prompt", alice, `{}`, 200)
	importJSON, _ := json.Marshal(map[string]any{"sourceProjectId": source, "castIds": []string{created.Data.Cast.ID}})
	for range 2 {
		f.request(t, "POST", "/api/dramas/"+target+"/cast/import", alice, string(importJSON), 200)
	}
	var count int64
	if err := f.db.Table("drama_casts").Where("project_id = ?", target).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("import repeated %d %v", count, err)
	}
	var settingsJSON string
	if err := f.db.Table("drama_productions").Select("settings_json").Where("project_id = ?", target).Scan(&settingsJSON).Error; err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal([]byte(settingsJSON), &settings); err != nil {
		t.Fatal(err)
	}
	presetBody, _ := json.Marshal(map[string]any{"name": "原生方案", "settings": settings, "budgetMicrocredits": 10000000})
	w = f.request(t, "POST", "/api/dramas/settings-presets", alice, string(presetBody), 200)
	var preset struct{ Data struct{ ID string } }
	if err := json.Unmarshal(w.Body.Bytes(), &preset); err != nil {
		t.Fatal(err)
	}
	f.request(t, "GET", "/api/dramas/settings-presets", alice, "", 200)
	f.request(t, "PATCH", "/api/dramas/settings-presets/"+preset.Data.ID, bob, `{"name":"other"}`, 404)
	f.request(t, "PATCH", "/api/dramas/settings-presets/"+preset.Data.ID, alice, `{"name":"renamed"}`, 200)
	f.request(t, "DELETE", "/api/dramas/settings-presets/"+preset.Data.ID, alice, "", 200)
	if err := f.db.Table("tasks").Count(&count).Error; err != nil || count != 0 {
		t.Fatal("draft actions dispatched a task")
	}
}

func TestStudioDramaRemainingQuoteRoute(t *testing.T) {
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
	f := newStudioFixture(t)
	studioWorkspaceFixture(f, "unset")
	const alice = "platform_session=alice"
	draft := f.request(t, "POST", "/api/dramas", alice, `{"name":"估价","commandId":"quote-draft","sourceFormat":"script","start":false,"chapters":[{"text":"合成文本"}]}`, 200)
	var created struct {
		Data struct{ Project struct{ ID string } }
	}
	if err := json.Unmarshal(draft.Body.Bytes(), &created); err != nil || created.Data.Project.ID == "" {
		t.Fatalf("create draft: %v", err)
	}
	path := "/api/dramas/" + created.Data.Project.ID + "/remaining-estimate"
	f.request(t, "POST", path, alice, "{}", http.StatusBadRequest)
	f.request(t, "POST", path, "platform_session=bob", `{"version":"obsolete"}`, http.StatusNotFound)
	r := httptest.NewRequest("POST", "https://studio.example.test"+path, strings.NewReader(`{"version":"obsolete"}`))
	r.Header.Set("Cookie", alice)
	r.Header.Set("Origin", "https://studio.example.test")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Studio-Identity-Version", "platform-id-v1")
	r.Header.Set("X-Studio-Actor-ID", "101")
	r.Header.Set(dramaEditorContractHeader, "1")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	if w.Code != http.StatusConflict || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("stale quote: %d %s", w.Code, w.Body.String())
	}
}

func TestStudioDramaFreeEditingDoesNotDispatch(t *testing.T) {
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "false")
	f := newStudioFixture(t)
	studioWorkspaceFixture(f, "unset")
	f.execution = func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("free editing reached model execution: %s", r.URL.Path)
		w.WriteHeader(http.StatusForbidden)
	}
	request := func(method, path string, input any, want int) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "https://studio.example.test"+path, strings.NewReader(string(body)))
		for name, value := range map[string]string{"Cookie": "platform_session=alice", "Origin": "https://studio.example.test", "Content-Type": "application/json", "X-Studio-Identity-Version": "platform-id-v1", "X-Studio-Actor-ID": "101", dramaEditorContractHeader: "1"} {
			r.Header.Set(name, value)
		}
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s = %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	draft := request("POST", "/api/dramas", gin.H{"commandId": "free-edit-draft", "name": "手工资料", "sourceFormat": "script", "episodeMode": "chapter", "start": false, "chapters": []gin.H{{"text": "角色走入房间。"}}}, 200)
	var created struct {
		Data struct {
			Project  model.Project
			Episodes []model.DramaEpisode
		}
	}
	if err := json.Unmarshal(draft.Body.Bytes(), &created); err != nil || created.Data.Project.ID == "" || len(created.Data.Episodes) == 0 {
		t.Fatalf("draft response: %s %v", draft.Body.String(), err)
	}
	projectID := created.Data.Project.ID
	base := "/api/dramas/" + projectID
	castBody := gin.H{"commandId": "free-edit-cast", "kind": "character", "name": "角色", "appearance": "蓝色外套"}
	f.request(t, "POST", base+"/cast", "", `{}`, http.StatusUnauthorized)
	castResponse := request("POST", base+"/cast", castBody, 200)
	var castResult struct {
		Data struct {
			model.DramaCast
			Command struct{ State string }
		}
	}
	if err := json.Unmarshal(castResponse.Body.Bytes(), &castResult); err != nil || castResult.Data.ID == "" || castResult.Data.Kind != "character" || castResult.Data.Command.State != "applied" {
		t.Fatalf("cast command must return the direct cast object used by the editor: %s %v", castResponse.Body.String(), err)
	}
	var cast model.DramaCast
	if err := f.db.Where("project_id = ?", projectID).First(&cast).Error; err != nil {
		t.Fatal(err)
	}
	castEdit := gin.H{"expectedRevision": cast.Revision, "name": "新角色名"}
	preview := request("POST", base+"/actions/preview", gin.H{"operation": "cast.edit", "target": gin.H{"castId": cast.ID}, "input": gin.H{"edit": gin.H{"cast": castEdit}}, "dispatchPolicy": "selected_only"}, 200)
	var checked struct {
		Data struct {
			Allowed   bool
			PreviewID string
			Pricing   struct{ Kind string }
		}
	}
	if err := json.Unmarshal(preview.Body.Bytes(), &checked); err != nil || !checked.Data.Allowed || checked.Data.PreviewID == "" || checked.Data.Pricing.Kind != "no_generation" {
		t.Fatalf("free save preview: %s %v", preview.Body.String(), err)
	}
	castEdit["commandId"], castEdit["previewId"] = "free-edit-cast-name", checked.Data.PreviewID
	request("PATCH", base+"/cast/"+cast.ID, castEdit, 200)
	// The name lives on the native asset. Read the same projection as a reopened project.
	savedCast, err := repository.NewStudio(f.db).DramaCast(projectID, cast.ID)
	if err != nil || savedCast.AssetID == "" || savedCast.AssetID != cast.AssetID || savedCast.Name != "新角色名" || savedCast.ImageStatus != model.DramaMediaDraft {
		t.Fatalf("cast edit not persisted as a draft: %+v %v", savedCast, err)
	}
	var chapter model.ProjectUnit
	if err := f.db.Where("project_id = ? AND kind = ?", projectID, model.ProjectUnitKindChapter).First(&chapter).Error; err != nil {
		t.Fatal(err)
	}
	request("PATCH", base+"/chapters/"+chapter.ID, gin.H{"commandId": "free-edit-chapter", "expectedRevision": chapter.Revision, "title": "修改后的原文", "text": "角色走入房间并打开书。"}, 200)
	if err := f.db.First(&chapter, "id = ?", chapter.ID).Error; err != nil || chapter.SourceText != "角色走入房间并打开书。" {
		t.Fatalf("chapter edit not persisted: %+v %v", chapter, err)
	}
	var production model.DramaProduction
	var episode model.DramaEpisode
	if err := f.db.First(&production, "project_id = ?", projectID).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.First(&episode, "id = ?", created.Data.Episodes[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	request("POST", base+"/episodes/"+episode.ID+"/first-shot", gin.H{"commandId": "free-edit-first-shot", "expectedProductionRevision": production.Revision, "expectedEpisodeRevision": episode.Revision, "scene": "书房", "action": "打开书"}, 200)
	var shot model.DramaShot
	var segment model.DramaSegment
	if err := f.db.First(&shot, "episode_id = ?", episode.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.First(&segment, "episode_id = ?", episode.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.First(&episode, "id = ?", episode.ID).Error; err != nil {
		t.Fatal(err)
	}
	request("PATCH", base+"/shots/"+shot.ID, gin.H{"commandId": "free-edit-shot", "expectedEpisodeRevision": episode.Revision, "expectedSegmentRevision": segment.Revision, "expectedSegmentId": segment.ID, "action": "翻开第二页"}, 200)
	if err := f.db.First(&shot, "id = ?", shot.ID).Error; err != nil || shot.Action != "翻开第二页" {
		t.Fatalf("shot edit not persisted: %+v %v", shot, err)
	}
	request("POST", base+"/start", gin.H{}, http.StatusNotImplemented)
	request("POST", base+"/cast/"+cast.ID+"/regenerate", gin.H{}, http.StatusNotImplemented)
	request("POST", base+"/episodes/"+episode.ID+"/segments/generate", gin.H{}, http.StatusNotImplemented)
	request("POST", base+"/actions/preview", gin.H{"operation": "cast.regenerate"}, http.StatusNotImplemented)
	for _, table := range []any{&model.Task{}, &model.DramaJob{}} {
		var count int64
		if err := f.db.Model(table).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("free editing created work in %T: count=%d err=%v", table, count, err)
		}
	}
	if err := f.db.First(&production, "project_id = ?", projectID).Error; err != nil || production.Status != model.DramaStatusDraft {
		t.Fatalf("free editing started production: %+v %v", production, err)
	}
}
