package app

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

func (f *fullDramaFixture) start(t *testing.T, media, review string) {
	t.Helper()
	req := f.draft(t, media, review)
	saved, err := f.s.SaveStudioDramaDraftCommand(t.Context(), f.session, "1", "", req)
	if err != nil {
		t.Fatal("save draft: ", err)
	}
	f.project = saved.Project.ID
	f.restart()
	draft, err := f.s.DramaDraft("1", f.project)
	if err != nil || draft.Form.StartCommandID != "full-start" || draft.BudgetMicrocredits != req.BudgetMicrocredits {
		t.Fatalf("reopen draft=%+v %v", draft, err)
	}
	if f.provider.admissionCount() != 0 || f.provider.modelTotal() != 0 {
		t.Fatal("draft generated")
	}
	p := mustDramaProduction(t, f.s, f.project)
	req.CommandID, req.Start, req.Draft, req.ExpectedRevision = "full-start", true, nil, &p.Revision
	started, err := f.s.StartStudioDramaCommand(t.Context(), f.session, "1", f.project, req)
	if err != nil {
		t.Fatal("start draft: ", err)
	}
	if started.Project.ID != f.project || started.Command.State != model.DramaCommandAccepted {
		t.Fatalf("start=%+v", started.Command)
	}
	f.restart()
	replayed, err := f.s.StartStudioDramaCommand(t.Context(), f.session, "1", f.project, req)
	if err != nil || !replayed.Command.Replayed || replayed.Project.ID != f.project || f.provider.admissionCount() != 1 {
		t.Fatalf("start replay=%+v %v issues=%d", replayed.Command, err, f.provider.admissionCount())
	}
	budget, err := f.s.StudioDramaBudget(t.Context(), "1", f.project)
	if err != nil || budget.ID != "full-budget" || budget.ObjectID != f.project || budget.MaxPoints != "1000" {
		t.Fatalf("budget=%+v %v", budget, err)
	}
}

func (f *fullDramaFixture) episodes(t *testing.T) []model.DramaEpisode {
	t.Helper()
	rows, err := f.s.repo.DramaEpisodes(f.project)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func (f *fullDramaFixture) tick(t *testing.T) {
	t.Helper()
	if err := f.s.tickDrama(mustDramaProduction(t, f.s, f.project)); err != nil {
		t.Fatal("scheduler: ", err)
	}
	var active []model.Task
	if err := f.db.Where("project_id = ? AND status IN ?", f.project, []model.TaskStatus{model.TaskStatusQueued, model.TaskStatusRunning}).Find(&active).Error; err != nil {
		t.Fatal(err)
	}
	for _, task := range active {
		if task.Type == "canvas_text" && !f.restartedText {
			f.restart()
			f.restartedText = true
		}
		if task.PlatformGenerationRequest != "" && !f.restartedMedia {
			f.restart()
			f.restartedMedia = true
		}
	}
	for range 4 {
		if err := f.s.ProcessNextTask(); err != nil {
			t.Fatal("task worker: ", err)
		}
	}
}

func (f *fullDramaFixture) until(t *testing.T, label string, done func([]model.DramaEpisode) bool) {
	t.Helper()
	for range 50 {
		if done(f.episodes(t)) {
			return
		}
		f.tick(t)
		failed, err := f.s.repo.DramaJobsByStatus(f.project, model.DramaJobFailed)
		if err != nil {
			t.Fatal(err)
		}
		if len(failed) > 0 {
			for _, job := range failed {
				t.Logf("failed job kind=%s status=%s task=%s error=%s", job.Kind, job.Status, job.TaskID, job.Error)
			}
			t.Fatalf("%s: original workflow failed", label)
		}
	}
	for _, episode := range f.episodes(t) {
		segments, _ := f.s.repo.DramaSegments(episode.ID)
		t.Logf("episode=%d stage=%s approved=%v released=%v error=%s segments=%+v", episode.Number, episode.Stage, episode.Approved, episode.MediaReleased, episode.Error, segments)
	}
	jobs, _ := f.s.repo.DramaJobsByStatus(f.project, model.DramaJobQueued, model.DramaJobRunning)
	for _, job := range jobs {
		t.Logf("pending=%+v", job)
	}
	t.Fatalf("%s did not complete", label)
}

func (f *fullDramaFixture) releaseStep(t *testing.T, episode model.DramaEpisode, target string) {
	t.Helper()
	p := mustDramaProduction(t, f.s, f.project)
	req := ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: target, EpisodeIDs: []string{episode.ID}}, CommandID: fmt.Sprintf("release-%s-%d", target, episode.Number), ExpectedProductionRevision: &p.Revision, ExpectedEpisodes: []DramaEpisodeVersion{{ID: episode.ID, Revision: episode.Revision}}, DispatchPolicy: DramaDispatchSelectedOnly}
	preview, err := f.s.PreviewStudioDramaAction(t.Context(), f.session, "1", f.project, releaseCommandPreviewRequest(req))
	if err != nil || !preview.Allowed || preview.PreviewID == "" {
		t.Fatalf("release preview=%+v %v", preview, err)
	}
	req.PreviewID = preview.PreviewID
	if _, err := f.s.ReleaseStudioDramaMediaCommand(t.Context(), f.session, "1", f.project, req); err != nil {
		t.Fatal("release: ", err)
	}
	if replay, err := f.s.ReleaseStudioDramaMediaCommand(t.Context(), f.session, "1", f.project, req); err != nil || !replay.Replayed {
		t.Fatalf("release replay=%+v %v", replay, err)
	}
}

func (f *fullDramaFixture) finalize(t *testing.T, episode model.DramaEpisode) {
	t.Helper()
	segments, err := f.s.repo.DramaSegments(episode.ID)
	if err != nil || len(segments) != 2 || !dramaSegmentVideoDone(segments[0]) || !dramaSegmentVideoDone(segments[1]) {
		t.Fatalf("final native segment=%+v %v", segments, err)
	}
	shots, err := f.s.repo.DramaShots(episode.ID)
	if err != nil || len(shots) != 6 {
		t.Fatalf("IC05 shot count=%d %v", len(shots), err)
	}
	counts := map[int]int{}
	for _, shot := range shots {
		counts[shot.SegmentIndex]++
	}
	if counts[0] != 3 || counts[1] != 3 {
		t.Fatalf("IC05 segment membership=%v", counts)
	}
	// Upload a real synthetic 16-second MP4 through the same app/SDK path used
	// after browser rendering. Browser multi-clip muxing is verified separately.
	uploadRequest := StudioUploadRequest{CommandID: fmt.Sprintf("final-upload-%d", episode.Number), Filename: "synthetic-final.mp4", ContentType: "video/mp4", ByteLength: strconv.Itoa(len(f.provider.final)), SHA256: fmt.Sprintf("%x", sha256.Sum256(f.provider.final)), StudioResourceMeta: StudioResourceMeta{Width: 1280, Height: 720, DurationMs: 16000}}
	upload, _, err := f.s.StudioCreateUpload(t.Context(), "1", f.session, uploadRequest)
	if err != nil || len(upload.Upload.Tickets) != 1 {
		t.Fatalf("final upload=%+v %v", upload, err)
	}
	ticket := upload.Upload.Tickets[0]
	put, err := http.NewRequestWithContext(t.Context(), http.MethodPut, ticket.URL, bytes.NewReader(f.provider.final))
	if err != nil {
		t.Fatal(err)
	}
	response, err := OutboundHTTPClient(time.Minute).Do(put)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal("final PUT failed")
	}
	complete := platformclient.UploadComplete{Parts: []platformclient.UploadPart{{PartNumber: 1, ETag: response.Header.Get("ETag")}}}
	upload, _, err = f.s.StudioUploadStatus(t.Context(), "1", f.session, upload.ID, &complete)
	if err != nil || upload.Resource == nil || upload.Resource.DurationMs != 16000 {
		t.Fatalf("final upload complete=%+v %v", upload, err)
	}
	req := DramaFinalCommandRequest{CommandID: fmt.Sprintf("final-%d", episode.Number), SaveDramaFinalRequest: SaveDramaFinalRequest{ResourceID: upload.Resource.ID, Revision: &episode.Revision}}
	saved, err := f.s.SaveStudioDramaFinalCommand(t.Context(), f.session, "1", f.project, episode.ID, req)
	if err != nil || !saved.Saved {
		t.Fatalf("final command=%+v %v", saved, err)
	}
	f.restart()
	replayed, err := f.s.SaveStudioDramaFinalCommand(t.Context(), f.session, "1", f.project, episode.ID, req)
	if err != nil || !replayed.Command.Replayed || replayed.EpisodeRevision != saved.EpisodeRevision {
		t.Fatalf("final replay=%+v %v", replayed, err)
	}
	_, body, err := f.s.OpenResource("1", upload.Resource.ID)
	if err != nil {
		t.Fatal("reopen final bytes: ", err)
	}
	actual, err := io.ReadAll(body)
	body.Close()
	if err != nil || !bytes.Equal(actual, f.provider.final) {
		t.Fatal("final bytes changed after reopen: ", err)
	}
}

func (f *fullDramaFixture) assertComplete(t *testing.T) {
	t.Helper()
	f.until(t, "all finals", func(episodes []model.DramaEpisode) bool {
		for _, e := range episodes {
			if e.Stage != model.DramaEpisodeDone || e.FinalResourceID == "" {
				return false
			}
		}
		return len(episodes) == 2
	})
	f.tick(t)
	p := mustDramaProduction(t, f.s, f.project)
	if p.Status != model.DramaStatusCompleted {
		t.Fatalf("production remained %s/%s", p.Status, p.Stage)
	}
	if !f.restartedText || !f.restartedMedia {
		t.Fatal("full flow missed queued text or in-flight media restart")
	}
	jobs, err := f.s.repo.DramaJobsByStatus(f.project, model.DramaJobQueued, model.DramaJobRunning, model.DramaJobFailed)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("unfinished original jobs=%+v %v", jobs, err)
	}
	var tasks []model.Task
	if err := f.db.Where("project_id = ?", f.project).Find(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		if task.Provider != "platform" || task.Status != model.TaskStatusSucceeded {
			t.Fatalf("non-native task=%+v", task)
		}
	}
	var finalTakes int64
	if err := f.db.Model(&model.DramaTake{}).Where("project_id = ? AND kind = ?", f.project, "final").Count(&finalTakes).Error; err != nil || finalTakes != 2 {
		t.Fatalf("final takes=%d %v", finalTakes, err)
	}
	f.provider.mu.Lock()
	defer f.provider.mu.Unlock()
	if len(tasks) != 16 || f.provider.textKinds["episode_assets"] != 2 || len(f.provider.assets) != 13 || len(f.provider.bindings) != 13 || f.provider.issues != 1 || f.provider.materialIssues != 1 || f.provider.unknown != 0 || f.provider.textKinds["bible"] != 1 || f.provider.textKinds["script"] != 2 || f.provider.textKinds["prompt"] != 4 || f.provider.textKinds["cast_extract"] != 0 || f.provider.mediaKinds["image"] != 3 || f.provider.mediaKinds["video"] != 4 || f.provider.uploadPuts != 6 {
		t.Fatalf("logical calls: tasks=%d assets=%d bindings=%d issues=%d material=%d text=%v media=%v tail uploads=%d unknown=%d", len(tasks), len(f.provider.assets), len(f.provider.bindings), f.provider.issues, f.provider.materialIssues, f.provider.textKinds, f.provider.mediaKinds, f.provider.uploadPuts, f.provider.unknown)
	}
	for id, count := range f.provider.postCounts {
		if count != 1 {
			t.Fatalf("request %s POST count=%d", id, count)
		}
	}
	t.Logf("complete: project=%s episodes=2 shots=12 segments=4 finalTakes=%d text=%v media=%v mediaReads=%d uploads=%d assets=%d bindings=%d nativeTasks=%d requestIDs=%d", f.project, finalTakes, f.provider.textKinds, f.provider.mediaKinds, f.provider.reads, f.provider.uploadPuts, len(f.provider.assets), len(f.provider.bindings), len(tasks), len(f.provider.postCounts))
}

func (f *fullDramaFixture) prepareManualAssets(t *testing.T) {
	t.Helper()
	f.until(t, "per-episode asset lists", func(e []model.DramaEpisode) bool {
		return len(e) == 2 && e[0].AssetCastIDsJSON != "" && e[1].AssetCastIDsJSON != ""
	})
	if f.provider.modelCount("image")+f.provider.modelCount("video")+f.provider.modelCount("script") != 0 {
		t.Fatal("manual production advanced before selection")
	}
	f.restart()
	f.releaseStep(t, f.episodes(t)[0], "assets")
	f.until(t, "selected reference images", func([]model.DramaEpisode) bool {
		casts, err := f.s.repo.DramaCasts(f.project)
		if err != nil {
			t.Fatal(err)
		}
		for _, cast := range casts {
			if cast.ImageStatus != model.DramaMediaReady {
				return false
			}
		}
		return len(casts) == 3
	})
	if f.provider.modelCount("video")+f.provider.modelCount("script") != 0 || mustDramaProduction(t, f.s, f.project).Status != model.DramaStatusWaiting {
		t.Fatal("asset generation advanced unselected work")
	}
}
func (f *fullDramaFixture) prepareManualVideo(t *testing.T, index int) {
	t.Helper()
	f.releaseStep(t, f.episodes(t)[index], "storyboards")
	f.until(t, "selected storyboard and prompts", func(e []model.DramaEpisode) bool { return e[index].Stage == model.DramaEpisodeReview })
	if f.provider.modelCount("video") != index*2 || f.provider.modelCount("script") != index+1 {
		t.Fatal("storyboard release exceeded selected scope")
	}
	f.releaseStep(t, f.episodes(t)[index], "episodes")
	f.until(t, "selected episode video", func(e []model.DramaEpisode) bool {
		summary, err := f.s.DramaSummary("1", f.project)
		if err != nil {
			t.Fatal(err)
		}
		return e[index].Stage == model.DramaEpisodeRender && summary.Episodes[index].NextAction.Action == DramaNextActionEditFinal
	})
	if f.provider.modelCount("video") != 2*(index+1) {
		t.Fatal("unexpected video count")
	}
}

func TestStudioDramaFullFlowManualEvery(t *testing.T) {
	f := newFullDramaFixture(t)
	f.start(t, DramaMediaManual, DramaReviewEvery)
	f.prepareManualAssets(t)
	for i := range 2 {
		f.prepareManualVideo(t, i)
		f.finalize(t, f.episodes(t)[i])
	}
	f.assertComplete(t)
}

func TestStudioDramaFullFlowAutoSample(t *testing.T) {
	f := newFullDramaFixture(t)
	f.start(t, DramaMediaAuto, DramaReviewSample)
	f.until(t, "legacy sample setting must not block the selected automatic scope", func(e []model.DramaEpisode) bool {
		return len(e) == 2 && e[0].Stage == model.DramaEpisodeRender && e[1].Stage == model.DramaEpisodeRender
	})
	if f.provider.modelCount("video") != 4 {
		t.Fatal("automatic scope must generate both episodes once")
	}
	for _, episode := range f.episodes(t) {
		f.finalize(t, episode)
	}
	f.assertComplete(t)
}

func TestStudioDramaFullFlowAutoAuto(t *testing.T) {
	f := newFullDramaFixture(t)
	f.start(t, DramaMediaAuto, DramaReviewAuto)
	f.until(t, "auto all videos", func(episodes []model.DramaEpisode) bool {
		return len(episodes) == 2 && episodes[0].Stage == model.DramaEpisodeRender && episodes[1].Stage == model.DramaEpisodeRender
	})
	for _, episode := range f.episodes(t) {
		f.finalize(t, episode)
	}
	f.assertComplete(t)
}
