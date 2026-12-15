package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStudioDramaPickerIndependentRevisions(t *testing.T) {
	var cache studioDramaCatalogCache
	scope := studioCatalogScope{user: "1"}
	first := cache.planningPrices(scope, "text-1", "")
	if first != cache.planningPrices(scope, "", "media-1") {
		t.Fatal("completing the other domain discarded current estimates")
	}
	next := cache.planningPrices(scope, "", "media-2")
	if first == next || next != cache.planningPrices(scope, "", "media-2") {
		t.Fatal("media revision must invalidate once")
	}
	if next == cache.planningPrices(scope, "text-2", "") {
		t.Fatal("text revision change missed after media refresh")
	}
}

func TestStudioDramaPickerProjectsAlternativesWithoutMergingRoles(t *testing.T) {
	const form = `{"editor":"studio-native.v1","kind":"video","default_variant":"video","variants":[
 {"id":"video","gateway_protocol":"modelark.video","defaults":{"/duration":4,"/resolution":"720p"},
 "specifications_schema":{"type":"object","properties":{"/duration":{"type":"integer","enum":[4,8]},"/resolution":{"type":"string","enum":["720p","1080p"]},"/ratio":{"type":"string","enum":["16:9","9:16"]}}},
 "binding":{"id":"native","protocol":"modelark.video","path":"/video","modes":["reference"],"parameter_rules":{},"choices":[
 {"parameter_rules":{},"native_reference_inputs":[{"role":"first_frame","max_items":1},{"role":"last_frame","max_items":1}]},
 {"parameter_rules":{},"native_reference_inputs":[{"role":"reference_image","max_items":9}]}]}}]}`
	// Single-image reference only, with no dedicated frame slot, cannot
	// accept the previous frame and the current artwork together.
	single := strings.Replace(form, `{"role":"first_frame","max_items":1},{"role":"last_frame","max_items":1}`, "", 1)
	single = strings.Replace(single, `"max_items":9`, `"max_items":1`, 1)
	for _, tc := range []struct {
		raw  string
		tail bool
	}{{form, true}, {single, false}} {
		row, err := studioDramaPickerOption(json.RawMessage(tc.raw))
		if err != nil || row.Reason != "" || row.MaxVideoSeconds != 8 || row.TailFrameChain != tc.tail || len(row.VideoResolutions) != 2 || len(row.VideoRatios) != 2 {
			t.Fatalf("unexpected display projection %+v err=%v", row, err)
		}
	}
	for _, bad := range []string{
		strings.Replace(form, "studio-native.v1", "neutral", 1),
		strings.Replace(form, `"default_variant":"video"`, `"default_variant":"missing"`, 1),
		strings.Replace(form, "parameter_rules", "absent", 1),
		strings.Replace(form, `"parameter_rules":{},"native_reference_inputs"`, `"parameter_rules":null,"native_reference_inputs"`, 1),
	} {
		if _, err := studioDramaPickerOption(json.RawMessage(bad)); err == nil {
			t.Fatal("unverified form accepted")
		}
	}
}
