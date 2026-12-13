package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/testdb"
)

func suiteSlotFixture(t *testing.T, product string) (*Service, *gorm.DB, suiteSlotCommit) {
	t.Helper()
	db, e := testdb.Open(t)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&model.Project{}, &model.DramaProduction{}, &model.DramaEpisode{}, &model.DramaShot{}, &model.EcommerceProject{}, &model.Resource{}, &model.StudioMaterialReference{}, &model.SuiteAdoption{}); e != nil {
		t.Fatal(e)
	}
	s := &Service{repo: repository.NewStudio(db)}
	in := suiteSlotCommit{Environment: "m2", UserID: "101", CommandID: "adopt-a", CandidateID: "candidate-a", CandidateVersion: 1, Target: SuiteSlotTarget{Project: SuiteProjectRef{OwnerProduct: product, WorkspaceID: "actual-workspace-101", ProjectID: "project-a"}}, Baseline: SuiteSlotBaseline{SourceRevision: 4, SlotRevision: 0}, ResourceID: "local-image-a", Media: SuiteFixedMedia{AssetID: "asset-a", VersionID: "version-a", FileID: "file-a", SHA256: strings.Repeat("a", 64)}}
	rows := []any{&model.Resource{ID: in.ResourceID, UserID: in.UserID, Provider: "platform", Kind: "image", Status: model.ResourceStatusReady, MimeType: "image/png", Size: 161}, &model.StudioMaterialReference{ResourceID: in.ResourceID, UserID: in.UserID, OwnerID: in.UserID, AssetID: in.Media.AssetID, VersionID: in.Media.VersionID, FileID: in.Media.FileID, SHA256: in.Media.SHA256, ByteLength: "161", BindingID: "binding-a", BindingCommandID: "binding-command-a"}}
	if product == "drama" {
		in.Target.SlotID = "still"
		in.Target.EpisodeID = "episode-a"
		in.Target.ShotID = "shot-a"
		rows = append(rows, &model.Project{ID: "project-a", UserID: "101", Name: "Work", Type: model.ProjectTypeShortDrama, Revision: 3}, &model.DramaProduction{ProjectID: "project-a", UserID: "101", Status: model.DramaStatusDraft, Revision: 5}, &model.DramaEpisode{ID: "episode-a", ProjectID: "project-a", Number: 1, Revision: 4, Title: "Episode"}, &model.DramaShot{ID: "shot-a", ProjectID: "project-a", EpisodeID: "episode-a", Position: 5, Dialogue: "Original dialogue", ImagePrompt: "Original prompt", CastIDsJSON: `["cast-a"]`}, &model.DramaShot{ID: "shot-b", ProjectID: "project-a", EpisodeID: "episode-a", Position: 1, Dialogue: "Other shot"})
	} else {
		in.Target.SlotID = "main-image"
		in.Target.TargetProductID = "product-a"
		in.Target.TargetSkuID = "sku-a"
		draft := `{"productName":"Cup","brand":"Original brand","price":"12.00","skus":[{"id":"sku-a","name":"Blue","price":"12.00"}]}`
		var parsed any
		json.Unmarshal([]byte(draft), &parsed)
		raw, _ := json.Marshal(parsed)
		hash := sha256.Sum256(raw)
		in.Baseline.FactsDigest = hex.EncodeToString(hash[:])
		rows = append(rows, &model.EcommerceProject{ID: "project-a", UserID: "101", Name: "Cup", Status: "draft", DraftJSON: draft, PlanJSON: `{"images":[{"id":"old-result"}]}`, TargetProductID: "product-a", Revision: 4}, &model.EcommerceProject{ID: "project-b", UserID: "101", Name: "Other", Status: "draft", DraftJSON: `{}`, PlanJSON: `{}`, TargetProductID: "product-b", Revision: 7})
	}
	for _, row := range rows {
		if project, ok := row.(*model.EcommerceProject); ok {
			e = s.repo.CreateEcommerceProject(project)
		} else {
			e = db.Create(row).Error
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	return s, db, in
}

func TestSuiteSlotsCommitOnlyTargetAndReplayOriginal(t *testing.T) {
	for _, product := range []string{"drama", "commerce"} {
		t.Run(product, func(t *testing.T) {
			s, db, in := suiteSlotFixture(t, product)
			first, replay, e := s.commitSuiteSlot(t.Context(), in)
			if e != nil || replay || first == nil || first.SlotRevision != 1 {
				t.Fatalf("first slot adoption=%+v replay=%v err=%v", first, replay, e)
			}
			again, replay, e := s.commitSuiteSlot(t.Context(), in)
			if e != nil || !replay || again.ID != first.ID {
				t.Fatalf("original receipt not replayed: %+v %v", again, e)
			}
			changed := in
			changed.CandidateID = "candidate-b"
			if _, _, e = s.commitSuiteSlot(t.Context(), changed); e == nil {
				t.Fatal("same command changed candidate")
			}
			changed.CommandID = "adopt-b"
			if _, _, e = s.commitSuiteSlot(t.Context(), changed); e == nil {
				t.Fatal("old slot baseline accepted")
			}
			var count int64
			db.Model(&model.SuiteAdoption{}).Count(&count)
			if count != 1 {
				t.Fatalf("history count=%d", count)
			}
			if product == "drama" {
				var shot, other model.DramaShot
				var ep model.DramaEpisode
				db.First(&shot, "id = ?", "shot-a")
				db.First(&other, "id = ?", "shot-b")
				db.First(&ep, "id = ?", "episode-a")
				if shot.StillAdoptionID != first.ID || shot.StillRevision != 1 || shot.Dialogue != "Original dialogue" || shot.ImagePrompt != "Original prompt" || shot.CastIDsJSON != `["cast-a"]` || other.StillAdoptionID != "" || other.Dialogue != "Other shot" || ep.Revision != 4 {
					t.Fatal("still changed unrelated source facts")
				}
			} else {
				var current, other model.EcommerceProject
				db.First(&current, "id = ?", "project-a")
				db.First(&other, "id = ?", "project-b")
				if current.MainImageAdoptionID != first.ID || current.MainImageRevision != 1 || current.Revision != 5 || !strings.Contains(current.DraftJSON, "Original brand") || current.PlanJSON != `{"images":[{"id":"old-result"}]}` || other.Revision != 7 || other.MainImageAdoptionID != "" {
					t.Fatal("main image changed product facts/history")
				}
			}
		})
	}
}

func TestSuiteSlotsRejectInvalidSourceAndMediaWithoutHistory(t *testing.T) {
	for _, product := range []string{"drama", "commerce"} {
		for _, name := range []string{"owner", "source-revision", "slot", "object", "pending", "video", "file", "hash", "binding", "removed"} {
			t.Run(product+"/"+name, func(t *testing.T) {
				s, db, in := suiteSlotFixture(t, product)
				switch name {
				case "owner":
					in.UserID = "202"
				case "source-revision":
					in.Baseline.SourceRevision = 3
				case "slot":
					in.Target.SlotID = "video"
				case "object":
					if product == "drama" {
						in.Target.ShotID = "shot-bogus"
					} else {
						in.Target.TargetProductID = "product-b"
					}
				case "pending":
					db.Model(&model.Resource{}).Where("id = ?", in.ResourceID).Update("status", model.ResourceStatusPending)
				case "video":
					db.Model(&model.Resource{}).Where("id = ?", in.ResourceID).Update("kind", "video")
				case "file":
					in.Media.FileID = "foreign-file"
				case "hash":
					in.Media.SHA256 = strings.Repeat("b", 64)
				case "binding":
					db.Model(&model.StudioMaterialReference{}).Where("resource_id = ?", in.ResourceID).Update("binding_id", "")
				case "removed":
					if product == "drama" {
						db.Delete(&model.DramaShot{}, "id = ?", "shot-a")
					} else {
						db.Model(&model.EcommerceProject{}).Where("id = ?", "project-a").Update("draft_json", `{"skus":[]}`)
					}
				}
				if _, _, e := s.commitSuiteSlot(t.Context(), in); e == nil {
					t.Fatal("invalid adoption accepted")
				}
				var count int64
				db.Model(&model.SuiteAdoption{}).Count(&count)
				if count != 0 {
					t.Fatal("rejected adoption wrote history")
				}
			})
		}
	}
}

func TestSuiteSlotsRollbackAndConcurrentCAS(t *testing.T) {
	for _, product := range []string{"drama", "commerce"} {
		t.Run(product, func(t *testing.T) {
			s, db, in := suiteSlotFixture(t, product)
			const callback = "suite:reject-history"
			db.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
				if tx.Statement.Table == "suite_adoptions" {
					tx.AddError(errors.New("injected history failure"))
				}
			})
			if _, _, e := s.commitSuiteSlot(t.Context(), in); e == nil {
				t.Fatal("injected transaction failure ignored")
			}
			db.Callback().Create().Remove(callback)
			other, e := testdb.Reopen(t, db)
			if e != nil {
				t.Fatal(e)
			}
			second := &Service{repo: repository.NewStudio(other)}
			var accepted atomic.Int64
			var wg sync.WaitGroup
			for i := 0; i < 20; i++ {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					request := in
					request.CommandID = fmt.Sprintf("parallel-%d", i)
					service := s
					if i%2 == 1 {
						service = second
					}
					if _, _, e := service.commitSuiteSlot(t.Context(), request); e == nil {
						accepted.Add(1)
					}
				}(i)
			}
			wg.Wait()
			if accepted.Load() != 1 {
				t.Fatalf("CAS accepted=%d", accepted.Load())
			}
			var count int64
			db.Model(&model.SuiteAdoption{}).Count(&count)
			if count != 1 {
				t.Fatalf("history=%d", count)
			}
		})
	}
}

func TestSuiteAdoptionHistoryProtectsMediaAfterSourceDeletion(t *testing.T) {
	s, db, in := suiteSlotFixture(t, "drama")
	if err := db.AutoMigrate(database.StudioModels()...); err != nil {
		t.Fatal(err)
	}
	adoption, _, err := s.commitSuiteSlot(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Delete(&model.DramaShot{}, "id = ?", in.Target.ShotID).Error; err != nil {
		t.Fatal(err)
	}
	in.CommandID = "after-delete"
	if _, _, err = s.commitSuiteSlot(t.Context(), in); err == nil {
		t.Fatal("deleted source accepted a new adoption")
	}
	snapshot, err := s.repo.ResourceReferenceSnapshot("101", "", []string{in.ResourceID})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ref := range snapshot.Direct {
		if ref.ID == adoption.ID && ref.ResourceID == in.ResourceID {
			found = true
		}
	}
	if !found {
		t.Fatal("immutable adopted media lost its deletion guard with the source object")
	}
}

func TestSuiteCommerceIdentityEnabledOnceAndPreservedByDraftSave(t *testing.T) {
	s, db, in := suiteSlotFixture(t, "commerce")
	if err := db.Model(&model.EcommerceProject{}).Where("id = ?", "project-a").Update("target_product_id", "").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.enableSuiteCommerceProduct(t.Context(), "202", "project-a", 4); err == nil {
		t.Fatal("foreign owner enabled product")
	}
	if _, err := s.enableSuiteCommerceProduct(t.Context(), "101", "project-a", 3); err == nil {
		t.Fatal("stale first enable accepted")
	}
	first, err := s.enableSuiteCommerceProduct(t.Context(), "101", "project-a", 4)
	if err != nil || first.TargetProductID == "" || first.Revision != 5 {
		t.Fatalf("product identity=%+v %v", first, err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			next, err := s.enableSuiteCommerceProduct(t.Context(), "101", "project-a", 4)
			if err != nil || next.TargetProductID != first.TargetProductID || next.Revision != 5 {
				t.Error("enable retry created another identity/version")
			}
		}()
	}
	wg.Wait()
	in.Target.TargetProductID = first.TargetProductID
	in.Baseline.SourceRevision = 5
	adoption, _, err := s.commitSuiteSlot(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	current, err := s.repo.EcommerceProject("101", "project-a")
	if err != nil {
		t.Fatal(err)
	}
	current.Name = "Edited original product"
	current.DraftJSON = `{"brand":"Changed by owner"}`
	if err = s.repo.SaveEcommerceProject(current, 6); err != nil {
		t.Fatal(err)
	}
	current, err = s.repo.EcommerceProject("101", "project-a")
	if err != nil {
		t.Fatal(err)
	}
	if current.TargetProductID != first.TargetProductID || current.MainImageAdoptionID != adoption.ID || current.MainImageRevision != 1 || current.Revision != 7 {
		t.Fatal("draft save reset product identity or main image")
	}
}

func TestSuitePrivateCandidateProtectsMediaWithoutAdoption(t *testing.T) {
	s, db, in := suiteSlotFixture(t, "drama")
	if err := db.AutoMigrate(database.StudioModels()...); err != nil {
		t.Fatal(err)
	}
	row := model.SuiteCandidate{Environment: "m2", ID: "private-candidate", Version: 1, UserID: in.UserID, WorkspaceID: in.Target.Project.WorkspaceID, OwnerProduct: "drama", ProjectID: in.Target.Project.ProjectID, CanvasID: "canvas", CommandID: "save-private", PayloadDigest: "private", PayloadJSON: `{}`, ResourceID: in.ResourceID}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.repo.ResourceReferenceSnapshot(in.UserID, "", []string{in.ResourceID})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ref := range snapshot.Direct {
		if ref.Kind == "跨产品候选" && ref.ResourceID == in.ResourceID {
			found = true
		}
	}
	if !found {
		t.Fatal("private candidate media could be deleted before delivery")
	}
}
