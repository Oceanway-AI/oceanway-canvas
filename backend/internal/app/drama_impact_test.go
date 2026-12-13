package app

import "testing"

func TestDramaImpactPagesBindStableObjectsAndRevisions(t *testing.T) {
	svc, _ := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project.ID
	runDramaTicks(t, svc, project, 30)
	casts, err := svc.repo.DramaCasts(project)
	if err != nil {
		t.Fatal(err)
	}
	castID := ""
	for _, cast := range casts {
		if cast.Name == "萧炎" {
			castID = cast.ID
		}
	}
	if castID == "" {
		t.Fatal("missing fixture role")
	}
	page, err := svc.DramaCastImpact("usr-drama", project, castID, DramaCastImpactRequest{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	items := page["items"].([]DramaCastImpactItem)
	if len(items) != 1 || items[0].SegmentID == "" || items[0].EpisodeTitle == "" || page["hasMore"] != true || page["complete"] != false {
		t.Fatalf("missing named page: %+v", page)
	}
	next, err := svc.DramaCastImpact("usr-drama", project, castID, DramaCastImpactRequest{Limit: 1, Cursor: page["cursor"].(string)})
	if err != nil || next["items"].([]DramaCastImpactItem)[0].SegmentID == items[0].SegmentID {
		t.Fatalf("pagination repeated object: %+v %v", next, err)
	}
	if _, err := svc.UpdateDramaCast("usr-drama", project, castID, UpdateDramaCastRequest{Category: ptr("新分类")}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DramaCastImpact("usr-drama", project, castID, DramaCastImpactRequest{Cursor: page["cursor"].(string)}); err == nil {
		t.Fatal("changed cast accepted an old impact cursor")
	}
	if _, err := svc.DramaCastImpact("another-user", project, castID); err == nil {
		t.Fatal("foreign impact readable")
	}
}
