package app

import (
	"fmt"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestDramaJobsPagesKeepAllRequests(t *testing.T) {
	svc, fake := newDramaTestService(t)
	projectID := createTestDrama(t, svc, DramaReviewAuto).Project.ID
	if err := fake.db.Where("project_id = ?", projectID).Delete(&model.DramaJob{}).Error; err != nil {
		t.Fatal(err)
	}
	statuses := []string{model.DramaJobQueued, model.DramaJobRunning, model.DramaJobSucceeded, model.DramaJobFailed, model.DramaJobCanceled}
	created := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	jobs := make([]model.DramaJob, 205)
	for i := range jobs {
		jobs[i] = model.DramaJob{ID: fmt.Sprintf("history-%03d", i), ProjectID: projectID, Kind: model.DramaJobBible, Status: statuses[i%len(statuses)], CreatedAt: created}
	}
	if err := svc.repo.CreateDramaJobs(jobs); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	cursor := ""
	for pageNumber := 0; pageNumber < 4; pageNumber++ {
		page, err := svc.DramaJobs("usr-drama", projectID, 60, cursor, "all")
		if err != nil {
			t.Fatal(err)
		}
		for _, job := range page.Jobs {
			if seen[job.ID] {
				t.Fatalf("duplicate request across pages: %s", job.ID)
			}
			seen[job.ID] = true
		}
		if pageNumber == 0 {
			// Concurrent status/updated_at changes and a new request must not
			// displace older requests from the next page.
			if err := fake.db.Model(&model.DramaJob{}).Where("id = ?", "history-010").Updates(map[string]any{"status": model.DramaJobFailed, "updated_at": time.Now()}).Error; err != nil {
				t.Fatal(err)
			}
			if err := svc.repo.CreateDramaJobs([]model.DramaJob{{ID: "new-request", ProjectID: projectID, Kind: model.DramaJobBible, Status: model.DramaJobSucceeded, CreatedAt: created.Add(time.Second)}}); err != nil {
				t.Fatal(err)
			}
		}
		cursor = page.NextCursor
		if (pageNumber < 3) != (cursor != "") {
			t.Fatalf("incorrect page continuation at %d: %+v", pageNumber, page)
		}
	}
	if len(seen) != len(jobs) || seen["new-request"] {
		t.Fatalf("lost request history: %d", len(seen))
	}
	for _, filter := range []string{"active", "failed", "finished"} {
		page, err := svc.DramaJobs("usr-drama", projectID, 200, "", filter)
		if err != nil || len(page.Jobs) == 0 {
			t.Fatalf("filter %s: %+v, %v", filter, page, err)
		}
		for _, job := range page.Jobs {
			active := job.Status == model.DramaJobQueued || job.Status == model.DramaJobRunning
			if (filter == "active" && !active) || (filter == "failed" && job.Status != model.DramaJobFailed) || (filter == "finished" && active) {
				t.Fatalf("filter %s included %s", filter, job.Status)
			}
		}
	}
	if _, err := svc.DramaJobs("another-user", projectID, 60, "", "all"); err == nil {
		t.Fatal("another user read the project's requests")
	}
	if err := svc.repo.CreateDramaJobs([]model.DramaJob{{ID: "foreign-job", ProjectID: "foreign-project", Status: model.DramaJobSucceeded, CreatedAt: created}}); err != nil {
		t.Fatal(err)
	}
	for _, request := range [][2]string{{"foreign-job", "all"}, {"missing-job", "all"}, {"", "unknown"}} {
		if _, err := svc.DramaJobs("usr-drama", projectID, 60, request[0], request[1]); err == nil {
			t.Fatalf("accepted invalid pagination/filter: %+v", request)
		}
	}
	if len(fake.byKind) != 0 {
		t.Fatalf("reading history dispatched work: %+v", fake.byKind)
	}
}
