//go:build studio_drama_browser

package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Manual UI verification uses the real router and isolated PostgreSQL. No
// provider execution is configured; every model request is a test failure.
func TestStudioDramaWorkspaceBrowser(t *testing.T) {
	address := os.Getenv("STUDIO_DRAMA_FIXTURE_ADDR")
	if !strings.HasPrefix(address, "127.0.0.1:") {
		t.Fatal("explicit loopback fixture address required")
	}
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "true")
	f := newStudioFixtureWithProduct(t, "", "drama")
	f.catalog = `{"success":true,"data":{"items":[]}}`
	f.account = func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{
			"version": "oceanway.account-summary.v1", "product": "drama",
			"user":         map[string]any{"id": 101, "status": 1, "display_name": "免费合成账号", "username": "fixture"},
			"workspace":    map[string]any{"id": "personal-101", "name": "个人空间", "kind": "personal", "actor_user_id": 101, "status": "active", "actions": []string{"workspace:read"}},
			"balance":      map[string]any{"state": "ready", "kind": "personal", "available_points": "0", "frozen_points": "0"},
			"applications": []any{},
		}})
	}
	f.materials = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/platform/v1/materials/authorization" {
			_ = json.NewEncoder(w).Encode(map[string]any{"authorization": "mat1.fixture.signature", "expires_at": time.Now().Add(time.Hour).Unix()})
			return
		}
		if r.URL.Path == "/api/platform/v1/materials/access" {
			var input platformclient.AccessRequest
			_ = json.NewDecoder(r.Body).Decode(&input)
			results := make([]platformclient.AccessResult, 0, len(input.Items))
			for _, item := range input.Items {
				preview := "einar.webp"
				if item.AssetID == "fixture-evening-asset" {
					preview = "character-final.webp"
				}
				results = append(results, platformclient.AccessResult{ItemID: item.ItemID, Status: "ready", AssetID: item.AssetID, VersionID: item.VersionID, FileID: item.AssetID + "-file", RequestedVariant: item.Variant, ActualVariant: item.Variant, URL: "https://studio.example.test/__fixture/looks/" + preview, ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), RefreshAt: time.Now().Add(30 * time.Minute).UTC().Format(time.RFC3339), Revision: "fixture-1"})
			}
			_ = json.NewEncoder(w).Encode(platformclient.AccessResponse{Protocol: platformclient.MaterialsProtocol, Results: results})
			return
		}
		w.WriteHeader(404)
	}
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
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
	}
	f.execution = func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("UI navigation submitted a model: %s", r.URL.Path)
		w.WriteHeader(403)
	}
	w := f.request(t, "POST", "/api/dramas", "platform_session=alice", `{"name":"短剧工作区合成验收","sourceFormat":"script","start":false,"chapters":[{"title":"初见","text":"林舟：明天见。\n周宁：我在车站等你。"},{"title":"归程","text":"林舟：我回来了。\n周宁：欢迎回家。"}]}`, 200)
	var created struct {
		Data struct{ Project struct{ ID string } }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	id := created.Data.Project.ID
	if err := f.db.Model(&model.DramaProduction{}).Where("project_id = ?", id).Updates(map[string]any{"status": model.DramaStatusWaiting, "stage": model.DramaStageProduce, "draft_json": "", "bible_json": `{"logline":"两个朋友在车站相约重逢。","tone":"温暖写实"}`}).Error; err != nil {
		t.Fatal(err)
	}
	var episodes []model.DramaEpisode
	f.db.Where("project_id = ?", id).Order("number").Find(&episodes)
	var project model.Project
	if err := f.db.First(&project, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"fixture-role", "fixture-evening"} {
		resource := model.Resource{ID: prefix + "-image", UserID: project.UserID, Provider: "platform", Status: model.ResourceStatusReady, Kind: "image", MimeType: "image/webp", Size: 1}
		binding := model.StudioMaterialReference{ResourceID: resource.ID, UserID: project.UserID, AssetID: prefix + "-asset", VersionID: prefix + "-version", FileID: prefix + "-asset-file", OwnerID: "101", BindingID: prefix + "-binding"}
		if err := f.db.Create(&resource).Error; err != nil {
			t.Fatal(err)
		}
		if err := f.db.Create(&binding).Error; err != nil {
			t.Fatal(err)
		}
	}
	cast := model.DramaCast{ID: "fixture-drama-role", ProjectID: id, Kind: "character", Name: "林舟", Appearance: "蓝色外套、短发", ImageStatus: model.DramaMediaReady, ImageResourceID: "fixture-role-image", Revision: 1}
	look := model.DramaCast{ID: "fixture-evening-look", ParentID: cast.ID, ProjectID: id, Kind: "character", Name: cast.Name, LookName: "晚装", ImageStatus: model.DramaMediaReady, ImageResourceID: "fixture-evening-image", Position: 1, Revision: 1}
	if err := repository.New(f.db).CreateDramaCasts([]model.DramaCast{cast, look}); err != nil {
		t.Fatal(err)
	}
	for _, episode := range episodes {
		if err := f.db.Model(&model.DramaEpisode{}).Where("id = ?", episode.ID).Updates(map[string]any{"stage": model.DramaEpisodeReview, "synopsis": "合成示例，检查编辑与导航", "revision": 1, "shot_count": 2}).Error; err != nil {
			t.Fatal(err)
		}
		for index := range 2 {
			segment := model.DramaSegment{ID: fmt.Sprintf("fixture-segment-%d-%d", episode.Number, index), ProjectID: id, EpisodeID: episode.ID, SegmentIndex: index, VideoPrompt: "c01 2.0s，参考图1站在车站，轻轻挥手。\nc02 3.0s，参考图1说：明天见。", PromptStatus: model.DramaMediaReady, PromptSeconds: 5, Revision: 1}
			if err := f.db.Create(&segment).Error; err != nil {
				t.Fatal(err)
			}
			shot := model.DramaShot{ID: fmt.Sprintf("fixture-shot-%d-%d", episode.Number, index), ProjectID: id, EpisodeID: episode.ID, SegmentIndex: index, Position: index, Speaker: "林舟", Dialogue: "明天见。", Action: "轻轻挥手", ShotSize: "中景", DurationMs: 5000, CastIDsJSON: `["fixture-drama-role"]`}
			if err := f.db.Create(&shot).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__fixture/looks/einar.webp" || r.URL.Path == "/__fixture/looks/character-final.webp" {
			http.ServeFile(w, r, "../../../web/public/welcome/charge/"+strings.TrimPrefix(r.URL.Path, "/__fixture/looks/"))
			return
		}
		if r.URL.Path == "/api/__fixture/drama" {
			var tasks, jobs, commands int64
			var current []model.DramaEpisode
			f.db.Model(&model.Task{}).Count(&tasks)
			f.db.Model(&model.DramaJob{}).Count(&jobs)
			f.db.Model(&model.DramaCommand{}).Count(&commands)
			f.db.Where("project_id = ?", id).Order("number").Find(&current)
			_ = json.NewEncoder(w).Encode(map[string]any{"projectId": id, "episodes": current, "tasks": tasks, "jobs": jobs, "commands": commands})
			return
		}
		r.Host = "studio.example.test"
		r.Header.Set("Origin", "https://studio.example.test")
		if _, err := r.Cookie("platform_session"); err != nil {
			r.AddCookie(&http.Cookie{Name: "platform_session", Value: "alice"})
		}
		f.router.ServeHTTP(w, r)
	}), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			t.Error(err)
		}
	}()
	t.Logf("FREE Studio workspace browser: http://%s; project=%s", address, id)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	_ = server.Close()
}
