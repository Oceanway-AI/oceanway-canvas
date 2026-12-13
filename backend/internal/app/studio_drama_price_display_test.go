package app

import (
	"encoding/json"
	"math/big"
	"testing"
)

func TestStudioDramaTextPublicPrice(t *testing.T) {
	cases := []struct {
		name, price, want string
		input, output     int64
	}{
		{"exact decimals", `{"status":"available","version":"v1","rate_unit":"million_tokens","rates":{"input":"0.123456789","output":"2.5"},"sales_multiplier":"7"}`, "0.148456789", 1_000_000, 10_000},
		{"no double multiplier", `{"status":"available","version":"v1","rate_unit":"million_tokens","rates":{"input":"100","output":"500"},"sales_multiplier":"0.5"}`, "2.148", 1000, 4096},
		{"zero is configured", `{"status":"available","version":"v1","rate_unit":"million_tokens","rates":{"input":"0","output":"0"}}`, "0", 1000, 4096},
		{"missing is not zero", `{"status":"available","version":"v1","rate_unit":"million_tokens","rates":{"input":"100"}}`, "", 1000, 4096},
		{"fixed call", `{"status":"available","version":"v1","rate_unit":"call","rates":{"call":"0.123456789"}}`, "0.123456789", 1000, 4096},
		{"minimum", `{"status":"available","version":"v1","rate_unit":"million_tokens","rates":{"input":"0.001","output":"0.001"},"minimum_charge_points":"0.0002"}`, "0.0002", 1, 1},
		{"unavailable", `{"status":"unavailable","version":"v1","rate_unit":"call","rates":{"call":"2"}}`, "", 1, 1},
		{"invalid decimal", `{"status":"available","version":"v1","rate_unit":"call","rates":{"call":"1/2"}}`, "", 1, 1},
		{"missing version", `{"status":"available","rate_unit":"call","rates":{"call":"1"}}`, "", 1, 1},
		{"opaque tariff", `{"status":"usage_dependent","version":"v1","rate_unit":"usage_dependent","rates":{}}`, "", 1, 1},
		{"negative usage", `{"status":"available","version":"v1","rate_unit":"call","rates":{"call":"1"}}`, "", -1, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := studioDramaTextPrice(json.RawMessage(tc.price), tc.input, tc.output)
			assertStudioDramaPrice(t, got, ok, tc.want)
		})
	}
}

func TestStudioDramaTextOrderedPublicTiers(t *testing.T) {
	price := json.RawMessage(`{"status":"usage_dependent","version":"v2","rate_unit":"million_tokens","rates":{},"tiers":[
		{"conditions":[{"dimension":"input_total","operator":"<","tokens":"272000"}],"otherwise":false,"rate_unit":"million_tokens","rates":{"input":"100","output":"500"}},
		{"conditions":[],"otherwise":true,"rate_unit":"million_tokens","rates":{"input":"200","output":"750"}}
	]}`)
	got, ok := studioDramaTextPrice(price, 271_999, 4096)
	assertStudioDramaPrice(t, got, ok, "29.2479")
	got, ok = studioDramaTextPrice(price, 272_000, 4096)
	assertStudioDramaPrice(t, got, ok, "57.472")
	for _, condition := range []string{
		`{"dimension":"unknown","operator":"<","tokens":"1"}`,
		`{"dimension":"input_total","operator":"==","tokens":"1"}`,
		`{"dimension":"input_total","operator":"<","tokens":"1.5"}`,
	} {
		raw := json.RawMessage(`{"status":"usage_dependent","version":"v1","tiers":[{"conditions":[` + condition + `],"rate_unit":"call","rates":{"call":"9"}},{"otherwise":true,"rate_unit":"call","rates":{"call":"1"}}]}`)
		got, ok = studioDramaTextPrice(raw, 10, 10)
		assertStudioDramaPrice(t, got, ok, "")
	}
	got, ok = studioDramaTextPrice(json.RawMessage(`{"status":"usage_dependent","version":"v1","tiers":[{"conditions":[{"dimension":"output","operator":">=","tokens":"4096"}],"rate_unit":"call","rates":{"call":"2"}}]}`), 10, 4096)
	assertStudioDramaPrice(t, got, ok, "2")
}

func TestStudioDramaTextUnconditionalPublicTier(t *testing.T) {
	for _, tc := range []struct {
		name, price, want string
	}{
		{"fixed call with flat projection", `{"status":"available","version":"fixed-v1","mode":"tiered_expr","rate_unit":"call","rates":{"call":"0.0025"},"tiers":[{"label":"standard","conditions":[],"otherwise":false,"rates":{"call":"0.0025"},"rate_unit":"call"}]}`, "0.0025"},
		{"linear token tier", `{"status":"available","version":"token-v1","mode":"tiered_expr","rate_unit":"million_tokens","rates":{},"tiers":[{"label":"standard","conditions":[],"otherwise":false,"rates":{"input":"100","output":"500"},"rate_unit":"million_tokens"}]}`, "2.148"},
		{"multiple unconditional tiers are ambiguous", `{"status":"available","version":"invalid-v1","rate_unit":"call","rates":{},"tiers":[{"conditions":[],"otherwise":false,"rates":{"call":"1"},"rate_unit":"call"},{"conditions":[],"otherwise":true,"rates":{"call":"2"},"rate_unit":"call"}]}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := studioDramaTextPrice(json.RawMessage(tc.price), 1000, 4096)
			assertStudioDramaPrice(t, got, ok, tc.want)
		})
	}
}

func TestStudioDramaMediaPublishedUnits(t *testing.T) {
	price := json.RawMessage(`{"status":"usage_dependent","version":"p1","sales_multiplier":"0.5","usage_schema":{"image_count":{"type":"number","unit":"count"}},"display_items":[{"basis":"unit","amount":"25","rate_unit":"count","dimension":"image_count","specification":{}}]}`)
	got, ok := studioDramaMediaDisplayPrice(price, map[string]any{"image_count": 12})
	assertStudioDramaPrice(t, got, ok, "300")
	got, ok = studioDramaMediaDisplayPrice(price, map[string]any{})
	assertStudioDramaPrice(t, got, ok, "")
	got, ok = studioDramaMediaDisplayPrice(price, map[string]any{"image_count": -1})
	assertStudioDramaPrice(t, got, ok, "")
	video := json.RawMessage(`{"status":"usage_dependent","version":"v1","usage_schema":{"completion_tokens":{"type":"number","unit":"token"},"resolution":{"enum":["720p","1080p"]},"video_input":{"enum":["none","video"]}},"display_items":[{"basis":"unit","amount":"4600","rate_unit":"million_tokens","dimension":"completion_tokens","specification":{"resolution":"720p","video_input":"none"}},{"basis":"unit","amount":"2800","rate_unit":"million_tokens","dimension":"completion_tokens","specification":{"resolution":"720p","video_input":"video"}}]}`)
	facts := map[string]any{"completion_tokens": json.Number("10000"), "resolution": "720p", "video_input": "none"}
	got, ok = studioDramaMediaDisplayPrice(video, facts)
	assertStudioDramaPrice(t, got, ok, "46")
	facts["video_input"] = "video"
	got, ok = studioDramaMediaDisplayPrice(video, facts)
	assertStudioDramaPrice(t, got, ok, "28")
	delete(facts, "completion_tokens")
	facts["duration"] = 10
	got, ok = studioDramaMediaDisplayPrice(video, facts)
	assertStudioDramaPrice(t, got, ok, "")
}

func TestStudioDramaMediaExamplesRequireExactUsage(t *testing.T) {
	price := json.RawMessage(`{"status":"usage_dependent","version":"v1","usage_schema":{"seconds":{"type":"number","unit":"second"},"audio":{"type":"boolean"}},"display_items":[{"basis":"example","amount":"7","rate_unit":"call","specification":{"audio":false},"usage":{"seconds":1,"audio":false}}]}`)
	for _, tc := range []struct {
		seconds any
		want    string
	}{{1, "7"}, {json.Number("1.0"), "7"}, {10, ""}} {
		got, ok := studioDramaMediaDisplayPrice(price, map[string]any{"seconds": tc.seconds, "audio": false})
		assertStudioDramaPrice(t, got, ok, tc.want)
	}
	got, ok := studioDramaMediaDisplayPrice(price, map[string]any{"seconds": 1, "audio": true})
	assertStudioDramaPrice(t, got, ok, "")
	conflict := json.RawMessage(`{"status":"available","version":"v1","display_items":[{"basis":"unit","amount":"1","rate_unit":"call","dimension":"call","specification":{}},{"basis":"unit","amount":"2","rate_unit":"call","dimension":"call","specification":{}}]}`)
	got, ok = studioDramaMediaDisplayPrice(conflict, nil)
	assertStudioDramaPrice(t, got, ok, "")
}

func assertStudioDramaPrice(t *testing.T, got *big.Rat, ok bool, expected string) {
	t.Helper()
	if expected == "" {
		if ok || got != nil {
			t.Fatalf("unpriced usage returned %v, %v", got, ok)
		}
		return
	}
	want, valid := new(big.Rat).SetString(expected)
	if !valid || !ok || got == nil || got.Cmp(want) != 0 {
		t.Fatalf("price got %v, %v; want %s", got, ok, expected)
	}
}
