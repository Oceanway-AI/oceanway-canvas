package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

// 短剧调度循环：每个运行中的项目按“同步任务结果 → 规划新工作 → 按优先级派发”推进。
// 所有状态都在数据库里，进程重启或多副本部署时由租约保证同一项目只被一个循环推进。

const (
	dramaTickInterval           = 3 * time.Second
	dramaLeaseTTL               = 2 * time.Minute
	dramaProjectsPerTick        = 20
	dramaEpisodeWindow          = 12
	dramaPlanBatchRunes         = 30000
	dramaPlanBatchChapters      = 12
	dramaBibleSampleRunes       = 40000
	dramaBudgetPauseReason      = "已达到预算上限，提高预算后可继续"
	dramaCreditsReason          = "可用积分不足，请处理额度后重试受影响任务"
	dramaPromptAutoRewriteLimit = 1
	dramaAttemptAutoRewrite     = "auto_rewrite"
)

var dramaWake = struct {
	once sync.Once
	ch   chan struct{}
}{}

func dramaWakeChannel() chan struct{} {
	dramaWake.once.Do(func() { dramaWake.ch = make(chan struct{}, 1) })
	return dramaWake.ch
}

func (s *Service) wakeDramaScheduler() {
	select {
	case dramaWakeChannel() <- struct{}{}:
	default:
	}
}

// wakeDramaAfterTask 在短剧任务进入终态后立即唤醒调度，回写结果和派发下一步不用等下一个轮询周期。
// 只看短剧提交的任务；分离式回查中的任务每 15 秒执行一次但仍未结束，不唤醒。
func (s *Service) wakeDramaAfterTask(taskID string, inputJSON string) {
	if !strings.Contains(inputJSON, `"drama_production"`) {
		return
	}
	task, err := s.repo.Task(taskID)
	if err != nil {
		return
	}
	switch task.Status {
	case model.TaskStatusSucceeded, model.TaskStatusFailed, model.TaskStatusCancelled:
		s.wakeDramaScheduler()
	}
}

func (s *Service) startDramaScheduler() {
	s.runWorkerLoop(func(ctx context.Context) {
		ticker := time.NewTicker(dramaTickInterval)
		defer ticker.Stop()
		for {
			s.tickDramaProductions(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-dramaWakeChannel():
			}
		}
	})
}

func (s *Service) tickDramaProductions(ctx context.Context) {
	if s.IsDraining() {
		return
	}
	productions, err := s.repo.RunningDramaProductions(dramaProjectsPerTick)
	if err != nil {
		slog.Warn("drama scheduler load failed", "error", err)
		return
	}
	for i := range productions {
		if ctx.Err() != nil {
			return
		}
		release, acquired, err := s.coordinator.Acquire(ctx, "drama:"+productions[i].ProjectID, 1, dramaLeaseTTL)
		if err != nil || !acquired {
			continue
		}
		if err := s.tickDrama(&productions[i]); err != nil {
			slog.Warn("drama tick failed", "project", productions[i].ProjectID, "error", err)
		}
		release()
	}
}

// dramaRun 是一次 tick 内的工作集，避免同一 tick 反复读库。
type dramaRun struct {
	platformRun *studioDramaAuthority
	s           *Service
	production  *model.DramaProduction
	project     *model.Project
	settings    DramaSettings
	meta        dramaBibleMeta
	casts       []model.DramaCast
	castByID    map[string]*model.DramaCast
	active      map[string]bool
	// running 是各并发池（见 dramaDispatchPool）正在运行的作业数。
	running map[string]int
	newJobs []model.DramaJob
	// imageSizes 缓存本轮调度中“期望画幅 → 模型尺寸参数”的换算，避免每张参考图重复读取能力合同。
	imageSizes map[string]dramaImageRequest
}

func dramaJobKey(kind, episodeID, shotID, castID string) string {
	if kind == model.DramaJobCompose {
		kind = model.DramaJobRender
	}
	return kind + "|" + episodeID + "|" + shotID + "|" + castID
}

func (s *Service) tickDrama(productionRow *model.DramaProduction) error {
	fresh, err := s.repo.DramaProduction(productionRow.ProjectID)
	if err != nil {
		return err
	}
	productionRow = fresh
	project, err := s.repo.ProjectForUser(productionRow.UserID, productionRow.ProjectID)
	if err != nil {
		return err
	}
	run := &dramaRun{s: s, production: productionRow, project: project, settings: parseDramaSettings(productionRow.SettingsJSON), meta: parseDramaBibleMeta(productionRow.BibleJSON)}
	if s.UsesPlatformIdentity() {
		run.platformRun, err = s.readStudioDramaAuthority(project.UserID, project.ID)
		if err != nil {
			return err
		}
	}
	status := productionRow.Status
	if err := run.syncJobs(); err != nil {
		return err
	}
	allowGeneration := run.production.Status == model.DramaStatusRunning
	if allowGeneration {
		if err := run.loadCasts(); err != nil {
			return err
		}
		if err := run.plan(); err != nil {
			return err
		}
		now := time.Now()
		run.production.LastTickAt = &now
	}
	if err := s.repo.CreateDramaJobs(run.newJobs); err != nil {
		return err
	}
	if err := run.dispatch(allowGeneration); err != nil {
		return err
	}
	return s.repo.SaveDramaProductionProgress(run.production, status, run.production.Status != status)
}

func (r *dramaRun) loadCasts() error {
	if r.castByID != nil {
		return nil
	}
	casts, err := r.s.repo.DramaCasts(r.production.ProjectID)
	if err != nil {
		return err
	}
	r.casts = casts
	r.castByID = make(map[string]*model.DramaCast, len(casts))
	for i := range r.casts {
		r.castByID[r.casts[i].ID] = &r.casts[i]
	}
	return nil
}

// syncJobs 读取已派发任务的终态并写回业务对象。
func (r *dramaRun) syncJobs() error {
	jobs, err := r.s.repo.DramaJobsByStatus(r.project.ID, model.DramaJobQueued, model.DramaJobRunning, model.DramaJobFailed)
	if err != nil {
		return err
	}
	r.active = map[string]bool{}
	r.running = map[string]int{}
	for i := range jobs {
		job := &jobs[i]
		condenseHeld := false
		if job.Status == model.DramaJobFailed {
			// 暂停后掉出运行中列表的可恢复失败：拉回运行并重新排队下载/保存。
			if err := r.recoverFailedJobMedia(job); err != nil {
				var deferred *dramaSyncDeferred
				if !errors.As(err, &deferred) {
					return err
				}
				slog.Warn("drama recoverable job sync deferred", "project", r.project.ID, "job", job.ID, "error", deferred.err)
			}
		}
		if job.Status == model.DramaJobRunning {
			if err := r.syncRunningJob(job); err != nil {
				var deferred *dramaSyncDeferred
				if !errors.As(err, &deferred) {
					return err
				}
				// 等待后台尾帧时保持作业运行，数据库错误留待下一轮重读。
				var tail *dramaPendingTail
				condenseHeld = errors.Is(deferred.err, errDramaCondensePaused)
				if !errors.As(deferred.err, &tail) && !condenseHeld {
					slog.Warn("drama job sync deferred", "project", r.project.ID, "job", job.ID, "error", deferred.err)
				}
			}
		}
		if job.Status == model.DramaJobQueued || job.Status == model.DramaJobRunning {
			r.active[dramaJobKey(job.Kind, job.EpisodeID, job.ShotID, job.CastID)] = true
			if job.Status == model.DramaJobRunning && !condenseHeld {
				r.running[dramaDispatchPool(job.Kind)]++
			}
		}
	}
	return nil
}

// dramaTaskMediaRecoveryRetryable 表示失败任务仍有作品恢复检查点且未用尽自动重试窗口。
func (s *Service) dramaTaskMediaRecoveryRetryable(task *model.Task) bool {
	if task == nil || task.Status != model.TaskStatusFailed || strings.TrimSpace(task.MediaRecoveryJSON) == "" {
		return false
	}
	checkpoint, err := s.decodeMediaCheckpoint(task)
	if err != nil {
		return false
	}
	return checkpoint.Attempts < len(mediaRecoveryDelays) && time.Since(checkpoint.StartedAt) < 20*time.Minute
}

// recoverFailedJobMedia 把“上游已成功、本地保存失败”的作业重新置为运行并排队恢复下载。
func (r *dramaRun) recoverFailedJobMedia(job *model.DramaJob) error {
	if strings.TrimSpace(job.TaskID) == "" {
		return nil
	}
	task, err := r.s.repo.Task(job.TaskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return &dramaSyncDeferred{err: err}
	}
	if !r.s.dramaTaskMediaRecoveryRetryable(task) {
		return nil
	}
	if err := r.s.repo.RequeueTaskMediaRecovery(task, task.MediaRecoveryJSON); err != nil {
		if errors.Is(err, repository.ErrTaskStateConflict) {
			return nil
		}
		return &dramaSyncDeferred{err: err}
	}
	job.Status, job.Error, job.FinishedAt = model.DramaJobRunning, "", nil
	if err := r.s.repo.SaveDramaJob(job); err != nil {
		return err
	}
	switch job.Kind {
	case model.DramaJobCastImage:
		_, _ = r.s.repo.UpdateDramaCastIf(job.CastID, []string{model.DramaMediaFailed}, map[string]any{"image_status": model.DramaMediaRunning})
	case model.DramaJobSegmentVideo:
		var payload dramaRevisionPayload
		_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
		_, _ = r.s.repo.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"video_status": model.DramaMediaRunning, "video_error": ""})
	}
	r.s.wakeTaskDispatcher()
	return nil
}

// dramaSyncDeferred 表示作业的任务或账单暂时读不到（如数据库繁忙），本轮跳过、下一轮重读。
type dramaSyncDeferred struct{ err error }

func (e *dramaSyncDeferred) Error() string { return e.err.Error() }

func (r *dramaRun) syncRunningJob(job *model.DramaJob) error {
	task, err := r.s.repo.Task(job.TaskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return r.failJob(job, "任务记录丢失")
	}
	if err != nil {
		// 读库出错不等于任务丢失：已付费的生成结果可能还在，不能直接判失败。
		return &dramaSyncDeferred{err: err}
	}
	if r.platformRun != nil && r.platformRun.BudgetID != "" && task.PlatformGenerationRequest != "" && task.Status == model.TaskStatusRunning {
		if e := r.readOriginalMedia(task); e != nil {
			return e
		}
	}
	switch task.Status {
	case model.TaskStatusSucceeded:
		if err := r.settleTaskAttempt(job, task, ""); err != nil {
			return err
		}
		if reading, err := dramaJobSkillReading(job); err != nil {
			return err
		} else if reading != nil {
			return r.queueDramaSkillWriter(job, reading, task.ID)
		}
		if applyErr := r.applyJob(job, task); applyErr != nil {
			var deferred *dramaSyncDeferred
			if errors.As(applyErr, &deferred) {
				return applyErr
			}
			var next *dramaJobContinued
			if errors.As(applyErr, &next) {
				if job.TaskID == next.taskID {
					return nil
				}
				previousTaskID := job.TaskID
				job.TaskID = next.taskID
				return r.s.repo.BindDramaJobTask(job, model.DramaJobRunning, previousTaskID)
			}
			var issue *dramaResultIssue
			if errors.As(applyErr, &issue) {
				return r.failJob(job, issue.message)
			}
			var textIssue *dramaTextOutputIssue
			if errors.As(applyErr, &textIssue) {
				return r.resolveInvalidTextOutput(job, textIssue)
			}
			return r.failJob(job, "结果处理失败（保留原任务，重试不重复生成）："+applyErr.Error())
		}
		now := time.Now()
		job.Status, job.FinishedAt, job.Error = model.DramaJobSucceeded, &now, ""
		return r.s.repo.SaveDramaJob(job)
	case model.TaskStatusFailed, model.TaskStatusCancelled:
		// 上游已出结果、仅本地下载/保存失败：若仍有自动重试额度则重新排队恢复，
		// 不把设定/段标失败，也不因作品暂停而丢掉已付费结果。
		if task.Status == model.TaskStatusFailed && r.s.dramaTaskMediaRecoveryRetryable(task) {
			if err := r.s.repo.RequeueTaskMediaRecovery(task, task.MediaRecoveryJSON); err != nil {
				if !errors.Is(err, repository.ErrTaskStateConflict) {
					return &dramaSyncDeferred{err: err}
				}
			} else {
				r.s.wakeTaskDispatcher()
			}
			return nil
		}
		if err := r.settleTaskAttempt(job, task, firstNonEmpty(task.Error, "生成失败")); err != nil {
			return err
		}
		if retried, err := r.scheduleMediaRetry(job, task); err != nil || retried {
			return err
		}
		return r.failJob(job, firstNonEmpty(task.Error, "生成失败"))
	}
	return nil
}

// settleTaskAttempt 在应用结果前先落库本次任务的去重记录，恢复时继续处理原结果。
// 写入冲突（作业已被取消或重试）或数据库错误时本轮跳过该作业，下一轮重新读取，不中断其他作业。
func (r *dramaRun) settleTaskAttempt(job *model.DramaJob, task *model.Task, reason string) error {
	if dramaAttemptRecorded(job, task.ID) {
		return nil
	}
	previousAttempts := job.AttemptsJSON
	recordDramaAttempt(job, task.ID, string(task.Status), reason)
	// 先原子保存去重记录，再处理结果，中断恢复只重做结果应用。
	if err := r.s.repo.RecordDramaJobAttempt(job, previousAttempts); err != nil {
		job.AttemptsJSON = previousAttempts
		return &dramaSyncDeferred{err: err}
	}
	return nil
}

// dramaResultIssue 是生成结果本身不合格（例如参考图画幅不符）：任务已成功结算，失败原因原样展示给用户。
type dramaResultIssue struct{ message string }

func (e *dramaResultIssue) Error() string { return e.message }

// dramaJobContinued 表示结果需要同一作业再跑一轮（例如段提示词超长时自动精简），taskID 是已提交的新任务。
type dramaJobContinued struct{ taskID string }

func (e *dramaJobContinued) Error() string { return "作业继续运行：" + e.taskID }

// dramaTextOutputIssue 表示文本模型已经返回结果，但分镜或段提示词需要重新生成。
// 这类错误只允许自动重写一次，额度、权限和模型能力错误仍进入待处理。
type dramaTextOutputIssue struct {
	message           string
	condenseExhausted bool
	timingConflict    bool
}

func (e *dramaTextOutputIssue) Error() string { return e.message }

func (r *dramaRun) resolveInvalidTextOutput(job *model.DramaJob, issue *dramaTextOutputIssue) error {
	var payload dramaRevisionPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return err
	}
	next := *job
	retainScript := job.Kind == model.DramaJobScript && (payload.TimingFailed || issue.timingConflict)
	if retainScript {
		payload.TimingFailed = true
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		next.PayloadJSON = string(encoded)
	} else {
		next.TaskID = ""
	}
	if !retainScript && job.Attempt < dramaPromptAutoRewriteLimit && !issue.condenseExhausted {
		next.Status, next.Error, next.StartedAt, next.FinishedAt = model.DramaJobQueued, "", nil, nil
		next.Attempt++
		recordDramaAttempt(&next, "", dramaAttemptAutoRewrite, issue.message)
	} else {
		now := time.Now()
		next.Status, next.Error, next.FinishedAt = model.DramaJobFailed, issue.message, &now
		if job.Attempt > 0 && !retainScript {
			next.Error = "自动重写后仍未通过：" + issue.message
		}
	}
	var err error
	if job.Kind == model.DramaJobScript {
		err = r.s.repo.WithDramaEpisodeRevision(job.ProjectID, job.EpisodeID, payload.Revision, func(repo *repository.Repository) error {
			if err := repo.BindDramaJobTask(&next, job.Status, job.TaskID); err != nil {
				return err
			}
			if next.Status == model.DramaJobFailed {
				_, err := repo.UpdateDramaEpisodeIfRevision(job.EpisodeID, payload.Revision, map[string]any{"error": truncateRunes(next.Error, 300)})
				return err
			}
			return nil
		})
	} else {
		err = r.s.repo.ResolveInvalidDramaPrompt(&next, job.TaskID, payload.Revision)
	}
	if errors.Is(err, repository.ErrDramaSegmentChanged) || errors.Is(err, repository.ErrDramaEpisodeRevisionConflict) {
		next = *job
		now := time.Now()
		next.Status, next.FinishedAt = model.DramaJobCanceled, &now
		err = r.s.repo.BindDramaJobTask(&next, job.Status, job.TaskID)
	}
	if err != nil {
		return &dramaSyncDeferred{err: err}
	}
	*job = next
	return nil
}

// taskCost 是任务实际扣费：已结算记实收（不含差额退回），已退回记 0。
// 订单还没结算时返回 dramaPendingBilling，由调用方推迟到下一轮；待人工核对（uncertain）或任务结束超过
// dramaBillingSettleGrace 仍未结算时按冻结额记，避免作业无限等待。读账单出错同样推迟，不按 0 记账。

// failJob 让失败落到具体镜头或设定上，进入“待处理”而不是卡住整条流水线。
func (r *dramaRun) failJob(job *model.DramaJob, reason string) error {
	failed := *job
	now := time.Now()
	failed.Status, failed.FinishedAt, failed.Error = model.DramaJobFailed, &now, truncateRunes(reason, 500)
	// 队列终态与业务对象必须一起提交；回写失败时下一轮仍可收尾原作业。
	err := r.s.repo.Transaction(func(repo *repository.Repository) error {
		if err := repo.BindDramaJobTask(&failed, job.Status, job.TaskID); err != nil {
			return err
		}
		return applyDramaJobFailure(repo, &failed, reason)
	})
	if err != nil {
		if errors.Is(err, repository.ErrDramaJobChanged) {
			return nil
		}
		return err
	}
	*job = failed
	return nil
}

func applyDramaJobFailure(repo *repository.Repository, job *model.DramaJob, reason string) error {
	switch job.Kind {
	case model.DramaJobCastImage:
		var payload dramaRevisionPayload
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return err
		}
		_, err := repo.UpdateDramaCastRevision(job.CastID, payload.Revision, map[string]any{"image_status": model.DramaMediaFailed})
		return err
	case model.DramaJobSegmentPrompt:
		var payload dramaRevisionPayload
		_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
		_, err := repo.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"prompt_status": model.DramaMediaFailed, "prompt_error": truncateRunes(reason, 300)})
		return err
	case model.DramaJobCastExtract:
		var payload dramaCastExtractPayload
		_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
		if payload.Preparation {
			_, err := repo.UpdateDramaEpisodeIfRevision(job.EpisodeID, payload.EpisodeRevision, map[string]any{"error": truncateRunes(reason, 300)})
			return err
		}
	case model.DramaJobScript, model.DramaJobRender, model.DramaJobCompose:
		if episode, err := repo.DramaEpisode(job.ProjectID, job.EpisodeID); err == nil {
			var payload dramaRenderRevision
			if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
				return err
			}
			if job.Kind == model.DramaJobCompose && (payload.Incomplete || episode.Stage != model.DramaEpisodeRender) {
				return nil
			}
			_, err = repo.UpdateDramaEpisodeIfRevision(episode.ID, payload.Revision, map[string]any{"error": truncateRunes(reason, 300)})
			return err
		}
	case model.DramaJobSegmentVideo:
		var payload dramaRevisionPayload
		_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
		_, err := repo.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"video_status": model.DramaMediaFailed, "video_error": truncateRunes(reason, 500)})
		return err
	}
	return nil
}

// recordDramaAttempt 追加一次提交记录；最多保留最近 20 次，供队列详情回看历次请求。
func recordDramaAttempt(job *model.DramaJob, taskID, status, reason string) {
	var attempts []DramaJobAttempt
	_ = json.Unmarshal([]byte(job.AttemptsJSON), &attempts)
	if taskID != "" {
		for _, attempt := range attempts {
			if attempt.TaskID == taskID {
				return
			}
		}
	}
	attempts = append(attempts, DramaJobAttempt{TaskID: taskID, Status: status, Error: truncateRunes(reason, 500), At: time.Now().Format(time.RFC3339)})
	if len(attempts) > 20 {
		attempts = attempts[len(attempts)-20:]
	}
	encoded, _ := json.Marshal(attempts)
	job.AttemptsJSON = string(encoded)
}

func dramaAttemptRecorded(job *model.DramaJob, taskID string) bool {
	var attempts []DramaJobAttempt
	_ = json.Unmarshal([]byte(job.AttemptsJSON), &attempts)
	for _, a := range attempts {
		if a.TaskID == taskID {
			return true
		}
	}
	return false
}

func (r *dramaRun) enqueue(kind, episodeID, shotID, castID string, priority int, label string, payload any) bool {
	if r.active == nil {
		r.active = map[string]bool{}
	}
	key := dramaJobKey(kind, episodeID, shotID, castID)
	if r.active[key] {
		return false
	}
	r.active[key] = true
	now := time.Now()
	job := model.DramaJob{ID: newID(), ProjectID: r.project.ID, Status: model.DramaJobQueued, RunWhilePaused: true, Kind: kind, EpisodeID: episodeID, ShotID: shotID, CastID: castID, Priority: priority, Label: truncateRunes(label, 200), CreatedAt: now, UpdatedAt: now}
	if payload != nil {
		encoded, _ := json.Marshal(payload)
		job.PayloadJSON = string(encoded)
	}
	r.newJobs = append(r.newJobs, job)
	return true
}

type dramaPlanPayload struct {
	Start         int    `json:"start"`
	End           int    `json:"end"`
	InvalidOutput string `json:"invalidOutput,omitempty"`
}

// plan 根据业务对象的当前状态推导需要的工作；它是幂等的，重复执行只会跳过已排队项。
func (r *dramaRun) plan() error {
	p := r.production
	if p.Stage == model.DramaStageBible {
		r.enqueue(model.DramaJobBible, "", "", "", dramaPriorityBible, "建立作品圣经：角色、场景与风格", nil)
		return nil
	}
	chapters, err := r.s.repo.DramaChapterSummaries(r.project.ID)
	if err != nil {
		return err
	}
	if !p.PlanDone {
		if p.PlanCursor >= len(chapters) {
			p.PlanDone = true
		} else if r.settings.EpisodeMode == DramaEpisodeModeChapter {
			// 规划中途改成按章分集：剩余章节直接分组建集，在途的规划结果因游标前移作废。
			if err := r.groupRemainingChapters(chapters); err != nil {
				return err
			}
		} else if !r.active[dramaJobKey(model.DramaJobPlan, "", "", "")] {
			// Unsuccessful planning must not create another paid request on the next
			// tick. An explicit retry transitions this same job out of failed.
			last, err := r.s.repo.LatestDramaJob(p.ProjectID, model.DramaJobPlan, "")
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if err == nil && last.Status == model.DramaJobFailed {
				var input dramaPlanPayload
				if err := json.Unmarshal([]byte(last.PayloadJSON), &input); err != nil {
					return err
				}
				if input.Start == p.PlanCursor {
					p.Status, p.PauseReason = model.DramaStatusWaiting, last.Error
					return nil
				}
			}
			end, runes := p.PlanCursor, 0
			for end < len(chapters) && end-p.PlanCursor < dramaPlanBatchChapters && (runes == 0 || runes+chapters[end].WordCount <= dramaPlanBatchRunes) {
				runes += chapters[end].WordCount
				end++
			}
			r.enqueue(model.DramaJobPlan, "", "", "", dramaPriorityPlan, fmt.Sprintf("分集规划：第 %d-%d 章", p.PlanCursor+1, end), dramaPlanPayload{Start: p.PlanCursor, End: end})
		}
	}
	episodes, err := r.s.repo.DramaEpisodes(r.project.ID)
	if err != nil {
		return err
	}
	// The first automatic run freezes the episodes produced by this upload.
	// Later mode commands always carry explicit IDs; adding an episode does not enlarge a run.
	if p.PlanDone && r.settings.MediaMode == DramaMediaAuto && len(r.settings.AutoEpisodeIDs) == 0 && len(episodes) > 0 {
		for _, episode := range episodes {
			r.settings.AutoEpisodeIDs = append(r.settings.AutoEpisodeIDs, episode.ID)
		}
		p.SettingsJSON = encodeDramaSettings(r.settings)
		if err := r.s.repo.UpdateDramaProduction(p.ProjectID, map[string]any{"settings_json": p.SettingsJSON}); err != nil {
			return err
		}
	}
	preparationDone := p.PlanDone
	inFlight := 0
	for i := range episodes {
		episode := &episodes[i]
		// 资产等待不占分镜窗口，其他集仍可准备和制作。
		if episode.Stage != model.DramaEpisodeQueued && episode.Stage != model.DramaEpisodeAssets && episode.Stage != model.DramaEpisodeDone && episode.Stage != model.DramaEpisodeReview && episode.Stage != model.DramaEpisodeRender && !r.mediaHeld(episode) {
			inFlight++
		}
	}
	allDone := p.PlanDone && len(episodes) > 0
	for i := range episodes {
		episode := &episodes[i]
		if episode.Stage != model.DramaEpisodeDone || episode.FinalStale {
			allDone = false
		}
		loadedStage := episode.Stage
		if !r.settings.automatesEpisode(episode.ID) {
			// Manual start prepares source, episodes and asset lists only.
			// Explicit step commands own all subsequent jobs, including prompt children.
			if r.settings.MediaMode == DramaMediaManual && (episode.Stage == model.DramaEpisodeQueued || episode.Stage == model.DramaEpisodeAssets) && episode.AssetCastIDsJSON == "" && episode.Error == "" {
				preparationDone = false
				if episode.Stage == model.DramaEpisodeQueued {
					episode.Stage = model.DramaEpisodeAssets
					if _, err := r.s.repo.UpdateDramaEpisodeIfRevision(episode.ID, episode.Revision, map[string]any{"stage": episode.Stage}); err != nil {
						return err
					}
				}
				if err := r.prepareEpisodeAssets(episode); err != nil {
					return err
				}
			}
			continue
		}
		if loadedStage == model.DramaEpisodeRender || (loadedStage == model.DramaEpisodeDone && !episode.FinalStale) {
			continue
		}
		if episode.Stage == model.DramaEpisodeQueued {
			if inFlight >= dramaEpisodeWindow {
				continue
			}
			episode.Stage = model.DramaEpisodeAssets
			inFlight++
		}
		if err := r.advanceEpisode(episode, loadedStage); err != nil {
			return err
		}
	}
	// 分镜与提示词是一次制作动作；已有分镜继续完成其提示词，不重建旧成果。
	segments, err := r.s.repo.PendingDramaSegments(r.project.ID)
	if err != nil {
		return err
	}
	episodeByID := map[string]model.DramaEpisode{}
	for _, episode := range episodes {
		episodeByID[episode.ID] = episode
	}
	for _, segment := range segments {
		episode := episodeByID[segment.EpisodeID]
		if !r.settings.automatesEpisode(episode.ID) {
			continue
		}
		if err := requireDramaEpisodeAssets(r.s.repo, r.project.ID, episode.ID); err != nil {
			var issue *AppError
			if errors.As(err, &issue) && issue.Reason == dramaEpisodeAssetsNotReady {
				continue
			}
			return err
		}
		number := episode.Number
		r.enqueue(model.DramaJobSegmentPrompt, segment.EpisodeID, segment.ID, "", segmentPriority(dramaRankPrompt, number, segment.SegmentIndex), fmt.Sprintf("第 %d 集第 %d 段 视频提示词", number, segment.SegmentIndex+1), nil)
		allDone = false
	}
	if allDone {
		p.Status, p.Stage = model.DramaStatusCompleted, model.DramaStageDone
	} else if r.settings.MediaMode == DramaMediaAuto && p.PlanDone && len(r.settings.AutoEpisodeIDs) > 0 && slices.ContainsFunc(episodes, func(e model.DramaEpisode) bool { return r.settings.automatesEpisode(e.ID) }) && !slices.ContainsFunc(episodes, func(e model.DramaEpisode) bool {
		return r.settings.automatesEpisode(e.ID) && e.Stage != model.DramaEpisodeRender && (e.Stage != model.DramaEpisodeDone || e.FinalStale)
	}) {
		// Automatic production ends at ready video segments. Editing/export is explicit.
		p.Status, p.PauseReason = model.DramaStatusWaiting, ""
	} else if r.settings.MediaMode == DramaMediaManual && preparationDone {
		p.Status, p.PauseReason = model.DramaStatusWaiting, ""
	}
	return nil
}

// failCastLook 把等待本体的造型落为失败，并写一条失败作业供「待处理」展示原因；
// 按造型版本号更新，同一次失败只落一条记录。
func (r *dramaRun) failCastLook(cast *model.DramaCast, reason string) error {
	applied, err := r.s.repo.UpdateDramaCastRevision(cast.ID, cast.Revision, map[string]any{"image_status": model.DramaMediaFailed})
	if err != nil || !applied {
		return err
	}
	cast.ImageStatus = model.DramaMediaFailed
	now := time.Now()
	job := model.DramaJob{
		ID: newID(), ProjectID: r.project.ID, Status: model.DramaJobFailed, Kind: model.DramaJobCastImage, CastID: cast.ID,
		Priority: castImagePriority(cast.Position), Label: truncateRunes("参考图："+cast.Name, 200), Error: truncateRunes(reason, 500),
		CreatedAt: now, UpdatedAt: now, FinishedAt: &now,
	}
	r.newJobs = append(r.newJobs, job)
	return nil
}

// 分步模式不自动进入视频阶段；显式段命令不受旧审批字段影响。
func (r *dramaRun) mediaHeld(episode *model.DramaEpisode) bool {
	return dramaMediaHeld(r.settings, episode)
}

func dramaMediaHeld(settings DramaSettings, e *model.DramaEpisode) bool {
	return !settings.automatesEpisode(e.ID) && (e.Stage == model.DramaEpisodePrompts || e.Stage == model.DramaEpisodeReview || e.Stage == model.DramaEpisodeVideo)
}

// advanceEpisode 推进单集：资产 → 分镜与提示词 → 段视频 → 成片。
func (r *dramaRun) advanceEpisode(e *model.DramaEpisode, loadedStage string) error {
	label := fmt.Sprintf("第 %d 集", e.Number)
	segments, err := r.s.repo.DramaSegments(e.ID)
	if err != nil {
		return err
	}
	// 从画布采用的视频可能只写入了视频（Agent 在事务内采用不做存储 IO），尾帧在后台补抽，不阻塞调度循环；
	// 补抽结果按段版本写回，完成后唤醒调度，下一段在下一轮拿到首帧。
	started := false
	for _, segment := range segments {
		if segment.VideoStatus != model.DramaMediaReady || segment.VideoResourceID == "" || segment.TailFrameResourceID != "" {
			continue
		}
		s, userID, segment := r.s, r.project.UserID, segment
		started = s.startDramaTail(dramaTailSourceKey(segment.VideoResourceID, segment.VideoContentDurationMs), func() error {
			if err := s.backfillDramaSegmentTail(userID, segment); err != nil {
				slog.Warn("drama tail backfill failed", "project", segment.ProjectID, "segment", segment.ID, "error", err)
			}
			return nil
		}) || started
	}
	if started {
		// 后台执行器可能已同步跑完（测试），按最新状态推进本集。
		if segments, err = r.s.repo.DramaSegments(e.ID); err != nil {
			return err
		}
	}
	// 旧作品可能已拥有分镜；补齐其资产而不重置镜头、提示词或制作进度。
	if r.settings.automatesEpisode(e.ID) && e.Stage != model.DramaEpisodeQueued && e.Stage != model.DramaEpisodeAssets && e.Stage != model.DramaEpisodeDone {
		plan, err := prepareDramaReleasedScope(r.s.repo, r.production, []string{e.ID}, dramaReleaseOptions{AssetsOnly: true, Paused: true})
		if err != nil {
			return err
		}
		if _, _, err := applyDramaReleasedScope(r.s.repo, r.production, plan); err != nil {
			return err
		}
	}
	if e.Stage == model.DramaEpisodePrompts || e.Stage == model.DramaEpisodeReview || e.Stage == model.DramaEpisodeVideo {
		for _, segment := range segments {
			if segment.VideoStatus == model.DramaMediaQueued {
				r.enqueueSegmentVideo(e, segment)
			}
		}
	}
	switch e.Stage {
	case model.DramaEpisodeAssets:
		if err := r.prepareEpisodeAssets(e); err != nil {
			return err
		}
	case model.DramaEpisodeScript:
		if e.Error != "" || r.active[dramaJobKey(model.DramaJobScript, e.ID, "", "")] {
			break
		}
		if err := requireDramaEpisodeAssets(r.s.repo, r.project.ID, e.ID); err != nil {
			var issue *AppError
			if errors.As(err, &issue) && issue.Reason == dramaEpisodeAssetsNotReady {
				break
			}
			return err
		}
		handled, err := r.applyDirectStoryboard(e)
		if err != nil {
			return err
		}
		if handled {
			// 分镜已直接写入（阶段与版本由 ApplyDramaScript 更新）或已记录错误，本轮不再回写阶段。
			return nil
		}
		r.enqueue(model.DramaJobScript, e.ID, "", "", episodePriority(dramaRankScript, e.Number), label+" 剧本与分镜", nil)
	case model.DramaEpisodePrompts:
		ready := len(segments) > 0
		for _, seg := range segments {
			if !dramaPromptReady(seg) {
				ready = false
			}
		}
		if ready {
			e.Stage = model.DramaEpisodeReview
		} else if _, err := r.enqueueSegmentVideos(e, segments, false); err != nil {
			return err
		}
	case model.DramaEpisodeReview:
		ready, err := r.enqueueSegmentVideos(e, segments, r.mediaHeld(e))
		if err != nil {
			return err
		}
		if ready {
			e.Stage = model.DramaEpisodeRender
		} else if !r.mediaHeld(e) {
			e.Stage = model.DramaEpisodeVideo
		}
	case model.DramaEpisodeVideo:
		ready, err := r.enqueueSegmentVideos(e, segments, false)
		if err != nil {
			return err
		}
		if ready {
			e.Stage = model.DramaEpisodeRender
		}
	case model.DramaEpisodeDone:
		if e.FinalStale {
			e.Stage = model.DramaEpisodeVideo
		}
	}
	if e.Stage != loadedStage {
		_, err = r.s.repo.UpdateDramaEpisodeIfRevision(e.ID, e.Revision, map[string]any{"stage": e.Stage})
	}
	return err
}

func (r *dramaRun) enqueueSegmentVideo(episode *model.DramaEpisode, segment model.DramaSegment) {
	var payload any
	if segment.VideoStatus == model.DramaMediaQueued {
		payload = dramaRevisionPayload{Revision: segment.Revision}
	}
	r.enqueue(model.DramaJobSegmentVideo, episode.ID, segment.ID, "", segmentPriority(dramaRankVideo, episode.Number, segment.SegmentIndex), fmt.Sprintf("第 %d 集 第 %d 段视频", episode.Number, segment.SegmentIndex+1), payload)
}

// enqueueSegmentVideos 提交可生成的段视频。尾帧续接时按段序只提交下一段（第 2 段起要等上一段尾帧）；
// 并行出片时本集所有满足条件的段一起提交，由派发并发与渠道排队决定实际出片节奏。
// requestedOnly 时只提交用户明确请求（queued）的段，用于全集尚未进入视频阶段时。返回全部段视频是否就绪。
// 等待条件与 dramaVideoWaitReason 同源，详情页显示的等待原因就是这里卡住的条件。
func (r *dramaRun) enqueueSegmentVideos(e *model.DramaEpisode, segments []model.DramaSegment, requestedOnly bool) (bool, error) {
	if r.episodeCastExtractPending(e.ID) {
		return false, nil
	}
	if len(segments) == 0 {
		return false, nil
	}
	if r.settings.parallelVideo() || r.settings.VideoContinuity == DramaContinuityScene {
		return r.enqueueParallelSegmentVideos(e, segments, requestedOnly)
	}
	var shots []model.DramaShot
	for i, seg := range segments {
		if dramaSegmentVideoDone(seg) {
			continue
		}
		// Edits mark media stale; only an explicit request may regenerate it.
		wanted := seg.VideoStatus == model.DramaMediaQueued || (!requestedOnly && seg.VideoStatus == "")
		if !wanted {
			return false, nil
		}
		if shots == nil {
			loaded, err := r.s.repo.DramaShots(e.ID)
			if err != nil {
				return false, err
			}
			shots = loaded
		}
		if dramaVideoWaitReason(r.settings, r.production, e, segments, i, shots, r.castLookup, r.episodeCastExtractPending(e.ID), false) == "" {
			r.enqueueSegmentVideo(e, seg)
		}
		return false, nil
	}
	return true, nil
}

// enqueueParallelSegmentVideos 是并行出片的提交：段与段互不依赖，过期、失败或未请求的段只影响自己。
// r.enqueue 按作业键去重，已在队列或生成中的段不会重复提交。
func (r *dramaRun) enqueueParallelSegmentVideos(e *model.DramaEpisode, segments []model.DramaSegment, requestedOnly bool) (bool, error) {
	var shots []model.DramaShot
	ready := true
	for i, seg := range segments {
		if dramaSegmentVideoDone(seg) {
			continue
		}
		ready = false
		wanted := seg.VideoStatus == model.DramaMediaQueued || (!requestedOnly && seg.VideoStatus == "")
		if !wanted {
			continue
		}
		if shots == nil {
			loaded, err := r.s.repo.DramaShots(e.ID)
			if err != nil {
				return false, err
			}
			shots = loaded
		}
		if dramaVideoWaitReason(r.settings, r.production, e, segments, i, shots, r.castLookup, r.episodeCastExtractPending(e.ID), false) == "" {
			r.enqueueSegmentVideo(e, seg)
		}
	}
	return ready, nil
}

func (r *dramaRun) castLookup(id string) (model.DramaCast, bool) {
	cast := r.castByID[id]
	if cast == nil {
		return model.DramaCast{}, false
	}
	return *cast, true
}

// dispatch 按优先级把排队工作提交为生成任务，受各并发池的同时生成数、账号并发约束。
// 挡住提交的条件与 dramaDispatchWaits 同源，详情页和队列显示的等待原因就是这里的判断。
func (r *dramaRun) dispatch(allowGeneration bool) error {
	if r.platformRun != nil && (r.platformRun.BudgetID == "" || !r.s.StudioDramaRunBudgetEnabled()) {
		return nil
	}
	queued, err := r.s.repo.DramaJobsByStatus(r.project.ID, model.DramaJobQueued)
	if err != nil {
		return err
	}
	sortDramaJobsForDispatch(queued)
	scopedWork := !allowGeneration && slices.ContainsFunc(queued, func(job model.DramaJob) bool { return job.RunWhilePaused })
	if scopedWork {
		if err := r.loadCasts(); err != nil {
			return err
		}
	}
	waits, err := r.queuedVideoWaits(queued, nil)
	if err != nil {
		return err
	}
	if err := r.queuedCastWaits(queued, waits); err != nil {
		return err
	}
	if err := r.applyPromptDependencies(queued, waits); err != nil {
		return err
	}
	for i := range queued {
		if r.platformRun != nil && r.platformRun.BudgetID != "" {
			p, e := r.s.repo.DramaProduction(r.project.ID)
			if e != nil {
				return e
			}
			if p.Status != model.DramaStatusRunning {
				r.production.Status, r.production.PauseReason = p.Status, p.PauseReason
				if p.PauseReason == "run_budget_exhausted" {
					return nil
				}
				if !queued[i].RunWhilePaused {
					continue
				}
			}
		}
		job := &queued[i]
		if job.Kind == model.DramaJobRender || job.Kind == model.DramaJobCompose {
			now := time.Now()
			job.Status, job.FinishedAt = model.DramaJobCanceled, &now
			if err := r.s.repo.BindDramaJobTask(job, model.DramaJobQueued, job.TaskID); err != nil && !errors.Is(err, repository.ErrDramaJobChanged) {
				return err
			}
			continue
		}
		if !job.RunWhilePaused || waits[job.ID] != "" || (job.NextRetryAt != nil && time.Now().Before(*job.NextRetryAt)) {
			continue
		}
		pool := dramaDispatchPool(job.Kind)
		if r.running[pool] >= r.settings.Concurrency {
			continue
		}
		task, skip, err := r.submit(job)
		var committed *dramaSyncDeferred
		if errors.As(err, &committed) {
			return err
		}
		if errors.Is(err, errDramaVideoWaiting) {
			continue
		}
		if errors.Is(err, repository.ErrDramaJobChanged) {
			// 派发期间作业被取消或重试：任务已随绑定一起回滚，按最新状态在下一轮处理。
			continue
		}
		if errors.Is(err, repository.ErrActiveTaskLimit) {
			return nil
		}
		if err != nil {
			message := err.Error()
			switch {
			case strings.Contains(message, "同时排队或运行的任务最多"):
				return nil
			case strings.Contains(message, "积分不足"):
				if allowGeneration {
					r.production.Status, r.production.PauseReason = model.DramaStatusWaiting, dramaCreditsReason
					return nil
				}
			case strings.Contains(message, "维护"):
				return nil
			}
			recordDramaAttempt(job, "", "rejected", message)
			if failErr := r.failJob(job, message); failErr != nil {
				return failErr
			}
			continue
		}
		if skip {
			now := time.Now()
			job.Status, job.FinishedAt = model.DramaJobCanceled, &now
			if err := r.s.repo.BindDramaJobTask(job, model.DramaJobQueued, job.TaskID); err != nil && !errors.Is(err, repository.ErrDramaJobChanged) {
				return err
			}
			continue
		}
		if job.Status != model.DramaJobRunning {
			if err := r.s.repo.Transaction(func(repo *repository.Repository) error {
				return bindDramaRunningTask(repo, job, task.ID)
			}); err != nil {
				return err
			}
		}
		r.running[pool]++

	}
	return nil
}

func bindDramaRunningTask(repo *repository.Repository, job *model.DramaJob, taskID string) error {
	bound := *job
	bound.NextRetryAt, bound.Error = nil, ""
	bound.Status, bound.TaskID = model.DramaJobRunning, taskID
	if bound.StartedAt == nil {
		now := time.Now()
		bound.StartedAt = &now
	}
	var err error
	switch job.Kind {
	case model.DramaJobSegmentPrompt:
		var payload dramaRevisionPayload
		_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
		_, err = repo.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"prompt_status": model.DramaMediaRunning})
	case model.DramaJobCastImage:
		_, err = repo.UpdateDramaCastIf(job.CastID, []string{"", model.DramaMediaDraft, model.DramaMediaQueued}, map[string]any{"image_status": model.DramaMediaRunning})
	case model.DramaJobSegmentVideo:
		var payload dramaRevisionPayload
		_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
		_, err = repo.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"video_status": model.DramaMediaRunning})
	}
	if err != nil {
		return err
	}
	if err := repo.BindDramaJobTask(&bound, job.Status, job.TaskID); err != nil {
		return err
	}
	*job = bound
	return nil
}

// ===== 结果回写 =====

func (r *dramaRun) applyJob(job *model.DramaJob, task *model.Task) error {
	switch job.Kind {
	case model.DramaJobBible:
		return r.applyBible(task)
	case model.DramaJobCastExtract:
		return r.applyCastExtract(job, task)
	case model.DramaJobPlan:
		return r.applyPlan(job, task)
	case model.DramaJobScript:
		return r.applyScript(job, task)
	case model.DramaJobCastImage:
		return r.applyCastImage(job, task)
	case model.DramaJobSegmentVideo:
		return r.applySegmentVideo(job, task)
	case model.DramaJobRender, model.DramaJobCompose:
		return r.applyRender(job, task)
	case model.DramaJobSegmentPrompt:
		return r.applySegmentPrompt(job, task)
	case model.DramaJobPromptCandidate:
		return r.applyPromptCandidate(job, task)
	}
	return nil
}

func dramaTaskText(task *model.Task) (string, error) {
	var result struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(task.ResultJSON), &result); err != nil || strings.TrimSpace(result.Text) == "" {
		return "", errors.New("模型没有返回文本结果")
	}
	return result.Text, nil
}

func (r *dramaRun) applyBible(task *model.Task) error {
	text, err := dramaTaskText(task)
	if err != nil {
		return err
	}
	bible, err := production.ParseBible(text)
	if err != nil {
		return fmt.Errorf("作品圣经解析失败：%w", err)
	}
	if err := r.mergeDramaAssetBible(bible); err != nil {
		return err
	}
	meta, _ := json.Marshal(dramaBibleMeta{WorldAnchor: bible.WorldAnchor, Logline: bible.Logline, Tone: bible.Tone, VisualRules: bible.VisualRules})
	r.production.BibleJSON = string(meta)
	r.meta = parseDramaBibleMeta(string(meta))
	r.production.Stage = model.DramaStageProduce
	return nil
}

// 全剧设定和本集资产提取共用合并规则，已有作品的名字、外观及图片不被模型覆盖。
func (r *dramaRun) mergeDramaAssetBible(bible production.Bible) error {
	existing, err := r.s.repo.DramaCasts(r.project.ID)
	if err != nil {
		return err
	}
	// 提前手动创建或跨季导入的设定不能阻止本季提取其余素材；同类型同名只补缺失项。
	// 重名角色存在歧义时保留现状，不把模型提取的造型挂到任意一条角色上。
	byName := map[string][]model.DramaCast{}
	lookNames, lookCounts := map[string]map[string]bool{}, map[string]int{}
	positions := map[string]int{}
	for _, cast := range existing {
		if cast.ParentID == "" {
			key := cast.Kind + "|" + production.NormalizeName(cast.Name)
			byName[key] = append(byName[key], cast)
			positions[cast.Kind] = max(positions[cast.Kind], cast.Position+1)
		} else {
			if lookNames[cast.ParentID] == nil {
				lookNames[cast.ParentID] = map[string]bool{}
			}
			lookNames[cast.ParentID][production.NormalizeName(cast.LookName)] = true
			lookCounts[cast.ParentID]++
		}
	}
	now := time.Now()
	casts := make([]model.DramaCast, 0, len(bible.Characters)+len(bible.Props)+len(bible.Scenes))
	addBase := func(cast model.DramaCast) model.DramaCast {
		cast.Position = positions[cast.Kind]
		positions[cast.Kind]++
		casts = append(casts, cast)
		key := cast.Kind + "|" + production.NormalizeName(cast.Name)
		byName[key] = append(byName[key], cast)
		return cast
	}
	for index, character := range bible.Characters {
		name := truncateRunes(character.Name, 60)
		matches := byName["character|"+production.NormalizeName(name)]
		if len(matches) > 1 {
			continue
		}
		var base model.DramaCast
		if len(matches) == 1 {
			base = matches[0]
		} else {
			base = addBase(model.DramaCast{ID: newID(), ProjectID: r.project.ID, Kind: "character", Name: name, AliasesJSON: encodeStringList(character.Aliases), Role: truncateRunes(character.Role, 60), Description: truncateRunes(character.Description, 1000), Appearance: truncateRunes(dramaCharacterAppearance(character), 1000), VoiceInstructions: truncateRunes(dramaCharacterVoice(character), 500), Importance: len(bible.Characters) - index, CreatedAt: now, UpdatedAt: now})
		}
		if lookNames[base.ID] == nil {
			lookNames[base.ID] = map[string]bool{}
		}
		for _, look := range character.Looks {
			key := production.NormalizeName(look.Name)
			if lookNames[base.ID][key] || lookCounts[base.ID] >= production.MaxCharacterLooks {
				continue
			}
			lookCounts[base.ID]++
			lookNames[base.ID][key] = true
			casts = append(casts, model.DramaCast{ID: newID(), ProjectID: r.project.ID, Kind: "character", ParentID: base.ID, Name: base.Name, LookName: truncateRunes(look.Name, 60), Appearance: truncateRunes(look.Appearance, 1000), LookFromChapter: int(look.FromChapter), LookToChapter: int(look.ToChapter), Position: base.Position*100 + lookCounts[base.ID], CreatedAt: now, UpdatedAt: now})
		}
	}
	for _, prop := range bible.Props {
		name := truncateRunes(prop.Name, 60)
		if len(byName["prop|"+production.NormalizeName(name)]) == 0 {
			addBase(model.DramaCast{ID: newID(), ProjectID: r.project.ID, Kind: "prop", Name: name, AliasesJSON: "[]", Description: truncateRunes(prop.Description, 1000), Appearance: truncateRunes(prop.Appearance, 1000), CreatedAt: now, UpdatedAt: now})
		}
	}
	for _, scene := range bible.Scenes {
		name := truncateRunes(scene.Name, 60)
		if len(byName["scene|"+production.NormalizeName(name)]) == 0 {
			addBase(model.DramaCast{ID: newID(), ProjectID: r.project.ID, Kind: "scene", Name: name, AliasesJSON: "[]", Description: truncateRunes(scene.Description, 1000), Appearance: truncateRunes(scene.Appearance, 1000), CreatedAt: now, UpdatedAt: now})
		}
	}
	if err := r.s.repo.CreateDramaCasts(casts); err != nil {
		return err
	}
	return nil
}

func nonEmpty(values ...string) []string {
	result := []string{}
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			result = append(result, strings.TrimSpace(value))
		}
	}
	return result
}

func (r *dramaRun) applyPlan(job *model.DramaJob, task *model.Task) error {
	var payload dramaPlanPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return err
	}
	if payload.Start != r.production.PlanCursor {
		// 游标已被其他回写推进，本次结果作废。
		return nil
	}
	text, err := dramaTaskText(task)
	if err != nil {
		return err
	}
	chapters, err := r.s.repo.DramaChapterSummaries(r.project.ID)
	if err != nil {
		return err
	}
	if payload.End > len(chapters) {
		payload.End = len(chapters)
	}
	batchIDs := make([]string, 0, payload.End-payload.Start)
	for _, chapter := range chapters[payload.Start:payload.End] {
		batchIDs = append(batchIDs, chapter.ID)
	}
	batch, err := r.loadChapters(batchIDs)
	if err != nil {
		return err
	}
	chapterIDs := make(map[int]string, len(batch))
	for _, chapter := range batch {
		chapterIDs[chapter.Index] = chapter.ID
	}
	planned, err := production.ParsePlan(text, batch)
	if err != nil {
		payload.InvalidOutput = truncateRunes(err.Error(), 400)
		encoded, encodeErr := json.Marshal(payload)
		if encodeErr != nil {
			return encodeErr
		}
		job.PayloadJSON = string(encoded)
		return &dramaResultIssue{message: "分集规划未通过，请核对原文后重试分集：" + payload.InvalidOutput}
	}
	next, err := r.s.repo.MaxDramaEpisodeNumber(r.project.ID)
	if err != nil {
		return err
	}
	now := time.Now()
	episodes := make([]model.DramaEpisode, 0, len(planned))
	for _, item := range planned {
		next++
		ids := make([]string, 0, len(item.Chapters))
		for _, index := range item.Chapters {
			ids = append(ids, chapterIDs[index])
		}
		episode := model.DramaEpisode{ID: newID(), ProjectID: r.project.ID, Number: next, Title: truncateRunes(item.Title, 60), Synopsis: truncateRunes(item.Synopsis, 1000), Hook: truncateRunes(item.Hook, 300), Cliffhanger: truncateRunes(item.Cliffhanger, 300), ChapterIDsJSON: encodeStringList(ids), SourceFormat: model.DramaSourceNovel, Stage: model.DramaEpisodeQueued, Revision: 1, CreatedAt: now, UpdatedAt: now}
		if len(item.SourceWindows) > 0 {
			byID := make(map[string]production.SourceWindow, len(item.SourceWindows))
			for number, window := range item.SourceWindows {
				byID[chapterIDs[number]] = window
			}
			encoded, err := json.Marshal(byID)
			if err != nil {
				return err
			}
			episode.SourceWindowsJSON = string(encoded)
		}
		episodes = append(episodes, episode)
	}
	expected := r.production.PlanCursor
	r.production.PlanCursor = payload.End
	r.production.PlanDone = payload.End >= len(chapters)
	return r.s.repo.AppendDramaEpisodes(r.production, episodes, expected)
}

// groupRemainingChapters 把尚未分集的章节按“每 N 章一集”直接建集，写入与模型规划同一游标 CAS。
func (r *dramaRun) groupRemainingChapters(chapters []model.ProjectUnit) error {
	next, err := r.s.repo.MaxDramaEpisodeNumber(r.project.ID)
	if err != nil {
		return err
	}
	episodes, err := groupDramaChapterEpisodes(r.project.ID, next+1, chapters[r.production.PlanCursor:], r.settings.ChaptersPerEpisode, model.DramaSourceNovel, time.Now())
	if err != nil {
		r.production.Status, r.production.PauseReason = model.DramaStatusWaiting, "分集失败："+err.Error()
		return nil
	}
	expected := r.production.PlanCursor
	r.production.PlanCursor, r.production.PlanDone = len(chapters), true
	return r.s.repo.AppendDramaEpisodes(r.production, episodes, expected)
}

func (r *dramaRun) applyScript(job *model.DramaJob, task *model.Task) error {
	text, err := dramaTaskText(task)
	if err != nil {
		return err
	}
	scripted, err := production.ParseScript(text)
	if err != nil {
		return fmt.Errorf("分镜脚本解析失败：%w", err)
	}
	episode, err := r.s.repo.DramaEpisode(r.project.ID, job.EpisodeID)
	if err != nil {
		return err
	}
	var payload dramaRevisionPayload
	_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
	if episode.Stage != model.DramaEpisodeScript || episode.Revision != payload.Revision {
		return nil
	}
	if payload.TimingFailed {
		if production.NormalizeSourceFormat(episode.SourceFormat) != production.SourceNovel {
			return &dramaTextOutputIssue{message: "本集素材类型已修改，无法沿用已有分镜，请确认后重新改编本集"}
		}
		unchanged, err := r.s.repo.DramaChaptersUnchangedSince(episode.ProjectID, decodeStringList(episode.ChapterIDsJSON), task.CreatedAt)
		if err != nil {
			return &dramaSyncDeferred{err: err}
		}
		if !unchanged {
			return &dramaTextOutputIssue{message: "原文已修改，无法沿用已有分镜，请确认后重新改编本集"}
		}
	}
	episode.NovelDialogueMode = payload.NovelDialogueMode
	if episode.NovelDialogueMode == production.NovelDialogueAdapted {
		chapters, err := r.loadEpisodeSources(episode)
		if err != nil {
			return err
		}
		texts := make([]string, len(chapters))
		for index, chapter := range chapters {
			texts[index] = chapter.Text
		}
		if _, missing := production.CheckAdaptedDialogueSources(texts, scripted); len(missing) > 0 {
			return &dramaTextOutputIssue{message: "改编台词需要本集原文中连续、可定位的 sourceQuote（1 至 300 字）：" + strings.Join(missing[:min(3, len(missing))], "、")}
		}
	}
	if payload.Rewrite != nil {
		payload.Rewrite.runWhilePaused = job.RunWhilePaused
	}
	return r.applyScriptShots(episode, scripted, production.ParseScriptCast(text), production.ParseScriptEpisode(text), false, &dramaScriptApplyOptions{rewrite: payload.Rewrite, runWhilePaused: job.RunWhilePaused})
}

// applyDirectStoryboard 用户上传的分镜能直接解析时跳过文本模型，镜头与台词原样入库。返回是否已处理。
func (r *dramaRun) applyDirectStoryboard(e *model.DramaEpisode) (bool, error) {
	if production.NormalizeSourceFormat(e.SourceFormat) != production.SourceStoryboard {
		return false, nil
	}
	chapters, err := r.loadEpisodeSources(e)
	if err != nil || len(chapters) == 0 {
		return false, err
	}
	texts := make([]string, 0, len(chapters))
	for _, chapter := range chapters {
		texts = append(texts, chapter.Text)
	}
	scripted, err := production.ParseStoryboardSource(strings.Join(texts, "\n"))
	if err == nil {
		if scripted == nil {
			return false, nil
		}
		e.NovelDialogueMode = ""
		err = r.applyScriptShots(e, scripted, nil, production.ScriptEpisode{}, true, nil)
	}
	if err != nil {
		_, saveErr := r.s.repo.UpdateDramaEpisodeIfRevision(e.ID, e.Revision, map[string]any{"error": "分镜导入失败：" + err.Error()})
		return true, saveErr
	}
	return true, nil
}

// applyScriptShots 把镜头表写入本集：解析角色、道具与场景引用，按分镜规则计时并切分剧情段。
// 剧本中的临时设定仅作文字保留。info 补齐逐集追加时缺少的梗概。
// imported 表示镜头来自用户分镜：写明的时长照写执行，只有模型写的剧本才按镜头节奏夹紧。
type dramaScriptApplyOptions struct {
	rewrite        *dramaRewriteSteps
	runWhilePaused bool
}

func (r *dramaRun) applyScriptShots(episode *model.DramaEpisode, scripted []production.ScriptShot, hints []production.ScriptCast, info production.ScriptEpisode, imported bool, options ...*dramaScriptApplyOptions) error {
	var rewrite *dramaRewriteSteps
	var runWhilePaused bool
	if len(options) > 0 && options[0] != nil {
		rewrite, runWhilePaused = options[0].rewrite, options[0].runWhilePaused
	}
	profile, err := r.videoProfile(r.settings.Models.Video)
	if err != nil {
		return err
	}
	casts, err := r.s.repo.DramaCasts(r.project.ID)
	if err != nil {
		return err
	}
	// 本集对应的原著章节序号（从 1 起），用于按章节选默认造型。
	chapterNumbers, err := r.dramaEpisodeChapterNumbers(episode)
	if err != nil {
		return err
	}
	characters, props, scenes := dramaKindIndex(casts, "character"), dramaKindIndex(casts, "prop"), dramaKindIndex(casts, "scene")
	now := time.Now()
	looksByCharacter := map[string][]model.DramaCast{}
	for _, cast := range casts {
		if cast.Kind == "character" && cast.ParentID != "" {
			looksByCharacter[cast.ParentID] = append(looksByCharacter[cast.ParentID], cast)
		}
	}
	// Unlisted details stay in the shot text; storyboard output cannot create
	// new mandatory assets or looks after the episode has prepared its assets.
	resolve := func(index *production.CastIndex, name string) string {
		if production.IsNarrator(name) {
			return ""
		}
		id, _ := index.Lookup(strings.TrimSpace(name))
		return id
	}
	resolveLook := func(characterID, chosen string) string {
		return dramaResolveShotLook(model.DramaCast{ID: characterID}, looksByCharacter[characterID], chosen, chapterNumbers)
	}
	shots := make([]model.DramaShot, 0, len(scripted))
	imageLimits := profile.scriptReferenceLimits(r.settings)
	readyImages := make(map[string]bool, len(casts))
	for _, cast := range casts {
		readyImages[cast.ID] = cast.ImageStatus == model.DramaMediaReady && cast.ImageResourceID != ""
	}
	for index, item := range scripted {
		// Keep unregistered visual details in text without inventing an asset ID.
		var details []string
		for _, name := range append(append([]string{}, item.Characters...), item.Props...) {
			if _, character := characters.Lookup(name); character {
				continue
			}
			if _, prop := props.Lookup(name); prop {
				continue
			}
			if strings.TrimSpace(name) != "" && !strings.Contains(item.Action, name) {
				details = append(details, name)
			}
		}
		if len(details) > 0 {
			item.Action += "；入画细节：" + strings.Join(details, "、")
		}
		// Keep the complete shot associations even when only text will fit.
		castIDs := []string{}
		lookIDs := []string{}
		imageIDs := []string{}
		resolveCharacter := func(name string) {
			id := resolve(characters, name)
			if id == "" || containsString(castIDs, id) {
				return
			}
			castIDs = append(castIDs, id)
			lookID := resolveLook(id, item.Looks[strings.TrimSpace(name)])
			if lookID != "" && !containsString(lookIDs, lookID) {
				lookIDs = append(lookIDs, lookID)
			}
			if readyImages[firstNonEmpty(lookID, id)] {
				imageIDs = append(imageIDs, id)
			}
		}
		for _, name := range item.Characters {
			resolveCharacter(name)
		}
		resolveCharacter(item.Speaker)
		propIDs := []string{}
		for _, name := range item.Props {
			if id := resolve(props, name); id != "" && !containsString(propIDs, id) {
				propIDs = append(propIDs, id)
			}
		}
		scripted[index].SceneCastID = resolve(scenes, item.Scene)
		shot := model.DramaShot{ID: newID(), ProjectID: r.project.ID, EpisodeID: episode.ID, Position: index, Scene: truncateRunes(item.Scene, 120), SceneCastID: scripted[index].SceneCastID, CastIDsJSON: encodeStringList(castIDs), LookCastIDsJSON: encodeStringList(lookIDs), PropIDsJSON: encodeStringList(propIDs), Speaker: truncateRunes(item.Speaker, 60), Dialogue: truncateRunes(item.Dialogue, dramaMaxDialogueRunes), Action: truncateRunes(item.Action, 1000), ShotSize: truncateRunes(item.ShotSize, 30), Camera: truncateRunes(item.Camera, 60), ImagePrompt: truncateRunes(item.ImagePrompt, 2000), VideoPrompt: truncateRunes(item.VideoPrompt, 2000), SourceQuote: truncateRunes(item.SourceQuote, 300), Transition: production.NormalizeTransition(item.Transition), CreatedAt: now, UpdatedAt: now}
		shots = append(shots, shot)
		if imageLimits.Enabled {
			capacity := imageLimits.Independent
			if index > 0 && imageLimits.Continue && (imageLimits.AcrossScenes || !dramaSceneCut(shots, index)) {
				capacity = imageLimits.WithTail
			}
			for _, id := range append(propIDs, shot.SceneCastID) {
				if readyImages[id] {
					imageIDs = append(imageIDs, id)
				}
			}
			scripted[index].Images = &production.ShotImageUse{IDs: imageIDs, Capacity: capacity}
		}
	}
	durations, segments, err := dramaScriptTiming(r.settings, scripted, episode.SourceFormat, imported, profile)
	if err != nil {
		var modelTiming *production.EpisodeModelTimingError
		return &dramaTextOutputIssue{message: err.Error(), timingConflict: errors.As(err, &modelTiming)}
	}
	var total int64
	for index, segment := range segments {
		for position := segment.Start; position < segment.End; position++ {
			shots[position].SegmentIndex = index
			shots[position].SegmentTitle = truncateRunes(segment.Title, 120)
			shots[position].DurationMs = durations[position]
			total += durations[position]
		}
	}
	fields := map[string]any{"shot_count": len(shots), "duration_ms": total, "stage": model.DramaEpisodePrompts, "error": "", "approved": false, "novel_dialogue_mode": episode.NovelDialogueMode}
	if strings.TrimSpace(episode.Synopsis) == "" && info.Synopsis != "" {
		fields["synopsis"], fields["hook"], fields["cliffhanger"] = truncateRunes(info.Synopsis, 1000), truncateRunes(info.Hook, 300), truncateRunes(info.Cliffhanger, 300)
	}
	revision := episode.Revision
	if rewrite != nil {
		fields["final_stale"] = episode.FinalResourceID != ""
	}
	var applied bool
	var promptJobs []model.DramaJob
	err = r.s.repo.Transaction(func(repo *repository.Repository) error {
		var saveErr error
		applied, saveErr = repo.ApplyDramaScript(episode.ID, &revision, fields, shots)
		if saveErr != nil || !applied {
			return saveErr
		}
		segments, err := repo.DramaSegments(episode.ID)
		if err != nil {
			return err
		}
		if rewrite != nil {
			return queueEpisodeRewritePrompts(repo, episode, segments, rewrite)
		}
		for _, segment := range segments {
			payload, _ := json.Marshal(dramaRevisionPayload{Revision: segment.Revision})
			promptJobs = append(promptJobs, model.DramaJob{ID: newID(), ProjectID: episode.ProjectID, EpisodeID: episode.ID, ShotID: segment.ID, Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobQueued, RunWhilePaused: runWhilePaused, PayloadJSON: string(payload), Priority: segmentPriority(dramaRankPrompt, episode.Number, segment.SegmentIndex), Label: fmt.Sprintf("第 %d 集第 %d 段 视频提示词", episode.Number, segment.SegmentIndex+1), CreatedAt: now, UpdatedAt: now})
		}
		return repo.CreateDramaJobs(promptJobs)
	})
	if err == nil && applied {
		if r.active == nil {
			r.active = map[string]bool{}
		}
		for _, job := range promptJobs {
			r.active[dramaJobKey(job.Kind, job.EpisodeID, job.ShotID, job.CastID)] = true
		}
	}
	return err
}

// dramaMaxDialogueRunes 是单镜台词的存储上限；远高于分镜规则的单镜字数，只防异常输入，不用于裁剪正常台词。
const dramaMaxDialogueRunes = 500

// dramaEpisodeChapterNumbers 返回本集引用的原著章节序号（从 1 起，即 position+1），按序号升序去重。
func (r *dramaRun) dramaEpisodeChapterNumbers(episode *model.DramaEpisode) ([]int, error) {
	ids := decodeStringList(episode.ChapterIDsJSON)
	if len(ids) == 0 {
		return nil, nil
	}
	units, err := r.s.repo.DramaChaptersByIDs(r.project.ID, ids)
	if err != nil {
		return nil, err
	}
	numbers := make([]int, 0, len(units))
	for _, unit := range units {
		numbers = append(numbers, unit.Position+1)
	}
	return numbers, nil
}

// dramaLookHintKey 返回角色的标准名归一后作为造型提示键的前缀；造型提示按角色名 + 造型名归并。
func dramaLookHintKey(casts []model.DramaCast, characterID string) string {
	for _, cast := range casts {
		if cast.ID == characterID {
			return production.NormalizeName(cast.Name)
		}
	}
	return ""
}

// dramaCastName 在已入库与本轮新建的设定里找角色名，供造型行沿用。
func dramaCastName(casts, created []model.DramaCast, characterID string) string {
	for _, cast := range append(append([]model.DramaCast{}, casts...), created...) {
		if cast.ID == characterID {
			return cast.Name
		}
	}
	return ""
}

func dramaKindIndex(casts []model.DramaCast, kind string) *production.CastIndex {
	index := production.NewCastIndex()
	for _, cast := range casts {
		if cast.Kind == kind {
			index.Add(cast.ID, append([]string{cast.Name}, decodeStringList(cast.AliasesJSON)...)...)
		}
	}
	return index
}

// dramaTaskResource 从任务结果中取第一个媒体资源 ID；兼容 storageKey 与裸 resourceId 两种写法。
func dramaTaskResource(task *model.Task) string {
	if id, _ := taskOutputResource(task.ResultJSON, task.Type); id != "" {
		return id
	}
	var value any
	if json.Unmarshal([]byte(task.ResultJSON), &value) != nil {
		return ""
	}
	var find func(any) string
	find = func(node any) string {
		switch item := node.(type) {
		case map[string]any:
			if id, ok := item["resourceId"].(string); ok && strings.TrimSpace(id) != "" {
				return strings.TrimSpace(id)
			}
			for _, child := range item {
				if id := find(child); id != "" {
					return id
				}
			}
		case []any:
			for _, child := range item {
				if id := find(child); id != "" {
					return id
				}
			}
		}
		return ""
	}
	return find(value)
}

func (r *dramaRun) applyCastImage(job *model.DramaJob, task *model.Task) error {
	resourceID := dramaTaskResource(task)
	if resourceID == "" {
		return errors.New("参考图任务没有返回图片")
	}
	// 版本始终入库；只有槽位仍在等待本任务时才切换当前参考图，用户期间发起的重做不会被旧结果覆盖。
	if err := r.s.repo.CreateDramaTake(&model.DramaTake{ID: newID(), ProjectID: r.project.ID, OwnerID: job.CastID, Kind: "cast", ResourceID: resourceID, TaskID: task.ID, Prompt: truncateRunes(task.Prompt, 2000), CreatedAt: time.Now()}); err != nil {
		return err
	}
	// 有的模型会无视尺寸参数出方图：画幅明显不符时不设为当前参考图（否则会带进每个剧情段），
	// 结果保留在版本记录里，设定标记失败并写明实际尺寸。
	if cast, err := r.s.repo.DramaCast(r.project.ID, job.CastID); err == nil {
		ratio := r.castImageRatio(cast.Kind)
		if resource, err := r.s.repo.ResourceForUser(r.project.UserID, resourceID); err == nil && resource != nil && dramaImageRatioMismatch(resource.Width, resource.Height, ratio) {
			return &dramaResultIssue{message: fmt.Sprintf("图片模型返回了 %d×%d（%s）的参考图，与要求的 %s 不符；结果已保留在版本记录中，请换用支持 %s 的图片模型后重新生成", resource.Width, resource.Height, dramaRatioLabel(fmt.Sprintf("%dx%d", resource.Width, resource.Height)), ratio, ratio)}
		}
	}
	_, err := r.s.repo.UpdateDramaCastIf(job.CastID, []string{model.DramaMediaRunning, model.DramaMediaQueued}, map[string]any{"image_resource_id": resourceID, "image_status": model.DramaMediaReady, "image_version": gorm.Expr("image_version + 1")})
	return err
}

func (r *dramaRun) applyRender(job *model.DramaJob, task *model.Task) error {
	var result timelineRenderResult
	if err := json.Unmarshal([]byte(task.ResultJSON), &result); err != nil || result.ResourceID == "" {
		return errors.New("成片渲染没有返回视频")
	}
	episode, err := r.s.repo.DramaEpisode(r.project.ID, job.EpisodeID)
	if err != nil {
		return err
	}
	if err := r.s.repo.CreateDramaTake(&model.DramaTake{ID: newID(), ProjectID: r.project.ID, OwnerID: episode.ID, Kind: "final", ResourceID: result.ResourceID, TaskID: task.ID, DurationMs: result.DurationMs, CreatedAt: time.Now()}); err != nil {
		return err
	}
	var payload dramaRenderRevision
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return err
	}
	if episode.Revision != payload.Revision || (job.Kind == model.DramaJobRender && episode.Stage != model.DramaEpisodeRender) {
		return nil
	}
	fields := map[string]any{"final_resource_id": result.ResourceID, "subtitle_srt": result.SubtitleSRT, "final_stale": payload.Incomplete}
	if !payload.Incomplete && (episode.Stage == model.DramaEpisodeRender || episode.Stage == model.DramaEpisodeDone || (episode.Stage == model.DramaEpisodeVideo && !r.mediaHeld(episode))) {
		fields["duration_ms"], fields["stage"], fields["error"] = result.DurationMs, model.DramaEpisodeDone, ""
	}
	_, err = r.s.repo.UpdateDramaEpisodeIfRevision(episode.ID, episode.Revision, fields)
	return err
}

// ===== 任务构建 =====

// submit 在派发时构建任务请求；skip=true 表示目标已不再需要该工作。
func (r *dramaRun) submit(job *model.DramaJob) (*model.Task, bool, error) {
	if job.RetryLimit == nil && (job.Kind == model.DramaJobCastImage || job.Kind == model.DramaJobSegmentVideo) {
		limit := r.settings.mediaRetryLimit()
		job.RetryLimit = &limit
	}
	reading, err := dramaJobSkillReading(job)
	if err != nil {
		return nil, false, err
	}
	if reading != nil {
		if err := setDramaJobSkillReading(job, nil); err != nil {
			return nil, false, err
		}
		if reading.PlanTaskID == "" {
			reading = nil
		}
	}
	switch job.Kind {
	case model.DramaJobBible:
		return r.submitBible(job, reading)
	case model.DramaJobPlan:
		return r.submitPlan(job, reading)
	case model.DramaJobScript:
		return r.submitScript(job, reading)
	case model.DramaJobCastImage:
		cast, err := r.s.repo.DramaCast(r.project.ID, job.CastID)
		if err != nil {
			return nil, false, err
		}
		var payload dramaRevisionPayload
		if job.PayloadJSON != "" {
			if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
				return nil, false, err
			}
		}
		if payload.PreviewBinding != nil && payload.Revision != cast.Revision {
			return nil, false, dramaPreviewStale()
		}
		payload.Revision = cast.Revision
		encoded, _ := json.Marshal(payload)
		job.PayloadJSON = string(encoded)
		return r.submitCastImage(job)
	case model.DramaJobCastExtract:
		return r.submitCastExtract(job, reading)
	case model.DramaJobSegmentVideo:
		return r.submitSegmentVideo(job)
	case model.DramaJobSegmentPrompt:
		return r.submitSegmentPrompt(job, reading)
	case model.DramaJobPromptCandidate:
		return r.submitPromptCandidate(job)
	}
	return nil, true, nil
}

// submitSegmentPrompt 让文本模型按镜头表把一个剧情段写成完整视频提示词。
func (r *dramaRun) submitSegmentPrompt(job *model.DramaJob, reading *dramaSkillReading) (*model.Task, bool, error) {
	segment, err := r.s.repo.DramaSegment(r.project.ID, job.ShotID)
	if err != nil {
		return nil, false, err
	}
	var payload dramaRevisionPayload
	if job.PayloadJSON != "" {
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return nil, false, err
		}
		if (job.Attempt > 0 || payload.Rewrite != nil || payload.TextStep != nil || reading != nil) && payload.Revision != segment.Revision {
			return nil, true, nil
		}
		if payload.Revision != segment.Revision {
			payload.PreviousWork = nil
		}
	}
	payload.Revision = segment.Revision
	initial, _ := json.Marshal(payload)
	job.PayloadJSON = string(initial)
	if segment.PromptStatus != "" && !(payload.Rewrite != nil && segment.PromptStatus == model.DramaMediaQueued) && !(reading != nil && segment.PromptStatus == model.DramaMediaRunning) {
		return nil, true, nil
	}
	shots, err := r.s.repo.DramaShots(segment.EpisodeID)
	if err != nil {
		return nil, false, err
	}
	castByID := make(map[string]model.DramaCast, len(r.casts))
	for _, cast := range r.casts {
		castByID[cast.ID] = cast
	}
	rows, err := r.s.repo.DramaSegments(segment.EpisodeID)
	if err != nil {
		return nil, false, err
	}
	drafts := buildDramaSegmentDrafts(r.settings, r.meta, shots, castByID, rows)
	for position, draft := range drafts {
		if draft.view.Index != segment.SegmentIndex {
			continue
		}
		previous := ""
		if position > 0 && !draft.input.NewScene {
			priorShots := drafts[position-1].input.Shots
			previous = priorShots[len(priorShots)-1].ContinuityRecord()
		}
		profile, err := r.videoProfile(segmentVideoChoice(*segment, r.settings.Models.Video))
		if err != nil {
			return nil, false, err
		}
		if draft.view.DurationMs > int64(profile.maxSeconds())*1000 {
			return nil, false, errors.New("剧情段时长超过所选模型上限")
		}
		seconds, err := r.settings.Storyboard.SegmentLimits(profile.Durations).RequestSeconds(draft.view.DurationMs, profile.Durations)
		if err != nil {
			return nil, false, err
		}
		draft.input.TrailingHandleMs = int64(seconds)*1000 - draft.view.DurationMs
		payload.ContentDurationMs = 0
		if draft.input.TrailingHandleMs > 0 {
			payload.ContentDurationMs = draft.view.DurationMs
		}
		preview := r.segmentPromptPreview(draft, segment, rows, castByID, profile)
		draft.input = segmentPromptInputWithAvailableReferences(draft.input, preview)
		labels := []string{}
		for _, ref := range draft.input.References {
			if ref.Label != "" {
				labels = append(labels, ref.Label)
			}
		}
		payload.PromptLabels = &labels
		maxChars, err := segmentPromptBudget(profile, preview)
		if err != nil {
			return nil, false, err
		}
		// 文本模型数字数常常超出要求，写作目标比硬上限再留一成；硬上限在结果回写时校验。
		draft.input.MaxChars = maxChars * 9 / 10
		payload.Seconds, payload.MaxChars, payload.Condensed = seconds, maxChars, 0
		encoded, _ := json.Marshal(payload)
		job.PayloadJSON = string(encoded)
		modelChoice, skillRef := r.settings.Models.textFor(DramaStepPrompt), r.settings.PromptSkill
		if payload.TextStep != nil {
			modelChoice, skillRef = payload.TextStep.Model, payload.TextStep.Skill
		}
		if payload.Rewrite != nil {
			modelChoice, skillRef = payload.Rewrite.Prompt.Model, payload.Rewrite.Prompt.Skill
		}
		method, err := r.writingMethod(modelChoice, skillRef, DramaStepPrompt, "视频提示词", &profile, reading)
		if err != nil {
			return nil, false, err
		}
		video := segmentVideoChoice(*segment, r.settings.Models.Video)
		method.focus = fmt.Sprintf("《%s》第 %d 段，%d 秒，共 %d 镜，视频模型 %s，运镜动感 %d/10。%s", draft.input.Title, draft.input.Index+1, seconds, len(draft.input.Shots), firstNonEmpty(video.Label, video.ModelKey, video.LogicalModelID), draft.input.CameraMotion, production.SegmentSoundDirection(draft.input.GenerateAudio, draft.input.SoundMode))
		prompt := production.SegmentWriterPrompt(draft.input, previous, method.promptSkill())
		if job.Attempt > 0 {
			prompt += "\n上次输出为空或正文过短。请根据本段镜头和对白，重新输出完整可用的视频提示词正文。"
		}
		task, err := r.createWritingTask(job, method, prompt, production.SegmentWriterSystemPrompt())
		return task, false, err
	}
	return nil, true, nil
}

// dramaPromptCondenseAttempts 是段提示词超出视频模型上限时自动精简的次数上限。
const dramaPromptCondenseAttempts = 2

// dramaMinPromptBudget 是段提示词正文至少要有的字符数；参考图说明占掉太多时直接报错，不写一段注定被拒的提示词。
const dramaMinPromptBudget = 300

const dramaMaxSegmentPromptRunes = 12000

func (r *dramaRun) segmentPromptPreview(draft dramaSegmentDraft, segment *model.DramaSegment, rows []model.DramaSegment, casts map[string]model.DramaCast, profile dramaVideoProfile) DramaSegmentRequest {
	var previous *model.DramaSegment
	for i := range rows {
		if rows[i].ID == segment.ID && i > 0 && !r.settings.parallelVideo() {
			previous = &rows[i-1]
		}
	}
	// 预演失败（如画幅不符）不阻止撰写：提交视频时会报出同一原因，届时也会再核对一次字数。
	preparation := dramaSegmentPreparation{videoProfile: func(DramaModelChoice) (dramaVideoProfile, error) { return profile, nil }, resource: r.s.repo.Resource, speakerIndex: dramaSpeakerIndex(casts)}
	// A previous generated draft does not dictate the new one. Keep manual bindings.
	writing := *segment
	writing.VideoPrompt = ""
	request, _, _, _ := preparation.prepare(r.settings, draft, writing, previous, casts)
	return request
}

// segmentPromptInputWithAvailableReferences keeps the logical labels that will
// actually be sent with the video request. Other assets remain available as
// text context without giving the text model a reference number it cannot use.
func segmentPromptInputWithAvailableReferences(input production.SegmentPromptInput, request DramaSegmentRequest) production.SegmentPromptInput {
	input.GenerateAudio = request.GenerateAudio
	input.FirstFrame = !request.TailFrameAsReference && (request.FirstFramePending || request.FirstFrameResourceID != "")
	input.TailFrameAsReference = request.TailFrameAsReference
	input.ReferenceCapacity = request.ReferenceCapacity
	sent := make(map[string]bool, len(request.References))
	for _, reference := range request.References {
		sent[reference.Label] = reference.Sent
	}
	input.References = slices.Clone(input.References)
	for index := range input.References {
		label := input.References[index].Label
		input.References[index].AttachmentOnly = request.ReferenceAttachmentsOnly && label != "" && sent[label]
		if !sent[label] || request.ReferenceAttachmentsOnly {
			input.References[index].Label = ""
		}
	}
	return input
}

// segmentPromptBudget 取制作台正文上限与模型扣除参考图说明后的可用字数中的较小值。
func segmentPromptBudget(profile dramaVideoProfile, request DramaSegmentRequest) (int, error) {
	if profile.PromptMaxChars <= 0 {
		return dramaMaxSegmentPromptRunes, nil
	}
	header := utf8.RuneCountInString(request.Header)
	budget := profile.PromptMaxChars - header - 2
	if budget < dramaMinPromptBudget {
		return 0, fmt.Errorf("开头的参考图说明占用 %d 个字符，所选视频模型的提示词上限只有 %d 个字符，放不下本段正文；请减少本段参考图，或换用提示词上限更大的视频模型", header, profile.PromptMaxChars)
	}
	return min(budget, dramaMaxSegmentPromptRunes), nil
}

func (payload dramaRevisionPayload) referenceIssue(text string) string {
	if payload.PromptLabels == nil {
		return ""
	}
	var invalid []string
	for _, label := range dramaPromptReferenceLabels(text) {
		if !slices.Contains(*payload.PromptLabels, label) {
			invalid = append(invalid, label)
		}
	}
	if len(invalid) == 0 {
		return ""
	}
	return "提示词引用了未附图的编号 " + strings.Join(invalid, "、") + "。新稿已保留，请改用素材名称或调整附图。"
}

func (r *dramaRun) applySegmentPrompt(job *model.DramaJob, task *model.Task) error {
	text, err := dramaTaskText(task)
	if err != nil {
		return &dramaTextOutputIssue{message: err.Error()}
	}
	prompt := production.CleanWrittenPrompt(text)
	if utf8.RuneCountInString(prompt) < 50 {
		return &dramaTextOutputIssue{message: "模型返回的视频提示词过短"}
	}
	var payload dramaRevisionPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return err
	}
	if payload.MaxChars <= 0 || payload.MaxChars > dramaMaxSegmentPromptRunes {
		payload.MaxChars = dramaMaxSegmentPromptRunes
	}
	fields := map[string]any{"video_prompt": prompt, "prompt_seconds": payload.Seconds, "prompt_content_duration_ms": production.ConfirmedSegmentEditPoint(prompt, payload.ContentDurationMs)}
	if chars := utf8.RuneCountInString(prompt); chars > payload.MaxChars {
		if payload.Condensed < dramaPromptCondenseAttempts {
			return r.condenseSegmentPrompt(job, payload, prompt, chars)
		}
		// 自动精简后仍超长：保存这一版供手动精简，本段标记失败；不截断，也不提交注定被拒的视频。
		if _, err := r.s.repo.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, fields); err != nil {
			return err
		}
		return &dramaTextOutputIssue{message: fmt.Sprintf("视频提示词 %d 个字符，自动精简 %d 次后仍超过本段上限 %d 个字符，请手动精简或重新撰写", chars, payload.Condensed, payload.MaxChars), condenseExhausted: true}
	}
	fields["prompt_status"], fields["prompt_error"] = model.DramaMediaReady, ""
	current, err := r.s.repo.DramaSegment(r.project.ID, job.ShotID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(current.VideoPromptOverride) != "" {
		fields["prompt_status"] = model.DramaMediaReady
		fields["prompt_error"] = ""
	} else {
		shots, err := r.s.repo.DramaShots(current.EpisodeID)
		if err != nil {
			return err
		}
		var segmentShots []production.SegmentShot
		for _, shot := range shots {
			if shot.SegmentIndex == current.SegmentIndex {
				segmentShots = append(segmentShots, production.SegmentShot{Speaker: shot.Speaker, Dialogue: shot.Dialogue})
			}
		}
		if issue := production.SegmentDialogueIssue(segmentShots, prompt); issue != "" {
			fields["prompt_status"] = model.DramaPromptConflict
			fields["prompt_error"] = issue + "。新稿已保留，请核对后保存，或重新撰写本段。"
		} else if issue := payload.referenceIssue(prompt); issue != "" {
			fields["prompt_status"], fields["prompt_error"] = model.DramaPromptConflict, issue
		}
	}
	if payload.Rewrite == nil {
		return r.s.repo.Transaction(func(repo *repository.Repository) error {
			applied, err := repo.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, fields)
			if err != nil || !applied {
				return err
			}
			return repo.CompleteDramaEpisodePrompts(job.ProjectID, job.EpisodeID)
		})
	}
	return r.s.repo.ApplyDramaRewritePrompt(job.ProjectID, job.EpisodeID, job.ShotID, payload.Revision, fields)
}

// condenseSegmentPrompt 让文本模型把超长的段提示词精简到上限内。同一作业换成精简任务继续运行，
// 撰写状态保持“撰写中”，精简结果回写时按同一上限再校验一次。
func (r *dramaRun) condenseSegmentPrompt(job *model.DramaJob, payload dramaRevisionPayload, prompt string, chars int) error {
	segment, err := r.s.repo.DramaSegment(r.project.ID, job.ShotID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if segment.Revision != payload.Revision {
		// 撰写期间镜头或参考图已改，这一版作废，调度会按新素材重写。
		return nil
	}
	if !job.RunWhilePaused {
		return &dramaSyncDeferred{err: errDramaCondensePaused}
	}
	// 计数随绑定一起落库；提交失败时恢复原值，不占用用户重试时的精简次数。
	previousPayload := job.PayloadJSON
	payload.Condensed++
	encoded, _ := json.Marshal(payload)
	job.PayloadJSON = string(encoded)
	modelChoice := r.settings.Models.textFor(DramaStepPrompt)
	if payload.TextStep != nil {
		modelChoice = payload.TextStep.Model
	}
	if payload.Rewrite != nil {
		modelChoice = payload.Rewrite.Prompt.Model
	}
	task, err := r.createTaskWith(job, modelChoice, "text", "text", production.SegmentCondensePrompt(prompt, payload.MaxChars), r.textInput(job, production.SegmentCondenseSystemPrompt(), DramaStepPrompt))
	if err != nil {
		job.PayloadJSON = previousPayload
		if errors.Is(err, repository.ErrDramaJobChanged) {
			return &dramaSyncDeferred{err: err}
		}
		return &dramaResultIssue{message: fmt.Sprintf("视频提示词 %d 个字符，超过本段上限 %d 个字符，自动精简未能提交：%s", chars, payload.MaxChars, err.Error())}
	}
	return &dramaJobContinued{taskID: task.ID}
}

var errDramaCondensePaused = errors.New("提示词任务尚未获得当前步骤执行许可")

func (r *dramaRun) metadata(job *model.DramaJob) map[string]any {
	return map[string]any{"source": "drama_production", "dramaJobId": job.ID, "domainProjectId": r.project.ID, "episodeId": job.EpisodeID, "shotId": job.ShotID}
}

func (r *dramaRun) createTaskWith(job *model.DramaJob, choice DramaModelChoice, capability string, operation string, prompt string, input map[string]any) (*model.Task, error) {
	req, err := dramaTaskRequest(r.project.ID, choice, capability, operation, prompt, input)
	if err != nil {
		return nil, err
	}
	if r.s.UsesPlatformIdentity() {
		return r.submitStudioDramaJob(job, req)
	}
	task, err := r.s.submitDramaTask(r.project.UserID, req, job)
	var modelErr *ModelError
	if errors.As(err, &modelErr) && modelErr.ErrorCode == ErrCodeInvalidModelSelection {
		return nil, dramaModelUnavailable(capability, choice, "不可用（"+modelErr.Error()+"）")
	}
	return task, err
}

func dramaTaskRequest(projectID string, choice DramaModelChoice, capability, operation, prompt string, input map[string]any) (CreateTaskRequest, error) {
	if choice.Empty() {
		return CreateTaskRequest{}, fmt.Errorf("没有可用的%s模型", map[string]string{"text": "文本", "image": "图片", "video": "视频"}[capability])
	}
	config, _ := input["config"].(map[string]any)
	if config == nil {
		config = map[string]any{}
	}
	if choice.ChannelID != "" {
		config["channelId"], config["model"], config["channelModelKey"] = choice.ChannelID, choice.ModelKey, choice.ModelKey
	}
	input["config"], input["mode"], input["prompt"] = config, capability, prompt
	return CreateTaskRequest{ProjectID: projectID, Type: "canvas_" + capability, Operation: operation, Prompt: prompt, LogicalModelID: choice.LogicalModelID, Model: choice.ModelKey, Input: input}, nil
}

// imageRequest 把某类参考图的期望画幅与分辨率换算到该类所用图片模型真正支持的尺寸；一轮调度内按模型、画幅与档位缓存。
func (r *dramaRun) imageRequest(kind string) dramaImageRequest {
	if r.imageSizes == nil {
		r.imageSizes = map[string]dramaImageRequest{}
	}
	choice, ratio, tier := r.settings.Models.imageFor(kind), r.castImageRatio(kind), r.settings.Assets.ResolutionFor(kind)
	key := dramaChoiceCacheKey(choice) + "|" + ratio + "|" + tier
	request, cached := r.imageSizes[key]
	if !cached {
		if r.platformRun != nil && r.platformRun.BudgetID != "" {
			m := r.platformRun.Media[choice.ModelKey]
			spec, err := CapabilitySpecFromModelCapabilityConfig(&m.Caps, "image")
			if err != nil {
				return dramaImageRequest{Issue: "图片模型未声明尺寸"}
			}
			// Native Platform variants publish JSON pointers; OAC's picker uses semantic keys.
			if size, ok := spec.Options["/size"]; ok && spec.ImageSize != nil && spec.ImageSize.Parameter == "size" {
				spec.Options["size"] = size
			}
			request = dramaImageRequestForSpec(spec, m.Defaults, ratio, tier)
		} else {
			request = r.s.dramaImageRequestFor(choice, ratio, tier)
		}
		r.imageSizes[key] = request
	}
	return request
}

func dramaChoiceCacheKey(choice DramaModelChoice) string {
	if choice.LogicalModelID != "" {
		return "l:" + choice.LogicalModelID
	}
	return "c:" + choice.ChannelID + ":" + choice.ModelKey
}

// castImageRatio 是设定参考图的期望画幅：场景与道具统一横版 16:9，角色按参考图方案。
func (r *dramaRun) castImageRatio(kind string) string {
	if kind == "character" {
		return r.settings.Assets.CharacterRatio
	}
	return production.AssetImageRatio
}

// textInput 让上游以流式返回：剧本与分镜这类长输出在非流式下要等全部写完才回第一个字节，
// 中转站前的网关（如 Cloudflare 约 100 秒无响应）会先断开并报 524；流式边写边回，连接一直有数据。
// 结果仍在流结束后整段写入任务结果，模型声明不支持流式时由执行层改走非流式。
func (r *dramaRun) textInput(job *model.DramaJob, systemPrompt string, step string) map[string]any {
	return map[string]any{
		"config":      map[string]any{"systemPrompt": systemPrompt},
		"textOptions": map[string]any{"stream": true, "thinkingLevel": r.settings.TextThinking.levelFor(step)},
		"metadata":    r.metadata(job),
	}
}

func (r *dramaRun) loadChapters(ids []string) ([]production.Chapter, error) {
	var units []model.ProjectUnit
	var err error
	if ids == nil {
		units, err = r.s.repo.DramaChapters(r.project.ID)
	} else {
		units, err = r.s.repo.DramaChaptersByIDs(r.project.ID, ids)
	}
	if err != nil {
		return nil, err
	}
	return dramaSourceChapters(units), nil
}

func dramaSourceChapters(units []model.ProjectUnit) []production.Chapter {
	chapters := make([]production.Chapter, 0, len(units))
	for _, unit := range units {
		chapters = append(chapters, production.Chapter{ID: unit.ID, Index: unit.Position + 1, Title: unit.Title, Text: unit.SourceText})
	}
	return chapters
}

func (r *dramaRun) submitBible(job *model.DramaJob, reading *dramaSkillReading) (*model.Task, bool, error) {
	chapters, err := r.loadChapters(nil)
	if err != nil {
		return nil, false, err
	}
	method, err := r.writingMethod(r.settings.Models.textFor(DramaStepBible), r.settings.BibleSkill, DramaStepBible, "资产提取", nil, reading)
	if err != nil {
		return nil, false, err
	}
	if len(chapters) > 0 {
		method.focus = fmt.Sprintf("从《%s》到《%s》共 %d 章提取角色、造型、道具与场景。作品画风《%s》。", chapters[0].Title, chapters[len(chapters)-1].Title, len(chapters), r.settings.StyleName)
	}
	prompt := production.BiblePrompt(r.project.Name, r.settings.Settings, chapters, dramaBibleSampleRunes, method.promptSkill())
	if notes := strings.TrimSpace(r.settings.WorldNotes); notes != "" {
		prompt = "【作者指定的作品世界锚卡】\n" + notes + "\n本卡优先于画风和推测。\n" + prompt
	}
	task, err := r.createWritingTask(job, method, prompt, production.BibleSystemPrompt())
	return task, false, err
}

func (r *dramaRun) bibleSummary() string {
	var b strings.Builder
	if direction := r.settings.worldDirection(r.meta); direction != "" {
		b.WriteString("世界锚卡：" + direction + "\n")
	}
	if r.meta.Logline != "" {
		b.WriteString("卖点：" + r.meta.Logline + "\n")
	}
	if r.meta.Tone != "" {
		b.WriteString("基调：" + r.meta.Tone + "\n")
	}
	b.WriteString(r.castSummary("character", 24, nil))
	return b.String()
}

func (r *dramaRun) castSummary(kind string, limit int, chapters []int) string {
	var b strings.Builder
	count := 0
	for _, cast := range r.casts {
		if cast.Kind != kind || cast.ParentID != "" || count >= limit {
			continue
		}
		count++
		aliases := decodeStringList(cast.AliasesJSON)
		line := "- " + cast.Name
		if len(aliases) > 0 {
			line += "（又称 " + strings.Join(aliases, "、") + "）"
		}
		if detail := firstNonEmpty(cast.Role, cast.Description); detail != "" {
			line += "：" + truncateRunes(detail, 60)
		}
		if cast.Appearance != "" && (kind != "character" || len(chapters) > 0) {
			line += " · 外观：" + truncateRunes(cast.Appearance, 100)
		}
		if kind == "character" && len(chapters) > 0 {
			if cast.VoiceInstructions != "" {
				line += " · 说话方式：" + truncateRunes(cast.VoiceInstructions, 100)
			}
			looks := dramaLooksForCharacter(r.casts, cast.ID)
			defaultLook := production.DefaultLook(dramaLookRanges(looks), chapters)
			for _, look := range looks {
				line += " · 造型：" + look.LookName
				if look.ID == defaultLook {
					line += "（本集默认）"
				}
			}
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func (r *dramaRun) submitPlan(job *model.DramaJob, reading *dramaSkillReading) (*model.Task, bool, error) {
	var payload dramaPlanPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return nil, false, err
	}
	if payload.Start != r.production.PlanCursor {
		return nil, true, nil
	}
	chapters, err := r.loadChapters(nil)
	if err != nil {
		return nil, false, err
	}
	if payload.End > len(chapters) {
		payload.End = len(chapters)
	}
	next, err := r.s.repo.MaxDramaEpisodeNumber(r.project.ID)
	if err != nil {
		return nil, false, err
	}
	previous := ""
	if last, err := r.s.repo.LastDramaEpisode(r.project.ID); err == nil && last != nil {
		previous = last.Cliffhanger
	}
	method, err := r.writingMethod(r.settings.Models.textFor(DramaStepPlan), r.settings.PlanSkill, DramaStepPlan, "分集规划", nil, reading)
	if err != nil {
		return nil, false, err
	}
	prompt := production.PlanPrompt(r.project.Name, r.settings.Settings, r.bibleSummary(), chapters[payload.Start:payload.End], next+1, previous, method.promptSkill())
	method.focus = fmt.Sprintf("为第 %d 至 %d 章规划分集，下一集编号 %d，目标单集 %d 秒。上集悬念：%s", payload.Start+1, payload.End, next+1, r.settings.EpisodeSeconds, dramaSkillExcerpt(previous))
	if payload.InvalidOutput != "" {
		prompt += "\n【上一版分集需要纠正】\n" + payload.InvalidOutput + "\n请按本批原文纠正取材范围，并为有意回看的内容交代用途。"
		payload.InvalidOutput = ""
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, false, err
		}
		method.writerPayload = string(encoded)
	}
	task, err := r.createWritingTask(job, method, prompt, production.PlanSystemPrompt())
	return task, false, err
}

func (r *dramaRun) submitScript(job *model.DramaJob, reading *dramaSkillReading) (*model.Task, bool, error) {
	episode, err := r.s.repo.DramaEpisode(r.project.ID, job.EpisodeID)
	if err != nil {
		return nil, true, nil
	}
	if episode.Stage != model.DramaEpisodeScript {
		return nil, true, nil
	}
	if err := requireDramaEpisodeAssets(r.s.repo, r.project.ID, episode.ID); err != nil {
		return nil, false, err
	}
	var payload dramaRevisionPayload
	if job.PayloadJSON != "" {
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return nil, false, err
		}
	}
	modelChoice, skillRef := r.settings.Models.textFor(DramaStepScript), r.settings.ScriptSkill
	if payload.Rewrite != nil {
		if payload.Revision != episode.Revision || !episode.RewriteReviewRequired {
			return nil, true, nil
		}
		modelChoice, skillRef = payload.Rewrite.Script.Model, payload.Rewrite.Script.Skill
	} else {
		if reading != nil && payload.Revision != episode.Revision {
			return nil, true, nil
		}
		payload.Revision = episode.Revision
		// A manual storyboard step enters dispatch directly, without the
		// automatic planner. Recognized source tables never need a model.
		if reading == nil {
			handled, err := r.applyDirectStoryboard(episode)
			if err != nil || handled {
				return nil, handled, err
			}
		}
	}
	if production.NormalizeSourceFormat(episode.SourceFormat) == production.SourceNovel {
		payload.NovelDialogueMode = r.settings.NovelDialogueMode
	} else {
		payload.NovelDialogueMode = ""
	}
	encodedPayload, err := json.Marshal(payload)
	if err != nil {
		return nil, false, err
	}
	job.PayloadJSON = string(encodedPayload)
	chapters, err := r.loadEpisodeSources(episode)
	if err != nil {
		return nil, false, err
	}
	profile, err := r.videoProfile(r.settings.Models.Video)
	if err != nil {
		return nil, false, err
	}
	method, err := r.writingMethod(modelChoice, skillRef, DramaStepScript, "分镜拆分", &profile, reading)
	if err != nil {
		return nil, false, err
	}
	method.focus = fmt.Sprintf("第 %d 集《%s》，目标 %d 秒，素材 %s，小说对白模式 %s，镜头节奏 %s、运镜动感 %d/10。%s", episode.Number, episode.Title, r.settings.EpisodeSeconds, episode.SourceFormat, payload.NovelDialogueMode, r.settings.Storyboard.Pacing, r.settings.Storyboard.CameraMotion, dramaSkillExcerpt(episode.Synopsis))
	chapterNumbers := make([]int, 0, len(chapters))
	for _, chapter := range chapters {
		chapterNumbers = append(chapterNumbers, chapter.Index)
	}
	prompt := production.ScriptPrompt(production.ScriptContext{
		ReferenceLimits: profile.scriptReferenceLimits(r.settings),
		Segment:         r.settings.Storyboard.SegmentLimits(profile.Durations), VideoDurations: profile.Durations,
		Title: r.project.Name, Settings: r.settings.Settings, VisualRules: r.meta.VisualRules, WorldDirection: r.settings.worldDirection(r.meta),
		EpisodeNumber: episode.Number, EpisodeTitle: episode.Title, Synopsis: episode.Synopsis, Hook: episode.Hook, Cliffhanger: episode.Cliffhanger,
		CastSummary: r.castSummary("character", 30, chapterNumbers), PropSummary: r.castSummary("prop", 20, nil), SceneSummary: r.castSummary("scene", 20, nil), SourceChapters: chapters,
		SourceFormat: episode.SourceFormat, Skill: method.promptSkill(),
	})
	if job.Attempt > 0 {
		var attempts []DramaJobAttempt
		if err := json.Unmarshal([]byte(job.AttemptsJSON), &attempts); err != nil {
			return nil, false, err
		}
		for _, attempt := range slices.Backward(attempts) {
			if attempt.Status == dramaAttemptAutoRewrite {
				prompt += "\n【上一版分镜需要纠正】\n" + attempt.Error + "\n请重新依据原文和本集大纲编排，遵守本次素材与对白规则，同时满足整集预算和视频模型的段时长。"
				break
			}
		}
	}
	brief, err := r.episodeAssetBrief(episode)
	if err != nil {
		return nil, false, err
	}
	prompt += brief
	task, err := r.createWritingTask(job, method, prompt, production.ScriptSystemPrompt(episode.SourceFormat, payload.NovelDialogueMode))
	return task, false, err
}

func (r *dramaRun) submitCastImage(job *model.DramaJob) (*model.Task, bool, error) {
	cast, err := r.s.repo.DramaCast(r.project.ID, job.CastID)
	// 槽位处于 running 可能是本工作的上一轮尝试，只有已就绪、已失败（终态）或锁定时才不再需要。
	if err != nil || cast.Locked || cast.ImageStatus == model.DramaMediaReady || cast.ImageStatus == model.DramaMediaDraft || cast.ImageStatus == model.DramaMediaFailed {
		return nil, true, nil
	}
	if !dramaCastHasImageBrief(*cast) {
		if job.RunWhilePaused {
			pending, err := r.s.scopedDramaCastExtractPending(r.project.ID, cast.ID)
			if err != nil {
				return nil, false, err
			}
			if pending {
				return nil, false, errDramaVideoWaiting
			}
		}
		// 没有外貌或外形描述时不凭名字和画风编造参考图，等补全后再生成。
		if cast.ImageStatus == model.DramaMediaQueued {
			if _, err := r.s.repo.UpdateDramaCastIf(cast.ID, []string{model.DramaMediaQueued}, map[string]any{"image_status": ""}); err != nil {
				return nil, false, err
			}
		}
		return nil, true, nil
	}
	req, waiting, err := r.castImageTask(job, cast)
	if waiting && job.RunWhilePaused && err == nil {
		return nil, false, errDramaVideoWaiting
	}
	if err != nil || waiting {
		return nil, waiting, err
	}
	task, err := r.createTaskWith(job, r.settings.Models.imageFor(cast.Kind), "image", req.Operation, req.Prompt, req.Input)
	return task, false, err
}

func (r *dramaRun) castImageTask(job *model.DramaJob, cast *model.DramaCast) (CreateTaskRequest, bool, error) {
	assets := r.settings.Assets
	// 造型以所属角色参考图识别身份，年龄、体态和服装按本次造型，仍使用作品的参考图方案。
	var baseImage *model.DramaCast
	operation := "text_to_image"
	if cast.ParentID != "" {
		base, baseErr := r.s.repo.DramaCast(r.project.ID, cast.ParentID)
		if baseErr != nil {
			return CreateTaskRequest{}, false, baseErr
		}
		// 底图还没生成：等角色本体参考图就绪后再排造型，保证同一张脸。
		if base.ImageStatus != model.DramaMediaReady || base.ImageResourceID == "" {
			if job.RunWhilePaused && (base.ImageStatus == model.DramaMediaFailed || base.Locked) {
				return CreateTaskRequest{}, false, BadAuthRequest("角色基础参考图失败或已锁定，请先处理基础图")
			}
			return CreateTaskRequest{}, true, nil
		}
		baseImage = base
		operation = "image_to_image"
	}
	prompt := buildDramaCastImagePrompt(r.settings, r.meta, *cast)
	// 资产参考图统一横版 16:9，与作品画幅无关：场景要容纳完整空间，道具要留足展示余量。
	// 角色按参考图方案的画幅（内置方案均为 16:9，自定义方案可改）。画幅通过尺寸参数约束，
	// 不只靠提示词；模型给不出接近的尺寸时直接失败并说明原因，不退回模型默认的方图。
	ratio := r.castImageRatio(cast.Kind)
	request := r.imageRequest(cast.Kind)
	if request.Issue != "" {
		return CreateTaskRequest{}, false, errors.New(request.Issue)
	}
	metadata := r.metadata(job)
	metadata["assetMode"], metadata["assetRatio"] = assets.Mode, ratio
	if assets.SourceSkillID != "" {
		metadata["assetSourceSkillId"], metadata["assetSourcePath"] = assets.SourceSkillID, assets.SourcePath
	}
	config := map[string]any{"count": "1"}
	request.apply(config)
	input := map[string]any{"config": config, "metadata": metadata}
	if baseImage != nil {
		ref, refErr := r.s.dramaResourceReference(baseImage.ImageResourceID, "参考图1", "reference_image")
		if refErr != nil {
			return CreateTaskRequest{}, false, refErr
		}
		input["referenceImages"] = []any{ref}
	}
	req, err := dramaTaskRequest(r.project.ID, r.settings.Models.imageFor(cast.Kind), "image", operation, prompt, input)
	return req, false, err
}

func dramaScriptTiming(settings DramaSettings, shots []production.ScriptShot, sourceFormat string, imported bool, profile dramaVideoProfile) ([]int64, []production.Segment, error) {
	format := production.NormalizeSourceFormat(sourceFormat)
	if !imported && format == production.SourceNovel {
		return settings.Storyboard.PlanEpisodeTiming(shots, settings.EpisodeSeconds, profile.Durations)
	}
	return settings.Storyboard.PlanWrittenTiming(shots, imported || format == production.SourceStoryboard, profile.Durations)
}

func dramaRenderSize(aspect string) (int, int) {
	switch aspect {
	case "16:9":
		return 1920, 1080
	case "1:1":
		return 1080, 1080
	case "3:4":
		return 1080, 1440
	case "4:3":
		return 1440, 1080
	}
	return 1080, 1920
}

func (s *Service) submitDramaTask(userID string, req CreateTaskRequest, job *model.DramaJob) (*model.Task, error) {
	if s.dramaTaskHook != nil {
		return s.dramaTaskHook(userID, req, nil)
	}

	req.prepareOnly = true
	task, err := s.CreateTask(userID, req)
	if err != nil {
		return nil, err
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return nil, err
	}
	if err := s.protectTaskSecrets(input); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	task.InputJSON = string(encoded)
	return s.persistDramaTask(job, task)
}

func (s *Service) persistDramaTask(job *model.DramaJob, task *model.Task) (*model.Task, error) {
	policy, err := s.RuntimePolicy()
	if err != nil {
		return nil, err
	}
	bound := *job
	bound.Status, bound.TaskID = model.DramaJobRunning, task.ID
	if bound.StartedAt == nil {
		// 精简续任务沿用作业原来的开始时间，队列里的耗时不被截断。
		now := time.Now()
		bound.StartedAt = &now
	}
	// 任务与作业绑定在同一事务中提交，提交前不会唤醒 dispatcher。绑定只在作业仍是派发前
	// 读到的状态时生效，期间被取消或重试则整笔回滚。
	s.storageMu.Lock()
	err = s.repo.Transaction(func(repo *repository.Repository) error {
		if job.Kind == model.DramaJobSegmentVideo {
			state, err := loadDramaEpisodeAssets(repo, job.ProjectID, job.EpisodeID)
			if err != nil {
				return err
			}
			if !state.Ready {
				return errDramaVideoWaiting
			}
		}
		if err := createTaskWithStorageQuotaRepository(repo, task, policy); err != nil {
			return err
		}
		return repo.BindDramaJobTask(&bound, job.Status, job.TaskID)
	})
	s.storageMu.Unlock()
	if errors.Is(err, repository.ErrActiveTaskLimit) {
		return nil, BadAuthRequest(fmt.Sprintf("同时排队或运行的任务最多 %d 个，请等待已有任务完成", policy.Task.ActiveTaskLimit))
	}
	if errors.Is(err, repository.ErrLogicalModelUnavailable) {
		return nil, BadAuthRequest("所选模型已停用、归档或配置已更新，请重新选择")
	}
	if err != nil {
		return nil, err
	}
	*job = bound
	s.recordActivity(task.UserID, "task", 1)
	_ = s.log(task.UserID, task.ID, "info", "短剧任务已进入队列并绑定作业", "")
	s.wakeTaskDispatcher()
	return taskForOutput(*task), nil
}
