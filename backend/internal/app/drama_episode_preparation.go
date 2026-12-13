package app

import (
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
)

// 资产需求先从本集原文获得，不能依赖尚未生成的正式分镜。
func (r *dramaRun) prepareEpisodeAssets(episode *model.DramaEpisode) error {
	if episode.Error != "" {
		return nil
	}
	if episode.AssetCastIDsJSON == "" {
		r.enqueue(model.DramaJobCastExtract, episode.ID, "", "", episodePriority(dramaRankScript, episode.Number), fmt.Sprintf("第 %d 集 资产清单", episode.Number), dramaCastExtractPayload{Preparation: true, PrepareImages: r.settings.automatesEpisode(episode.ID), EpisodeRevision: episode.Revision})
		return nil
	}
	if !r.settings.automatesEpisode(episode.ID) {
		return nil
	}
	plan, err := prepareDramaReleasedScope(r.s.repo, r.production, []string{episode.ID}, dramaReleaseOptions{AssetsOnly: true, Paused: true})
	if err != nil {
		return err
	}
	if _, _, err := applyDramaReleasedScope(r.s.repo, r.production, plan); err != nil {
		return err
	}
	ready, err := loadDramaEpisodeAssets(r.s.repo, r.project.ID, episode.ID)
	if err != nil {
		return err
	}
	if ready.Ready {
		episode.Stage = model.DramaEpisodeScript
	}
	return nil
}

func (settings DramaSettings) automatesEpisode(id string) bool {
	return settings.MediaMode == DramaMediaAuto && containsString(settings.AutoEpisodeIDs, id)
}

func (r *dramaRun) episodeAssetBrief(episode *model.DramaEpisode) (string, error) {
	casts, err := r.s.repo.DramaCasts(r.project.ID)
	if err != nil {
		return "", err
	}
	ids := decodeStringList(episode.AssetCastIDsJSON)
	var result strings.Builder
	result.WriteString("\n【本集已准备的当前资产】\n以这些资产的现有外观和造型编排本集，使用标准名称。资源ID用于标识当前版本，不代表你已看过图片像素。\n")
	for _, cast := range casts {
		if !containsString(ids, cast.ID) {
			continue
		}
		if cast.ImageStatus != model.DramaMediaReady {
			continue
		}
		fmt.Fprintf(&result, "%s：%s %s；说明：%s；外观：%s；当前资源：%s\n", cast.Kind, cast.Name, cast.LookName, cast.Description, cast.Appearance, cast.ImageResourceID)
	}
	return result.String(), nil
}

func (r *dramaRun) submitEpisodeAssets(job *model.DramaJob, episode *model.DramaEpisode, payload dramaCastExtractPayload, reading *dramaSkillReading) (*model.Task, bool, error) {
	if episode.Stage != model.DramaEpisodeAssets || episode.AssetCastIDsJSON != "" || episode.Revision != payload.EpisodeRevision {
		return nil, true, nil
	}
	chapters, err := r.loadEpisodeSources(episode)
	if err != nil {
		return nil, false, err
	}
	method, err := r.writingMethod(r.settings.Models.textFor(DramaStepBible), r.settings.BibleSkill, DramaStepBible, "本集资产提取", nil, reading)
	if err != nil {
		return nil, false, err
	}
	method.focus = fmt.Sprintf("第 %d 集《%s》的角色、造型、场景及关键道具；尚未生成分镜。", episode.Number, episode.Title)
	prompt := production.BiblePrompt(r.project.Name, r.settings.Settings, chapters, dramaEpisodeSourceRunes, method.promptSkill())
	prompt += "\n【本集资产清单】\n只输出本集原文实际需要的角色、场景和关键道具，不输出分镜。已有资产使用其标准名称，不重复创建别名；不存在的类别返回空数组。\n"
	prompt += "【已有角色】\n" + r.castSummary("character", 100, nil) + "\n【已有场景】\n" + r.castSummary("scene", 100, nil) + "\n【已有道具】\n" + r.castSummary("prop", 100, nil)
	if direction := r.settings.worldDirection(r.meta); direction != "" {
		prompt = "【作品世界设定】\n" + direction + "\n" + prompt
	}
	task, err := r.createWritingTask(job, method, prompt, "你是影视美术指导。请从本集原文提取本集资产清单，仅输出约定的JSON，不生成镜头或视频提示词。")
	return task, false, err
}

func (r *dramaRun) applyEpisodeAssets(job *model.DramaJob, payload dramaCastExtractPayload, bible production.Bible) error {
	err := r.s.repo.WithDramaEpisodeRevision(job.ProjectID, job.EpisodeID, payload.EpisodeRevision, func(repo *repository.Repository) error {
		episode, err := repo.DramaEpisode(job.ProjectID, job.EpisodeID)
		if err != nil || episode.AssetCastIDsJSON != "" || episode.Stage != model.DramaEpisodeAssets {
			return err
		}
		writer := &dramaRun{s: &Service{repo: repo}, project: r.project}
		if err := writer.mergeDramaAssetBible(bible); err != nil {
			return err
		}
		casts, err := repo.DramaCasts(job.ProjectID)
		if err != nil {
			return err
		}
		baseIDs := []string{}
		for _, cast := range casts {
			if cast.ParentID == "" {
				baseIDs = append(baseIDs, cast.ID)
			}
		}
		if err := writer.applyLateAssetBible(dramaCastExtractPayload{CastIDs: baseIDs}, bible); err != nil {
			return err
		}
		casts, err = repo.DramaCasts(job.ProjectID)
		if err != nil {
			return err
		}
		numbers, err := writer.dramaEpisodeChapterNumbers(episode)
		if err != nil {
			return err
		}
		byName := map[string][]model.DramaCast{}
		for _, cast := range casts {
			if cast.ParentID == "" {
				key := cast.Kind + "|" + production.NormalizeName(cast.Name)
				byName[key] = append(byName[key], cast)
			}
		}
		ids := []string{}
		add := func(kind, name string) error {
			matches := byName[kind+"|"+production.NormalizeName(name)]
			if len(matches) != 1 {
				return BadAuthRequest("本集资产名称无法唯一定位：" + name)
			}
			cast := matches[0]
			id := cast.ID
			if kind == "character" {
				if look := dramaResolveShotLook(cast, dramaLooksForCharacter(casts, cast.ID), "", numbers); look != "" {
					id = look
				}
			}
			if !containsString(ids, id) {
				ids = append(ids, id)
			}
			return nil
		}
		for _, item := range bible.Characters {
			if err := add("character", item.Name); err != nil {
				return err
			}
		}
		for _, item := range bible.Scenes {
			if err := add("scene", item.Name); err != nil {
				return err
			}
		}
		for _, item := range bible.Props {
			if err := add("prop", item.Name); err != nil {
				return err
			}
		}
		_, err = repo.UpdateDramaEpisodeIfRevision(episode.ID, episode.Revision, map[string]any{"asset_cast_ids_json": encodeStringList(ids), "error": ""})
		if err != nil || !payload.PrepareImages {
			return err
		}
		// 已受理的“准备资产”包含提取清单后的出图，不因切回分步丢失子任务。
		plan, err := prepareDramaReleasedScope(repo, r.production, []string{episode.ID}, dramaReleaseOptions{AssetsOnly: true, Paused: true})
		if err != nil {
			return err
		}
		_, _, err = applyDramaReleasedScope(repo, r.production, plan)
		return err
	})
	if errors.Is(err, repository.ErrDramaEpisodeRevisionConflict) {
		return nil // 用户编辑后的集不能被旧提取结果覆盖。
	}
	return err
}

func dramaEpisodeAssetPlanMissing(episode *model.DramaEpisode, shots []model.DramaShot) bool {
	return episode != nil && len(shots) == 0 && strings.TrimSpace(episode.AssetCastIDsJSON) == "" && (episode.Stage == model.DramaEpisodeAssets || episode.Stage == model.DramaEpisodeQueued)
}
