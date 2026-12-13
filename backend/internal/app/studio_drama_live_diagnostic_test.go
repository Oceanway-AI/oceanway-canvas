//go:build studio_drama_readonly

package app

import (
	"encoding/json"
	"fmt"
	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
)

// Opt-in original-state compilation only. No gateway client or worker exists.
func TestStudioDramaOriginalMediaReadOnly(t *testing.T) {
	if os.Getenv("STUDIO_READONLY_PROJECT") != "dcb9e188dc8a19bf6066c4e4a5f0d962" {
		t.Skip("requires exact original work")
	}
	db, e := gorm.Open(postgres.Open("host=/tmp/ow-studio-native.lnWUfm port=18583 user=studio_local dbname=studio_native sslmode=disable default_transaction_read_only=on"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	sql, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	defer sql.Close()
	s := &Service{repo: repository.NewStudio(db), dataDir: os.Getenv("STUDIO_READONLY_DATA"), studioPlatform: &platformintegration.Gateway{}}
	project := "dcb9e188dc8a19bf6066c4e4a5f0d962"
	a, e := s.readStudioDramaAuthority("4", project)
	if e != nil {
		t.Fatal(e)
	}
	if os.Getenv("STUDIO_READONLY_BUDGET") == "1" {
		client, err := platformclient.NewClient(platformclient.Config{Origin: "https://test.oceanway.tech", Product: "studio", ProductKey: os.Getenv("STUDIO_PLATFORM_PRODUCT_KEY"), HTTPClient: &http.Client{Transport: budgetReadOnlyTransport{}}})
		if err != nil {
			t.Fatal("invalid budget-read configuration")
		}
		s.studioPlatform.Client = client
		balance, err := s.StudioDramaBudget(t.Context(), "4", project)
		if err != nil {
			t.Fatalf("budget read failed (%T)", err)
		}
		t.Logf("budget=%s spent=%s held=%s remaining=%s", balance.MaxPoints, balance.SpentPoints, balance.HeldPoints, balance.RemainingPoints)
		return
	}
	p, e := s.repo.DramaProduction(project)
	if e != nil {
		t.Fatal(e)
	}
	casts, e := s.repo.DramaCasts(project)
	if e != nil {
		t.Fatal(e)
	}
	byID := map[string]model.DramaCast{}
	for _, c := range casts {
		byID[c.ID] = c
	}
	segment, e := s.repo.DramaSegment(project, "d0d7fb36bf88da503e26123b6bf533b2")
	if e != nil {
		t.Fatal(e)
	}
	rows, e := s.repo.DramaSegments(segment.EpisodeID)
	if e != nil {
		t.Fatal(e)
	}
	shots, e := s.repo.DramaShots(segment.EpisodeID)
	if e != nil {
		t.Fatal(e)
	}
	settings := parseDramaSettings(p.SettingsJSON)
	run := dramaRun{s: s, platformRun: a}
	prep := dramaSegmentPreparation{videoProfile: run.videoProfile, resource: s.repo.Resource, speakerIndex: dramaSpeakerIndex(byID)}
	if os.Getenv("STUDIO_READONLY_ALL_SEGMENTS") == "1" {
		episodes, err := s.repo.DramaEpisodes(project)
		if err != nil {
			t.Fatal(err)
		}
		checked := 0
		blocked := 0
		for _, episode := range episodes {
			rows, err := s.repo.DramaSegments(episode.ID)
			if err != nil {
				t.Fatal(err)
			}
			shots, err := s.repo.DramaShots(episode.ID)
			if err != nil {
				t.Fatal(err)
			}
			for index, draft := range buildDramaSegmentDrafts(settings, parseDramaBibleMeta(p.BibleJSON), shots, byID, rows) {
				var prior *model.DramaSegment
				if index > 0 {
					copy := rows[index-1]
					// Size/role fixture only: future tails are not generated or persisted.
					copy.VideoStatus, copy.TailFrameResourceID = model.DramaMediaReady, "dd0a92a9-afcf-5761-9546-d3d1b12ca186"
					prior = &copy
				}
				request, refs, audios, err := prep.prepare(settings, draft, rows[index], prior, byID)
				if err != nil {
					t.Logf("episode=%d segment=%d preview=%v", episode.Number, index, err)
					blocked++
					continue
				}
				meta := map[string]any{"videoEditOperation": request.Operation}
				cfg := map[string]any{"channelId": StudioPlatformChannelID, "model": settings.Models.Video.ModelKey, "videoSeconds": strconv.Itoa(request.Seconds), "videoGenerateAudio": strconv.FormatBool(request.GenerateAudio)}
				dramaVideoScreen{Size: request.Size, Resolution: request.Resolution}.apply(cfg)
				req := CreateTaskRequest{ProjectID: project, Type: "canvas_video", Model: settings.Models.Video.ModelKey, Prompt: request.submissionPrompt(rows[index], meta), Input: map[string]any{"mode": "video", "config": cfg, "referenceImages": refs, "referenceAudios": audios, "metadata": meta}}
				accepted := false
				for _, v := range a.Media[req.Model].Variants {
					params, ok := dramaNativeParameters(v, cfg)
					if !ok {
						continue
					}
					cfg["nativeVariantId"], cfg["nativeParameters"] = v.ID, params
					if _, err = s.studioMediaBody(t.Context(), "4", req, v); err == nil {
						accepted = true
						break
					}
				}
				if !accepted {
					t.Logf("episode=%d segment=%d body=%v", episode.Number, index, err)
					blocked++
					continue
				}
				checked++
			}
		}
		if checked != 90 || blocked > 0 {
			t.Fatalf("accepted=%d blocked=%d", checked, blocked)
		}
		t.Logf("All %d native request combinations accepted with synthetic same-size future tail references; HTTP=0; writes=0", checked)
		return
	}
	for _, d := range buildDramaSegmentDrafts(settings, parseDramaBibleMeta(p.BibleJSON), shots, byID, rows) {
		if d.view.Index != segment.SegmentIndex {
			continue
		}
		request, refs, audios, e := prep.prepare(settings, d, *segment, &rows[segment.SegmentIndex-1], byID)
		if e != nil {
			t.Fatal(e)
		}
		meta := map[string]any{"videoEditOperation": request.Operation}
		prompt := request.submissionPrompt(*segment, meta)
		cfg := map[string]any{"channelId": StudioPlatformChannelID, "model": settings.Models.Video.ModelKey, "videoSeconds": strconv.Itoa(request.Seconds), "videoGenerateAudio": strconv.FormatBool(request.GenerateAudio)}
		dramaVideoScreen{Size: request.Size, Resolution: request.Resolution}.apply(cfg)
		input := map[string]any{"mode": "video", "config": cfg, "referenceImages": refs, "referenceAudios": audios, "metadata": meta}
		req := CreateTaskRequest{ProjectID: project, Type: "canvas_video", Operation: request.Operation, Model: settings.Models.Video.ModelKey, Prompt: prompt, Input: input}
		t.Logf("operation=%s firstFrame=%t refs=%d size=%s resolution=%s seconds=%d", request.Operation, request.FirstFrameResourceID != "", len(refs), request.Size, request.Resolution, request.Seconds)
		for _, v := range a.Media[req.Model].Variants {
			params, compatible := dramaNativeParameters(v, cfg)
			if !compatible {
				t.Logf("variant=%s parameters=false", v.ID)
				continue
			}
			cfg["nativeVariantId"], cfg["nativeParameters"] = v.ID, params
			body, e := s.studioMediaBody(t.Context(), "4", req, v)
			if e != nil {
				t.Logf("variant=%s rejected=%s", v.ID, e.Error())
				continue
			}
			var summary map[string]any
			_ = json.Unmarshal(body, &summary)
			t.Logf("variant=%s accepted=true bytes=%d fields=%d", v.ID, len(body), len(summary))
		}
	}
}

type budgetReadOnlyTransport struct{}

func (budgetReadOnlyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || r.URL.Host != "test.oceanway.tech" || !strings.Contains(r.URL.Path, "run-budget") {
		return nil, fmt.Errorf("only the original budget GET is permitted")
	}
	return http.DefaultTransport.RoundTrip(r)
}
