package trial

import (
	"testing"
	"time"
)

func TestTicks(t *testing.T) {
	if Ticks(30*time.Second, 156_250_000) != 4_687_500_000 {
		t.Error("30 s")
	}
	if Ticks(300*time.Second, 322_265_625) != 96_679_687_500 {
		t.Error("300 s ở 322 MHz")
	}
	if Ticks(-1, 1) != 0 || TicksToDuration(156_250_000, 156_250_000) != time.Second {
		t.Error("biên")
	}
	c := &Controller{}
	seen := map[uint8]bool{}
	for i := 0; i < 600; i++ {
		id := c.NextTrialID()
		if id == 0 {
			t.Fatal("trial_id 0")
		}
		seen[id] = true
	}
	if len(seen) != 255 {
		t.Errorf("%d id", len(seen))
	}
}
