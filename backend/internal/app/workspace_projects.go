package app

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/canvas"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type WorkspaceProjectSummary struct {
	ID              string              `json:"id"`
	Name            string              `json:"name"`
	Type            string              `json:"type"`
	HomeSite        string              `json:"homeSite"`
	Status          model.ProjectStatus `json:"status"`
	Revision        int64               `json:"revision"`
	UpdatedAt       time.Time           `json:"updatedAt"`
	CoverResourceID string              `json:"coverResourceId,omitempty"`
	MainCanvasID    string              `json:"mainCanvasId,omitempty"`
}

type WorkspaceProjectPage struct {
	Items      []WorkspaceProjectSummary `json:"items"`
	NextCursor string                    `json:"nextCursor,omitempty"`
}

type WorkspaceCanvasSummary struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	Title     string    `json:"title"`
	Role      string    `json:"role"`
	Revision  int64     `json:"revision"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type WorkspaceProjectDetail struct {
	MaterialSync    string                   `json:"materialSync,omitempty"`
	Project         WorkspaceProjectSummary  `json:"project"`
	Canvases        []WorkspaceCanvasSummary `json:"canvases"`
	Content         []model.ProjectUnit      `json:"content"`
	Materials       []ProjectAssetSummary    `json:"materials"`
	CanvasUnitLinks []model.CanvasUnitLink   `json:"canvasUnitLinks"`
}

type CreateWorkspaceProjectRequest struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type CreateWorkspaceProjectCanvasRequest struct {
	Title string `json:"title"`
	Role  string `json:"role"`
}

type workspaceProjectCursor struct {
	ID        string    `json:"id"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func workspaceProjectSummary(project model.Project) WorkspaceProjectSummary {
	return WorkspaceProjectSummary{ID: project.ID, Name: project.Name, Type: project.Type, HomeSite: project.HomeSite,
		Status: project.Status, Revision: project.Revision, UpdatedAt: project.UpdatedAt,
		CoverResourceID: project.CoverResourceID, MainCanvasID: project.MainCanvasID}
}

func workspaceCanvasSummary(document model.CanvasProject, mainCanvasID string) WorkspaceCanvasSummary {
	role := "auxiliary"
	if document.ID == mainCanvasID {
		role = "main"
	}
	return WorkspaceCanvasSummary{ID: document.ID, ProjectID: document.ProjectID, Title: document.Title,
		Role: role, Revision: document.Revision, UpdatedAt: document.UpdatedAt}
}

func (s *Service) WorkspaceProjects(userID, site, projectType, query, cursor string, limit int) (WorkspaceProjectPage, error) {
	page := WorkspaceProjectPage{Items: make([]WorkspaceProjectSummary, 0)}
	site = strings.TrimSpace(site)
	if site == "" {
		site = "all"
	}
	if site != "all" && site != model.ProjectHomeStudio && site != model.ProjectHomeDrama && site != model.ProjectHomeCommerce {
		return page, BadAuthRequest("项目站点无效")
	}
	if projectType != "" && projectType != model.ProjectTypeShortDrama && projectType != model.ProjectTypeCommerce && projectType != model.ProjectTypeGeneral {
		return page, BadAuthRequest("项目类型无效")
	}
	if limit < 1 || limit > 100 || utf8.RuneCountInString(query) > 240 {
		return page, BadAuthRequest("项目查询范围无效")
	}
	var after workspaceProjectCursor
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || len(raw) > 256 || json.Unmarshal(raw, &after) != nil || after.ID == "" || after.UpdatedAt.IsZero() {
			return page, BadAuthRequest("项目分页游标无效")
		}
	}
	projects, err := s.repo.WorkspaceProjects(userID, site, projectType, strings.TrimSpace(query), after.ID, after.UpdatedAt, limit+1)
	if err != nil {
		return page, err
	}
	if len(projects) > limit {
		last := projects[limit-1]
		raw, err := json.Marshal(workspaceProjectCursor{ID: last.ID, UpdatedAt: last.UpdatedAt})
		if err != nil {
			return page, err
		}
		page.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
		projects = projects[:limit]
	}
	for _, project := range projects {
		page.Items = append(page.Items, workspaceProjectSummary(project))
	}
	return page, nil
}

func (s *Service) CreateWorkspaceProject(userID string, req CreateWorkspaceProjectRequest) (WorkspaceProjectSummary, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > 240 || req.Type != model.ProjectTypeGeneral {
		return WorkspaceProjectSummary{}, BadAuthRequest("请输入项目名称并选择通用项目")
	}
	now := time.Now().UTC()
	project := model.Project{ID: newID(), UserID: userID, Name: name, Type: model.ProjectTypeGeneral,
		HomeSite: model.ProjectHomeStudio, Status: model.ProjectStatusActive, Revision: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.CreateProject(&project); err != nil {
		if errors.Is(err, repository.ErrProjectNameConflict) {
			conflict := NewAppError(http.StatusConflict, "项目名称已存在")
			conflict.Reason = ReasonProjectNameConflict
			return WorkspaceProjectSummary{}, conflict
		}
		return WorkspaceProjectSummary{}, err
	}
	return workspaceProjectSummary(project), nil
}

// WorkspaceProjectDetail is a read model only: it neither reconciles tasks nor
// creates canvases/material bindings. Domain editors retain their own commands.
func (s *Service) WorkspaceProjectDetail(userID, projectID string) (WorkspaceProjectDetail, error) {
	detail := WorkspaceProjectDetail{Canvases: []WorkspaceCanvasSummary{}, Content: []model.ProjectUnit{}, Materials: []ProjectAssetSummary{}, CanvasUnitLinks: []model.CanvasUnitLink{}}
	project, err := s.repo.ProjectForUser(userID, projectID)
	if err != nil {
		return detail, err
	}
	detail.Project = workspaceProjectSummary(*project)
	detail.MaterialSync, err = s.repo.MaterialProjectState(userID, project.HomeSite, projectID)
	if err != nil {
		return detail, err
	}
	canvases, err := s.repo.ProjectCanvasSummaries(userID, projectID)
	if err != nil {
		return detail, err
	}
	for _, document := range canvases {
		detail.Canvases = append(detail.Canvases, workspaceCanvasSummary(document, project.MainCanvasID))
	}
	units, err := s.repo.ProjectUnitSummaries(projectID)
	if err != nil {
		return detail, err
	}
	detail.Content = append(detail.Content, units...)
	links, err := s.repo.ProjectCanvasUnitLinks(projectID)
	if err != nil {
		return detail, err
	}
	detail.CanvasUnitLinks = append(detail.CanvasUnitLinks, links...)
	detail.Materials, err = s.ProjectAssets(userID, projectID)
	return detail, err
}

func (s *Service) CreateWorkspaceProjectCanvas(userID, projectID string, req CreateWorkspaceProjectCanvasRequest) (WorkspaceCanvasSummary, error) {
	if req.Role != "main" && req.Role != "auxiliary" {
		return WorkspaceCanvasSummary{}, BadAuthRequest("画布用途无效")
	}
	title := strings.TrimSpace(req.Title)
	if utf8.RuneCountInString(title) > 240 {
		return WorkspaceCanvasSummary{}, BadAuthRequest("画布名称过长")
	}
	quota, err := (canvasHost{svc: s}).CanvasQuotaCheck(userID)
	if err != nil {
		return WorkspaceCanvasSummary{}, err
	}
	var result WorkspaceCanvasSummary
	err = (canvasHost{svc: s}).WithStorageLock(func() error {
		return s.repo.Transaction(func(repo *repository.Repository) error {
			project, err := repo.LockProjectForUser(userID, projectID)
			if err != nil {
				return err
			}
			if project.Status == model.ProjectStatusArchived {
				return BadAuthRequest("归档项目不能创建画布")
			}
			if req.Role == "main" && project.MainCanvasID != "" {
				document, err := repo.CanvasProjectForUser(userID, project.MainCanvasID)
				if err != nil {
					return err
				}
				if document.ProjectID != projectID {
					return NewAppError(http.StatusConflict, "项目主画布归属不一致")
				}
				result = workspaceCanvasSummary(*document, project.MainCanvasID)
				return nil
			}
			if title == "" {
				name := []rune(project.Name)
				name = name[:min(len(name), 230)]
				title = string(name) + " · 辅助画布"
				if req.Role == "main" {
					title = string(name) + " · 主画布"
				}
			}
			now := time.Now().UTC()
			document := model.CanvasProject{ID: newID(), UserID: userID, ProjectID: projectID, Title: title, CreatedAt: now, UpdatedAt: now}
			raw, err := json.Marshal(map[string]any{"id": document.ID, "projectId": projectID, "title": title,
				"nodes": []any{}, "connections": []any{}, "viewport": map[string]any{"x": 0, "y": 0, "k": 1}, "createdAt": now, "updatedAt": now})
			if err != nil {
				return err
			}
			document.PayloadJSON = string(raw)
			if err := quota(repo, true, int64(len(raw))); err != nil {
				return err
			}
			if err := canvas.SaveDocumentWithHistory(repo, nil, &document, "automatic"); err != nil {
				return err
			}
			if req.Role == "main" {
				project.MainCanvasID = document.ID
				if err := repo.SetProjectMainCanvas(userID, projectID, document.ID); err != nil {
					return err
				}
			} else if err := repo.BumpProjectRevision(projectID); err != nil {
				return err
			}
			result = workspaceCanvasSummary(document, project.MainCanvasID)
			return nil
		})
	})
	return result, err
}
