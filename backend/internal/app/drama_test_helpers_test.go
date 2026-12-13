package app

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

func assertSkillRuntimeStatus(t *testing.T, err error, status int) {
	t.Helper()
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Status != status {
		t.Fatalf("error = %v, want HTTP %d", err, status)
	}
}

func mustDramaProduction(t *testing.T, svc *Service, project string) *model.DramaProduction {
	t.Helper()
	p, err := svc.repo.DramaProduction(project)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
