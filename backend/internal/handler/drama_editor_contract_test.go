package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

func TestStudioDramaFeaturesReflectRegisteredAndBudgetedOperations(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(strconv.FormatBool(enabled), func(t *testing.T) {
			t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
			t.Setenv("STUDIO_NATIVE_PAID_GENERATION", strconv.FormatBool(enabled))
			t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", strconv.FormatBool(enabled))
			f := newStudioFixture(t)
			features, err := studioFeatures(f.svc)
			if err != nil {
				t.Fatal(err)
			}
			for _, op := range []string{"draft.create", "draft.save", "project.delete", "production.mode", "shot.first", "cast.edit"} {
				if !slices.Contains(features.DramaEditor.CommandOperations, op) {
					t.Fatalf("missing free operation %s", op)
				}
			}
			for _, op := range []string{"production.start", "segment.generate", "media.release"} {
				if slices.Contains(features.DramaEditor.CommandOperations, op) != enabled {
					t.Fatalf("operation %s advertised outside registered scope", op)
				}
			}
			if !enabled && len(features.DramaEditor.ScopedOperations) != 0 {
				t.Fatal("generation scope advertised while execution routes are closed")
			}
		})
	}
}

func TestStudioDramaCommandHTTPRecovery(t *testing.T) {
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "true")
	f := newStudioFixture(t)
	f.workspace = func(w http.ResponseWriter, r *http.Request) {
		var data any
		switch r.URL.Path {
		case "/api/platform/v1/me/workspace-selection":
			data = platformclient.WorkspaceSelection{ActorUserID: 101, State: "unset"}
		case "/api/platform/v1/me/workspaces":
			data = platformclient.WorkspacePage{PersonalWorkspaceID: "personal-101"}
		case "/api/platform/v1/workspaces/personal-101/context":
			data = platformclient.WorkspaceContext{ID: "personal-101", Kind: "personal", Status: "active", ActorUserID: 101, Actions: []string{"workspace:read"}}
		default:
			t.Errorf("unexpected workspace read: %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
	}
	request := func(method, path, body, version string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "https://studio.example.test"+path, strings.NewReader(body))
		r.Header.Set("Cookie", "platform_session=alice")
		r.Header.Set("Origin", "https://studio.example.test")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Studio-Identity-Version", "platform-id-v1")
		r.Header.Set("X-Studio-Actor-ID", "101")
		r.Header.Set(dramaEditorContractHeader, version)
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s = %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	request("POST", "/api/dramas", `{}`, "99", 409)
	request("POST", "/api/dramas", `{}`, "1", 428)
	body := `{"commandId":"draft-http-one","name":"合成草稿","sourceFormat":"script","episodeMode":"chapter","start":false,"chapters":[{"text":"纯合成原文"}]}`
	first := request("POST", "/api/dramas", body, "1", 200)
	var result struct {
		Data struct {
			Project struct{ ID string }
			Command struct{ Replayed bool }
		}
	}
	if err := json.Unmarshal(first.Body.Bytes(), &result); err != nil || result.Data.Project.ID == "" || result.Data.Command.Replayed {
		t.Fatalf("create receipt: %s %v", first.Body.String(), err)
	}
	project := result.Data.Project.ID
	request("GET", "/api/dramas/commands/draft-http-one", "", "1", 200)
	second := request("POST", "/api/dramas", body, "1", 200)
	if err := json.Unmarshal(second.Body.Bytes(), &result); err != nil || result.Data.Project.ID != project || !result.Data.Command.Replayed {
		t.Fatalf("replayed receipt: %s %v", second.Body.String(), err)
	}
	request("POST", "/api/dramas", strings.Replace(body, "合成草稿", "changed", 1), "1", 409)
	request("PUT", "/api/dramas/"+project+"/draft", body, "1", 428)
	request("PATCH", "/api/dramas/"+project+"/settings", `{}`, "1", 400)
	chaptersResponse := request("GET", "/api/dramas/"+project+"/chapters", "", "1", 200)
	var chapters struct {
		Data struct {
			Chapters []struct {
				ID       string
				Revision int64
			}
		}
	}
	if err := json.Unmarshal(chaptersResponse.Body.Bytes(), &chapters); err != nil || len(chapters.Data.Chapters) != 1 {
		t.Fatalf("chapters response: %s %v", chaptersResponse.Body.String(), err)
	}
	chapterID := chapters.Data.Chapters[0].ID
	edit := `{"commandId":"chapter-edit-one","expectedRevision":0,"title":"第一标题"}`
	request("PATCH", "/api/dramas/"+project+"/chapters/"+chapterID, edit, "1", 200)
	request("PATCH", "/api/dramas/"+project+"/chapters/"+chapterID, `{"expectedRevision":1,"title":"之后的标题"}`, "", 200)
	current := request("PATCH", "/api/dramas/"+project+"/chapters/"+chapterID, edit, "1", 200)
	var applied struct {
		Data struct {
			SupersededSinceApply bool
			Receipt              struct{ Revision int64 }
			Chapter              struct {
				Revision int64
				Title    string
			}
		}
	}
	if err := json.Unmarshal(current.Body.Bytes(), &applied); err != nil || !applied.Data.SupersededSinceApply || applied.Data.Receipt.Revision != 1 || applied.Data.Chapter.Revision != 2 || applied.Data.Chapter.Title != "之后的标题" {
		t.Fatalf("original receipt must be distinct from a newer current object: %s %v", current.Body.String(), err)
	}
	request("DELETE", "/api/dramas/"+project+"/shots/missing?expectedRevision=bad", "", "", 400)
	cast := `{"commandId":"cast-http-one","kind":"character","name":"角色","appearance":"蓝色外套"}`
	for range 2 {
		request("POST", "/api/dramas/"+project+"/cast", cast, "1", 200)
	}
	encode := func(value any) string {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	var castRow model.DramaCast
	if err := f.db.Where("project_id = ?", project).First(&castRow).Error; err != nil {
		t.Fatal(err)
	}
	castPath := "/api/dramas/" + project + "/cast/" + castRow.ID
	castEdit := encode(map[string]any{"commandId": "cast-edit-http", "expectedRevision": castRow.Revision, "name": "改名角色"})
	request("PATCH", castPath, castEdit, "1", 200)
	request("PATCH", castPath, encode(map[string]any{"expectedRevision": castRow.Revision + 1, "name": "后来名称"}), "", 200)
	castReplay := request("PATCH", castPath, castEdit, "1", 200)
	var castResult struct {
		Data struct {
			SupersededSinceApply bool
			Cast                 model.DramaCast
			Receipt              struct{ Revision int64 }
			Command              struct{ Replayed bool }
		}
	}
	if err := json.Unmarshal(castReplay.Body.Bytes(), &castResult); err != nil || !castResult.Data.SupersededSinceApply || !castResult.Data.Command.Replayed || castResult.Data.Cast.Name != "后来名称" || castResult.Data.Receipt.Revision != castRow.Revision+1 {
		t.Fatalf("cast replay must retain receipt and project current data: %s %v", castReplay.Body.String(), err)
	}
	lookCreate := encode(map[string]any{"commandId": "look-create-http", "parentRevision": castResult.Data.Cast.Revision, "lookName": "出门造型", "appearance": "白色外套"})
	lookFirst := request("POST", castPath+"/looks", lookCreate, "1", 200)
	lookSecond := request("POST", castPath+"/looks", lookCreate, "1", 200)
	var lookA, lookB struct {
		Data struct {
			Cast    model.DramaCast
			Parent  model.DramaCast
			Command struct{ Replayed bool }
		}
	}
	if err := json.Unmarshal(lookFirst.Body.Bytes(), &lookA); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(lookSecond.Body.Bytes(), &lookB); err != nil || lookA.Data.Cast.ID == "" || lookA.Data.Cast.ID != lookB.Data.Cast.ID || !lookB.Data.Command.Replayed || lookA.Data.Parent.Revision != castResult.Data.Cast.Revision+1 {
		t.Fatalf("look create duplicated or missing parent revision: %s %v", lookSecond.Body.String(), err)
	}
	var production model.DramaProduction
	if err := f.db.Where("project_id = ?", project).First(&production).Error; err != nil {
		t.Fatal(err)
	}
	settings := encode(map[string]any{"commandId": "settings-noop-http", "expectedRevision": production.Revision})
	for range 2 {
		request("PATCH", "/api/dramas/"+project+"/settings", settings, "1", 200)
	}
	if err := f.db.Model(&model.DramaProduction{}).Where("project_id = ?", project).Updates(map[string]any{"status": model.DramaStatusWaiting, "stage": model.DramaStageProduce, "plan_done": true, "draft_json": ""}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Where("project_id = ?", project).First(&production).Error; err != nil {
		t.Fatal(err)
	}
	addEpisode := encode(map[string]any{"commandId": "add-episode-http", "expectedProductionRevision": production.Revision, "sourceFormat": "script", "title": "新集", "text": "周宁：欢迎回来。"})
	added := request("POST", "/api/dramas/"+project+"/episodes", addEpisode, "1", 200)
	var structure struct {
		Data struct {
			ObjectID           string
			EpisodeIDs         []string
			ProductionRevision int64
			Deleted            bool
			Command            struct{ Replayed bool }
		}
	}
	if err := json.Unmarshal(added.Body.Bytes(), &structure); err != nil || len(structure.Data.EpisodeIDs) != 1 {
		t.Fatalf("structure receipt: %s %v", added.Body.String(), err)
	}
	newID := structure.Data.ObjectID
	addReplay := request("POST", "/api/dramas/"+project+"/episodes", addEpisode, "1", 200)
	if err := json.Unmarshal(addReplay.Body.Bytes(), &structure); err != nil || !structure.Data.Command.Replayed || structure.Data.ObjectID != newID {
		t.Fatalf("create replay: %s %v", addReplay.Body.String(), err)
	}
	var newEpisode model.DramaEpisode
	if err := f.db.Where("id = ?", newID).First(&newEpisode).Error; err != nil {
		t.Fatal(err)
	}
	deleteParams := url.Values{"commandId": {"delete-episode-http"}, "expectedProductionRevision": {strconv.FormatInt(structure.Data.ProductionRevision, 10)}, "expectedRevision": {strconv.FormatInt(newEpisode.Revision, 10)}}
	deletePath := "/api/dramas/" + project + "/episodes/" + newID + "?" + deleteParams.Encode()
	request("DELETE", deletePath, "", "1", 200)
	deletedReplay := request("DELETE", deletePath, "", "1", 200)
	if err := json.Unmarshal(deletedReplay.Body.Bytes(), &structure); err != nil || !structure.Data.Command.Replayed || !structure.Data.Deleted || structure.Data.ObjectID != newID {
		t.Fatalf("delete replay after target removal: %s %v", deletedReplay.Body.String(), err)
	}
	if err := f.db.Where("project_id = ?", project).First(&production).Error; err != nil {
		t.Fatal(err)
	}
	pause := encode(map[string]any{"commandId": "mode-http", "mode": "manual", "expectedProductionRevision": production.Revision, "dispatchPolicy": "selected_only"})
	for range 2 {
		request("POST", "/api/dramas/"+project+"/mode", pause, "1", 200)
	}
	continueBody := encode(map[string]any{"commandId": "continue-no-root-http", "expectedProductionRevision": production.Revision, "dispatchPolicy": "resume_project"})
	request("POST", "/api/dramas/"+project+"/start", continueBody, "1", 501)
	request("POST", "/api/dramas/"+project+"/pause", continueBody, "1", 501)
	request("GET", "/api/dramas/commands/continue-no-root-http?projectId="+project, "", "1", 404)
	var projects, casts, tasks int64
	f.db.Model(&model.Project{}).Where("id = ?", project).Count(&projects)
	f.db.Model(&model.DramaCast{}).Where("project_id = ?", project).Count(&casts)
	f.db.Model(&model.Task{}).Where("project_id = ?", project).Count(&tasks)
	if projects != 1 || casts != 2 || tasks != 0 {
		t.Fatalf("duplicate effects: projects=%d casts=%d tasks=%d", projects, casts, tasks)
	}
	if err := f.db.Where("id = ?", chapterID).Delete(&model.ProjectUnit{}).Error; err != nil {
		t.Fatal(err)
	}
	unavailable := request("PATCH", "/api/dramas/"+project+"/chapters/"+chapterID, edit, "1", 200)
	var savedOnly struct {
		Data struct {
			Saved              bool
			CurrentUnavailable bool
			Command            struct {
				State    string
				Replayed bool
			}
		}
	}
	if err := json.Unmarshal(unavailable.Body.Bytes(), &savedOnly); err != nil || !savedOnly.Data.Saved || !savedOnly.Data.CurrentUnavailable || savedOnly.Data.Command.State != "applied" || !savedOnly.Data.Command.Replayed {
		t.Fatalf("current projection failure must retain original committed receipt: %s %v", unavailable.Body.String(), err)
	}
}
