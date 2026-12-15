package app

import (
	"errors"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// The local task keeps its original locator. Only this server-side envelope
// carries the separately authenticated catalog key, never model-native input.
func (s *Service) freezeMediaOrigin(repo *repository.Repository, task *model.Task, budgetProject string, cmd *platformclient.MediaCommand) (string, error) {
	cmd.ProjectID = ""
	if task.UserID == "" || cmd.WorkspaceID != "" || task.PlatformWorkspaceID != "" {
		return "", Forbidden("素材空间与任务不匹配")
	}
	if task.ProjectID != "" {
		p, c, err := repo.LockMaterialOrigin(task.UserID, task.ProjectID)
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, repository.ErrTaskStateConflict) {
			return "", Forbidden("无法确认素材所属作品")
		}
		if err != nil {
			return "", err
		}
		if c.PlatformWorkspaceID != "" || p.PlatformWorkspaceID != "" || p.Status == model.ProjectStatusArchived {
			return "", Forbidden("作品或画布当前不可用")
		}
		if p.ID != "" {
			if task.PlatformProduct != p.HomeSite || !materialProjectSite(*p) {
				return "", Forbidden("作品所属应用与任务不匹配")
			}
			cmd.ProjectID = p.ID
		} else {
			if task.PlatformProduct != model.ProjectHomeStudio {
				return "", Forbidden("自由画布归属 Studio")
			}
			cmd.ProjectID = c.ID
		}
	}
	if budgetProject != "" && (budgetProject != cmd.ProjectID || cmd.ProductTaskID != budgetProject || task.PlatformProduct != model.ProjectHomeDrama) {
		return "", Forbidden("预算与作品不匹配")
	}
	if cmd.ProjectID != "" && !studioMaterialID.MatchString(cmd.ProjectID) {
		return "", BadAuthRequest("素材项目标识无效")
	}
	return s.encryptStudioValue(*cmd)
}

func materialProjectSite(p model.Project) bool {
	switch p.Type {
	case model.ProjectTypeShortDrama:
		return p.HomeSite == model.ProjectHomeDrama
	case model.ProjectTypeGeneral:
		return p.HomeSite == model.ProjectHomeStudio
	case model.ProjectTypeCommerce:
		return p.HomeSite == model.ProjectHomeCommerce
	}
	return false
}
