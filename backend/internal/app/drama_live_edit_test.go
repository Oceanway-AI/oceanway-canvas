package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

// Existing PostgreSQL command fixture; all external model calls are forbidden.
func TestDramaPageAgentAndCanvasEditShareObjects(t *testing.T) {
	t.Run("layout does not create a second business draft", func(t *testing.T) {
		before := map[string]any{"nodes": []any{map[string]any{"id": "bound", "x": 1, "metadata": map[string]any{"dramaBinding": map[string]any{"id": "cast", "field": "name"}, "content": "苏禾"}}}}
		raw, _ := json.Marshal(before)
		var after map[string]any
		_ = json.Unmarshal(raw, &after)
		node := creationMaps(after["nodes"])[0]
		node["x"] = 2
		if err := validateAgentDramaCanvasMutation(before, after); err != nil {
			t.Fatal(err)
		}
		node["metadata"].(map[string]any)["content"] = "另一个名字"
		if err := validateAgentDramaCanvasMutation(before, after); err == nil {
			t.Fatal("generic node tool forked business content")
		}
	})
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	s := f.s
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected provider request: %s", r.URL.Path)
		w.WriteHeader(500)
	}))
	defer server.Close()
	env := map[string]string{"STUDIO_PLATFORM_PRODUCT": "drama", "STUDIO_PLATFORM_ORIGIN": server.URL, "STUDIO_PLATFORM_PRODUCT_KEY": "fixture-only", "STUDIO_PUBLIC_ORIGIN": "https://studio.example.test", "STUDIO_PLATFORM_SESSION_HOSTS": "studio.example.test", "STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://studio.example.test"}
	gateway, err := platformintegration.NewGatewayFromEnv(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	s.studioPlatform = gateway
	page := &AgentPageContext{Kind: "drama", ProjectID: f.project, View: "board", EpisodeID: f.episode, SegmentID: f.segment.ID}
	if err := s.validateAgentDramaPage("1", page, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.validateAgentDramaPage("other", page, nil); err == nil {
		t.Fatal("foreign owner accepted")
	}
	if err := s.validateAgentDramaPage("1", page, &model.CanvasProject{ProjectID: "other"}); err == nil {
		t.Fatal("wrong canvas accepted")
	}
	request := CloudAgentRequest{PageContext: page, PermissionMode: "auto", IdempotencyKey: "page-agent-fixture", DramaLinked: true, DramaCommandScope: &dramaCommandScope{Owner: "1", Product: "drama", Workspace: "personal-1"}}
	raw, _ := json.Marshal(map[string]any{"cloudAgent": cloudAgentState{Version: 1, Request: request}})
	id := cloudAgentID("1", request.IdempotencyKey)
	task := model.Task{ID: id, UserID: "1", Operation: cloudAgentOperation, Type: "canvas_text", Status: model.TaskStatusRunning, PlatformProduct: "drama", InputJSON: string(raw)}
	if err := f.db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	state := &cloudAgentRuntime{RuntimeRunID: id, Request: request}
	read := cloudAgentCall{ID: "read"}
	read.Function.Arguments = `{}`
	value, err := cloudAgentHandleDramaGetContext(s.repo, "1", state, read, s)
	if err != nil {
		t.Fatal(err)
	}
	if value.(map[string]any)["selection"].(*AgentPageContext).SegmentID != f.segment.ID {
		t.Fatal("selection not hydrated")
	}
	facts := value.(map[string]any)
	if _, ok := facts["drama"].(map[string]any)["revision"]; !ok {
		t.Fatal("production revision unavailable to shared commands")
	}
	chapters := facts["chapters"].([]DramaChapterRef)
	if len(chapters) == 0 {
		t.Fatal("source chapter index missing")
	}
	read.Function.Arguments = fmt.Sprintf(`{"chapterId":%q}`, chapters[0].ID)
	source, err := cloudAgentHandleDramaGetContext(s.repo, "1", state, read, s)
	if err != nil || source.(map[string]any)["chapter"].(map[string]any)["sourceText"] == "" {
		t.Fatalf("project source unavailable: %v", err)
	}
	edit := cloudAgentCall{ID: "edit-title"}
	edit.Function.Arguments = fmt.Sprintf(`{"kind":"episode","id":%q,"patch":{"title":"从画布继续","expectedRevision":2}}`, f.episode)
	edit.Function.Name = "drama_edit"
	binding, ok := cloudAgentRegistry().Lookup(edit.Function.Name)
	if !ok || binding.Handler.ServiceWrite == nil || binding.Handler.Preview == nil {
		t.Fatal("missing drama edit binding")
	}
	if _, err := cloudAgentReadTool(s.repo, "1", state, edit, s); err == nil {
		t.Fatal("read dispatch accepted a write")
	}
	card, err := binding.Handler.Preview(s.repo, "1", "", edit)
	if err != nil || len(card.Items) != 1 || card.Items[0].NodeID != f.episode || len(card.Items[0].Fields) != 1 || card.Items[0].Fields[0] != "title" {
		t.Fatalf("approval preview: %+v %v", card, err)
	}
	original, err := s.repo.DramaEpisode(f.project, f.episode)
	if err != nil || original.Revision != 2 {
		t.Fatal("preview mutated the episode")
	}
	malformed := edit
	malformed.Function.Arguments = `{"kind":"segment","episodeId":"episode","patch":{"videoPromptOverride":"edit"}}`
	if _, err := binding.Handler.Preview(s.repo, "1", "", malformed); err == nil {
		t.Fatal("accepted missing target and version")
	}
	if _, err := binding.Handler.ServiceWrite(s, "1", state, edit); err != nil {
		t.Fatal(err)
	}
	if _, err := binding.Handler.ServiceWrite(s, "1", state, edit); err != nil {
		t.Fatalf("replay: %v", err)
	}
	episode, _ := s.repo.DramaEpisode(f.project, f.episode)
	if episode.Title != "从画布继续" || episode.Revision != 3 {
		t.Fatalf("edit/replay: %+v", episode)
	}
	// The same original episode command reorders existing shots, keeps media,
	// and rejects stale or incomplete sets without enqueuing work.
	shot := model.DramaShot{ID: "second-shot", ProjectID: f.project, EpisodeID: f.episode, SegmentIndex: 0, Position: 1, DurationMs: 5000}
	if err := f.db.Create(&shot).Error; err != nil {
		t.Fatal(err)
	}
	edit.ID = "reorder"
	edit.Function.Arguments = fmt.Sprintf(`{"kind":"episode","id":%q,"patch":{"expectedRevision":3,"shotOrder":{"segmentId":%q,"expectedSegmentRevision":3,"ids":["second-shot","candidate-shot"]}}}`, f.episode, f.segment.ID)
	if _, err := binding.Handler.ServiceWrite(s, "1", state, edit); err != nil {
		t.Fatal(err)
	}
	shots, _ := s.repo.DramaShots(f.episode)
	if len(shots) != 2 || shots[0].ID != "second-shot" {
		t.Fatalf("order: %+v", shots)
	}
	segment, _ := s.repo.DramaSegment(f.project, f.segment.ID)
	if segment.VideoResourceID != "old-video" {
		t.Fatal("reorder deleted old media")
	}
	edit.ID = "stale-order"
	if _, err := binding.Handler.ServiceWrite(s, "1", state, edit); err == nil {
		t.Fatal("stale edit accepted")
	}
	changed := *page
	changed.ProjectID = "another"
	state.Request.PageContext = &changed
	if _, _, err := s.dramaAgentCommandContext("1", state); err == nil {
		t.Fatal("frozen target replaced")
	}
	state.Request.PageContext = page
	state.Request.PermissionMode = "read_only"
	if _, err := binding.Handler.ServiceWrite(s, "1", state, edit); err == nil {
		t.Fatal("read-only domain write accepted")
	}
	if _, _, err := s.dramaAgentCommandContext("1", state); err == nil {
		t.Fatal("read-only writes accepted")
	}
	state.Request.PermissionMode = "auto"
	produce := cloudAgentCall{ID: "produce"}
	produce.Function.Arguments = `{"action":"assets","expectedProductionRevision":1}`
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
	if _, err := cloudAgentHandleDramaProduce(s.repo, "1", state, produce, s); err == nil {
		t.Fatal("disabled generation accepted")
	}
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "true")
	if _, err := cloudAgentHandleDramaProduce(s.repo, "1", state, produce, s); err == nil {
		t.Fatal("missing original budget accepted")
	}
	var jobs, tasks int64
	f.db.Model(&model.DramaJob{}).Count(&jobs)
	f.db.Model(&model.Task{}).Count(&tasks)
	if jobs != 0 || tasks != 1 || f.provider.mediaPosts.Load() != 0 || f.provider.textPosts.Load() != 0 {
		t.Fatalf("edit dispatched: jobs=%d tasks=%d", jobs, tasks)
	}
}
