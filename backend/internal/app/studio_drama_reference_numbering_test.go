package app

import "testing"

func TestStudioNativeDramaPromptKeepsAssetIdentity(t *testing.T) {
	input := canvasGenerationInput{ReferenceImages: []providerMedia{
		{ID: "first-frame", Role: "reference_image"}, {ID: "cast:scene"}, {ID: "cast:hero"},
	}, Metadata: map[string]any{dramaReferenceBindingsKey: []dramaReferenceBinding{
		{Label: "参考图1", MediaID: "cast:hero"}, {Label: "参考图9", MediaID: "cast:scene"}, {Label: dramaTailReferenceLabel, MediaID: "first-frame"},
	}}}
	prompt := "参考图1站在参考图9里，以" + dramaTailReferenceLabel + "接续。"
	got, err := studioNativeDramaPrompt(prompt, input)
	if err != nil || got != "参考图3站在参考图2里，以参考图1接续。" {
		t.Fatalf("asset labels shifted: %q %v", got, err)
	}
	input.ReferenceImages[0].Role = "first_frame"
	input.Metadata[dramaReferenceBindingsKey] = []dramaReferenceBinding{{Label: "参考图1", MediaID: "cast:hero"}, {Label: "参考图9", MediaID: "cast:scene"}}
	got, err = studioNativeDramaPrompt("参考图1站在参考图9里。", input)
	if err != nil || got != "参考图2站在参考图1里。" {
		t.Fatalf("frame-only image consumed a reference index: %q %v", got, err)
	}
	input.ReferenceImages = input.ReferenceImages[:2]
	if _, err = studioNativeDramaPrompt(prompt, input); err == nil {
		t.Fatal("missing asset must fail before generation")
	}
	input.Metadata = nil
	got, err = studioNativeDramaPrompt(prompt, input)
	if err != nil || got != prompt {
		t.Fatal("non-drama prompt changed")
	}
}
