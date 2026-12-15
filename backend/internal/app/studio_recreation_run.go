package app

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// Local integration: Studio is the sole authority for the job. Neither the
// renderer nor Hypit receives a session, database connection or product key.
type RecreationInput struct {
	CommandID   string          `json:"commandId"`
	Source      string          `json:"source"`
	Identity    string          `json:"identity"`
	Prompt      string          `json:"prompt"`
	SkillID     string          `json:"skillId"`
	Director    string          `json:"director"`
	Image       string          `json:"image"`
	Video       string          `json:"video"`
	Resolution  string          `json:"resolution"`
	Ratio       string          `json:"ratio"`
	Parent      string          `json:"parent,omitempty"`
	Redo        string          `json:"redo,omitempty"`
	RedoFrom    int64           `json:"redoFromMs,omitempty"`
	RedoUntil   int64           `json:"redoUntilMs,omitempty"`
	Optimize    bool            `json:"optimize,omitempty"`
	Mode        string          `json:"mode,omitempty"`
	Images      []string        `json:"images,omitempty"`
	StyleImages []string        `json:"styleImages,omitempty"`
	Style       string          `json:"style,omitempty"`
	Snapshot    json.RawMessage `json:"snapshot,omitempty"`
}

type RecreationIssue struct {
	Segment      string `json:"segment"`
	SegmentFrom  *int64 `json:"segmentFromMs,omitempty"`
	SegmentUntil *int64 `json:"segmentUntilMs,omitempty"`
	From         int64  `json:"fromMs"`
	Until        int64  `json:"untilMs"`
	Message      string `json:"message"`
}

type RecreationRun struct {
	ID               string                 `json:"id"`
	Status           string                 `json:"status"`
	Stage            string                 `json:"stage"`
	Detail           string                 `json:"detail,omitempty"`
	ResourceID       string                 `json:"resourceId,omitempty"`
	Updated          time.Time              `json:"updated"`
	Issues           []RecreationIssue      `json:"issues,omitempty"`
	Parent           string                 `json:"parent,omitempty"`
	Redone           string                 `json:"redone,omitempty"`
	Suggestion       string                 `json:"suggestion,omitempty"`
	ReviewIncomplete bool                   `json:"reviewIncomplete,omitempty"`
	PairedReview     bool                   `json:"pairedReview,omitempty"`
	QuietReference   bool                   `json:"quietReference,omitempty"`
	Created          time.Time              `json:"created"`
	Input            *RecreationInput       `json:"input,omitempty"`
	RetryAudio       []string               `json:"retryAudio,omitempty"`
	ApprovedAudio    []string               `json:"approvedAudio,omitempty"`
	Muted            bool                   `json:"muted,omitempty"`
	VideoRetries     []recreationVideoRetry `json:"videoRetries,omitempty"`
	VideoFailed      []string               `json:"videoFailed,omitempty"`
	CaptureFailed    []string               `json:"captureFailed,omitempty"`
}

type recreationVideoRetry struct {
	Tasks []string `json:"tasks"`
	Model string   `json:"model"`
}

var recreationVideoModel = regexp.MustCompile(`^seedance-2\.0(-mini)?(-ch[0-9]{2})?$`)

func (r RecreationRun) activeVideo(fallback string) string {
	if n := len(r.VideoRetries); n > 0 {
		return r.VideoRetries[n-1].Model
	}
	return fallback
}

// Only an explicit continuation of the exact failed tasks can select a new
// route. The accepted user input and existing tasks remain immutable.
func (r *RecreationRun) continueVideo(prior RecreationRun, modelName string, tasks []string) error {
	r.VideoRetries = prior.VideoRetries
	if (len(prior.VideoFailed) == 0 || len(prior.RetryAudio) > 0) && len(tasks) == 0 && modelName == "" {
		return nil
	}
	if prior.Status != "failed" || len(tasks) == 0 || !slices.Equal(prior.VideoFailed, tasks) || len(prior.RetryAudio) != 0 || !recreationVideoModel.MatchString(modelName) {
		return creationConflict("请刷新任务后确认要继续的失败视频和渠道")
	}
	r.VideoRetries = append(slices.Clone(r.VideoRetries), recreationVideoRetry{Tasks: slices.Clone(tasks), Model: modelName})
	return nil
}

type recreationJob struct {
	s       *Service
	user    *model.User
	session platformclient.SessionContext
	input   RecreationInput
	dir     string
	state   RecreationRun
	row     model.StudioRecreation
	// Only the explicit resume endpoint may approve a new attempt for a
	// failed capture. Replaying the original creation command cannot do so.
	resumed *RecreationRun
}

var activeRecreations sync.Map

func recreationDir(user, key string) (string, error) {
	dir := os.Getenv("STUDIO_RECREATION_DATA")
	if !filepath.IsAbs(dir) || !studioMaterialID.MatchString(key) {
		return "", BadAuthRequest("复刻服务或任务标识不可用")
	}
	return filepath.Join(dir, studioTaskID(user, "recreate:"+key)), nil
}

func (s *Service) RecreationStatus(user, key string) (RecreationRun, error) {
	var state RecreationRun
	dir, e := recreationDir(user, key)
	if e != nil {
		return state, e
	}
	row, e := s.repo.RecreationRecord(user, "run", key)
	if errors.Is(e, gorm.ErrRecordNotFound) {
		// One-time import of a verified pre-index Studio work directory.
		b, err := os.ReadFile(filepath.Join(dir, "run.json"))
		intent, ie := os.ReadFile(filepath.Join(dir, "intent.json"))
		var original RecreationInput
		if err != nil || ie != nil || json.Unmarshal(b, &state) != nil || json.Unmarshal(intent, &original) != nil || original.CommandID != key || state.ID != key {
			return state, NotFound("复刻任务不存在")
		}
		row = model.StudioRecreation{UserID: user, Kind: "run", Key: key, Intent: string(intent), Payload: string(b), CreatedAt: state.Updated}
		if _, e = s.repo.SaveRecreation(&row, 0); e != nil {
			return state, e
		}
	} else if e != nil {
		return state, e
	}
	return s.recreationSnapshot(dir, row)
}

func recreationLeaseScope(dir string) string {
	return "studio:recreation:" + filepath.Base(dir)
}

func (s *Service) recreationSnapshot(dir string, row model.StudioRecreation) (RecreationRun, error) {
	var state RecreationRun
	if e := json.Unmarshal([]byte(row.Payload), &state); e != nil {
		return state, e
	}
	var in RecreationInput
	if e := json.Unmarshal([]byte(row.Intent), &in); e != nil {
		return state, e
	}
	state.Input = &in
	state.Created = row.CreatedAt
	if state.Status == "failed" && strings.HasPrefix(state.Detail, "生成未完成 ") && len(state.VideoFailed) == 0 {
		// Resolve the original pilot receipt from this user's private job.
		// Never infer a failed generation from the displayed stage alone.
		files, _ := filepath.Glob(filepath.Join(dir, "exchange", "*.receipt.json"))
		for _, f := range files {
			data, e := os.ReadFile(f)
			var receipt struct{ TaskID, Status, Kind, Funds, Error string }
			if e == nil && json.Unmarshal(data, &receipt) == nil && receipt.Kind == "video" && receipt.Status == "failed" &&
				receipt.Funds == "released" && receipt.TaskID != "" && strings.Contains(state.Detail, receipt.TaskID) &&
				strings.Contains(receipt.Error, "模型供应服务配置异常") {
				state.VideoFailed = append(state.VideoFailed, receipt.TaskID)
			}
		}
		slices.Sort(state.VideoFailed)
	}
	if state.Status == "succeeded" && len(state.Issues) > 0 {
		var plan struct {
			Shots []recreationShot `json:"shots"`
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "plan.json")); err == nil && json.Unmarshal(raw, &plan) == nil {
			for i := range state.Issues {
				state.Issues[i].limitRedoToAppearance(plan.Shots)
			}
		}
	}
	if _, ok := activeRecreations.Load(dir); !ok && state.Status == "running" {
		busy, err := s.coordinator.HasActiveLease(context.Background(), recreationLeaseScope(dir))
		if err != nil {
			return state, err
		}
		if !busy {
			state.Status = "interrupted"
			state.Detail = "制作已暂停，点击继续将先查询原任务。"
		}
	}
	return state, nil
}

// Older pilot takes may contain multiple shots, separated by unchanged
// inserts. Preserve the accepted portions and expose the precise replacement
// range in the UI before the user submits a revision.
func (issue *RecreationIssue) limitRedoToAppearance(shots []recreationShot) {
	if issue.SegmentFrom == nil || issue.SegmentUntil == nil {
		return
	}
	left, right := *issue.SegmentFrom, *issue.SegmentUntil
	var hit *recreationShot
	for i, s := range shots {
		if !s.Target || s.From >= issue.Until || s.Until <= issue.From || s.From >= right || s.Until <= left {
			continue
		}
		if hit != nil {
			return
		}
		hit = &shots[i]
	}
	if hit != nil {
		a, b := max(left, hit.From), min(right, hit.Until)
		if b > a && issue.From >= a && issue.Until <= b {
			issue.SegmentFrom, issue.SegmentUntil = &a, &b
		}
	}
}

func (j *recreationJob) save(phase, stage, detail string) error {
	j.state.Status, j.state.Stage, j.state.Detail, j.state.Updated = phase, stage, detail, time.Now()
	data, e := json.Marshal(j.state)
	if e != nil {
		return e
	}
	j.row.Payload = string(data)
	ok, e := j.s.repo.SaveRecreation(&j.row, j.row.Revision)
	if e != nil {
		return e
	}
	if !ok {
		return creationConflict("同一命令已在处理，请刷新作品")
	}
	path := filepath.Join(j.dir, "run.json")
	if e = os.WriteFile(path+".tmp", data, 0600); e != nil {
		return e
	}
	return os.Rename(path+".tmp", path)
}

func (s *Service) StartRecreation(user *model.User, session platformclient.SessionContext, in RecreationInput) (RecreationRun, error) {
	return s.startRecreation(user, session, in, nil, "", nil, nil)
}

func (s *Service) ResumeRecreation(user *model.User, session platformclient.SessionContext, key string, mute []string, video string, tasks []string) (RecreationRun, error) {
	state, err := s.RecreationStatus(user.ID, key)
	if err != nil || (state.Status != "failed" && state.Status != "interrupted") {
		return state, err
	}
	return s.startRecreation(user, session, *state.Input, mute, video, tasks, &state)
}

// Only this run's recorded failures are eligible. The original intent and all
// previously accepted model command IDs stay unchanged on ordinary resume.
func (state *RecreationRun) resumeAudio(mute []string) error {
	if len(state.RetryAudio) == 0 && len(mute) == 0 {
		return nil
	}
	if len(mute) == 0 || !slices.Equal(state.RetryAudio, mute) {
		return creationConflict("音频版权审核未通过，请核对失败片段后选择去掉参考音轨重试")
	}
	state.ApprovedAudio = append(state.ApprovedAudio, mute...)
	state.RetryAudio = nil
	state.Muted = true
	return nil
}

func (s *Service) startRecreation(user *model.User, session platformclient.SessionContext, in RecreationInput, mute []string, video string, tasks []string, resumed *RecreationRun) (RecreationRun, error) {
	var out RecreationRun
	if !user.PlatformAuthenticated || session.Origin == "" {
		return out, BadAuthRequest("请先登录 Studio")
	}
	if in.Parent != "" {
		base, e := s.recreationRevision(user.ID, in)
		if e != nil {
			return out, e
		}
		in = base
	} else if in.Redo != "" || in.RedoFrom != 0 || in.RedoUntil != 0 {
		return out, BadAuthRequest("请选择原作品的问题片段")
	}
	if in.SkillID == "" {
		skill, e := s.recreationSkill(user)
		if e != nil {
			return out, e
		}
		in.SkillID = skill
	}
	if in.Director == "" {
		in.Director = "gpt-6.2-astra"
	}
	in.Image = recreationImageModel(in.Image)
	if in.Mode != "" && in.Mode != "motion_transfer" && in.Mode != "object_swap" {
		return out, BadAuthRequest("请选择复刻方式")
	}
	if !in.Optimize && !recreationVideoModel.MatchString(in.Video) {
		return out, BadAuthRequest("请选择支持视频参考的 Seedance 2.0 或 Mini")
	}
	if len(in.Images)+len(in.StyleImages) > 8 {
		return out, BadAuthRequest("最多使用九张图片")
	}
	seen := map[string]bool{in.Identity: true}
	for _, id := range slices.Concat(in.Images, in.StyleImages) {
		if !studioMaterialID.MatchString(id) || seen[id] {
			return out, BadAuthRequest("请检查参考图，不能重复")
		}
		seen[id] = true
	}
	if !studioMaterialID.MatchString(in.Source) || !studioMaterialID.MatchString(in.Identity) || !studioMaterialID.MatchString(in.SkillID) || strings.TrimSpace(in.Prompt) == "" {
		return out, BadAuthRequest("请选择原视频、身份图和复刻要求")
	}
	dir, e := recreationDir(user.ID, in.CommandID)
	if e != nil {
		return out, e
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return out, e
	}
	body, _ := json.Marshal(in)
	path := filepath.Join(dir, "intent.json")
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(body))
	if hash, loaded := activeRecreations.LoadOrStore(dir, fingerprint); loaded {
		if hash != fingerprint {
			return out, creationConflict("复刻命令对应另一份输入")
		}
		return s.RecreationStatus(user.ID, in.CommandID)
	}
	started := false
	defer func() {
		if !started {
			activeRecreations.Delete(dir)
		}
	}()
	lease, acquired, err := s.coordinator.AcquireLease(context.Background(), recreationLeaseScope(dir), 1, 45*time.Second)
	if err != nil {
		return out, err
	}
	if !acquired {
		return out, creationConflict("此作品正在制作中，请刷新作品查看进度")
	}
	defer func() {
		if !started {
			lease.Release()
		}
	}()
	next := RecreationRun{ID: in.CommandID, Parent: in.Parent, Redone: in.Redo}
	row, err := s.repo.RecreationRecord(user.ID, "run", in.CommandID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = model.StudioRecreation{UserID: user.ID, Kind: "run", Key: in.CommandID, Intent: string(body)}
	} else if err != nil {
		return out, err
	} else {
		if row.Intent != string(body) {
			return out, creationConflict("复刻命令对应另一份输入")
		}
		done, err := s.recreationSnapshot(dir, row)
		if err != nil {
			return out, err
		}
		if done.Status == "succeeded" || resumed == nil || !resumed.Updated.Equal(done.Updated) {
			return done, nil
		}
		next.ApprovedAudio, next.RetryAudio, next.Muted = done.ApprovedAudio, done.RetryAudio, done.Muted
		if err := next.continueVideo(done, video, tasks); err != nil {
			return out, err
		}
		if _, err = os.Stat(path); err != nil {
			return out, creationConflict("请先恢复原工程缓存，避免重复生成")
		}
	}
	if err := next.resumeAudio(mute); err != nil {
		return out, err
	}
	old, e := os.ReadFile(path)
	if e == nil {
		if string(old) != string(body) {
			return out, creationConflict("复刻命令对应另一份输入")
		}
		if done, err := s.RecreationStatus(user.ID, in.CommandID); err == nil && done.Status == "succeeded" {
			return done, nil
		}
	} else if errors.Is(e, os.ErrNotExist) {
		if e = os.WriteFile(path, body, 0600); e != nil {
			return out, e
		}
	} else {
		return out, e
	}
	j := &recreationJob{s: s, row: row, user: &model.User{ID: user.ID, PlatformSessionID: user.PlatformSessionID, PlatformAuthenticated: true}, session: session, input: in, dir: dir, state: next, resumed: resumed}
	if e = j.save("running", "准备制作", ""); e != nil {
		return out, e
	}
	out = j.state
	out.Input = &in
	out.Created = j.row.CreatedAt
	started = true
	go func() {
		defer activeRecreations.Delete(dir)
		defer lease.Release()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Hour)
		defer cancel()
		go func() {
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if lease.Renew(ctx) != nil {
						cancel()
						return
					}
				}
			}
		}()
		if err := j.execute(ctx); err != nil {
			if ctx.Err() == nil {
				_ = j.save("failed", j.state.Stage, err.Error())
			}
		} else if j.input.Optimize {
			_ = j.save("succeeded", "优化完成", "")
		} else {
			_ = j.save("succeeded", "作品已保存", "")
		}
	}()
	return out, nil
}

func (j *recreationJob) execute(ctx context.Context) error {
	worker, e := filepath.Abs("recreation/worker.py")
	if e != nil {
		return e
	}
	cmd := exec.CommandContext(ctx, "python", "-u", "-X", "utf8", worker)
	cmd.Dir = j.dir
	if j.input.Parent != "" {
		base, err := recreationDir(j.user.ID, j.input.Parent)
		if err != nil {
			return err
		}
		cmd.Env = append(cmd.Env, "STUDIO_RECREATION_PARENT="+base)
	}
	for _, key := range []string{"SYSTEMROOT", "WINDIR", "PATH", "PATHEXT", "TEMP", "TMP", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "HOME", "LANG", "STUDIO_HYPIT_ROOT", "STUDIO_HYPIT_CHROME"} {
		if val := os.Getenv(key); val != "" {
			cmd.Env = append(cmd.Env, key+"="+val)
		}
	}
	log, e := os.OpenFile(filepath.Join(j.dir, "worker.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer log.Close()
	cmd.Stderr = log
	replies, e := cmd.StdinPipe()
	if e != nil {
		return e
	}
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	if e = cmd.Start(); e != nil {
		return e
	}
	input := bufio.NewScanner(stdout)
	input.Buffer(make([]byte, 65536), 2<<20)
	encoder := json.NewEncoder(replies)
	var failure string
	for input.Scan() {
		var call struct {
			Op      string          `json:"op"`
			Args    json.RawMessage `json:"args"`
			Request string          `json:"request"`
		}
		if e = json.Unmarshal(input.Bytes(), &call); e != nil {
			break
		}
		value, err := j.invoke(ctx, call.Op, call.Args)
		reply := map[string]any{"data": value}
		if err != nil {
			failure = err.Error()
			reply = map[string]any{"error": failure}
			var app *AppError
			if errors.As(err, &app) {
				reply["status"] = app.Status
			}
		} else {
			failure = ""
		}
		reply["request"] = call.Request
		if e = encoder.Encode(reply); e != nil {
			break
		}
	}
	_ = replies.Close()
	if e != nil || input.Err() != nil {
		_ = cmd.Process.Kill()
	}
	if err := cmd.Wait(); err != nil || (j.state.ResourceID == "" && j.state.Suggestion == "") {
		if failure != "" {
			return errors.New(failure)
		}
		return errors.New("制作中断，请检查当前步骤并沿原任务继续")
	}
	return nil
}

func (j *recreationJob) invoke(ctx context.Context, op string, a json.RawMessage) (any, error) {
	var v struct {
		Stage, Detail, ID, Name, Kind, File string
		Width, Height                       int
		DurationMs                          int64
		Issues                              []RecreationIssue
		ReviewIncomplete                    bool
		PairedReview, QuietReference        bool
		Muted                               bool
		TaskIDs                             []string
	}
	if err := json.Unmarshal(a, &v); err != nil {
		return nil, err
	}
	switch op {
	case "progress":
		return nil, j.save("running", v.Stage, v.Detail)
	case "audioDecision":
		if len(v.TaskIDs) == 0 || j.input.Optimize {
			return nil, BadAuthRequest("缺少音频失败片段")
		}
		for _, id := range v.TaskIDs {
			if !slices.Contains(j.state.ApprovedAudio, id) && !slices.Contains(j.state.RetryAudio, id) {
				j.state.RetryAudio = append(j.state.RetryAudio, id)
			}
		}
		if len(j.state.RetryAudio) != 0 {
			return false, j.save("running", "音频版权审核未通过", "")
		}
		return true, nil
	case "failedVideos":
		j.state.VideoFailed = mergeRecreationFailures(j.state.VideoFailed, v.TaskIDs)
		return true, nil
	case "failedCaptures":
		j.state.CaptureFailed = mergeRecreationFailures(j.state.CaptureFailed, v.TaskIDs)
		return true, nil
	case "failed":
		return nil, errors.New(v.Detail)
	case "catalog":
		return j.catalog(ctx, v.Name, v.Kind)
	case "fetch":
		return j.fetch(ctx, v.ID, v.File)
	case "upload":
		return j.upload(ctx, v.File, StudioResourceMeta{Width: v.Width, Height: v.Height, DurationMs: v.DurationMs})
	case "uploadGroup":
		var group struct{ Items []json.RawMessage }
		if err := json.Unmarshal(a, &group); err != nil || len(group.Items) == 0 || len(group.Items) > 4 {
			return nil, BadAuthRequest("素材批次大小无效")
		}
		// Independent uploads only. Each still uses Studio's per-file command,
		// adoption and receipt. Preserve original ordering on return.
		results := make([]any, len(group.Items))
		errs := make([]error, len(group.Items))
		var wg sync.WaitGroup
		for i, item := range group.Items {
			wg.Add(1)
			go func(index int, data json.RawMessage) {
				defer wg.Done()
				results[index], errs[index] = j.invoke(ctx, "upload", data)
			}(i, item)
		}
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			return nil, err
		}
		return results, nil
	case "agent":
		var req CloudAgentRequest
		if e := json.Unmarshal(a, &req); e != nil {
			return nil, e
		}
		if req.Recreation == nil || req.CanvasID != j.canvas() || req.ChannelModelKey != j.input.Director {
			return nil, BadAuthRequest("制作上下文不一致")
		}
		r, _, err := j.s.CreateStudioCloudAgentRun(ctx, j.user.ID, j.session, req, "")
		if err != nil {
			return nil, err
		}
		return r.ID, nil
	case "agentStatus":
		return j.agentStatus(v.ID)
	case "nodes":
		return j.bind(a)
	case "submit", "poll":
		if j.input.Optimize || (j.input.Parent != "" && j.input.Redo == "") {
			return nil, BadAuthRequest("此任务只允许使用现有素材")
		}
		return j.task(ctx, a, op == "submit")
	case "suggestion":
		if !j.input.Optimize || strings.TrimSpace(v.Detail) == "" {
			return nil, BadAuthRequest("没有有效的建议")
		}
		j.state.Suggestion = strings.TrimSpace(v.Detail)
		return true, nil
	case "finish":
		res, e := j.s.StudioResource(ctx, j.user.ID, v.ID)
		if e != nil {
			return nil, e
		}
		if res.Kind != "video" || res.Status != model.ResourceStatusReady {
			return nil, errors.New("成片尚未保存")
		}
		j.state.ResourceID = v.ID
		j.state.Muted = j.state.Muted || v.Muted
		j.state.Issues, j.state.ReviewIncomplete = v.Issues, v.ReviewIncomplete
		j.state.PairedReview, j.state.QuietReference = v.PairedReview, v.QuietReference
		return true, nil
	}
	return nil, io.ErrUnexpectedEOF
}

// A revision always belongs to a new command. The caller cannot swap models,
// change references or name another user's working directory.
func (s *Service) recreationRevision(user string, req RecreationInput) (RecreationInput, error) {
	var in RecreationInput
	if req.CommandID == req.Parent || req.Optimize || (req.Redo == "" && (req.RedoFrom != 0 || req.RedoUntil != 0)) {
		return in, BadAuthRequest("请使用新的复刻命令")
	}
	status, err := s.RecreationStatus(user, req.Parent)
	if err != nil {
		return in, err
	}
	if status.Status != "succeeded" || status.ResourceID == "" {
		return in, creationConflict("原作品未完成")
	}
	var from, until int64
	segment := req.Redo
	if segment != "" {
		ok := false
		for _, i := range status.Issues {
			if i.Segment == segment && recreationName.MatchString(i.Segment) && i.SegmentFrom != nil && i.SegmentUntil != nil && *i.SegmentUntil > *i.SegmentFrom {
				if (req.RedoFrom != 0 || req.RedoUntil != 0) && (req.RedoFrom != *i.SegmentFrom || req.RedoUntil != *i.SegmentUntil) {
					continue
				}
				if ok && (from != *i.SegmentFrom || until != *i.SegmentUntil) {
					return in, BadAuthRequest("请选择本次要重做的出现时间")
				}
				ok = true
				from, until = *i.SegmentFrom, *i.SegmentUntil
			}
		}
		if !ok {
			return in, BadAuthRequest("请选择已标注问题的片段")
		}
	}
	dir, err := recreationDir(user, req.Parent)
	if err != nil {
		return in, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "intent.json"))
	if err != nil || json.Unmarshal(data, &in) != nil || in.CommandID != req.Parent {
		return in, NotFound("找不到原作品输入")
	}
	in.Parent, in.Redo, in.CommandID = req.Parent, req.Redo, req.CommandID
	in.Video = status.activeVideo(in.Video)
	in.RedoFrom, in.RedoUntil = from, until
	return in, nil
}

func mergeRecreationFailures(previous, incoming []string) []string {
	ids := append(slices.Clone(previous), incoming...)
	slices.Sort(ids)
	return slices.Compact(ids)
}

func (j *recreationJob) canvas() string {
	return "vr" + strings.ReplaceAll(filepath.Base(j.dir), "-", "")
}
