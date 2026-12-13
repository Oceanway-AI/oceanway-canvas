package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

// 逐集追加、插入与删除集、原文与镜头编辑、上传锁定参考图。修改只把受影响的下游标记过期，不会自动花钱重做媒体。

// AddDramaEpisode 新增一集：这段原文直接成为新的一集，调度循环为它写剧本，已有各集的内容不受影响。
// 不指定锚点时追加到末尾；指定时插到那一集之前或之后，后续集号顺延。
func (s *Service) AddDramaEpisode(userID, projectID string, req AddDramaEpisodeRequest) (DramaEpisodeDetail, error) {
	return s.addDramaEpisodeWithCommit(userID, projectID, req, nil)
}

func (s *Service) addDramaEpisodeWithCommit(userID, projectID string, req AddDramaEpisodeRequest, commit dramaStructureCommit) (DramaEpisodeDetail, error) {
	project, productionRow, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return DramaEpisodeDetail{}, err
	}
	text := strings.TrimSpace(strings.ReplaceAll(req.Text, "\r\n", "\n"))
	runes := utf8.RuneCountInString(text)
	if runes == 0 {
		return DramaEpisodeDetail{}, BadAuthRequest("本集原文不能为空")
	}
	if runes > production.ScriptSourceChapterRunes {
		return DramaEpisodeDetail{}, BadAuthRequest(fmt.Sprintf("本集原文 %d 字，单集不超过 %d 字，请拆成多集分别添加", runes, production.ScriptSourceChapterRunes))
	}
	title := strings.TrimSpace(req.Title)
	if utf8.RuneCountInString(title) > 60 {
		return DramaEpisodeDetail{}, BadAuthRequest("集标题不能超过 60 字")
	}
	var placement *repository.DramaEpisodePlacement
	if anchorID := strings.TrimSpace(req.AnchorEpisodeID); anchorID != "" {
		if req.Position != "before" && req.Position != "after" {
			return DramaEpisodeDetail{}, BadAuthRequest("请选择插入到这一集之前还是之后")
		}
		placement = &repository.DramaEpisodePlacement{AnchorEpisodeID: anchorID, Before: req.Position == "before"}
	}
	// 标题留空时由事务按最终集号取默认标题。
	now := time.Now()
	chapter := model.ProjectUnit{ID: newID(), ProjectID: project.ID, Kind: model.ProjectUnitKindChapter, Title: title, SourceText: text, WordCount: runes, Status: model.ProjectUnitStatusReady, CreatedAt: now, UpdatedAt: now}
	episode := newDramaChapterEpisode(project.ID, 0, chapter, production.NormalizeSourceFormat(req.SourceFormat), now)
	checks := []repository.DramaRevisionCheck{{Kind: "production", ID: projectID, Expected: req.ExpectedProductionRevision}}
	if placement != nil {
		checks = append(checks, repository.DramaRevisionCheck{Kind: "episode", ID: placement.AnchorEpisodeID, Expected: req.AnchorEpisodeRevision})
	}
	if !productionRow.PlanDone {
		return DramaEpisodeDetail{}, BadAuthRequest("前面的章节还在分集规划，完成后再加入新的一集")
	}
	if err := s.addDramaEpisodeSource(project.ID, &chapter, &episode, placement, commit, checks...); err != nil {
		switch {
		case errors.Is(err, repository.ErrDramaPlanPending):
			if placement != nil {
				return DramaEpisodeDetail{}, BadAuthRequest("前面的章节还在分集规划，完成后再插入新的一集")
			}
			return DramaEpisodeDetail{}, BadAuthRequest("前面的章节还在分集规划，完成后再追加新的一集")
		case errors.Is(err, gorm.ErrRecordNotFound):
			return DramaEpisodeDetail{}, NewAppError(http.StatusNotFound, "要插入位置旁的那一集不存在或已删除，请刷新后重试")
		}
		return DramaEpisodeDetail{}, dramaEditRevisionError(projectID, err)
	}
	// 已完成的作品重新交给调度循环写新集剧本；暂停中的保持暂停，由用户点继续。
	if commit == nil {
		if err := s.reopenDrama(productionRow); err != nil {
			return DramaEpisodeDetail{}, err
		}
	}
	return s.DramaEpisodeDetail(userID, projectID, episode.ID)
}

// addDramaEpisodeSource 写入新集；插入会给后续集改号，期间持有调度租约，不让一轮调度拿着旧集号派发作业或写标签。
func (s *Service) addDramaEpisodeSource(projectID string, chapter *model.ProjectUnit, episode *model.DramaEpisode, placement *repository.DramaEpisodePlacement, commit dramaStructureCommit, checks ...repository.DramaRevisionCheck) error {
	if placement != nil {
		release, err := s.lockDramaSchedule(projectID)
		if err != nil {
			return err
		}
		defer release()
	}
	result := DramaStructureResult{ObjectType: "episode", ObjectID: episode.ID, EpisodeID: episode.ID, EpisodeIDs: []string{episode.ID}, ChapterIDs: []string{chapter.ID}}
	return s.commitDramaStructure(projectID, result, checks, func(repo *repository.Repository) error {
		return repo.AddDramaEpisodeSource(projectID, chapter, episode, placement, checks...)
	}, commit)
}

// DeleteDramaEpisode 删除一集：剧本、分镜、剧情段、段视频与成片的版本和调度作业一并删除，后续集号前移一位；
// 只属于这一集的原文退回原著目录的预留章节，之后可以重新加入制作。
// 这一集生成过视频时 confirm 必须是“第 N 集”（不计空白），否则返回 409 drama_episode_confirm_required。
func (s *Service) DeleteDramaEpisode(userID, projectID, episodeID, confirm string, requests ...DramaDeleteEditRequest) error {
	var req DramaDeleteEditRequest
	if len(requests) > 0 {
		req = requests[0]
	}
	return s.deleteDramaEpisodeWithCommit(userID, projectID, episodeID, confirm, req, nil)
}

func (s *Service) deleteDramaEpisodeWithCommit(userID, projectID, episodeID, confirm string, req DramaDeleteEditRequest, commit dramaStructureCommit) error {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return err
	}
	release, err := s.lockDramaSchedule(project.ID)
	if err != nil {
		return err
	}
	err = s.deleteDramaEpisode(project.ID, strings.TrimSpace(episodeID), confirm, req, commit)
	release()
	if err != nil {
		return err
	}
	// 删掉的可能是最后一集未完成的，交给调度循环重新判断作品是否全部完成。
	s.wakeDramaScheduler()
	return nil
}

func (s *Service) deleteDramaEpisode(projectID, episodeID, confirm string, req DramaDeleteEditRequest, commit dramaStructureCommit) error {
	episode, err := s.repo.DramaEpisode(projectID, episodeID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return NewAppError(http.StatusNotFound, "这一集不存在或已删除，请刷新后重试")
	}
	if err != nil {
		return err
	}
	want := model.DramaEpisodeDefaultTitle(episode.Number)
	confirmed := false
	if confirm = strings.TrimSpace(confirm); confirm != "" {
		// 集号可能刚因插入或删除变动：确认文字必须对上当前集号，对不上要求重新确认，不按旧集号删除。
		if strings.Join(strings.Fields(confirm), "") != strings.Join(strings.Fields(want), "") {
			return dramaEpisodeConfirmError(want, fmt.Sprintf("确认文字不一致，请输入“%s”", want))
		}
		confirmed = true
	}
	episodes, err := s.repo.DramaEpisodes(projectID)
	if err != nil {
		return err
	}
	shared := map[string]bool{}
	for _, other := range episodes {
		if other.ID == episode.ID {
			continue
		}
		for _, id := range decodeStringList(other.ChapterIDsJSON) {
			shared[id] = true
		}
	}
	release := []string{}
	for _, id := range decodeStringList(episode.ChapterIDsJSON) {
		if !shared[id] {
			release = append(release, id)
		}
	}
	checks := []repository.DramaRevisionCheck{
		{Kind: "production", ID: projectID, Expected: req.ExpectedProductionRevision},
		{Kind: "episode", ID: episode.ID, Expected: req.ExpectedRevision},
	}
	productionRow, err := s.repo.DramaProduction(projectID)
	if err == nil && !productionRow.PlanDone {
		err = repository.ErrDramaPlanPending
	}
	if err == nil {
		err = s.repo.ValidateDramaEpisodeDeletion(projectID, *episode, confirmed)
	}
	if err == nil {
		result := DramaStructureResult{ObjectType: "episode", ObjectID: episode.ID, Deleted: true, ChapterIDs: release}
		err = s.commitDramaStructure(projectID, result, checks, func(repo *repository.Repository) error {
			return repo.DeleteDramaEpisode(projectID, episode.ID, release, confirmed, checks...)
		}, commit)
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return NewAppError(http.StatusNotFound, "这一集不存在或已删除，请刷新后重试")
	case errors.Is(err, repository.ErrDramaPlanPending):
		return BadAuthRequest("前面的章节还在分集规划，完成后再删除")
	case errors.Is(err, repository.ErrDramaLastEpisode):
		return BadAuthRequest("作品至少保留一集；不再需要这部作品时，可以在作品列表里删除整部作品")
	case errors.Is(err, repository.ErrDramaEpisodeBusy):
		return NewAppError(http.StatusConflict, "本集还有已提交的生成任务在进行，等它们完成后再删除；暂停制作不会中断已提交的任务")
	case errors.Is(err, repository.ErrDramaEpisodeConfirmRequired):
		return dramaEpisodeConfirmError(want, fmt.Sprintf("%s生成过分镜视频，删除后视频与成片无法恢复；请输入“%s”确认删除", want, want))
	}
	return dramaEditRevisionError(projectID, err)
}

func dramaEpisodeConfirmError(confirmText, message string) *AppError {
	err := NewAppError(http.StatusConflict, message)
	err.Reason = ReasonDramaEpisodeConfirmRequired
	err.Details = map[string]any{"confirmText": confirmText}
	return err
}

// dramaScheduleLockWait 是插入、删除集等待调度循环让出作品租约的上限；一轮调度通常在秒级内结束。
const dramaScheduleLockWait = 10 * time.Second

// lockDramaSchedule 取得与调度循环相同的作品租约，结构性修改期间不会有一轮调度基于旧的集列表派发或回写。
func (s *Service) lockDramaSchedule(projectID string) (func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), dramaScheduleLockWait)
	defer cancel()
	release, err := s.coordinator.AcquireWithWait(ctx, "drama:"+projectID, 1, dramaLeaseTTL)
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, NewAppError(http.StatusConflict, "调度正在处理这部作品，请稍后再试")
	}
	if err != nil {
		return nil, err
	}
	return release, nil
}

// DramaChapterOutline 返回原著目录：全部章节（含导入时未选中的预留章节）的标题、字数、是否已加入制作，以及使用它的第一集。
func (s *Service) DramaChapterOutline(userID, projectID string) ([]DramaChapterRef, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	units, err := s.repo.DramaChapterOutline(project.ID)
	if err != nil {
		return nil, err
	}
	episodes, err := s.repo.DramaEpisodes(project.ID)
	if err != nil {
		return nil, err
	}
	episodeByChapter := map[string]int{}
	for _, episode := range episodes {
		for _, id := range decodeStringList(episode.ChapterIDsJSON) {
			if _, exists := episodeByChapter[id]; !exists {
				episodeByChapter[id] = episode.Number
			}
		}
	}
	result := make([]DramaChapterRef, 0, len(units))
	for _, unit := range units {
		result = append(result, DramaChapterRef{ID: unit.ID, Revision: unit.Revision, Title: unit.Title, Position: unit.Position, WordCount: unit.WordCount, Reserved: unit.Status == model.ProjectUnitStatusReserved, EpisodeNumber: episodeByChapter[unit.ID]})
	}
	return result, nil
}

// ProduceDramaChapters 把预留的原著章节加入制作：按章节顺序建成新的集追加在末尾，调度循环随后为它们写剧本；
// 这些章节里新出现的角色、道具与场景在写剧本时即时建档。暂停中的制作保持暂停。
func (s *Service) ProduceDramaChapters(userID, projectID string, req ProduceDramaChaptersRequest) (ProduceDramaChaptersResult, error) {
	return s.produceDramaChaptersWithCommit(userID, projectID, req, nil)
}

func (s *Service) produceDramaChaptersWithCommit(userID, projectID string, req ProduceDramaChaptersRequest, commit dramaStructureCommit) (ProduceDramaChaptersResult, error) {
	project, productionRow, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return ProduceDramaChaptersResult{}, err
	}
	if len(req.ChapterIDs) == 0 || len(req.ChapterIDs) > dramaMaxChapters {
		return ProduceDramaChaptersResult{}, BadAuthRequest("请选择要加入制作的章节")
	}
	if req.ChaptersPerEpisode < 0 || req.ChaptersPerEpisode > dramaMaxChaptersPerEpisode {
		return ProduceDramaChaptersResult{}, BadAuthRequest(fmt.Sprintf("每集章数需为 1 到 %d", dramaMaxChaptersPerEpisode))
	}
	wanted := make(map[string]bool, len(req.ChapterIDs))
	for _, id := range req.ChapterIDs {
		if id = strings.TrimSpace(id); id != "" {
			wanted[id] = true
		}
	}
	units, err := s.repo.DramaChapterOutline(project.ID)
	if err != nil {
		return ProduceDramaChaptersResult{}, err
	}
	chosen := make([]model.ProjectUnit, 0, len(wanted))
	for _, unit := range units {
		if !wanted[unit.ID] {
			continue
		}
		if unit.Status != model.ProjectUnitStatusReserved {
			return ProduceDramaChaptersResult{}, BadAuthRequest(fmt.Sprintf("“%s”已在制作中", unit.Title))
		}
		// 与导入时同一上限：剧本提示词每章最多读取这么多字，超出会丢台词。
		if unit.WordCount > production.ScriptSourceChapterRunes {
			return ProduceDramaChaptersResult{}, BadAuthRequest(fmt.Sprintf("第 %d 章原文 %d 字，单章不超过 %d 字，请先修改原文拆开", unit.Position+1, unit.WordCount, production.ScriptSourceChapterRunes))
		}
		chosen = append(chosen, unit)
	}
	if len(chosen) == 0 || len(chosen) != len(wanted) {
		return ProduceDramaChaptersResult{}, BadAuthRequest("选择的章节不存在，请刷新后重试")
	}
	perEpisode := req.ChaptersPerEpisode
	if perEpisode == 0 {
		perEpisode = max(1, parseDramaSettings(productionRow.SettingsJSON).ChaptersPerEpisode)
	}
	// 集号在事务内按现有最大集号分配。
	episodes, err := groupDramaChapterEpisodes(project.ID, 0, chosen, perEpisode, production.NormalizeSourceFormat(project.SourceType), time.Now())
	if err != nil {
		return ProduceDramaChaptersResult{}, err
	}
	ids := make([]string, 0, len(chosen))
	for _, unit := range chosen {
		ids = append(ids, unit.ID)
	}
	checks := []repository.DramaRevisionCheck{{Kind: "production", ID: projectID, Expected: req.ExpectedProductionRevision}}
	if req.ExpectedChapters != nil {
		versions := map[string]int64{}
		for _, item := range req.ExpectedChapters {
			if _, duplicate := versions[item.ID]; duplicate || !wanted[item.ID] || item.Revision < 0 {
				return ProduceDramaChaptersResult{}, BadAuthRequest("章节版本与所选章节不一致")
			}
			versions[item.ID] = item.Revision
		}
		if len(versions) != len(ids) {
			return ProduceDramaChaptersResult{}, BadAuthRequest("请提供所有已选章节的版本")
		}
		for _, id := range ids {
			revision := versions[id]
			checks = append(checks, repository.DramaRevisionCheck{Kind: "chapter", ID: id, Expected: &revision})
		}
	}
	if !productionRow.PlanDone {
		return ProduceDramaChaptersResult{}, BadAuthRequest("前面的章节还在分集规划，完成后再加入新的章节")
	}
	episodeIDs := make([]string, 0, len(episodes))
	for _, episode := range episodes {
		episodeIDs = append(episodeIDs, episode.ID)
	}
	structure := DramaStructureResult{ObjectType: "production", ObjectID: project.ID, EpisodeIDs: episodeIDs, ChapterIDs: ids}
	if err := s.commitDramaStructure(projectID, structure, checks, func(repo *repository.Repository) error {
		return repo.ProduceDramaChapters(project.ID, ids, episodes, checks...)
	}, commit); err != nil {
		if errors.Is(err, repository.ErrDramaPlanPending) {
			return ProduceDramaChaptersResult{}, BadAuthRequest("前面的章节还在分集规划，完成后再加入新的章节")
		}
		if errors.Is(err, repository.ErrDramaChaptersChanged) {
			return ProduceDramaChaptersResult{}, BadAuthRequest("章节状态已变化，请刷新后重试")
		}
		return ProduceDramaChaptersResult{}, dramaEditRevisionError(projectID, err)
	}
	if commit == nil {
		if err := s.reopenDrama(productionRow); err != nil {
			return ProduceDramaChaptersResult{}, err
		}
	}
	result := ProduceDramaChaptersResult{EpisodeIDs: make([]string, 0, len(episodes))}
	for _, episode := range episodes {
		result.EpisodeIDs = append(result.EpisodeIDs, episode.ID)
	}
	updatedProduction, err := s.repo.DramaProduction(projectID)
	if err != nil {
		return ProduceDramaChaptersResult{}, err
	}
	result.ProductionRevision = updatedProduction.Revision
	return result, nil
}

// UpdateDramaChapter 修改原文；已写好的剧本保持不变，用户确认后点重新改编才会按新原文重写。
func (s *Service) UpdateDramaChapter(userID, projectID, chapterID string, req UpdateDramaChapterRequest) (model.ProjectUnit, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return model.ProjectUnit{}, err
	}
	unit, err := s.repo.ProjectUnit(project.ID, chapterID)
	if err != nil {
		return model.ProjectUnit{}, err
	}
	if unit.Kind != model.ProjectUnitKindChapter {
		return model.ProjectUnit{}, BadAuthRequest("只能修改原文章节")
	}
	if err := checkDramaReadRevision(projectID, "chapter", unit.ID, req.ExpectedRevision, unit.Revision); err != nil {
		return model.ProjectUnit{}, err
	}
	fields, err := prepareDramaChapterFields(*unit, req)
	if err != nil {
		return model.ProjectUnit{}, err
	}
	if len(fields) == 0 {
		return *unit, nil
	}
	if err := s.repo.UpdateDramaChapterSource(project.ID, unit.ID, fields, req.ExpectedRevision); err != nil {
		return model.ProjectUnit{}, dramaEditRevisionError(projectID, err)
	}
	updated, err := s.repo.ProjectUnit(project.ID, unit.ID)
	if err != nil {
		return model.ProjectUnit{}, err
	}
	return *updated, nil
}

func prepareDramaChapterFields(unit model.ProjectUnit, req UpdateDramaChapterRequest) (map[string]any, error) {
	fields := map[string]any{}
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" || utf8.RuneCountInString(title) > 200 {
			return nil, BadAuthRequest("章节标题需为 1 到 200 字")
		}
		if title != unit.Title {
			fields["title"] = title
		}
	}
	if req.Text != nil {
		text := strings.TrimSpace(strings.ReplaceAll(*req.Text, "\r\n", "\n"))
		runes := utf8.RuneCountInString(text)
		if runes == 0 {
			return nil, BadAuthRequest("原文不能为空")
		}
		// 剧本提示词每章最多读取 ScriptSourceChapterRunes 字，超出部分的台词会丢失，所以修改后不能变得更长。
		if limit := max(production.ScriptSourceChapterRunes, unit.WordCount); runes > limit {
			return nil, BadAuthRequest(fmt.Sprintf("原文 %d 字，超过单集上限 %d 字，请拆成多集", runes, limit))
		}
		if text != unit.SourceText {
			fields["source_text"], fields["word_count"] = text, runes
		}
	}
	return fields, nil
}

// UpdateDramaEpisode 修改集标题或素材类型；素材类型在下次重新改编时生效。
func (s *Service) UpdateDramaEpisode(userID, projectID, episodeID string, req UpdateDramaEpisodeRequest) (model.DramaEpisode, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return model.DramaEpisode{}, err
	}
	episode, err := s.repo.DramaEpisode(project.ID, episodeID)
	if err != nil {
		return model.DramaEpisode{}, err
	}
	if err := checkDramaReadRevision(projectID, "episode", episode.ID, req.ExpectedRevision, episode.Revision); err != nil {
		return model.DramaEpisode{}, err
	}
	fields, err := prepareDramaEpisodeFields(*episode, req)
	if err != nil {
		return model.DramaEpisode{}, err
	}
	if len(fields) == 0 {
		return *episode, nil
	}
	if err := s.repo.WithDramaEditRevisions(projectID, []repository.DramaRevisionCheck{{Kind: "episode", ID: episode.ID, Expected: req.ExpectedRevision}}, func(repo *repository.Repository) error { return repo.UpdateDramaEpisodeMeta(episode.ID, fields) }); err != nil {
		return model.DramaEpisode{}, dramaEditRevisionError(projectID, err)
	}
	updated, err := s.repo.DramaEpisode(project.ID, episode.ID)
	if err != nil {
		return model.DramaEpisode{}, err
	}
	return *updated, nil
}

func prepareDramaEpisodeFields(episode model.DramaEpisode, req UpdateDramaEpisodeRequest) (map[string]any, error) {
	fields := map[string]any{}
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" || utf8.RuneCountInString(title) > 60 {
			return nil, BadAuthRequest("集标题需为 1 到 60 字")
		}
		if title != episode.Title {
			fields["title"] = title
		}
	}
	if req.SourceFormat != nil {
		format := strings.TrimSpace(*req.SourceFormat)
		if format != production.SourceNovel && format != production.SourceScript && format != production.SourceStoryboard {
			return nil, BadAuthRequest("素材类型无效")
		}
		if format != episode.SourceFormat {
			fields["source_format"] = format
		}
	}
	return fields, nil
}

// InsertDramaShot 在指定镜头前或后插入一个空镜头，沿用其场景与出场角色，归入同一剧情段。
func (s *Service) InsertDramaShot(userID, projectID, shotID string, req InsertDramaShotRequest) (model.DramaShot, error) {
	return s.insertDramaShotWithCommit(userID, projectID, shotID, req, nil)
}

func (s *Service) insertDramaShotWithCommit(userID, projectID, shotID string, req InsertDramaShotRequest, commit dramaStructureCommit) (model.DramaShot, error) {
	project, productionRow, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return model.DramaShot{}, err
	}
	anchor, err := s.repo.DramaShot(project.ID, shotID)
	if err != nil {
		return model.DramaShot{}, err
	}
	position := anchor.Position
	switch req.Position {
	case "after":
		position++
	case "before":
	default:
		return model.DramaShot{}, BadAuthRequest("请选择插入到镜头之前还是之后")
	}
	shots, err := s.repo.DramaShots(anchor.EpisodeID)
	if err != nil {
		return model.DramaShot{}, err
	}
	if len(shots) >= production.MaxScriptShots {
		return model.DramaShot{}, BadAuthRequest(fmt.Sprintf("单集最多 %d 个镜头", production.MaxScriptShots))
	}
	settings := parseDramaSettings(productionRow.SettingsJSON)
	now := time.Now()
	shot := model.DramaShot{
		ID: newID(), ProjectID: project.ID, EpisodeID: anchor.EpisodeID, Position: position, SegmentIndex: anchor.SegmentIndex, SegmentTitle: anchor.SegmentTitle,
		Scene: anchor.Scene, SceneCastID: anchor.SceneCastID, CastIDsJSON: firstNonEmpty(anchor.CastIDsJSON, "[]"), PropIDsJSON: "[]",
		ShotSize: anchor.ShotSize, Camera: "固定", Transition: production.TransitionCut, DurationMs: settings.Storyboard.ShotMs(0, ""), CreatedAt: now, UpdatedAt: now,
	}
	// An unstarted personal draft has no frozen execution/model contract yet.
	// Keep its structural edits free; started projects retain duration admission.
	freeDraft := commit != nil && s.UsesPlatformIdentity() && s.StudioNativeDraftsEnabled() && productionRow.Status == model.DramaStatusDraft
	if !freeDraft {
		if err := s.checkDramaSegmentDuration(project.ID, productionRow, shot, shot.DurationMs); err != nil {
			return model.DramaShot{}, err
		}
	}
	checks, err := s.dramaShotRevisionChecks(projectID, *anchor, req.ExpectedEpisodeRevision, req.ExpectedSegmentRevision, req.ExpectedSegmentID)
	if err != nil {
		return model.DramaShot{}, err
	}
	result := dramaShotStructureResult(shot, checks, false)
	if err := s.commitDramaStructure(projectID, result, checks, func(repo *repository.Repository) error {
		if freeDraft {
			status, err := repo.DramaProductionStatusForUpdate(projectID)
			if err != nil {
				return err
			}
			if status != model.DramaStatusDraft {
				return NewAppError(409, "作品已开工，请刷新后按当前视频合同编辑")
			}
		}
		return repo.InsertDramaShot(shot, checks...)
	}, commit); err != nil {
		return model.DramaShot{}, dramaEditRevisionError(projectID, err)
	}
	if commit != nil {
		return shot, nil
	}
	return shot, s.reopenDrama(productionRow)
}

// DeleteDramaShot 删除一个镜头。剧情段的唯一镜头不能删，否则会改变分段与段间衔接。
func (s *Service) DeleteDramaShot(userID, projectID, shotID string, requests ...DramaDeleteEditRequest) error {
	var req DramaDeleteEditRequest
	if len(requests) > 0 {
		req = requests[0]
	}
	return s.deleteDramaShotWithCommit(userID, projectID, shotID, req, nil)
}

func (s *Service) deleteDramaShotWithCommit(userID, projectID, shotID string, req DramaDeleteEditRequest, commit dramaStructureCommit) error {
	project, productionRow, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return err
	}
	shot, err := s.repo.DramaShot(project.ID, shotID)
	if err != nil {
		return err
	}
	shots, err := s.repo.DramaShots(shot.EpisodeID)
	if err != nil {
		return err
	}
	inSegment := 0
	for _, item := range shots {
		if item.SegmentIndex == shot.SegmentIndex {
			inSegment++
		}
	}
	if inSegment <= 1 {
		return BadAuthRequest("这是本剧情段唯一的镜头，删除会改变分段；可以改写它的内容，或重新改编本集")
	}
	checks, err := s.dramaShotRevisionChecks(projectID, *shot, req.ExpectedEpisodeRevision, req.ExpectedSegmentRevision, req.ExpectedSegmentID)
	if err != nil {
		return err
	}
	result := dramaShotStructureResult(*shot, checks, true)
	if err := s.commitDramaStructure(projectID, result, checks, func(repo *repository.Repository) error {
		return repo.DeleteDramaShot(*shot, checks...)
	}, commit); err != nil {
		return dramaEditRevisionError(projectID, err)
	}
	if commit != nil {
		return nil
	}
	return s.reopenDrama(productionRow)
}

// SetDramaCastImage 用用户上传的图片作为参考图并锁定：之后不会被自动或批量重做覆盖，
// 生成剧情段视频时这张图随请求发送，并在提示词里标明形象以它为准。
func (s *Service) SetDramaCastImage(userID, projectID, castID string, req SetDramaCastImageRequest) (map[string]any, error) {
	return s.setDramaCastImageWithCommit(userID, projectID, castID, req, nil)
}

func (s *Service) setDramaCastImageWithCommit(userID, projectID, castID string, req SetDramaCastImageRequest, commit dramaCastEditCommit) (map[string]any, error) {
	project, productionRow, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	cast, err := s.repo.DramaCast(project.ID, castID)
	if err != nil {
		return nil, err
	}
	if err := checkDramaReadRevision(projectID, "cast", cast.ID, req.ExpectedRevision, cast.Revision); err != nil {
		return nil, err
	}
	resourceID := strings.TrimSpace(req.ResourceID)
	if resourceID == "" {
		return nil, BadAuthRequest("请先上传图片")
	}
	resource, err := s.repo.ResourceForUser(userID, resourceID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, BadAuthRequest("图片不存在或无权使用")
		}
		return nil, err
	}
	if resource.Status != model.ResourceStatusReady || !strings.HasPrefix(resource.MimeType, "image/") {
		return nil, BadAuthRequest("请上传已完成的图片文件")
	}
	source := strings.TrimSpace(req.Source)
	if source != "" && source != "upload" && source != "canvas" {
		return nil, BadAuthRequest("参考图来源无效")
	}
	unchanged := cast.ImageResourceID == resource.ID && cast.ImageStatus == model.DramaMediaReady && cast.Locked
	if unchanged && commit == nil {
		// 重复采用同一张图（双击、Agent 重放）不再新增版本，也不再让剧情段过期。
		return map[string]any{"cast": cast, "affectedSegments": 0, "unchanged": true}, nil
	}
	take := &model.DramaTake{ID: newID(), ProjectID: project.ID, OwnerID: cast.ID, Kind: "cast", ResourceID: resource.ID, Prompt: dramaTakeUploadPrompt, CreatedAt: time.Now()}
	if source == "canvas" {
		take.Prompt = dramaTakeCanvasPrompt
		if task := s.dramaCanvasSourceTask(userID, req.TaskID, resource.ID); task != nil {
			take.TaskID, take.Prompt = task.ID, truncateRunes(firstNonEmpty(strings.TrimSpace(task.Prompt), dramaTakeCanvasPrompt), 2000)
		}
	}
	affected := 0
	if err := s.commitDramaCastEdit(projectID, *cast, []repository.DramaRevisionCheck{{Kind: "cast", ID: cast.ID, Expected: req.ExpectedRevision}}, !unchanged, func(repo *repository.Repository) error {
		if unchanged {
			return nil
		}
		if err := repo.CancelQueuedDramaJobs(project.ID, func(db *gorm.DB) *gorm.DB {
			return db.Where("cast_id = ? AND kind = ?", cast.ID, model.DramaJobCastImage)
		}); err != nil {
			return err
		}
		if err := repo.CreateDramaTake(take); err != nil {
			return err
		}
		if err := repo.UpdateDramaCastFields(cast.ID, map[string]any{"image_resource_id": resource.ID, "image_status": model.DramaMediaReady, "image_version": gorm.Expr("image_version + 1"), "locked": true}); err != nil {
			return err
		}
		if req.RestyleSegments {
			affected, err = restyleDramaCastSegments(repo, project.ID, cast.ID)
		}
		return err
	}, commit); err != nil {
		return nil, dramaEditRevisionError(projectID, err)
	}
	if commit == nil {
		if err := s.reopenDrama(productionRow); err != nil {
			return nil, err
		}
	}
	updated, err := s.repo.DramaCast(project.ID, cast.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"cast": updated, "affectedSegments": affected, "unchanged": unchanged}, nil
}

// dramaDialogueCheck 核对小说入选台词的出处，或剧本和分镜的全文台词。忠实转录共用章节时无法归集。
func (s *Service) dramaDialogueCheck(projectID string, episode *model.DramaEpisode, chapters []model.ProjectUnit, shots []model.DramaShot, casts []model.DramaCast) (*DramaDialogueCheck, error) {
	if len(shots) == 0 || len(chapters) == 0 {
		return nil, nil
	}
	dialogues := make([]production.DialogueLine, 0, len(shots))
	for _, shot := range shots {
		dialogues = append(dialogues, production.DialogueLine{Speaker: shot.Speaker, Text: shot.Dialogue})
	}
	characters := dramaKindIndex(casts, "character")
	check := &DramaDialogueCheck{Mode: "transcription"}
	if production.NormalizeSourceFormat(episode.SourceFormat) == production.SourceNovel {
		texts := make([]string, len(chapters))
		for index, chapter := range chapters {
			texts[index] = chapter.SourceText
		}
		if episode.NovelDialogueMode == production.NovelDialogueAdapted {
			check.Mode = production.NovelDialogueAdapted
			adapted := make([]production.ScriptShot, len(shots))
			for index, shot := range shots {
				adapted[index] = production.ScriptShot{Speaker: shot.Speaker, Dialogue: shot.Dialogue, SourceQuote: shot.SourceQuote}
			}
			check.SourceLines, check.Missing = production.CheckAdaptedDialogueSources(texts, adapted)
		} else {
			check.Mode = production.NovelDialogueVerbatim
			check.SourceLines, check.Missing = production.CheckNovelDialogue(texts, dialogues, characters)
		}
	} else {
		episodes, err := s.repo.DramaEpisodes(projectID)
		if err != nil {
			return nil, err
		}
		mine := map[string]bool{}
		for _, id := range decodeStringList(episode.ChapterIDsJSON) {
			mine[id] = true
		}
		for _, other := range episodes {
			if other.ID == episode.ID {
				continue
			}
			for _, id := range decodeStringList(other.ChapterIDsJSON) {
				if mine[id] {
					return nil, nil
				}
			}
		}
		var lines []production.DialogueLine
		for _, chapter := range chapters {
			source, err := production.SourceDialogueLines(chapter.SourceText, episode.SourceFormat)
			if err != nil {
				return &DramaDialogueCheck{Issue: chapter.Title + "：" + err.Error(), Missing: []string{}}, nil
			}
			lines = append(lines, source...)
		}
		check.SourceLines, check.Missing = len(lines), production.MissingDialogue(lines, dialogues, characters)
	}
	check.MissingCount = len(check.Missing)
	if len(check.Missing) > 30 {
		check.Missing = check.Missing[:30]
	}
	return check, nil
}
