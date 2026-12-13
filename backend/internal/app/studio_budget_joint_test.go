//go:build studio_budget_joint

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/testdb"
)

type jointManifest struct {
	URL, Cookie    string
	Key            string `json:"product_key"`
	Command, Image struct {
		Model  string
		Native json.RawMessage `json:"native_request"`
	}
}
type jointHost struct {
	svc     *Service
	db      *gorm.DB
	restart func()
	m       jointManifest
	path    string
	session platformclient.SessionContext
}

func ownedJoint(t *testing.T, which string) *jointHost {
	t.Helper()
	file := os.Getenv(which)
	if file == "" {
		t.Skip("requires disposable provider")
	}
	p := &jointHost{path: filepath.Dir(file)}
	b, e := os.ReadFile(file)
	mustJoint(t, e)
	mustJoint(t, json.Unmarshal(b, &p.m))
	u, e := url.Parse(p.m.URL)
	if e != nil || u.Hostname() != "127.0.0.1" || u.Scheme != "http" {
		t.Fatal("requires loopback")
	}
	env := map[string]string{"STUDIO_PLATFORM_ORIGIN": p.m.URL, "STUDIO_PLATFORM_PRODUCT_KEY": p.m.Key, "STUDIO_PUBLIC_ORIGIN": "https://studio.oceanway.tech", "STUDIO_PLATFORM_SESSION_HOSTS": "studio.oceanway.tech", "STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://studio.oceanway.tech"}
	p.session = platformclient.SessionContext{Host: "studio.oceanway.tech", Origin: "https://studio.oceanway.tech", Cookie: p.m.Cookie}
	g, e := platformintegration.NewGatewayFromEnv(func(k string) string { return env[k] })
	mustJoint(t, e)
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "true")
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "true")
	testdb.UseRedis(t)
	db, e := testdb.Open(t, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	mustJoint(t, e)
	p.db = db
	mustJoint(t, database.MigrateStudioSchema(db))
	dir := t.TempDir()
	p.restart = func() {
		if p.svc != nil {
			mustJoint(t, p.svc.Close())
		}
		p.svc, e = NewStudio(repository.NewStudio(db), dir, g)
		mustJoint(t, e)
	}
	p.restart()
	t.Cleanup(func() { _ = p.svc.Close() })
	return p
}
func mustJoint(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func (p *jointHost) start(t *testing.T, total int64) *dramaRun {
	t.Helper()
	c := DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: "fixture-chat"}
	req := CreateDramaRequest{Name: "synthetic-" + newID(), CommandID: newID(), BudgetMicrocredits: total * 1000000, Start: true, SourceFormat: "script", Chapters: []DramaChapterInput{{Title: "第1集", Text: "第一场 合成车站"}, {Title: "第2集", Text: "第二场 合成车站"}}}
	req.Settings.MediaMode = "auto"
	req.Settings.VideoContinuity = DramaContinuityParallel
	req.Settings.AspectRatio = "16:9"
	req.Settings.Models = DramaModels{Text: c, Image: DramaModelChoice{ChannelID: c.ChannelID, ModelKey: "fixture-image"}, Video: DramaModelChoice{ChannelID: c.ChannelID, ModelKey: "fixture-video"}}
	// Exercise original save, reload, and start service semantics for the protocol vectors.
	d := req
	d.Start = false
	d.CommandID = "save-" + req.CommandID
	d.Draft = &DramaDraftForm{SourceText: "第1集\n第一场 合成车站\n第2集\n第二场 合成车站", StartCommandID: req.CommandID}
	saved, e := p.svc.SaveStudioDramaDraftCommand(t.Context(), p.session, "1", "", d)
	mustJoint(t, e)
	view, e := p.svc.DramaDraft("1", saved.Project.ID)
	mustJoint(t, e)
	if view.Form.StartCommandID != req.CommandID || view.BudgetMicrocredits != req.BudgetMicrocredits {
		t.Fatal("draft lost intent")
	}
	req.ExpectedRevision = &view.ProductionRevision
	out, e := p.svc.StartStudioDramaCommand(t.Context(), p.session, "1", saved.Project.ID, req)
	mustJoint(t, e)
	p.restart()
	out2, e := p.svc.StartStudioDramaCommand(t.Context(), p.session, "1", saved.Project.ID, req)
	mustJoint(t, e)
	if out2.Project.ID != out.Project.ID || !out2.Command.Replayed {
		t.Fatal("duplicate start")
	}
	a, e := p.svc.readStudioDramaAuthority("1", out.Project.ID)
	mustJoint(t, e)
	production, e := p.svc.repo.DramaProduction(out.Project.ID)
	mustJoint(t, e)
	if a.StartID != req.CommandID || a.Payer != "1" || a.Workspace == "" || a.MaxPoints != fmt.Sprint(total) {
		t.Fatal("invalid frozen budget")
	}
	return &dramaRun{s: p.svc, project: &out.Project, production: production, platformRun: a, settings: req.Settings}
}
func (p *jointHost) child(t *testing.T, run *dramaRun, kind string) (*model.DramaJob, func() (*model.Task, error)) {
	t.Helper()
	typ := "image"
	n := p.m.Image
	if kind == "video" {
		typ = "video"
		n = p.m.Command
	}
	m := run.platformRun.Media[n.Model]
	if len(m.Variants) == 0 {
		t.Fatal("unmanaged fixture model")
	}
	j := &model.DramaJob{ID: newID(), ProjectID: run.project.ID, Status: model.DramaJobQueued, Kind: map[string]string{"image": model.DramaJobCastImage, "video": model.DramaJobSegmentVideo}[typ]}
	mustJoint(t, p.svc.repo.CreateDramaJobs([]model.DramaJob{*j}))
	req := CreateTaskRequest{ProjectID: run.project.ID, Type: "canvas_" + typ, Model: n.Model, Prompt: "free", Input: map[string]any{"mode": typ, "config": map[string]any{"channelId": StudioPlatformChannelID, "model": n.Model}}}
	return j, func() (*model.Task, error) {
		return run.persistAndSendDramaMedia(t.Context(), j, req, m.Variants[0], n.Native, m)
	}
}
func (p *jointHost) balance(t *testing.T, id string) platformclient.RunBudgetBalance {
	t.Helper()
	b, e := p.svc.StudioDramaBudget(t.Context(), "1", id)
	mustJoint(t, e)
	return b
}
func (p *jointHost) text(t *testing.T, r *dramaRun, prompt string) *model.Task {
	t.Helper()
	job := model.DramaJob{ID: newID(), ProjectID: r.project.ID, Status: model.DramaJobQueued, Kind: model.DramaJobBible}
	mustJoint(t, p.svc.repo.CreateDramaJobs([]model.DramaJob{job}))
	req := CreateTaskRequest{ProjectID: r.project.ID, Type: "canvas_text", Model: "fixture-chat", Operation: "text", Prompt: prompt, Input: map[string]any{"mode": "text", "config": map[string]any{"channelId": StudioPlatformChannelID, "model": "fixture-chat"}}}
	child, e := r.submitStudioDramaJob(&job, req)
	mustJoint(t, e)
	return child
}
func TestStudioBudgetJointRace(t *testing.T) {
	p := ownedJoint(t, "JOINT_RACE_MANIFEST")
	r := p.start(t, 700)
	previous := p.text(t, r, "synthetic complete")
	mustJoint(t, p.svc.ProcessNextTask())
	saved, e := p.svc.repo.TaskForUser("1", previous.ID)
	mustJoint(t, e)
	if saved.Status != model.TaskStatusSucceeded || saved.ResultJSON == "" || p.balance(t, r.project.ID).RemainingPoints != "600" {
		t.Fatal("expected original result and 600 available")
	}
	queued := p.text(t, r, "queued before budget pause")
	r2 := *r
	prod := *r.production
	r2.production = &prod
	_, one := p.child(t, r, "image")
	_, two := p.child(t, &r2, "video")
	bar := make(chan struct{})
	done := make(chan error, 2)
	for _, f := range []func() (*model.Task, error){one, two} {
		go func() { <-bar; _, e := f(); done <- e }()
	}
	close(bar)
	mustJoint(t, <-done)
	mustJoint(t, <-done)
	b := p.balance(t, r.project.ID)
	var rows []model.Task
	mustJoint(t, p.db.Where("project_id=? AND type IN ?", r.project.ID, []string{"canvas_image", "canvas_video"}).Find(&rows).Error)
	prod2, e := p.svc.repo.DramaProduction(r.project.ID)
	mustJoint(t, e)
	t.Logf("race total=%s held=%s spent=%s available=%s project=%s reason=%s", b.MaxPoints, b.HeldPoints, b.SpentPoints, b.RemainingPoints, prod2.Status, prod2.PauseReason)
	for _, v := range rows {
		t.Logf("child kind=%s status=%s stage=%s provider_id=%t", v.Type, v.Status, v.Stage, v.ProviderRequestID != "")
	}
	if len(rows) != 2 || b.HeldPoints != "400" || b.SpentPoints != "100" || b.RemainingPoints != "200" || prod2.Status != model.DramaStatusWaiting || prod2.PauseReason != "run_budget_exhausted" {
		t.Fatal("race/pause mismatch")
	}
	var accepted, denied int
	for _, row := range rows {
		if row.Status == model.TaskStatusRunning && row.ProviderRequestID != "" {
			accepted++
		}
		if row.Status == model.TaskStatusFailed && row.ProviderRequestID == "" {
			denied++
		}
	}
	if accepted != 1 || denied != 1 {
		t.Fatal("expected exactly one admission")
	}
	p.restart()
	again := p.balance(t, r.project.ID)
	if again != b {
		t.Fatal("restart changed budget")
	}
	mustJoint(t, p.svc.ProcessNextTask())
	waiting, e := p.svc.repo.StudioExecution("1", queued.ID)
	mustJoint(t, e)
	restored, e := p.svc.repo.TaskForUser("1", saved.ID)
	mustJoint(t, e)
	if waiting.State != "prepared" || restored.ResultJSON != saved.ResultJSON || p.balance(t, r.project.ID) != b {
		t.Fatal("new dispatch or lost result while paused")
	}
	t.Log("after pause/restart: prepared text not submitted; earlier result identical")
}
func TestStudioBudgetJointTextRefusal(t *testing.T) {
	p := ownedJoint(t, "JOINT_RACE_MANIFEST")
	r := p.start(t, 40)
	child := p.text(t, r, "text quote 100 on 40")
	mustJoint(t, p.svc.ProcessNextTask())
	before, e := p.svc.repo.DramaProduction(r.project.ID)
	mustJoint(t, e)
	t.Logf("after POST: status=%s reason=%s", before.Status, before.PauseReason)
	time.Sleep(5200 * time.Millisecond)
	mustJoint(t, p.svc.ProcessNextTask())
	after, e := p.svc.repo.DramaProduction(r.project.ID)
	mustJoint(t, e)
	row, e := p.svc.repo.TaskForUser("1", child.ID)
	mustJoint(t, e)
	t.Logf("after original lookup: status=%s reason=%s task=%s stage=%s balance=%+v", after.Status, after.PauseReason, row.Status, row.Stage, p.balance(t, r.project.ID))
	if after.PauseReason != "run_budget_exhausted" || row.Status != model.TaskStatusFailed || p.balance(t, r.project.ID).RemainingPoints != "40" {
		t.Fatal("missing scoped text rejection")
	}
}
func TestStudioBudgetJointFinal(t *testing.T) {
	p := ownedJoint(t, "JOINT_FINAL_MANIFEST")
	var runs []*dramaRun
	var tasks []*model.Task
	for _, n := range []int64{80, 40} {
		r := p.start(t, n)
		_, submit := p.child(t, r, "video")
		v, e := submit()
		mustJoint(t, e)
		b := p.balance(t, r.project.ID)
		if b.HeldPoints != "40" {
			t.Fatalf("expected 40 got %+v", b)
		}
		runs = append(runs, r)
		tasks = append(tasks, v)
	}
	poll := func() { mustJoint(t, os.WriteFile(filepath.Join(p.path, "poll"), nil, 0600)); time.Sleep(time.Second) }
	count := func() int {
		var s struct {
			Posts int `json:"supplier_posts"`
		}
		raw, _ := os.ReadFile(filepath.Join(p.path, "status.json"))
		_ = json.Unmarshal(raw, &s)
		return s.Posts
	}
	poll()
	start := time.Now()
	for count() < 2 && time.Since(start) < 15*time.Second {
		time.Sleep(150 * time.Millisecond)
	}
	if count() != 2 {
		t.Fatalf("expected 2 free dispatches, got %d", count())
	}
	p.restart()
	mustJoint(t, os.WriteFile(filepath.Join(p.path, "final"), nil, 0600))
	for i, r := range runs {
		r.s = p.svc
		t.Logf("before restart poll: %+v", p.balance(t, r.project.ID))
		orig, e := p.svc.repo.TaskForUser("1", tasks[i].ID)
		mustJoint(t, e)
		if orig.PlatformGenerationRequest != tasks[i].PlatformGenerationRequest {
			t.Fatal("original lost")
		}
	}
	for i := 0; i < 8; i++ {
		poll()
		if p.balance(t, runs[0].project.ID).SpentPoints == "60" {
			break
		}
	}
	for i, r := range runs {
		b := p.balance(t, r.project.ID)
		grant, e := p.svc.decryptSettingSecret(r.platformRun.grant)
		mustJoint(t, e)
		g, e := p.svc.studioPlatform.Client.GetMediaGeneration(t.Context(), platformclient.MediaGenerationAuth{Execution: &platformclient.ExecutionContext{Authorization: grant}}, tasks[i].PlatformGenerationRequest)
		mustJoint(t, e)
		t.Logf("after worker restart max=%s held=%s spent=%s remaining=%s exec=%s funds=%s provider_task=%s", b.MaxPoints, b.HeldPoints, b.SpentPoints, b.RemainingPoints, g.ExecutionState, g.FundsState, g.TaskID)
		if g.ExecutionState != "succeeded" || g.TaskID == "" || i == 0 && (b.HeldPoints != "0" || b.SpentPoints != "60" || b.RemainingPoints != "20" || g.FundsState != "settled") || i == 1 && (b.HeldPoints != "40" || b.SpentPoints != "0" || b.RemainingPoints != "0" || g.FundsState == "settled") {
			t.Fatal("unexpected final settlement")
		}
	}
	if count() != 2 {
		t.Fatal("duplicate supplier call after restart")
	}
}
func TestStudioBudgetJointUnknownText(t *testing.T) {
	p := ownedJoint(t, "JOINT_RACE_MANIFEST")
	r := p.start(t, 600)
	job := model.DramaJob{ID: newID(), ProjectID: r.project.ID, Status: model.DramaJobQueued, Kind: model.DramaJobBible}
	mustJoint(t, p.svc.repo.CreateDramaJobs([]model.DramaJob{job}))
	req := CreateTaskRequest{ProjectID: r.project.ID, Type: "canvas_text", Model: "fixture-chat", Operation: "text", Prompt: "joint_truncate", Input: map[string]any{"mode": "text", "config": map[string]any{"channelId": StudioPlatformChannelID, "model": "fixture-chat"}}}
	child, e := r.submitStudioDramaJob(&job, req)
	mustJoint(t, e)
	readCount := func() int {
		b, _ := os.ReadFile(filepath.Join(p.path, "status.json"))
		var s struct {
			Count int `json:"text_posts"`
		}
		_ = json.Unmarshal(b, &s)
		return s.Count
	}
	initial := readCount()
	mustJoint(t, p.svc.ProcessNextTask())
	time.Sleep(300 * time.Millisecond)
	p.restart()
	auth, e := p.svc.decryptSettingSecret(r.platformRun.grant)
	mustJoint(t, e)
	for range 2 {
		result, err := p.svc.studioPlatform.Client.RecoverText(context.Background(), platformclient.ExecutionContext{Authorization: auth}, "studio-"+child.ID)
		mustJoint(t, err)
		if result.Data.Status != "pending" || result.Data.RequestID != "studio-"+child.ID {
			t.Fatal("unknown must retain original pending child")
		}
		t.Logf("original recovery status=%s", result.Data.Status)
	}
	time.Sleep(5200 * time.Millisecond)
	mustJoint(t, p.svc.ProcessNextTask())
	current, e := p.svc.repo.TaskForUser("1", child.ID)
	mustJoint(t, e)
	if current.Status != model.TaskStatusRunning || current.ID != child.ID {
		t.Fatal("host worker lost unknown request")
	}
	b := p.balance(t, r.project.ID)
	after := readCount()
	t.Logf("unknown child=%s held=%s spent=%s calls=%d", child.ID, b.HeldPoints, b.SpentPoints, after-initial)
	if b.HeldPoints != "100" || b.SpentPoints != "0" || b.RemainingPoints != "500" || after-initial != 1 {
		t.Fatal("unknown hold/recovery mismatch")
	}
	_ = strings.HasPrefix
}
