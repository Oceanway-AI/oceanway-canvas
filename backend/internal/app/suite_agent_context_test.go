package app

import (
	"encoding/json"
	"testing"
)

func TestSuiteAgentSourceIsServerDerivedBoundedAndNotAuthority(t *testing.T) {
	ref := SuiteProjectRef{OwnerProduct: "drama", WorkspaceID: "personal", ProjectID: "film"}
	snapshot := &SuiteProjectSnapshot{SuiteProjectContext: SuiteProjectContext{Ref: ref, Title: "Film", Revision: 7}, Slots: []SuiteSlotView{{Label: "Episode 2", Excerpt: "Original story"}}}
	source := suiteAgentSource("101", "original", snapshot)
	if source.ActorID != "101" || source.CanvasID != "original" || source.Project != ref || source.Revision != 7 || source.Authority != "只读来源观察；画布操作仍受当前画布授权约束；业务采用须回Drama明确确认" {
		t.Fatalf("context lost scope: %+v", source)
	}
	a := CloudAgentRequest{CanvasID: "original", Prompt: "edit", SuiteSource: source}
	b := a
	b.SuiteSource = &SuiteAgentSource{Title: "forged", Project: SuiteProjectRef{ProjectID: "foreign"}}
	if cloudAgentFingerprint(a, "") != cloudAgentFingerprint(b, "") {
		t.Fatal("server source entered caller command identity")
	}
	raw, _ := json.Marshal(a)
	var restored CloudAgentRequest
	if json.Unmarshal(raw, &restored) != nil || restored.SuiteSource.Project != ref {
		t.Fatal("durable source lost")
	}
	snapshot.Title = "later"
	snapshot.Slots[0].Excerpt = "changed"
	if source.Title != "Film" || source.Slots[0].Excerpt != "Original story" {
		t.Fatal("run retargeted after navigation")
	}
}
