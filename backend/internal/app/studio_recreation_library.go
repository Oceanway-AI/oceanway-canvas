package app

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

var recreationPackageLock sync.Mutex

func (s *Service) recreationSkill(user *model.User) (string, error) {
	recreationPackageLock.Lock()
	defer recreationPackageLock.Unlock()
	added, err := s.AddedSkills(user.ID)
	if err != nil {
		return "", err
	}
	for _, skill := range added {
		if skill.SkillName == "hypit" && skill.IsOwner {
			return skill.SkillID, nil
		}
	}
	path := os.Getenv("STUDIO_HYPIT_SKILL")
	if !filepath.IsAbs(path) {
		return "", BadAuthRequest("请先配置复刻技能包")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", BadAuthRequest("复刻技能包未就绪或版本不同")
	}
	switch fmt.Sprintf("%x", sha256.Sum256(data)) {
	case "16af6d2fe51c3357b54e51d0f59aed98c64c2c0ba9ebf355611008461413bab7": // reproducible archive
	case "e42eb749ffa14abe2ce5c2e750ba701123fe98abdfb600cc156649114afaa004": // original local pilot archive
	default:
		return "", BadAuthRequest("复刻技能包未就绪或版本不同")
	}
	item, err := s.skillDomain().InstallPrivateArchive(user.ID, data, user)
	if err != nil {
		return "", err
	}
	return item.SkillID, nil
}

func (s *Service) RecreationRuns(user string) ([]RecreationRun, error) {
	rows, err := s.repo.RecreationRecords(user, "run")
	if err != nil {
		return nil, err
	}
	runs := make([]RecreationRun, 0, len(rows))
	for _, row := range rows {
		dir, e := recreationDir(user, row.Key)
		if e != nil {
			return nil, e
		}
		state, e := s.recreationSnapshot(dir, row)
		if e != nil {
			return nil, e
		}
		if !state.Input.Optimize {
			runs = append(runs, state)
		}
	}
	return runs, nil
}

func (s *Service) RecreationDraft(user string, body json.RawMessage) (json.RawMessage, error) {
	if len(body) == 0 {
		row, err := s.repo.RecreationRecord(user, "draft", "page")
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return json.RawMessage("null"), nil
		}
		return json.RawMessage(row.Payload), err
	}
	var draft map[string]json.RawMessage
	var rev int64
	if json.Unmarshal(body, &draft) != nil || json.Unmarshal(draft["draftRevision"], &rev) != nil || rev < 0 || len(draft["input"]) == 0 {
		return nil, BadAuthRequest("草稿无效")
	}
	draft["draftRevision"] = json.RawMessage(strconv.FormatInt(rev+1, 10))
	body, err := json.Marshal(draft)
	if err != nil {
		return nil, err
	}
	row := model.StudioRecreation{UserID: user, Kind: "draft", Key: "page", Payload: string(body)}
	ok, err := s.repo.SaveRecreation(&row, rev)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, creationConflict("另一窗口已更新草稿，请选择保留的版本")
	}
	return body, nil
}

// The public catalog is an offline manifest, never an arbitrary filesystem
// path from the browser. Only media referenced by a published item are served.
type recreationLibrary struct {
	Templates []map[string]any `json:"templates"`
	Styles    []map[string]any `json:"styles"`
	Media     map[string]struct {
		Path     string `json:"path"`
		Mime     string `json:"mimeType"`
		Kind     string `json:"kind"`
		Width    int    `json:"width"`
		Height   int    `json:"height"`
		Duration int    `json:"durationMs"`
		Audio    bool   `json:"hasAudio"`
		Bytes    int64  `json:"bytes"`
	} `json:"media"`
	Allowed map[string]bool `json:"-"`
}

var recreationLibraryLoad = sync.OnceValues(func() (*recreationLibrary, error) {
	f, err := os.Open(os.Getenv("STUDIO_RECREATION_CATALOG"))
	if err != nil {
		return nil, BadAuthRequest("模板库未配置")
	}
	defer f.Close()
	var lib recreationLibrary
	if err = json.NewDecoder(f).Decode(&lib); err != nil {
		return nil, err
	}
	lib.Allowed = map[string]bool{}
	var expand func(any) any
	expand = func(v any) any {
		switch item := v.(type) {
		case map[string]any:
			if hash, ok := item["$media"].(string); ok {
				m, found := lib.Media[hash]
				if !found || len(hash) != 64 || !studioMaterialID.MatchString(hash) {
					return nil
				}
				lib.Allowed[hash] = true
				return map[string]any{"resourceId": "", "assetId": "", "versionId": "", "name": filepath.Base(m.Path), "url": "/api/viral-recreations/library/" + hash, "kind": m.Kind, "mimeType": m.Mime, "width": m.Width, "height": m.Height, "durationMs": m.Duration, "hasAudio": m.Audio, "bytes": m.Bytes, "sha256": hash}
			}
			for k, val := range item {
				item[k] = expand(val)
			}
		case []any:
			for i, val := range item {
				item[i] = expand(val)
			}
		}
		return v
	}
	for _, items := range [][]map[string]any{lib.Templates, lib.Styles} {
		for _, item := range items {
			if item["published"] != true {
				continue
			}
			item["version"] = creationHash(item)[:24]
			expand(item)
		}
	}
	return &lib, nil
})

func RecreationCatalog(kind string) ([]map[string]any, error) {
	lib, err := recreationLibraryLoad()
	if err != nil {
		return nil, err
	}
	items := lib.Templates
	if kind == "styles" {
		items = lib.Styles
	}
	out := []map[string]any{}
	for _, item := range items {
		if item["published"] == true {
			out = append(out, item)
		}
	}
	return out, nil
}

func RecreationCatalogMedia(hash string) (string, string, error) {
	lib, err := recreationLibraryLoad()
	if err != nil {
		return "", "", err
	}
	media := lib.Media[hash]
	dir := os.Getenv("STUDIO_RECREATION_LIBRARY")
	if !lib.Allowed[hash] || !filepath.IsAbs(dir) || !filepath.IsLocal(media.Path) || !(strings.HasPrefix(media.Mime, "image/") || media.Mime == "video/mp4") || media.Mime == "image/svg+xml" {
		return "", "", NotFound("模板素材不可用")
	}
	path, err := filepath.EvalSymlinks(filepath.Join(dir, media.Path))
	if err != nil {
		return "", "", NotFound("模板文件不存在")
	}
	relative, err := filepath.Rel(dir, path)
	if err != nil || !filepath.IsLocal(relative) {
		return "", "", NotFound("模板文件不存在")
	}
	return path, media.Mime, nil
}
