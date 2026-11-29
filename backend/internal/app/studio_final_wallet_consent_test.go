package app

import (
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

func TestStudioNativeFinalWalletBillScope(t *testing.T) {
	task := model.Task{Type: "canvas_video", Provider: "platform", PlatformGenerationRequest: "original-command", ProviderRequestID: "original-task"}
	receipt := platformclient.MediaGeneration{RequestID: "original-command", TaskID: "original-task", ExecutionState: "succeeded", FinalWalletConsent: &platformclient.MediaFinalWalletBill{State: "required", TotalPoints: "25.1234", PriceVersion: "original-price"}}
	if bill := studioFinalBill(&task, receipt); bill == nil || bill.TotalPoints != "25.1234" {
		t.Fatalf("native task bill missing: %+v", bill)
	}
	for _, scenario := range []string{"team", "other-task", "other-request", "image", "failed", "settled", "missing-price", "zero-count-gift"} {
		t.Run(scenario, func(t *testing.T) {
			localTask, localReceipt, localBill := task, receipt, *receipt.FinalWalletConsent
			localReceipt.FinalWalletConsent = &localBill
			switch scenario {
			case "team":
				localTask.PlatformWorkspaceID = "team-original"
			case "other-task":
				localReceipt.TaskID = "different-task"
			case "other-request":
				localReceipt.RequestID = "different-command"
			case "image":
				localTask.Type = "canvas_image"
			case "failed":
				localReceipt.ExecutionState = "failed"
			case "settled":
				localReceipt.FundsState = "settled"
			case "missing-price":
				localBill.PriceVersion = ""
			case "zero-count-gift":
				localReceipt.FundsState, localReceipt.SettledPoints, localReceipt.FinalWalletConsent = "settled", "0", nil
			}
			if got := studioFinalBill(&localTask, localReceipt); got != nil {
				t.Fatalf("unexpected confirmation: %+v", got)
			}
		})
	}
}
