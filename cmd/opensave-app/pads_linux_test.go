//go:build linux

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fakePad struct {
	name          string
	valve, gone   bool
	state         padState
	opened, freed *int
}

func (p *fakePad) path() string           { return p.name }
func (p *fakePad) valves() bool           { return p.valve }
func (p *fakePad) read() (padState, bool) { return p.state, !p.gone }
func (p *fakePad) close()                 { *p.freed++ }

// padDesk is a computer with controllers, and the page that hears of them.
type padDesk struct {
	pads          []fakePad
	opened, freed int
	heard         []padReport
	reader        padReader
	now           time.Time
}

func newPadDesk(pads ...fakePad) *padDesk {
	d := &padDesk{pads: pads, now: time.Unix(100, 0)}
	d.reader = padReader{
		find: func() (found []padDevice) {
			for i := range d.pads {
				p := d.pads[i]
				p.opened, p.freed = &d.opened, &d.freed
				d.opened++
				found = append(found, &p)
			}
			return found
		},
		tell: func(r padReport) { d.heard = append(d.heard, r) },
	}
	return d
}

func (d *padDesk) turn() time.Duration {
	d.now = d.now.Add(padLook)
	return d.reader.turn(d.now)
}

func (d *padDesk) last() padReport {
	if len(d.heard) == 0 {
		return padReport{}
	}
	return d.heard[len(d.heard)-1]
}

func pressing(codes ...int) padState {
	s := padState{axes: map[uint16]axisInfo{}}
	for _, c := range codes {
		s.keys[c/8] |= 1 << (c % 8)
	}
	return s
}

// The Deck's controls and Steam's virtual controller, which the browser engine
// leaves out, are read here; the rest stays the engine's.
func TestValvesControllersAreReadByTheAppAndNoOthers(t *testing.T) {
	steam := fakePad{name: "event5", valve: true, state: pressing(btnA)}
	deck := fakePad{name: "event6", valve: true, state: pressing(0x137)}
	xbox := fakePad{name: "event7", state: pressing(0x131)}
	for name, c := range map[string]struct {
		pads []fakePad
		want padReport
	}{
		"none":                 {nil, padReport{From: padsBrowser}},
		"Steam's virtual one":  {[]fakePad{steam}, padReport{From: padsApp, Buttons: 1 << 0}},
		"both of Valve's":      {[]fakePad{steam, deck}, padReport{From: padsApp, Buttons: 1<<0 | 1<<5}},
		"another kind":         {[]fakePad{xbox}, padReport{From: padsBrowser}},
		"another beside Steam": {[]fakePad{steam, xbox}, padReport{From: padsBrowser}},
	} {
		d := newPadDesk(c.pads...)
		d.reader.order(true)
		d.turn()
		if d.last() != c.want {
			t.Errorf("%s: the page heard %+v, want %+v", name, d.last(), c.want)
		}
		d.reader.order(false)
		if wait := d.turn(); wait != 0 || d.opened != d.freed {
			t.Errorf("%s: with the page not listening, %d of %d are still open and it looks again in %v", name, d.opened-d.freed, d.opened, wait)
		}
	}
}

func TestAControllerThatGoesOrArrivesIsNoticed(t *testing.T) {
	d := newPadDesk(fakePad{name: "event5", valve: true})
	d.reader.order(true)
	if wait := d.turn(); wait != padRead || d.last().From != padsApp {
		t.Fatalf("heard %+v, next look in %v", d.last(), wait)
	}
	heard := len(d.heard)
	d.turn()
	if len(d.heard) != heard {
		t.Error("the page was told of nothing new")
	}
	if d.opened-d.freed != 1 {
		t.Errorf("%d open for one controller", d.opened-d.freed)
	}
	d.pads = nil
	if wait := d.turn(); wait != padLook || d.last().From != padsBrowser || d.opened != d.freed {
		t.Errorf("after it went: heard %+v, %d open, next look in %v", d.last(), d.opened-d.freed, wait)
	}
	d.pads = []fakePad{{name: "event9", valve: true, state: pressing(0x131)}}
	if d.turn(); d.last() != (padReport{From: padsApp, Buttons: 1 << 1}) {
		t.Errorf("after another came: heard %+v", d.last())
	}
}

// How the kernel's names for buttons and axes come out in the browser's.
func TestAControllersStateAsTheBrowserNumbersIt(t *testing.T) {
	stick := func(v int32) axisInfo { return axisInfo{Value: v, Min: -32768, Max: 32767} }
	for name, c := range map[string]struct {
		state padState
		want  padReport
	}{
		"face buttons":   {pressing(btnA, 0x131, 0x133, 0x134), padReport{Buttons: 0b1111}},
		"shoulders":      {pressing(0x136, 0x137, 0x138, 0x139), padReport{Buttons: 0b11110000}},
		"View and Menu":  {pressing(0x13a, 0x13b), padReport{Buttons: 1<<8 | 1<<9}},
		"D-pad as keys":  {pressing(0x220, 0x223), padReport{Buttons: 1<<12 | 1<<15}},
		"D-pad as axes":  {padState{axes: map[uint16]axisInfo{absHat0X: {Value: -1, Min: -1, Max: 1}, absHat0Y: {Value: 1, Min: -1, Max: 1}}}, padReport{Buttons: 1<<14 | 1<<13}},
		"a touchpad":     {padState{axes: map[uint16]axisInfo{absHat0X: {Value: -20000, Min: -32767, Max: 32767}}}, padReport{}},
		"triggers":       {padState{axes: map[uint16]axisInfo{absZ: {Value: 255, Max: 255}, absRZ: {Value: 20, Max: 255}}}, padReport{Buttons: 1 << padLT}},
		"sticks":         {padState{axes: map[uint16]axisInfo{absX: stick(32767), absRY: stick(-32768)}}, padReport{Axes: [4]float64{1, 0, 0, -1}}},
		"sticks at rest": {padState{axes: map[uint16]axisInfo{absX: stick(900), absY: stick(-2000)}}, padReport{}},
	} {
		var got padReport
		got.add(c.state)
		if got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

// A folder with no controllers in it, or none at all, as in a Flatpak without
// leave to use devices.
func TestNoControllersToFind(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "event0"), []byte("not a device"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{dir, filepath.Join(dir, "gone")} {
		if got := findPads(d); len(got) != 0 {
			t.Errorf("found %d controllers in %s", len(got), d)
		}
	}
}
