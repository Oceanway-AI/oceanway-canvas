package handler

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
)

func TestStudioNativeWorkspaceDrafts(t *testing.T) {
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "false")
	f := newStudioFixture(t)
	const alice, bob = "platform_session=alice", "platform_session=bob"
	f.request(t, "GET", "/api/dramas", "", "", 401)
	f.request(t, "GET", "/api/ecommerce/projects", "", "", 401)
	f.request(t, "GET", "/api/dramas/settings-presets/recommended", alice, "", 200)
	drama := `{"name":"夜班","sourceFormat":"script","chapters":[{"title":"第一集","text":"林晚：请进。"}],"draft":{"sourceText":"第一集\n林晚：请进。"},"start":false}`
	w := f.request(t, "POST", "/api/dramas", alice, drama, 200)
	var created struct {
		Data struct{ Project struct{ ID string } }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || created.Data.Project.ID == "" {
		t.Fatalf("drama not created: %s", w.Body.String())
	}
	path := "/api/dramas/" + created.Data.Project.ID
	f.request(t, "GET", path+"/draft", alice, "", 200)
	f.request(t, "GET", path+"/draft", bob, "", 404)
	f.request(t, "PUT", path+"/draft", alice, drama, 200)
	f.request(t, "POST", path+"/start", alice, "{}", 501)
	f.request(t, "POST", "/api/dramas", alice, `{"name":"不应开工","chapters":[{"text":"一场戏"}],"start":true}`, 400)
	f.request(t, "POST", "/api/dramas", alice, `{"commandId":"closed-generation","budgetMicrocredits":1000000,"name":"不应开工","chapters":[{"text":"一场戏"}],"start":true}`, 501)

	w = f.request(t, "POST", "/api/ecommerce/projects", alice, "{}", 200)
	var item struct{ Data model.EcommerceProject }
	if err := json.Unmarshal(w.Body.Bytes(), &item); err != nil || item.Data.ID == "" {
		t.Fatalf("commerce not created: %s", w.Body.String())
	}
	path = "/api/ecommerce/projects/" + item.Data.ID
	f.request(t, "GET", path+"?history=active", alice, "", 200)
	f.request(t, "GET", path, bob, "", 404)
	f.request(t, "GET", path+"/rounds", alice, "", 200)
	f.request(t, "GET", path+"/rounds", bob, "", 404)
	f.request(t, "POST", path+"/tasks", alice, "{}", 501)
	var tasks int64
	if err := f.db.Model(&model.Task{}).Count(&tasks).Error; err != nil || tasks != 0 {
		t.Fatalf("draft operations created tasks: %d, %v", tasks, err)
	}
}
