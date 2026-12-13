package handler

import (
	"encoding/json"
	"fmt"
	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"yingce/backend/internal/model"
)

func TestStudioDramaFreeFirstShotHTTP(t *testing.T) {
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
	f := newStudioFixture(t)
	f.workspace = func(w http.ResponseWriter, r *http.Request) {
		id := 101
		if cookie, _ := r.Cookie("platform_session"); cookie != nil && cookie.Value == "bob" {
			id = 202
		}
		space := fmt.Sprintf("personal-%d", id)
		var data any
		switch {
		case strings.HasSuffix(r.URL.Path, "/workspace-selection"):
			data = platformclient.WorkspaceSelection{ActorUserID: id, State: "unset"}
		case strings.HasSuffix(r.URL.Path, "/workspaces"):
			data = platformclient.WorkspacePage{PersonalWorkspaceID: space}
		case strings.HasSuffix(r.URL.Path, "/context"):
			data = platformclient.WorkspaceContext{ID: space, Kind: "personal", Status: "active", ActorUserID: id, Actions: []string{"workspace:read"}}
		default:
			t.Errorf("unexpected workspace read %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
	}
	w := f.request(t, "POST", "/api/dramas", "platform_session=alice", `{"commandId":"free-source","name":"手工草稿","sourceFormat":"script","start":false,"chapters":[{"text":"合成原文"}]}`, 200)
	var draft struct {
		Data struct {
			Project  struct{ ID string }
			Episodes []struct{ ID string }
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &draft); err != nil || len(draft.Data.Episodes) == 0 {
		t.Fatalf("draft: %s %v", w.Body.String(), err)
	}
	var p model.DramaProduction
	var ep model.DramaEpisode
	f.db.Where("project_id = ?", draft.Data.Project.ID).First(&p)
	f.db.Where("id = ?", draft.Data.Episodes[0].ID).First(&ep)
	path := "/api/dramas/" + p.ProjectID + "/episodes/" + ep.ID + "/first-shot"
	body := fmt.Sprintf(`{"commandId":"free-first","expectedProductionRevision":%d,"expectedEpisodeRevision":%d,"scene":"桌前","action":"看书"}`, p.Revision, ep.Revision)
	f.request(t, "POST", path, "", body, 401)
	f.request(t, "POST", path, "platform_session=bob", body, 404)
	first := f.request(t, "POST", path, "platform_session=alice", body, 200)
	second := f.request(t, "POST", path, "platform_session=alice", body, 200)
	var a, b struct {
		Data struct {
			ObjectID        string
			SegmentID       string
			EpisodeRevision int64
			SegmentRevision int64
			Command         struct{ Replayed bool }
		}
	}
	_ = json.Unmarshal(first.Body.Bytes(), &a)
	_ = json.Unmarshal(second.Body.Bytes(), &b)
	if a.Data.ObjectID == "" || b.Data.ObjectID != a.Data.ObjectID || !b.Data.Command.Replayed {
		t.Fatal("original first-shot receipt not recovered")
	}
	insertPath := "/api/dramas/" + p.ProjectID + "/shots/" + a.Data.ObjectID + "/insert"
	insertBody := fmt.Sprintf(`{"commandId":"free-second","position":"after","expectedEpisodeRevision":%d,"expectedSegmentRevision":%d,"expectedSegmentId":%q}`, a.Data.EpisodeRevision, a.Data.SegmentRevision, a.Data.SegmentID)
	request := httptest.NewRequest("POST", "https://studio.example.test"+insertPath, strings.NewReader(insertBody))
	for name, value := range map[string]string{"Cookie": "platform_session=alice", "Origin": "https://studio.example.test", "Content-Type": "application/json", "X-Studio-Identity-Version": "platform-id-v1", "X-Studio-Actor-ID": "101", "X-Studio-Drama-Contract": "1"} {
		request.Header.Set(name, value)
	}
	response := httptest.NewRecorder()
	f.router.ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatalf("free insert route status=%d body=%s", response.Code, response.Body.String())
	}
	features := f.request(t, "GET", "/api/features", "platform_session=alice", "", 200)
	if !strings.Contains(features.Body.String(), `"shot.insert"`) {
		t.Fatal("free insert contract is not advertised")
	}
	var count int64
	f.db.Model(&model.Task{}).Count(&count)
	if count != 0 {
		t.Fatal("free edit created a task")
	}
}
