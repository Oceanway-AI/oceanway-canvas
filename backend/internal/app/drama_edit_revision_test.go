package app

import (
	"errors"
	"sync"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/testdb"
)

func requireDramaRevisionConflict(t *testing.T, err error, kind string) {
	t.Helper()
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Status != 409 || appErr.Reason != "drama_revision_conflict" {
		t.Fatalf("want version conflict for %s, got %v", kind, err)
	}
	details := appErr.Details
	if details["objectType"] != kind || details["objectId"] == "" {
		t.Fatalf("missing conflict object: %#v", appErr.Details)
	}
}

func TestDramaVersionedDraftRejectsStaleWholeForm(t *testing.T) {
	svc, _ := newDramaTestService(t)
	settings := DramaSettings{ReviewMode: DramaReviewAuto, MediaMode: DramaMediaManual, Concurrency: 4, Models: fakeDramaModels, EpisodeMode: DramaEpisodeModeChapter, ChaptersPerEpisode: 1}
	settings.AspectRatio = "9:16"
	req := CreateDramaRequest{Name: "版本草稿", Settings: settings, Chapters: []DramaChapterInput{{Title: "第一章", Text: "甲"}}, Draft: &DramaDraftForm{SourceText: "甲"}}
	created, err := svc.CreateDrama("usr-drama", req)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := svc.DramaDraft("usr-drama", created.Project.ID)
	if err != nil {
		t.Fatal(err)
	}
	req.ExpectedRevision = &draft.ProductionRevision
	req.Chapters[0].Text = "第一次保存"
	req.Draft.SourceText = "第一次保存"
	saved, err := svc.SaveDramaDraft("usr-drama", created.Project.ID, req)
	if err != nil || saved.Production.Revision != draft.ProductionRevision+1 {
		t.Fatalf("draft save: %+v %v", saved.Production, err)
	}
	req.Chapters[0].Text = "旧窗口保存"
	_, err = svc.SaveDramaDraft("usr-drama", created.Project.ID, req)
	requireDramaRevisionConflict(t, err, "production")
	chapters, err := svc.repo.DramaChapters(created.Project.ID)
	if err != nil || len(chapters) != 1 || chapters[0].SourceText != "第一次保存" {
		t.Fatalf("stale draft replaced chapters: %+v %v", chapters, err)
	}
}

func TestDramaVersionedChapterAndEpisodeEdits(t *testing.T) {
	svc, _ := newDramaTestService(t)
	summary := createTestDrama(t, svc, DramaReviewSample)
	p := summary.Project.ID
	runDramaTicks(t, svc, p, 24)
	summary, err := svc.DramaSummary("usr-drama", p)
	if err != nil || len(summary.Episodes) == 0 {
		t.Fatalf("episodes: %+v %v", summary.Episodes, err)
	}
	chapters, err := svc.repo.DramaChapters(p)
	if err != nil || len(chapters) == 0 {
		t.Fatalf("chapters: %v %v", chapters, err)
	}
	chapter := chapters[0]
	text := "第一份原文修改"
	updated, err := svc.UpdateDramaChapter("usr-drama", p, chapter.ID, UpdateDramaChapterRequest{Text: &text, ExpectedRevision: &chapter.Revision})
	if err != nil || updated.Revision != chapter.Revision+1 || updated.SourceText != text {
		t.Fatalf("chapter save: %+v %v", updated, err)
	}
	other := "不应覆盖第一份原文"
	_, err = svc.UpdateDramaChapter("usr-drama", p, chapter.ID, UpdateDramaChapterRequest{Text: &other, ExpectedRevision: &chapter.Revision})
	requireDramaRevisionConflict(t, err, "chapter")
	outline, err := svc.DramaChapterOutline("usr-drama", p)
	if err != nil || outline[0].Revision != updated.Revision {
		t.Fatalf("chapter outline loses revision: %+v %v", outline, err)
	}
	episode, err := svc.repo.DramaEpisode(p, summary.Episodes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	title := "改名后的集"
	episodeAfter, err := svc.UpdateDramaEpisode("usr-drama", p, episode.ID, UpdateDramaEpisodeRequest{Title: &title, ExpectedRevision: &episode.Revision})
	if err != nil || episodeAfter.Revision != episode.Revision+1 || episodeAfter.Title != title {
		t.Fatalf("episode save: %+v %v", episodeAfter, err)
	}
	_, err = svc.UpdateDramaEpisode("usr-drama", p, episode.ID, UpdateDramaEpisodeRequest{Title: &other, ExpectedRevision: &episode.Revision})
	requireDramaRevisionConflict(t, err, "episode")
	unchanged, err := svc.UpdateDramaEpisode("usr-drama", p, episode.ID, UpdateDramaEpisodeRequest{Title: &title, ExpectedRevision: &episodeAfter.Revision})
	if err != nil || unchanged.Revision != episodeAfter.Revision {
		t.Fatalf("no-op must retain revision: %+v %v", unchanged, err)
	}
}

func TestDramaVersionedCastConcurrentCategoryDoesNotLoseEdit(t *testing.T) {
	svc, _ := newDramaTestService(t)
	p := createTestDrama(t, svc, DramaReviewSample).Project.ID
	cast, err := svc.CreateDramaCast("usr-drama", p, CreateDramaCastRequest{Kind: "character", Name: "新角色", Appearance: "测试角色"})
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	results := make(chan error, 2)
	var group sync.WaitGroup
	for _, category := range []string{"类别甲", "类别乙"} {
		group.Add(1)
		go func(value string) {
			defer group.Done()
			<-ready
			_, err := svc.UpdateDramaCast("usr-drama", p, cast.ID, UpdateDramaCastRequest{Category: &value, ExpectedRevision: &cast.Revision})
			results <- err
		}(category)
	}
	close(ready)
	group.Wait()
	close(results)
	success, conflicts := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else {
			requireDramaRevisionConflict(t, err, "cast")
			conflicts++
		}
	}
	after, err := svc.repo.DramaCast(p, cast.ID)
	if err != nil || success != 1 || conflicts != 1 || after.Revision != cast.Revision+1 {
		t.Fatalf("concurrent edit: success=%d conflict=%d after=%+v err=%v", success, conflicts, after, err)
	}
	_, err = svc.AddDramaCastLook("usr-drama", p, cast.ID, DramaCastLookRequest{LookName: "礼服", Appearance: "白色礼服", ParentRevision: &cast.Revision})
	requireDramaRevisionConflict(t, err, "cast")
	rows, _ := svc.repo.DramaCasts(p)
	if len(dramaLooksForCharacter(rows, cast.ID)) != 0 {
		t.Fatal("stale parent must not create a look")
	}
}

func TestDramaVersionedSegmentShotAndTakeIdentity(t *testing.T) {
	svc, _ := newDramaTestService(t)
	p := createTestDrama(t, svc, DramaReviewSample).Project.ID
	runDramaTicks(t, svc, p, 24)
	summary, err := svc.DramaSummary("usr-drama", p)
	if err != nil {
		t.Fatal(err)
	}
	e := summary.Episodes[0].ID
	detail, err := svc.DramaEpisodeDetail("usr-drama", p, e)
	if err != nil || len(detail.Segments) == 0 || len(detail.Shots) == 0 {
		t.Fatalf("detail: %v", err)
	}
	segment := detail.Segments[0]
	prompt := "人物走入房间。"
	if err := svc.UpdateDramaSegment("usr-drama", p, e, segment.Index, UpdateDramaSegmentRequest{VideoPromptOverride: &prompt, ExpectedRevision: &segment.Revision, ExpectedSegmentID: segment.ID}); err != nil {
		t.Fatal(err)
	}
	err = svc.UpdateDramaSegment("usr-drama", p, e, segment.Index, UpdateDramaSegmentRequest{VideoPromptOverride: &prompt, ExpectedRevision: &segment.Revision, ExpectedSegmentID: segment.ID})
	requireDramaRevisionConflict(t, err, "segment")
	current, err := svc.repo.DramaSegment(p, segment.ID)
	if err != nil {
		t.Fatal(err)
	}
	err = svc.UpdateDramaSegment("usr-drama", p, e, segment.Index, UpdateDramaSegmentRequest{VideoPromptOverride: &prompt, ExpectedRevision: &current.Revision, ExpectedSegmentID: "old-segment-at-same-index"})
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Status != 409 || appErr.Reason != "drama_segment_identity_conflict" {
		t.Fatalf("identity conflict: %v", err)
	}
	action := "旧窗口不应覆盖"
	_, err = svc.UpdateDramaShot("usr-drama", p, detail.Shots[0].ID, UpdateDramaShotRequest{Action: &action, ExpectedEpisodeRevision: &detail.Episode.Revision, ExpectedSegmentRevision: &segment.Revision, ExpectedSegmentID: segment.ID})
	requireDramaRevisionConflict(t, err, "episode")
	_, err = svc.RestoreDramaSegmentTake("usr-drama", p, e, segment.Index, RestoreDramaSegmentTakeRequest{ExpectedSegmentID: "old-segment", ExpectedRevision: &current.Revision, TakeID: "unused"})
	if !errors.As(err, &appErr) || appErr.Reason != "drama_segment_identity_conflict" {
		t.Fatalf("take must reject before resolving another segment: %v", err)
	}
}

func TestDramaRevisionTransactionRollbackKeepsContentAndVersion(t *testing.T) {
	svc, _ := newDramaTestService(t)
	p := createTestDrama(t, svc, DramaReviewSample).Project.ID
	cast, err := svc.CreateDramaCast("usr-drama", p, CreateDramaCastRequest{Kind: "prop", Name: "道具", Appearance: "测试道具"})
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("after-write failure")
	err = svc.repo.WithDramaEditRevisions(p, []repository.DramaRevisionCheck{{Kind: "cast", ID: cast.ID, Expected: &cast.Revision}}, func(repo *repository.Repository) error {
		if err := repo.UpdateDramaCastFields(cast.ID, map[string]any{"category": "新类别"}); err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	after, err := svc.repo.DramaCast(p, cast.ID)
	if err != nil || after.Revision != cast.Revision || after.Category != cast.Category || after.ImageStatus != model.DramaMediaDraft {
		t.Fatalf("transaction failed to roll back: %+v %v", after, err)
	}
}

func TestDramaVersionedCastImageConflictDoesNotCreateTake(t *testing.T) {
	svc, fake := newDramaTestService(t)
	p := createTestDrama(t, svc, DramaReviewSample).Project.ID
	cast, err := svc.CreateDramaCast("usr-drama", p, CreateDramaCastRequest{Kind: "character", Name: "版本角色", Appearance: "测试角色"})
	if err != nil {
		t.Fatal(err)
	}
	category := "新类别"
	_, err = svc.UpdateDramaCast("usr-drama", p, cast.ID, UpdateDramaCastRequest{Category: &category, ExpectedRevision: &cast.Revision})
	if err != nil {
		t.Fatal(err)
	}
	resource := fake.resource("usr-drama", "image", "image/png")
	_, err = svc.SetDramaCastImage("usr-drama", p, cast.ID, SetDramaCastImageRequest{ResourceID: resource, ExpectedRevision: &cast.Revision, RestyleSegments: true})
	requireDramaRevisionConflict(t, err, "cast")
	takes, err := svc.repo.DramaTakes(p, cast.ID, "cast", 20)
	if err != nil || len(takes) != 0 {
		t.Fatalf("stale adoption created take: %+v %v", takes, err)
	}
	after, _ := svc.repo.DramaCast(p, cast.ID)
	if after.ImageResourceID != "" || after.Locked {
		t.Fatalf("stale adoption mutated cast: %+v", after)
	}
}

func TestDramaVersionedEpisodeStructureRejectsStaleAnchor(t *testing.T) {
	testdb.UseRedis(t)
	svc, _ := newDramaTestService(t)
	coordinator, err := platform.NewCoordinator()
	if err != nil {
		t.Fatal(err)
	}
	svc.coordinator = coordinator
	p := createTestDrama(t, svc, DramaReviewSample).Project.ID
	runDramaTicks(t, svc, p, 24)
	before, err := svc.DramaSummary("usr-drama", p)
	if err != nil || len(before.Episodes) == 0 {
		t.Fatalf("summary: %+v %v", before, err)
	}
	anchor := before.Episodes[0]
	title := "锚点改名"
	_, err = svc.UpdateDramaEpisode("usr-drama", p, anchor.ID, UpdateDramaEpisodeRequest{Title: &title, ExpectedRevision: &anchor.Revision})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.AddDramaEpisode("usr-drama", p, AddDramaEpisodeRequest{Text: "不应插入", Title: "新集", AnchorEpisodeID: anchor.ID, Position: "after", ExpectedProductionRevision: &before.Production.Revision, AnchorEpisodeRevision: &anchor.Revision})
	requireDramaRevisionConflict(t, err, "episode")
	after, err := svc.DramaSummary("usr-drama", p)
	if err != nil || len(after.Episodes) != len(before.Episodes) || after.Production.Revision != before.Production.Revision {
		t.Fatalf("stale structural edit changed directory: %+v %v", after, err)
	}
}
