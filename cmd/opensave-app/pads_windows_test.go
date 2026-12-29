//go:build windows

package main

import (
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"
)

// The names are as Windows gives them: a maker's and a model's number, and
// IG_ for what XInput reads.
func TestPadAmong(t *testing.T) {
	var (
		adapter   = inputDevice{name: `\\?\HID#VID_045E&PID_02FF&IG_00#8&2d3c6ba5&0&0000#{4d1e55b2-f16f-11cf-88cb-001111000030}`, pad: true}
		bluetooth = inputDevice{name: `\\?\HID#{00001812-0000-1000-8000-00805f9b34fb}&Dev&VID_045e&PID_0b13&REV_0509&0c3526&ig_00#9&2f&0&0000#{4d1e55b2}`, pad: true}
		dualSense = inputDevice{name: `\\?\HID#VID_054C&PID_0CE6&MI_03#8&1b&0&0000#{4d1e55b2}`, pad: true}
		keyboard  = inputDevice{name: `\\?\HID#VID_31E3&PID_1210&MI_01#8&1c&0&0000#{884b96c3}`, desk: true}
		itsPad    = inputDevice{name: `\\?\HID#VID_31E3&PID_1210&MI_02&Col03#8&1c&0&0002#{4d1e55b2}`, pad: true}
		builtIn   = inputDevice{name: `\\?\ACPI#MSFT0001#4&2e1&0#{884b96c3}`, desk: true}
		stick     = inputDevice{name: `\\?\HID#HIDCLASS&Col01#1&2d595ca7&0&0000#{4d1e55b2}`, pad: true}
		headset   = inputDevice{name: `\\?\HID#VID_045E&PID_02FF&IG_00#8&2d3c6ba5&0&0001#{4d1e55b2}`}
	)
	for name, c := range map[string]struct {
		devices []inputDevice
		want    padKind
	}{
		"nothing listed":                                {nil, noPad},
		"a keyboard and a mouse":                        {[]inputDevice{keyboard, builtIn}, noPad},
		"an Xbox controller on the adapter":             {[]inputDevice{keyboard, adapter}, xboxPad},
		"an Xbox controller over Bluetooth":             {[]inputDevice{bluetooth}, xboxPad},
		"a PlayStation controller":                      {[]inputDevice{keyboard, dualSense}, otherPad},
		"both, whichever comes first":                   {[]inputDevice{dualSense, adapter}, xboxPad},
		"both, the other way round":                     {[]inputDevice{adapter, dualSense}, xboxPad},
		"a keyboard that lists a controller of its own": {[]inputDevice{keyboard, itsPad}, noPad},
		"that keyboard, and a real one":                 {[]inputDevice{itsPad, dualSense, keyboard}, otherPad},
		"a joystick without a maker's number":           {[]inputDevice{builtIn, stick}, otherPad},
		"something else on an Xbox controller":          {[]inputDevice{headset}, noPad},
	} {
		if got := padAmong(c.devices); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestXInputAsAStandardGamepad(t *testing.T) {
	for bit, want := range []int{12, 13, 14, 15, 9, 8, 10, 11, 4, 5, -1, -1, 0, 1, 2, 3} {
		var r padReport
		r.add(xinputPad{Buttons: 1 << bit})
		if want < 0 && r.Buttons != 0 || want >= 0 && r.Buttons != 1<<want {
			t.Errorf("XInput's bit %d came out as %b, want button %d", bit, r.Buttons, want)
		}
	}

	var r padReport
	r.add(xinputPad{LeftTrigger: 30, RightTrigger: 31})
	if r.Buttons != 1<<7 {
		t.Errorf("triggers at 30 and 31 came out as %b, want only the right one down", r.Buttons)
	}

	r = padReport{}
	r.add(xinputPad{LX: 32767, LY: 32767, RX: -32768, RY: -32768})
	if want := [4]float64{1, -1, -1, 1}; r.Axes != want {
		t.Errorf("sticks pushed right and up, left and down came out as %v, want %v", r.Axes, want)
	}

	// Two in use: what either has pressed, and the stick pushed furthest.
	r = padReport{}
	r.add(xinputPad{Buttons: 0x1000, LY: -16384})
	r.add(xinputPad{Buttons: 0x2000, LY: 8192})
	if r.Buttons != 0b11 || r.Axes[1] != 0.5 {
		t.Errorf("two controllers came out as %b %v, want A and B down and the stick half down", r.Buttons, r.Axes)
	}
}

// fakePads is a PC with XInput, whose window and controllers a test sets. It
// opens and closes controllers as XInput does: asked about a place where it
// has none open it opens all there are, and it finds that one has gone only
// when asked about it again.
type fakePads struct {
	mu      sync.Mutex
	away    bool // another window is in front
	other   bool // there is a controller XInput does not read
	pads    [xinputPlaces]*xinputPad
	open    [xinputPlaces]bool
	asked   int
	reports []padReport
}

func (f *fakePads) lock() func() { f.mu.Lock(); return f.mu.Unlock }

func (f *fakePads) reader() padReader {
	return padReader{tell: f.tell, sys: padSystem{
		inFront: func() bool { defer f.lock()(); return !f.away },
		find: func() padKind {
			defer f.lock()()
			for _, p := range f.pads {
				if p != nil {
					return xboxPad
				}
			}
			if f.other {
				return otherPad
			}
			return noPad
		},
		ask: func(place int) (xinputPad, bool) {
			defer f.lock()()
			f.asked++
			if !f.open[place] || f.pads[place] == nil {
				for p := range f.open {
					if p == place || !f.open[p] {
						f.open[p] = f.pads[p] != nil
					}
				}
			}
			if !f.open[place] {
				return xinputPad{}, false
			}
			return *f.pads[place], true
		},
	}}
}

func (f *fakePads) tell(r padReport) { defer f.lock()(); f.reports = append(f.reports, r) }

func (f *fakePads) heard() []padReport {
	defer f.lock()()
	r := f.reports
	f.reports = nil
	return r
}

func TestReadingAController(t *testing.T) {
	f := &fakePads{}
	r := f.reader()
	r.order(true)
	now := time.Now()
	turns := func(n int) (wait time.Duration) {
		for range n {
			wait = r.turn(now)
			now = now.Add(wait)
		}
		return wait
	}
	expect := func(what string, want ...padReport) {
		t.Helper()
		if got := f.heard(); !slices.Equal(got, want) {
			t.Errorf("%s: the page heard %+v, want %+v", what, got, want)
		}
	}
	none := padReport{From: padsNone}

	turns(3)
	expect("no controller", none)
	if f.asked != 0 {
		t.Error("XInput was used with no controller there")
	}

	// One is switched on, and from then it is read every frame.
	f.pads[2] = &xinputPad{}
	if wait := turns(1); wait != padRead {
		t.Errorf("a controller is there, and it is read again in %v", wait)
	}
	turns(5)
	expect("switched on", padReport{From: padsApp})
	f.pads[2].Buttons = 0x1000
	turns(5)
	f.pads[2].Buttons = 0
	turns(5)
	expect("A pressed and let go", padReport{From: padsApp, Buttons: 1}, padReport{From: padsApp})
	// A stick at rest that trembles is no news.
	for i := range 20 {
		f.pads[2].LX = int16(i * 200)
		turns(1)
	}
	expect("a trembling stick")

	// A second one works too, noticed within a second; the places without a
	// controller are not asked about in between, which is slow.
	f.asked = 0
	turns(20)
	if f.asked > 20+xinputPlaces {
		t.Errorf("20 frames with one controller asked XInput %d times", f.asked)
	}
	f.pads[0] = &xinputPad{Buttons: 0x2000}
	turns(int(padLook/padRead) + 1)
	expect("a second controller", padReport{From: padsApp, Buttons: 2})
	f.pads[0] = nil
	turns(1)
	expect("the second one gone", padReport{From: padsApp})
	f.pads[2] = nil
	turns(3)
	expect("both gone", none)
	f.pads[1] = &xinputPad{}
	turns(2)
	expect("switched on again", padReport{From: padsApp})

	// Another window in front: nothing of what is pressed there is told, and
	// nothing is left pressed here.
	f.pads[1].Buttons = 0x1000
	turns(1)
	f.away = true
	turns(3)
	f.pads[1].Buttons = 0x2000
	turns(3)
	expect("another window in front", padReport{From: padsApp, Buttons: 1}, none)
	r.order(false)
	turns(3)
	f.pads[1] = nil
	if wait := turns(2); wait != 0 {
		t.Errorf("in the background with no controller, there is another look in %v", wait)
	}
	expect("told to stop")

	// Nor is one looked for there, even with a page that has not noticed.
	f.pads[1], f.asked = &xinputPad{}, 0
	r.order(true)
	turns(20)
	expect("the page mistaken about its window", none)
	if f.asked != 0 {
		t.Errorf("in the background XInput was asked %d times for a controller it did not have open", f.asked)
	}
}

// GitHub #191: a controller on the Xbox Wireless Adapter does not come back
// while something still has it open from before it was switched off. However
// controllers, windows and pages come and go, nothing keeps one open for long
// after it has gone, and none is looked for in the background.
func TestNothingKeepsAControllerThatIsOffOpen(t *testing.T) {
	const soon = padLinger + 50*time.Millisecond
	for seed := range uint64(300) {
		rng := rand.New(rand.NewPCG(seed, 191))
		f := &fakePads{away: true}
		r := f.reader()
		start := time.Now()
		now, next := start, time.Time{} // next is when the reader has its turn; zero for not at all
		var off [xinputPlaces]time.Time
		turn := func() {
			next = time.Time{}
			if wait := r.turn(now); wait > 0 {
				next = now.Add(wait)
			}
		}
		for range 400 {
			event := now.Add(time.Duration(rng.IntN(3000)) * time.Millisecond)
			for !next.IsZero() && next.Before(event) {
				now = next
				turn()
				for p := range f.pads {
					if f.open[p] && f.pads[p] == nil && now.Sub(off[p]) > soon {
						t.Fatalf("seed %d, after %v: controller %d is still open %v after it was switched off",
							seed, now.Sub(start), p, now.Sub(off[p]))
					}
				}
			}
			now = event
			switch p := rng.IntN(xinputPlaces); rng.IntN(5) {
			case 0, 1:
				if f.pads[p] == nil {
					f.pads[p] = &xinputPad{}
				} else {
					f.pads[p], off[p] = nil, now
				}
			case 2: // the page notices the window going, or coming back
				f.away = !f.away
				r.order(!f.away)
				turn()
			case 3: // or it does not
				f.away = !f.away
			case 4: // loaded again
				r.order(!f.away)
				turn()
			}
			if next.IsZero() && f.open != [xinputPlaces]bool{} {
				t.Fatalf("seed %d, after %v: the reader stopped with %v open", seed, now.Sub(start), f.open)
			}
		}
	}
}

func TestAControllerXInputDoesNotRead(t *testing.T) {
	f := &fakePads{other: true}
	r := f.reader()
	r.order(true)
	now := time.Now()
	now = now.Add(r.turn(now))
	if got := f.heard(); !slices.Equal(got, []padReport{{From: padsBrowser}}) || f.asked != 0 {
		t.Errorf("the page heard %+v, and XInput was asked %d times", got, f.asked)
	}
	// An Xbox one beside it is the app's.
	f.pads[0] = &xinputPad{}
	r.turn(now)
	if got := f.heard(); !slices.Equal(got, []padReport{{From: padsApp}}) {
		t.Errorf("with an Xbox controller too, the page heard %+v", got)
	}
}

func TestWatchingStartsAndStops(t *testing.T) {
	f := &fakePads{pads: [xinputPlaces]*xinputPad{{Buttons: 0x1000}}}
	w := &padWatcher{reader: f.reader()}
	report := []padReport{{From: padsApp, Buttons: 1}}
	hears := func(what string) {
		t.Helper()
		var got []padReport
		for end := time.Now().Add(5 * time.Second); len(got) == 0 && time.Now().Before(end); time.Sleep(time.Millisecond) {
			got = f.heard()
		}
		if !slices.Equal(got, report) {
			t.Fatalf("%s: the page heard %+v, want %+v", what, got, report)
		}
	}

	if !w.watch(false) || w.orders != nil {
		t.Error("told to stop before it ever started, the app does not say it reads controllers, or started")
	}
	w.watch(true)
	hears("started")
	w.watch(true)
	hears("asked again, by a page loaded again")
	w.watch(false)
	time.Sleep(3 * padRead)
	if got := f.heard(); len(got) > 0 {
		t.Errorf("stopped, and the page still heard %+v", got)
	}
	w.watch(true)
	hears("started again")
	w.watch(false)
}

// The real calls, on this machine, whatever is plugged into it.
func TestTheRealDeviceListAndXInput(t *testing.T) {
	list := rawInputDevices()
	for _, d := range list {
		dev := d.describe()
		if dev.name == "" {
			t.Errorf("device %+v has no name", d)
		}
		t.Logf("%+v", dev)
	}
	kind := padFinder()()
	t.Logf("%d devices, a controller among them: %v", len(list), kind)

	if err := procXInputGetState.Find(); err != nil {
		t.Skip(err)
	}
	connected := 0
	for place := range xinputPlaces {
		if pad, ok := askXInput(place); ok {
			connected++
			t.Logf("controller %d: %+v", place, pad)
		}
	}
	if connected > 0 && kind != xboxPad {
		t.Errorf("XInput has %d controllers, and none of them is on Windows' list of input devices", connected)
	}
}
