package app

import (
	"fmt"
	"testing"

	"yingce/backend/internal/model"
)

// TC-DR-LAUNCH-04 / TC-CORE-MAT-03. Read one archived look through each
// consumer without dispatching a model, moving a node or posting a snapshot.
func TestDramaMaterialChannelsUseOneWorkAndLook(t *testing.T) {
	f := newPromptCandidateFixtureForProduct(t, model.DramaStatusWaiting, "drama")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "false")
	if err := f.s.repo.CreateDramaCasts([]model.DramaCast{
		{ID: "base", ProjectID: f.project, Kind: "character", Name: "甲", ImageResourceID: "basepic"},
		{ID: "look", ParentID: "base", ProjectID: f.project, Kind: "character", Name: "甲", LookName: "夜", ImageResourceID: "night"},
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := f.s.DramaCasts("1", f.project)
	if err != nil {
		t.Fatal(err)
	}
	var look model.DramaCast
	for _, row := range rows {
		if row.ID == "look" {
			look = row
		}
	}
	if look.AssetID == "" || look.AssetVersionID == "" || look.ParentID != "base" || look.ImageResourceID != "night" {
		t.Fatal("制作页未解析造型及版本")
	}
	for _, id := range []string{"primary", "aux", "free"} {
		project := f.project
		if id == "free" {
			project = ""
		}
		raw := fmt.Sprintf(`{"nodes":[{"id":"%s-node","metadata":{"characterAssetId":"%s"}}]}`, id, look.AssetID)
		if err = f.db.Create(&model.CanvasProject{ID: id, UserID: "1", ProjectID: project, Title: "同名画布", PayloadJSON: raw}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = f.db.Model(&model.Project{}).Where("id=?", f.project).Update("main_canvas_id", "primary").Error; err != nil {
		t.Fatal(err)
	}
	detail, err := f.s.WorkspaceProjectDetail("1", f.project)
	if err != nil || detail.Project.MainCanvasID != "primary" || len(detail.Canvases) != 2 {
		t.Fatalf("项目目录 %+v %v", detail, err)
	}
	entry, err := f.s.DramaCanvas("1", f.project)
	if err != nil || entry["canvasId"] != "primary" || entry["canvasCount"] != 2 {
		t.Fatalf("影视入口 %v %v", entry, err)
	}
	usage, err := f.s.WorkspaceMaterialUsage("1", look.AssetID, "", 8)
	if err != nil || len(usage.Items) != 1 || usage.Items[0].Project.ID != f.project {
		t.Fatalf("素材反查 %+v %v", usage, err)
	}
	var found bool
	nodes := map[string]string{}
	for _, l := range usage.Items[0].Locations {
		if l.Kind == "cast" && l.CastID == "look" && l.AssetVersionID == look.AssetVersionID {
			found = true
		}
		if l.Kind == "canvas" {
			nodes[l.CanvasID] = l.NodeID
		}
	}
	if !found || len(nodes) != 2 || nodes["primary"] != "primary-node" || nodes["aux"] != "aux-node" {
		t.Fatalf("造型与主辅画布 %+v", usage)
	}
	read := func(actor, id string) (any, error) {
		call := cloudAgentCall{ID: "lookup"}
		call.Function.Name = "drama_get_context"
		call.Function.Arguments = `{"castId":"look"}`
		return cloudAgentHandleDramaGetContext(f.s.repo, actor, &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: id}}, call, f.s)
	}
	for _, id := range []string{"primary", "aux"} {
		value, e := read("1", id)
		if e != nil {
			t.Fatal(e)
		}
		ctx := value.(map[string]any)
		got, ok := ctx["cast"].(*model.DramaCast)
		if !ok || ctx["source"] != "drama_db" || got.AssetID != look.AssetID || got.AssetVersionID != look.AssetVersionID || got.ImageResourceID != look.ImageResourceID || got.ParentID != look.ParentID {
			t.Fatalf("Agent %s 造型不一致 %+v", id, got)
		}
	}
	if _, e := read("1", "free"); e == nil {
		t.Fatal("自由画布被误认为作品")
	}
	if _, e := read("2", "primary"); e == nil {
		t.Fatal("跨账号可读")
	}
	var count int64
	if err = f.db.Model(&model.Project{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("只读后项目数 %d %v", count, err)
	}
}
