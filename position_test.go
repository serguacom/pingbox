package main

import "testing"

func pinnedTo(bucket int64) position { return position{pinned: true, bucket: bucket} }

// At the limit, the pane of these bounds shows buckets 100 to 109.
var wide = bounds{oldest: 100, newest: 1000, slots: 10}

func TestPositionFollowShowsNewest(t *testing.T) {
	var p position
	if got := p.anchor(wide); got != 1000 {
		t.Errorf("anchor = %d, want 1000", got)
	}
	later := wide
	later.newest = 1005
	if got := p.anchor(later); got != 1005 {
		t.Errorf("anchor after newest increases = %d, want 1005", got)
	}
}

func TestPositionMoveFromFollowPins(t *testing.T) {
	p := position{}.move(-1, wide)
	if p != pinnedTo(999) {
		t.Fatalf("position = %+v, want pinned to 999", p)
	}
	later := wide
	later.newest = 1005
	if got := p.anchor(later); got != 999 {
		t.Errorf("anchor after newest increases = %d, want 999", got)
	}
}

func TestPositionMoveToNewestFollows(t *testing.T) {
	cases := []struct {
		name string
		from position
		d    int64
	}{
		{"one step", pinnedTo(999), 1},
		{"past newest", pinnedTo(950), 60},
		{"past newest from follow", position{}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.from.move(tc.d, wide); got != (position{}) {
				t.Errorf("position = %+v, want follow", got)
			}
		})
	}
}

func TestPositionMoveAndHomeStopAtLow(t *testing.T) {
	low := int64(109) // oldest + slots - 1
	if got := pinnedTo(200).move(-168, wide); got != pinnedTo(low) {
		t.Errorf("move below low = %+v, want pinned to %d", got, low)
	}
	if got := wide.home(); got != pinnedTo(low) {
		t.Errorf("home = %+v, want pinned to %d", got, low)
	}
}

func TestPositionEndFollows(t *testing.T) {
	if got := wide.end(); got != (position{}) {
		t.Errorf("end = %+v, want follow", got)
	}
}

func TestPositionAllBucketsInPaneFollows(t *testing.T) {
	cases := map[string]bounds{
		"equal":  {oldest: 991, newest: 1000, slots: 10},
		"larger": {oldest: 995, newest: 1000, slots: 10},
	}
	for name, b := range cases {
		t.Run(name, func(t *testing.T) {
			for _, d := range []int64{-1, 1, -168, 168} {
				if got := (position{}).move(d, b); got != (position{}) {
					t.Errorf("move %d = %+v, want follow", d, got)
				}
			}
			if got := b.home(); got != (position{}) {
				t.Errorf("home = %+v, want follow", got)
			}
		})
	}
}

func TestPositionNormalize(t *testing.T) {
	higherLow := bounds{oldest: 150, newest: 1000, slots: 10}
	if got := pinnedTo(120).normalize(higherLow); got != pinnedTo(159) {
		t.Errorf("below a higher low = %+v, want pinned to 159", got)
	}
	lowIsNewest := bounds{oldest: 995, newest: 1000, slots: 10}
	if got := pinnedTo(997).normalize(lowIsNewest); got != (position{}) {
		t.Errorf("with low equal to newest = %+v, want follow", got)
	}
	if got := pinnedTo(500).normalize(wide); got != pinnedTo(500) {
		t.Errorf("in range = %+v, want pinned to 500", got)
	}
}

func TestPositionSlotsBelowOneAreOne(t *testing.T) {
	for _, slots := range []int{1, 0, -2} {
		b := bounds{oldest: 100, newest: 1000, slots: slots}
		if got := b.home(); got != pinnedTo(100) {
			t.Errorf("slots %d: home = %+v, want pinned to 100", slots, got)
		}
	}
}
