package app

import "testing"

func TestSuiteProjectionUsesActualSourceSlotsAndCurrentFixedMedia(t *testing.T) {
	for _, product := range []string{"drama", "commerce"} {
		t.Run(product, func(t *testing.T) {
			s, _, in := suiteSlotFixture(t, product)
			slots, _, err := s.suiteProjectSlots(t.Context(), in.UserID, in.Target.Project)
			if err != nil || len(slots) == 0 {
				t.Fatal("source snapshot missing", err)
			}
			var target *SuiteSlotView
			for i := range slots {
				if slots[i].Target.ShotID == in.Target.ShotID {
					target = &slots[i]
					break
				}
			}
			if target == nil || target.Baseline != in.Baseline || target.Current != nil {
				t.Fatalf("wrong initial baseline: %+v", target)
			}
			if product == "commerce" && (target.Target.TargetProductID != "product-a" || len(target.SkuIDs) != 1 || target.SkuIDs[0] != "sku-a") {
				t.Fatal("invented product/SKU")
			}
			adoption, _, err := s.commitSuiteSlot(t.Context(), in)
			if err != nil {
				t.Fatal(err)
			}
			slots, _, err = s.suiteProjectSlots(t.Context(), in.UserID, in.Target.Project)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, slot := range slots {
				if slot.Current != nil && slot.Current.ID == adoption.ID {
					found = true
					if slot.Current.ResourceID != in.ResourceID || slot.Current.VersionID != in.Media.VersionID || slot.Baseline.SlotRevision != 1 {
						t.Fatal("wrong fixed current")
					}
				}
			}
			if !found {
				t.Fatal("current not projected")
			}
			if _, _, err = s.suiteProjectSlots(t.Context(), "202", in.Target.Project); err == nil {
				t.Fatal("foreign source projected")
			}
		})
	}
}
