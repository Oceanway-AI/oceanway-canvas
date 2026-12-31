package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

func nativeBrowserWorkspace(w http.ResponseWriter, r *http.Request) {
	id := 101
	if c, _ := r.Cookie("platform_session"); c != nil && c.Value == "bob" {
		id = 202
	}
	ws := "personal-" + strconv.Itoa(id)
	personal := map[string]any{"id": ws, "kind": "personal", "name": "个人空间", "status": "active", "actor_user_id": id, "actions": []string{"workspace:read"}}
	var data any
	switch r.URL.Path {
	case "/api/platform/v1/me/workspace-selection":
		data = map[string]any{"actor_user_id": id, "state": "unset"}
	case "/api/platform/v1/me/workspaces":
		data = map[string]any{"items": []any{personal}, "personal_workspace_id": ws}
	case "/api/platform/v1/workspaces/" + ws + "/context":
		data = personal
	default:
		w.WriteHeader(403)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
}

func TestStudioOriginalDramaStart(t *testing.T) {
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "true")
	f := newStudioFixture(t)
	f.catalog = `{"success":true,"data":{"items":[{"model_name":"writer","model_type":"text","invocation_status":"published_text","supported_protocols":["openai-chat"],"price":{"status":"available","version":"p1"}},{"model_name":"film","model_type":"video","invocation_status":"available","price":{"status":"available","version":"p2"},"media_generation_profile":{"default_variant":"film","variants":[{"id":"film","protocol":"doubao-video","operation":"generate","method":"POST","path":"/doubao/api/v3/contents/generations/tasks","defaults":{"duration":4,"ratio":"16:9","resolution":"720p"},"specifications_schema":{"type":"object","properties":{"duration":{"type":"integer","enum":[4,6]},"ratio":{"type":"string","enum":["16:9"]},"resolution":{"type":"string","enum":["720p"]}}},"parameter_bindings":{"duration":"duration","ratio":"ratio","resolution":"resolution"}}]}}]}}`
	f.workspace = nativeBrowserWorkspace
	f.catalog = strings.Replace(f.catalog, `"model_name":"writer"`, `"model_name":"writer","content":{"text_capability":{"context_window_tokens":1000000,"max_output_tokens":128000,"max_images":0,"max_image_bytes":0}}`, 1)
	var catalog, images struct {
		Data struct {
			Items []json.RawMessage `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(strings.Replace(f.catalog, `"id":"film"`, `"id":"film","media_generation_v1":true`, 1)), &catalog); err != nil {
		t.Fatal(err)
	}
	imageCatalog := strings.NewReplacer(`"square"`, `"1536x1024"`, `"size":{"enum"`, `"size":{"type":"string","enum"`).Replace(studioGenerationCatalog)
	if err := json.Unmarshal([]byte(imageCatalog), &images); err != nil {
		t.Fatal(err)
	}
	catalog.Data.Items = append(catalog.Data.Items, images.Data.Items...)
	wire, err := json.Marshal(map[string]any{"success": true, "data": catalog.Data})
	if err != nil {
		t.Fatal(err)
	}
	f.catalog = string(wire)
	const alice = "platform_session=alice"
	grant := "exb_" + strings.Repeat("a", 48)
	settings := `{"aspectRatio":"16:9","episodeSeconds":85,"mediaMode":"manual","videoContinuity":"parallel","models":{"text":{"channelId":"oceanway-platform","modelKey":"writer"},"image":{"channelId":"oceanway-platform","modelKey":"exact-image"},"video":{"channelId":"oceanway-platform","modelKey":"film"}}}`
	body := `{"name":"原生分集","commandId":"start-script","start":true,"sourceFormat":"script","chapters":[{"title":"第1集","text":"周宁：请进。"}],"settings":` + settings + `}`
	f.request(t, "GET", "/api/dramas/models", alice, "", 200)
	f.execution = func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/media/price-preview") || r.Header.Get("X-Platform-Execution-Authorization") != "" {
			t.Errorf("estimate attempted execution: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
			return
		}
		var in platformclient.MediaPriceEstimateRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Fatal(err)
		}
		kind := "image"
		if in.Model == "film" {
			kind = "video"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": platformclient.MediaPriceEstimate{State: "unavailable", Model: in.Model, ModelType: kind, VariantID: in.VariantID, PriceVersion: in.ExpectedPriceVersion, CapabilityRevision: in.ExpectedCapabilityRevision, ConnectionRevision: in.ExpectedConnectionRevision, Unit: "points"}})
	}
	estimateResponse := f.request(t, "POST", "/api/dramas/estimate", alice, `{"chapterCount":1,"settings":`+settings+`}`, 200)
	var estimate struct {
		Data struct {
			Priced bool   `json:"priced"`
			Max    int64  `json:"maxMicrocredits"`
			Note   string `json:"note"`
		} `json:"data"`
	}
	if json.Unmarshal(estimateResponse.Body.Bytes(), &estimate) != nil || estimate.Data.Priced || estimate.Data.Max != 0 || !strings.Contains(estimate.Data.Note, "无法完整估价") {
		t.Fatal("incomplete prices must not produce an automatic hard budget")
	}
	f.execution = nil
	if f.fullCatalogCalls != 1 {
		t.Fatalf("draft estimate downloaded the full Platform catalog again: %d full reads", f.fullCatalogCalls)
	}
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "false")
	f.request(t, "POST", "/api/dramas", alice, strings.Replace(body, `"start":true`, `"start":true,"budgetMicrocredits":300000000`, 1), 503)
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "true")
	f.request(t, "POST", "/api/dramas", alice, body, 400)
	f.request(t, "POST", "/api/dramas", alice, strings.Replace(body, `"manual"`, `"auto"`, 1), 400)
	body = strings.Replace(body, `"start":true`, `"start":true,"budgetMicrocredits":300000000`, 1)
	issues := 0
	f.execution = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/internal/relay/chat/completions" {
			var body struct {
				MaxTokens int `json:"max_tokens"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.MaxTokens != 128000 {
				t.Errorf("original drama relay max_tokens = %d, want published 128000: %v", body.MaxTokens, err)
			}
			if r.Header.Get("Cookie") != "" || r.Header.Get("X-Platform-Execution-Authorization") != grant || r.Header.Get("X-Platform-Run-Max-Points") != "auto" {
				t.Error("wrong worker authority")
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"logline\":\"雨夜\",\"characters\":[{\"name\":\"周宁\",\"appearance\":\"白衬衣\"}],\"props\":[{\"name\":\"笔记\",\"appearance\":\"蓝色封面\"}],\"scenes\":[{\"name\":\"大厅\",\"appearance\":\"明亮\"}]}"}}]}`))
			return
		}
		if r.URL.Path != "/api/platform/v1/execution-authorizations" {
			http.NotFound(w, r)
			return
		}
		var request struct {
			TaskReference string                   `json:"task_reference"`
			RunBudget     platformclient.RunBudget `json:"run_budget"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		if request.RunBudget.ObjectID != request.TaskReference || request.RunBudget.StartCommandID != "start-script" || request.RunBudget.MaxPoints != "300" {
			t.Error("missing original cumulative authorization")
		}
		issues++
		_ = json.NewEncoder(w).Encode(map[string]any{"authorization_id": grant, "run_budget_id": "pool-fixture", "product": "studio", "task_reference": request.TaskReference, "expires_at": time.Now().Add(time.Hour).Unix()})
	}
	w := f.request(t, "POST", "/api/dramas", alice, body, 200)
	var out struct {
		Data struct {
			Project    struct{ ID string }
			Production struct{ Status string }
		}
	}
	if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil || out.Data.Project.ID == "" || out.Data.Production.Status != "running" {
		t.Fatal("missing native production")
	}
	f.request(t, "POST", "/api/dramas", alice, body, 200)
	f.request(t, "POST", "/api/dramas", alice, strings.Replace(body, "原生分集", "其他项目", 1), 409)
	otherDraft := strings.NewReplacer(`"name":"原生分集"`, `"name":"新轮草稿"`, `"start":true`, `"start":false`).Replace(body)
	draftResponse := f.request(t, "POST", "/api/dramas", alice, otherDraft, 200)
	var savedDraft struct {
		Data struct{ Project struct{ ID string } }
	}
	if err := json.Unmarshal(draftResponse.Body.Bytes(), &savedDraft); err != nil || savedDraft.Data.Project.ID == "" {
		t.Fatal("missing new draft")
	}
	f.request(t, "PUT", "/api/dramas/"+savedDraft.Data.Project.ID+"/draft", alice, strings.Replace(body, "原生分集", "新轮草稿", 1), 409)
	var draftTasks int64
	if err := f.db.Model(&model.Task{}).Where("project_id = ?", savedDraft.Data.Project.ID).Count(&draftTasks).Error; err != nil || draftTasks != 0 || issues != 1 {
		t.Fatalf("conflicting command dispatched work: tasks=%d issues=%d err=%v", draftTasks, issues, err)
	}
	f.request(t, "GET", "/api/dramas/"+out.Data.Project.ID+"/chapters", alice, "", 200)
	f.request(t, "GET", "/api/dramas/"+out.Data.Project.ID+"/chapters", "platform_session=bob", "", 404)
	f.request(t, "POST", "/api/dramas/"+out.Data.Project.ID+"/media/release", alice, `{"target":"invalid"}`, 428)
	f.requestWithHeaders(t, "POST", "/api/dramas/"+out.Data.Project.ID+"/media/release", alice, `{"target":"invalid","commandId":"reject-invalid-release","expectedProductionRevision":1}`, 400, map[string]string{dramaEditorContractHeader: "1"})
	f.request(t, "PATCH", "/api/dramas/"+out.Data.Project.ID+"/settings", "platform_session=bob", `{"settings":`+settings+`}`, 404)
	var savedProduction model.DramaProduction
	if err := f.db.First(&savedProduction, "project_id = ?", out.Data.Project.ID).Error; err != nil {
		t.Fatal(err)
	}
	var savedSettings map[string]any
	if err := json.Unmarshal([]byte(savedProduction.SettingsJSON), &savedSettings); err != nil {
		t.Fatal(err)
	}
	savedSettings["language"] = "英语"
	updatedSettings, err := json.Marshal(map[string]any{"settings": savedSettings})
	if err != nil {
		t.Fatal(err)
	}
	f.request(t, "PATCH", "/api/dramas/"+out.Data.Project.ID+"/settings", alice, string(updatedSettings), 200)
	if err := f.db.First(&savedProduction, "project_id = ?", out.Data.Project.ID).Error; err != nil || !strings.Contains(savedProduction.SettingsJSON, `"language":"英语"`) {
		t.Fatalf("original settings update did not persist: %v", err)
	}
	if issues != 1 {
		t.Fatalf("issued %d delegations", issues)
	}
	f.svc.StartStudioWorker()
	deadline := time.Now().Add(18 * time.Second)
	for {
		var count int64
		if err := f.db.Model(&model.DramaCast{}).Where("project_id = ?", out.Data.Project.ID).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count >= 3 {
			break
		}
		if time.Now().After(deadline) {
			var jobs []model.DramaJob
			f.db.Where("project_id = ?", out.Data.Project.ID).Find(&jobs)
			for _, j := range jobs {
				t.Log(j.Kind, j.Status, j.Error)
			}
			t.Fatal("original asset extraction did not write character/prop/scene rows")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := f.db.First(&savedProduction, "project_id = ?", out.Data.Project.ID).Error; err != nil {
		t.Fatal(err)
	}
	mode, err := json.Marshal(map[string]any{"commandId": "original-manual", "expectedProductionRevision": savedProduction.Revision, "mode": "manual", "dispatchPolicy": "selected_only"})
	if err != nil {
		t.Fatal(err)
	}
	f.requestWithHeaders(t, "POST", "/api/dramas/"+out.Data.Project.ID+"/mode", alice, string(mode), 200, map[string]string{dramaEditorContractHeader: "1"})
	var authorityBefore model.StudioExecution
	if err := f.db.First(&authorityBefore, "task_id = ?", out.Data.Project.ID).Error; err != nil {
		t.Fatal(err)
	}
	var catalogAfter struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(f.catalog), &catalogAfter); err != nil {
		t.Fatal(err)
	}
	var alternate map[string]any
	if err := json.Unmarshal(catalog.Data.Items[0], &alternate); err != nil {
		t.Fatal(err)
	}
	alternate["model_name"] = "writer-new"
	catalogAfter.Data.Items = append(catalogAfter.Data.Items, alternate)
	catalogJSON, _ := json.Marshal(map[string]any{"success": true, "data": catalogAfter.Data})
	f.catalog = string(catalogJSON)
	savedSettings["models"].(map[string]any)["text"] = map[string]any{"channelId": "oceanway-platform", "modelKey": "writer-new"}
	switchJSON, _ := json.Marshal(map[string]any{"settings": savedSettings})
	f.request(t, "PATCH", "/api/dramas/"+out.Data.Project.ID+"/settings", alice, string(switchJSON), 200)
	var authorityAfter model.StudioExecution
	if err := f.db.First(&authorityAfter, "task_id = ?", out.Data.Project.ID).Error; err != nil {
		t.Fatal(err)
	}
	if authorityAfter.AuthorizationEncrypted != authorityBefore.AuthorizationEncrypted || issues != 1 {
		t.Fatal("model change replaced the original production grant")
	}
}

func TestStudioNativePaidAdmission(t *testing.T) {
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "true")
	// Use the same product identity as the work owner. The material origin
	// guard rejects a Studio credential for a Drama or Commerce project.
	for _, product := range []string{model.ProjectHomeCommerce, model.ProjectHomeDrama} {
		t.Run(product, func(t *testing.T) { testNativePaidAdmission(t, product) })
	}
}
func testNativePaidAdmission(t *testing.T, product string) {
	f := newStudioFixtureWithProduct(t, "", product)
	f.catalog = studioGenerationCatalog
	const alice, bob = "platform_session=alice", "platform_session=bob"
	parseID := func(path, body string, drama bool) string {
		t.Helper()
		w := f.request(t, "POST", path, alice, body, 200)
		var wire struct {
			Data struct {
				ID      string
				Project struct{ ID string }
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &wire); err != nil {
			t.Fatal(err)
		}
		if drama {
			return wire.Data.Project.ID
		}
		return wire.Data.ID
	}
	projectID := ""
	if product == model.ProjectHomeDrama {
		projectID = parseID("/api/dramas", `{"name":"原文","sourceFormat":"script","chapters":[{"title":"一","text":"夜幕降临。"}]}`, true)
	} else {
		projectID = parseID("/api/ecommerce/projects", `{}`, false)
	}
	f.request(t, "GET", "/api/model-catalog", alice, "", 200)
	posts, estimates := 0, 0
	f.execution = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/media/price-preview") {
			estimates++
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"state": "available", "points": "2.75", "model": "exact-image", "model_type": "image", "variant_id": "generate", "price_version": "price-1", "unit": "points", "calculated_at": time.Now().Unix()}})
			return
		}
		if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/media-generations") {
			t.Errorf("unexpected platform request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
			return
		}
		var cmd platformclient.MediaCommand
		if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil || cmd.Consumption == nil || cmd.Consumption.WalletMaxPoints != "2.75" {
			t.Errorf("incorrect cap: %v", err)
		}
		posts++
		_ = json.NewEncoder(w).Encode(map[string]any{"request_id": cmd.RequestID, "task_id": "platform-" + cmd.RequestID, "revision": 1, "execution_state": "running", "outputs": []any{}, "retry_after_ms": 2500})
	}
	source := "studio-native-" + product
	{
		var req map[string]any
		_ = json.Unmarshal([]byte(studioGenerationInput), &req)
		req["commandId"], req["projectId"] = "paid-"+projectID, projectID
		req["input"].(map[string]any)["metadata"] = map[string]any{"source": source}
		opts := req["platform"].(map[string]any)
		opts["expectedUserId"], opts["variantId"] = "101", "generate"
		delete(opts, "walletMaxPoints")
		body := func() string { b, _ := json.Marshal(req); return string(b) }
		f.request(t, "POST", "/api/tasks", alice, strings.Replace(body(), source, "create-page", 1), 400)
		w := f.request(t, "POST", "/api/tasks/estimate", alice, body(), 200)
		if !strings.Contains(w.Body.String(), `"points":"2.75"`) {
			t.Fatal(w.Body.String())
		}
		before := posts
		f.request(t, "POST", "/api/tasks", alice, body(), 400)
		opts["nativePaidConfirmed"] = true
		f.request(t, "POST", "/api/tasks", alice, body(), 400)
		opts["walletMaxPoints"] = "2.75"
		var quote struct {
			Data struct {
				Receipt any `json:"nativePriceReceipt"`
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &quote); err != nil || quote.Data.Receipt == nil {
			t.Fatal("missing estimate receipt")
		}
		f.request(t, "POST", "/api/tasks", alice, body(), 409)
		opts["nativePriceReceipt"] = quote.Data.Receipt
		opts["walletMaxPoints"] = "2.74"
		f.request(t, "POST", "/api/tasks", alice, body(), 409)
		opts["walletMaxPoints"] = "2.75"
		f.request(t, "POST", "/api/tasks", alice, strings.Replace(body(), `"prompt":"cat"`, `"prompt":"altered"`, 1), 409)
		opts["expectedUserId"] = "202"
		f.request(t, "POST", "/api/tasks", bob, body(), 404)
		opts["expectedUserId"] = "101"
		t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
		f.request(t, "POST", "/api/tasks", alice, body(), 403)
		t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "true")
		if posts != before {
			t.Fatal("unconfirmed or unauthorized request dispatched")
		}
		w = f.request(t, "POST", "/api/tasks", alice, body(), 200)
		var result struct{ Data model.Task }
		_ = json.Unmarshal(w.Body.Bytes(), &result)
		if result.Data.ID == "" || result.Data.ProjectID != projectID {
			t.Fatal("missing project task")
		}
		f.request(t, "POST", "/api/tasks", alice, body(), 200)
		if posts != before+1 {
			t.Fatal("duplicate generation")
		}
	}
	if estimates != 1 || posts != 1 {
		t.Fatalf("estimates %d, posts %d", estimates, posts)
	}
	if product != model.ProjectHomeDrama {
		return
	}
	f.catalog = `{"success":true,"data":{"items":[{"model_name":"writer","model_type":"text","invocation_status":"published_text","supported_protocols":["openai-chat"],"price":{"status":"available","version":"p1"}}]}}`
	issues, texts := 0, 0
	f.execution = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/platform/v1/execution-authorizations":
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			issues++
			_ = json.NewEncoder(w).Encode(map[string]any{"authorization_id": "exa_native_fixture", "product": product, "task_reference": in["task_reference"], "expires_at": time.Now().Add(time.Hour).Unix()})
		case r.URL.Path == "/internal/relay/chat/completions":
			texts++
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"分镜一：雨夜。"}}]}`))
		case strings.HasSuffix(r.URL.Path, "/release"):
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected text route %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}
	textBody := `{"commandId":"native-text-command","projectId":"` + projectID + `","type":"canvas_text","operation":"text","prompt":"生成分镜","model":"writer","platform":{"expectedUserId":"101","expectedPriceVersion":"p1","nativePaidConfirmed":true},"input":{"mode":"text","config":{"channelId":"oceanway-platform","model":"writer"},"metadata":{"source":"studio-native-drama"}}}`
	f.request(t, "POST", "/api/tasks", alice, strings.Replace(textBody, `"nativePaidConfirmed":true`, `"nativePaidConfirmed":false`, 1), 400)
	w := f.request(t, "POST", "/api/tasks", alice, textBody, 200)
	var reply struct{ Data model.Task }
	_ = json.Unmarshal(w.Body.Bytes(), &reply)
	if reply.Data.ID == "" || reply.Data.ProjectID != projectID {
		t.Fatal("text project not bound")
	}
	f.request(t, "POST", "/api/tasks", alice, textBody, 200)
	if err := f.svc.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}
	w = f.request(t, "GET", "/api/tasks/"+reply.Data.ID, alice, "", 200)
	if issues != 1 || texts != 1 || !strings.Contains(w.Body.String(), "分镜一") {
		t.Fatalf("text did not complete with one charge: issues=%d texts=%d", issues, texts)
	}
}
