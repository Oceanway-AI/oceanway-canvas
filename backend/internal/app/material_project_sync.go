package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Independent of task admission, paid generation and Agent recovery. Only
// worker-authorized catalog PUTs are possible from this loop.
func (s *Service) syncMaterialProjects(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for range 8 {
				more, err := s.syncOneMaterialProject(ctx, time.Now())
				if err != nil && ctx.Err() == nil {
					slog.Warn("素材目录同步状态暂不可用")
				}
				if !more || err != nil {
					break
				}
			}
		}
	}
}

func (s *Service) syncOneMaterialProject(ctx context.Context, now time.Time) (bool, error) {
	products := []string{s.SiteProduct(ctx)}
	if s.sites != nil {
		products = []string{model.ProjectHomeStudio, model.ProjectHomeDrama, model.ProjectHomeCommerce}
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	repo := s.repo.WithContext(ctx)
	row, err := repo.ClaimMaterialProject(products, now)
	if err != nil || row.ProjectID == "" {
		return false, err
	}
	// No snapshot could have left the host before the durable staging write.
	if row.Removed && row.Revision == 0 {
		row.State = "synced"
		return true, finishMaterialProject(repo, &row, now)
	}
	var snapshot platformclient.ProjectSnapshot
	err = repo.ReadMaterialProject(func(read *repository.Repository) error {
		var e error
		snapshot, e = buildMaterialProjectSnapshot(read, row)
		return e
	})
	if err != nil {
		row.State = "failed"
		if errors.Is(err, repository.ErrTaskStateConflict) {
			row.State = "conflict"
		}
		return true, finishMaterialProject(repo, &row, now)
	}
	snapshot.Revision = strconv.FormatInt(row.Revision, 10)
	data, err := json.Marshal(snapshot)
	if err != nil {
		return true, err
	}
	if string(data) != row.Snapshot {
		row.Revision++
		snapshot.Revision = strconv.FormatInt(row.Revision, 10)
		data, err = json.Marshal(snapshot)
		if err != nil {
			return true, err
		}
		row.Snapshot = string(data)
		row.Attempts = 0
	}
	if row.Delivered == row.Revision {
		row.State = "synced"
		return true, finishMaterialProject(repo, &row, now)
	}
	row.State = "pending"
	// Commit the exact revision before sending. Reopening after a lost response
	// reuses this revision. A concurrent edit invalidates our wake token.
	if ok, e := repo.SaveMaterialProject(row); e != nil || !ok {
		return true, e
	}
	row.State = s.deliverMaterialProject(ctx, row, snapshot)
	return true, finishMaterialProject(repo, &row, now)
}

func (s *Service) deliverMaterialProject(ctx context.Context, row model.StudioMaterialProject, snapshot platformclient.ProjectSnapshot) string {
	ctx, err := s.siteContext(ctx, row.Product)
	if err != nil {
		return "failed"
	}
	repo := s.repo.WithContext(ctx)
	grant, err := repo.LatestStudioMaterialAuthorityForProduct(row.UserID, row.Product)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// Another worker may have retired the last grant after our claim.
		return "pending"
	}
	client, err := s.materialsWithAuthority(ctx, grant, err)
	if err != nil {
		return "failed"
	}
	result, err := client.PutProject(ctx, row.ProjectID, snapshot)
	if result.Response == nil {
		return "failed"
	}
	if materialGrantRejected(result.Response, err) {
		if err := repo.ExpireStudioMaterialAuthority(*grant); err != nil {
			return "failed"
		}
		return "pending"
	}
	if result.Response.StatusCode == 409 {
		return "conflict"
	}
	if err != nil || result.Response.StatusCode != 200 {
		return "failed"
	}
	receipt := result.Data
	if receipt.App != row.Product || receipt.ProjectID != row.ProjectID || receipt.Revision != snapshot.Revision || receipt.Deleted != snapshot.Deleted || receipt.Title != snapshot.Title || receipt.Path != snapshot.Path || receipt.AssetCount != strconv.Itoa(len(snapshot.Members)) {
		return "conflict"
	}
	return "synced"
}

// The product key, origin and object permissions can also yield 403. Only a
// complete, explicit denial of this material grant invalidates the local copy.
func materialGrantRejected(response *platformclient.Response, err error) bool {
	var rejection *platformclient.Error
	if response.StatusCode != http.StatusForbidden || !errors.As(err, &rejection) || rejection.Truncated {
		return false
	}
	var body struct {
		Success *bool  `json:"success"`
		Code    string `json:"code"`
	}
	return json.Unmarshal(response.Body, &body) == nil && body.Success != nil && !*body.Success && body.Code == "PLATFORM_MATERIAL_AUTHORIZATION_DENIED"
}

func finishMaterialProject(repo *repository.Repository, row *model.StudioMaterialProject, now time.Time) error {
	if row.State == "synced" {
		row.Delivered = row.Revision
		row.Attempts = 0
		// Reconcile indirect changes (e.g. history expiry) without sending unchanged
		// documents. Tombstones wake only on an explicit restoration.
		row.NextAt = now.Add(10 * time.Minute)
		if row.Removed {
			row.NextAt = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
		}
	} else if row.State == "pending" {
		// ClaimMaterialProject requires an unexpired grant for this owner and
		// product. Without one the exact staged revision sleeps until login.
		row.Attempts = 0
		row.NextAt = now
	} else {
		row.Attempts++
		row.NextAt = now.Add(time.Second * 5 << min(row.Attempts-1, 7))
	}
	_, err := repo.SaveMaterialProject(*row)
	return err
}
