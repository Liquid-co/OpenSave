package daemon

import (
	"testing"
	"time"
)

// An offer is announced once, so one that comes too soon after a scan must
// still be looked for: when the wait is over. Not after Stop.
func TestOfferScan_TooSoonIsPutOffNotDropped(t *testing.T) {
	was := offerScanEvery
	offerScanEvery = 100 * time.Millisecond
	defer func() { offerScanEvery = was }()
	d := newTestDaemon(t)
	last := func() time.Time {
		d.offerScanMu.Lock()
		defer d.offerScanMu.Unlock()
		return d.lastOfferScan
	}
	just := time.Now()
	d.offerScanMu.Lock()
	d.lastOfferScan = just
	d.offerScanMu.Unlock()

	d.scanForOffer()
	if !last().Equal(just) {
		t.Fatal("scanned again at once")
	}
	for end := time.Now().Add(10 * time.Second); last().Equal(just); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the scan put off never ran")
		}
	}
	for running := true; running; time.Sleep(5 * time.Millisecond) {
		d.offerScanMu.Lock()
		running = d.offerScanRunning
		d.offerScanMu.Unlock()
	}

	d.stopOfferScans()
	before := last()
	time.Sleep(2 * offerScanEvery)
	d.scanForOffer()
	if !last().Equal(before) {
		t.Error("a scan started after Stop")
	}
}
