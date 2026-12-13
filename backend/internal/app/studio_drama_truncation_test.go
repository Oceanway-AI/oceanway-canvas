package app

import "testing"

func TestDramaOutputLimitReceipt(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"stop_reason":"max_tokens"}`:                          true,
		`{"choices":[{"finish_reason":"length"}]}`:              true,
		`{"incomplete_details":{"reason":"max_output_tokens"}}`: true,
		`{"stop_reason":"end_turn"}`:                            false,
		`{"text":"max_tokens"}`:                                 false,
		`{"stop_reason":`:                                       false,
	} {
		if dramaStoppedAtOutputLimit([]byte(raw)) != want {
			t.Errorf("unexpected stop classification: %s", raw)
		}
	}
}
