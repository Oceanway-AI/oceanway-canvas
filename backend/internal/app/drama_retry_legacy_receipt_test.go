package app

import (
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestStudioDramaRetryRestoresReceiptBeforePreviewFieldExisted(t *testing.T) {
	s, _, session, provider, input := newDramaProductionCommandFixture(t)
	// This is the exact pre-preview DTO layout. An already committed intent
	// cannot gain a new empty JSON field when the server is upgraded.
	legacy := struct {
		CommandID                  string `json:"commandId"`
		ExpectedProductionRevision *int64 `json:"expectedProductionRevision"`
		Scope                      string `json:"scope"`
		DispatchPolicy             string `json:"dispatchPolicy"`
	}{"legacy-retry-receipt", input.ExpectedProductionRevision, "images", DramaDispatchSelectedOnly}
	scope, err := s.studioDramaCommandScope(t.Context(), session, "1")
	if err != nil {
		t.Fatal(err)
	}
	intent, err := newDramaCommandIntent(scope, legacy.CommandID, "retry_failed", "preview-project", legacy)
	if err != nil {
		t.Fatal(err)
	}
	intent.ProjectID = "preview-project"
	row, _, err := s.repo.CompleteDramaCommand(intent, repository.DramaCommandOutcome{ProjectID: "preview-project", State: model.DramaCommandApplied, ResultJSON: `{"target":"images","jobIds":["already-created"],"dispatchPolicy":"selected_only"}`})
	if err != nil {
		t.Fatal(err)
	}
	req := RetryFailedDramaCommandRequest{CommandID: legacy.CommandID, ExpectedProductionRevision: legacy.ExpectedProductionRevision, Scope: legacy.Scope, DispatchPolicy: legacy.DispatchPolicy}
	replayed, err := s.RetryFailedStudioDramaCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil || !replayed.Replayed || string(replayed.Result) != row.ResultJSON {
		t.Fatalf("legacy accepted retry cannot recover: %+v %v", replayed, err)
	}
	if provider.quotes.Load() != 0 || provider.otherWrites.Load() != 0 {
		t.Fatal("legacy recovery quoted or submitted new work")
	}
}
