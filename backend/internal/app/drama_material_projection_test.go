package app

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// TC-CORE-MAT-03. Build the wire sample consumed by Platform's isolated T08
// test. The revision is a fixture sequence, not a live publication cursor.
func TestDramaMaterialProjectionSample(t *testing.T) {
	db := newPostgresTestDB(t)
	if err := database.MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
	svc := &Service{repo: repository.NewStudio(db)}
	save := func(row any) {
		t.Helper()
		if e := db.Create(row).Error; e != nil {
			t.Fatal(e)
		}
	}
	save(&model.Project{ID: "work", Name: "First", Type: "short-drama", HomeSite: "drama", UserID: "12"})
	for _, version := range []string{"member-v1", "member-v2", "both-v1"} {
		asset := strings.Split(version, "-")[0]
		id := "res-" + version
		save(&model.Resource{ID: id, UserID: "12", Kind: "image", Status: model.ResourceStatusReady, Provider: "platform", MimeType: "image/png"})
		save(&model.StudioMaterialReference{Product: "drama", ResourceID: id, UserID: "12", OwnerID: "12", AssetID: asset, VersionID: version, FileID: asset, BindingID: "b-" + version})
		save(&model.Asset{ID: version, UserID: "12", Kind: "image", Title: "同名图片", Category: "material", PayloadJSON: `{"data":{"storageKey":"resource:` + id + `"}}`})
	}
	save(&model.Asset{ID: "text", UserID: "12", Kind: "text", Title: "场记", Category: "material", PayloadJSON: `{"data":{"text":"场记"}}`})
	for _, id := range []string{"member-v1", "member-v2", "both-v1", "text", "both-v1"} {
		if _, err := svc.LinkProjectAsset("12", "work", LinkProjectAssetRequest{AssetID: id}); err != nil {
			t.Fatal(err)
		}
	}
	work, err := svc.WorkspaceProjectDetail("12", "work")
	if err != nil || len(work.Materials) != 4 {
		t.Fatalf("本地引用 %+v %v", work.Materials, err)
	}
	var ids []string
	for _, ref := range work.Materials {
		if resource, ok := strings.CutPrefix(ref.StorageKey, "resource:"); ok {
			ids = append(ids, resource)
		} else if ref.MediaType != "text" {
			t.Fatal("丢失原件", ref.ID)
		}
	}
	pins, err := svc.repo.StudioBoundMaterialResources("12", ids)
	if err != nil || len(pins) != 3 {
		t.Fatalf("固定绑定 %d %v", len(pins), err)
	}
	snapshot := platformclient.ProjectSnapshot{Title: work.Project.Name, Path: "/projects/" + work.Project.ID, Revision: "2"}
	for _, pin := range pins {
		p := pin.Reference
		if p.OwnerID != "12" || p.VersionID == "" || p.FileID == "" {
			t.Fatal("原件身份不完整")
		}
		snapshot.Members = append(snapshot.Members, platformclient.ProjectMember{AssetID: p.AssetID, VersionID: p.VersionID})
	}
	sort.Slice(snapshot.Members, func(i, j int) bool { return snapshot.Members[i].VersionID < snapshot.Members[j].VersionID })
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("T08-WIRE %s", data)
	if foreign, e := svc.repo.StudioBoundMaterialResources("13", ids); e != nil || len(foreign) > 0 {
		t.Fatal("跨账号出现绑定", e)
	}
}
