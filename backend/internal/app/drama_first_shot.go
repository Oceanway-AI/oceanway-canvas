package app

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaFirstShotCommandRequest struct {
	CommandID                  string `json:"commandId"`
	ExpectedProductionRevision *int64 `json:"expectedProductionRevision"`
	ExpectedEpisodeRevision    *int64 `json:"expectedEpisodeRevision"`
	Scene                      string `json:"scene"`
	Action                     string `json:"action"`
	Dialogue                   string `json:"dialogue"`
	ImagePrompt                string `json:"imagePrompt"`
}

func (s *Service) CreateStudioDramaFirstShotCommand(ctx context.Context, session platformclient.SessionContext, owner, project, episode string, in DramaFirstShotCommandRequest) (DramaStructureCommandAccepted, error) {
	if !s.UsesPlatformIdentity() || !s.StudioNativeDraftsEnabled() {
		return DramaStructureCommandAccepted{}, NewAppError(503, "手工草稿编辑暂不可用")
	}
	return s.runDramaStructureCommand(ctx, session, owner, project, episode, in.CommandID, "shot.first", in, func() error {
		if err := dramaRequireEditVersion(in.ExpectedProductionRevision); err != nil {
			return err
		}
		if err := dramaRequireEditVersion(in.ExpectedEpisodeRevision); err != nil {
			return err
		}
		if strings.TrimSpace(in.Scene) == "" || strings.TrimSpace(in.Action) == "" || utf8.RuneCountInString(in.Scene) > 240 || utf8.RuneCountInString(in.Action) > 4000 || utf8.RuneCountInString(in.Dialogue) > 4000 || utf8.RuneCountInString(in.ImagePrompt) > 8000 {
			return BadAuthRequest("请填写场景与动作，并保持镜头文字在长度范围内")
		}
		return nil
	}, func(commit dramaStructureCommit) error {
		now := time.Now()
		shot := model.DramaShot{ID: newID(), ProjectID: project, EpisodeID: episode, Position: 0, SegmentIndex: 0, SegmentTitle: "第 1 段", Scene: strings.TrimSpace(in.Scene), Action: strings.TrimSpace(in.Action), Dialogue: strings.TrimSpace(in.Dialogue), ImagePrompt: strings.TrimSpace(in.ImagePrompt), ShotSize: "中景", Camera: "固定", Transition: "cut", DurationMs: 4000, CastIDsJSON: "[]", PropIDsJSON: "[]", LookCastIDsJSON: "[]", CreatedAt: now, UpdatedAt: now}
		segment := model.DramaSegment{ID: newID(), ProjectID: project, EpisodeID: episode, SegmentIndex: 0, Revision: 1, CreatedAt: now, UpdatedAt: now}
		checks := []repository.DramaRevisionCheck{{Kind: "production", ID: project, Expected: in.ExpectedProductionRevision}, {Kind: "episode", ID: episode, Expected: in.ExpectedEpisodeRevision}}
		result := DramaStructureResult{ObjectType: "shot", ObjectID: shot.ID, EpisodeID: episode, SegmentID: segment.ID}
		return commit(result, checks, func(repo *repository.Repository) error {
			return repo.WithDramaEditRevisions(project, checks, func(tx *repository.Repository) error {
				status, err := tx.DramaProductionStatusForUpdate(project)
				if err != nil {
					return err
				}
				if status != model.DramaStatusDraft {
					return NewAppError(409, "仅未开工的空集可手工创建首镜头")
				}
				shots, err := tx.DramaShots(episode)
				if err != nil {
					return err
				}
				segments, err := tx.DramaSegments(episode)
				if err != nil {
					return err
				}
				if len(shots) != 0 || len(segments) != 0 {
					return NewAppError(409, "本集已有镜头，请使用原分镜编辑")
				}
				return tx.CreateDramaFirstShotRecords(&shot, &segment)
			})
		})
	})
}
