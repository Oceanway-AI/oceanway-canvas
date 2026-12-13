package app

import (
	"encoding/json"
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

func TestDramaCommandRejectionRetainsOnlyRecoveryMetadata(t *testing.T) {
	details := dramaCommandRejectionDetails(map[string]any{"confirmText": "删除第 2 集", "objectType": "episode", "objectId": "episode-2", "expectedRevision": int64(3), "currentRevision": int64(4), "reloadPath": "/dramas/work", "cookie": "private", "prompt": "private", "commandId": "forged", "admitted": true})
	raw, err := json.Marshal(dramaCommandRejection{Status: 409, Reason: "drama_episode_confirm_required", Message: "请确认", Details: details})
	if err != nil {
		t.Fatal(err)
	}
	err = readDramaCommandRejection(&model.DramaCommand{CommandID: "original", Operation: "episode.delete", State: model.DramaCommandRejected, ResultJSON: string(raw)})
	var failure *AppError
	if !errors.As(err, &failure) || failure.Details["confirmText"] != "删除第 2 集" || failure.Details["commandId"] != "original" || failure.Details["admitted"] != false || failure.Details["currentRevision"] != float64(4) {
		t.Fatalf("recovered rejection = %+v", failure)
	}
	for _, key := range []string{"cookie", "prompt"} {
		if _, ok := failure.Details[key]; ok {
			t.Fatalf("rejection retained %s", key)
		}
	}
}
