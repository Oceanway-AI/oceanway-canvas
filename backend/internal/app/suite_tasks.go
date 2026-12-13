package app

import (
	"context"
	"errors"
	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"net/http"
	"yingce/backend/internal/model"
)

// Resolve the persistent task first. Request project IDs cannot replace the
// source authority of an existing task or of an Agent conversation's history.
func (s *Service) AuthorizeSuiteTask(ctx context.Context, session platformclient.SessionContext, user *model.User, id string, byCommand bool) (*platformclient.Response, error) {
	var task *model.Task
	var err error
	if byCommand {
		task, err = s.StudioTaskByCommand(user.ID, id, "")
	} else {
		task, err = s.repo.WithContext(ctx).TaskForUser(user.ID, id)
	}
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NotFound("任务不存在")
		}
		return nil, err
	}
	response := &platformclient.Response{Header: http.Header{}}
	if err = s.authorizeSuiteTaskProject(ctx, session, user.ID, task.ProjectID, response); err != nil {
		return response, err
	}
	run := task.AgentRunID
	if run == "" && task.Operation == "cloud_agent" {
		run = task.ID
	}
	if run != "" {
		next, err := s.AuthorizeSuiteAgentHistory(ctx, session, user, "run", run)
		if next != nil {
			next.AppendCookies(response.Header)
		}
		return response, err
	}
	return response, nil
}

func (s *Service) authorizeSuiteTaskProject(ctx context.Context, session platformclient.SessionContext, user, project string, response *platformclient.Response) error {
	if project == "" {
		return nil
	}
	next, err := s.AuthorizeSuiteCanvas(ctx, session, &model.User{ID: user, PlatformAuthenticated: true}, project)
	if next != nil {
		next.AppendCookies(response.Header)
	}
	return err
}

func (s *Service) SuiteTasks(ctx context.Context, session platformclient.SessionContext, user *model.User, options TaskListOptions) ([]TaskSummary, *platformclient.Response, error) {
	response := &platformclient.Response{Header: http.Header{}}
	if err := s.authorizeSuiteTaskProject(ctx, session, user.ID, options.ProjectID, response); err != nil {
		return nil, response, err
	}
	ids, err := s.repo.WithContext(ctx).SuiteBoundCanvasIDs(user.ID)
	if err != nil {
		return nil, response, err
	}
	for _, id := range ids {
		if err := s.authorizeSuiteTaskProject(ctx, session, user.ID, id, response); err != nil {
			options.excludedSuiteCanvases = append(options.excludedSuiteCanvases, id)
		}
	}
	tasks, err := s.TasksWithOptions(user.ID, options)
	return tasks, response, err
}
