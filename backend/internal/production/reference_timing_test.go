package production

import "testing"

func TestReferenceAwarePartition(t *testing.T) {
	// All cuts cost 12 s and two calls. A cut after the first shot avoids
	// overflowing the first gallery. The remaining shots share one image.
	scenes := []ShotScene{
		{Name: "店", Images: &ShotImageUse{IDs: []string{"a", "b"}, Capacity: 2}},
		{Name: "店", Images: &ShotImageUse{IDs: []string{"c"}, Capacity: 1}},
		{Name: "店", Images: &ShotImageUse{IDs: []string{"c"}, Capacity: 1}},
	}
	for _, tc := range []struct {
		max        int64
		count, cut int
	}{{8000, 2, 1}, {12000, 1, 3}} {
		parts, cost := partitionShots(scenes, []int64{4000, 4000, 4000}, SegmentLimits{MaxMs: tc.max}, nil, 0)
		if cost != 12000 || len(parts) != tc.count || parts[0].End != tc.cut {
			t.Fatalf("cuts=%+v cost=%d", parts, cost)
		}
	}
}
