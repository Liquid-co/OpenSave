//go:build linux

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The browser engine reads controllers on Linux through libmanette, which
// leaves out every one of Valve's: the Steam Deck's own controls, and the
// virtual one Steam makes of any controller for the games it runs. That one is
// all there is in the Deck's Game Mode, so no button did anything there.
//
// So the app reads Valve's itself, from the kernel. Any other kind is still
// the engine's, and with one of those connected so is everything: Steam's
// virtual one is then most often the same controller a second time.

const (
	// padLook is how often a controller is looked for.
	padLook = time.Second
	// padRead is how often one is read: about once a frame.
	padRead = 16 * time.Millisecond

	valve = 0x28de
)

// padWatcher reads controllers while the page wants them read.
type padWatcher struct {
	reader padReader

	mu     sync.Mutex
	orders chan bool // nil until the page first wants them read
}

func newPadWatcher(tell func(padReport)) *padWatcher {
	return &padWatcher{reader: padReader{find: func() []padDevice { return findPads("/dev/input") }, tell: tell}}
}

func (w *padWatcher) watch(on bool) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.orders == nil {
		if !on {
			return true
		}
		w.orders = make(chan bool)
		go w.reader.run(w.orders)
	}
	w.orders <- on
	return true
}

// padDevice is a controller, open.
type padDevice interface {
	path() string
	valves() bool
	// read is what is pressed on it; false once it has gone.
	read() (padState, bool)
	close()
}

// padReader does the reading, all of it on one goroutine. Nothing is open
// while the page does not want controllers read.
type padReader struct {
	find func() []padDevice
	tell func(padReport)

	on     bool
	pads   []padDevice // Valve's, when there is no other kind
	looked time.Time
	said   padReport
}

func (r *padReader) run(orders <-chan bool) {
	next := time.NewTimer(0)
	next.Stop()
	for {
		select {
		case on := <-orders:
			r.order(on)
		case <-next.C:
		}
		if wait := r.turn(time.Now()); wait > 0 {
			next.Reset(wait)
		} else {
			next.Stop()
		}
	}
}

func (r *padReader) order(on bool) {
	r.on = on
	// A page that asks wants to hear how things are now, whatever was said
	// before: it may have been loaded again.
	r.said, r.looked = padReport{}, time.Time{}
}

// turn looks for controllers, reads those that are open, tells the page what
// changed, and says how long to wait before the next; 0 for until the page
// says something.
func (r *padReader) turn(now time.Time) time.Duration {
	if !r.on {
		r.let()
		return 0
	}
	if now.Sub(r.looked) >= padLook {
		r.looked = now
		r.look()
	}
	// What is pressed on all of them together, so any can be used.
	rep := padReport{From: padsApp}
	r.pads = slices.DeleteFunc(r.pads, func(p padDevice) bool {
		state, ok := p.read()
		if !ok {
			p.close()
			return true
		}
		rep.add(state)
		return false
	})
	if len(r.pads) == 0 {
		// The engine waits for one of another kind to arrive.
		r.say(padReport{From: padsBrowser})
		return padLook
	}
	r.say(rep)
	return padRead
}

// look opens the controllers there are now, and closes those not to be read.
func (r *padReader) look() {
	found := r.find()
	others := slices.ContainsFunc(found, func(p padDevice) bool { return !p.valves() })
	open := r.pads[:0:0]
	for _, p := range found {
		have := slices.IndexFunc(r.pads, func(o padDevice) bool { return o.path() == p.path() })
		switch {
		case others:
			p.close()
		case have >= 0: // the one already open stays, unless it has gone
			p.close()
			open = append(open, r.pads[have])
		default:
			open = append(open, p)
		}
	}
	for _, p := range r.pads {
		if !slices.Contains(open, p) {
			p.close()
		}
	}
	r.pads = open
}

func (r *padReader) let() {
	for _, p := range r.pads {
		p.close()
	}
	r.pads = nil
}

func (r *padReader) say(rep padReport) {
	if rep != r.said {
		r.said = rep
		r.tell(rep)
	}
}

// padState is what the kernel says of a controller: the keys down, and where
// each axis is within its range.
type padState struct {
	keys keyBits
	axes map[uint16]axisInfo
}

// axisInfo is the kernel's struct input_absinfo.
type axisInfo struct{ Value, Min, Max, Fuzz, Flat, Resolution int32 }

// The kernel's codes (linux/input-event-codes.h).
const (
	evKey, evAbs = 1, 3
	keyMax       = 0x2ff

	btnA                       = 0x130
	absX, absY, absZ           = 0, 1, 2
	absRX, absRY, absRZ        = 3, 4, 5
	absHat0X, absHat0Y  uint16 = 16, 17
)

type keyBits [keyMax/8 + 1]byte

func (k *keyBits) has(code int) bool { return k[code/8]&(1<<(code%8)) != 0 }

// padKeys is the browser's number for each button. X and Y are named, not
// placed, by Valve's as by the driver for Xbox controllers.
var padKeys = map[int]int{
	btnA: 0, 0x131: 1, 0x133: 2, 0x134: 3, // A, B, X, Y
	0x136: 4, 0x137: 5, 0x138: padLT, 0x139: padRT, // L1, R1, L2, R2
	0x13a: 8, 0x13b: 9, // View, Menu
	0x13d: 10, 0x13e: 11, // the sticks pressed
	0x220: 12, 0x221: 13, 0x222: 14, 0x223: 15, // the D-pad: up, down, left, right
}

func (r *padReport) add(s padState) {
	for code, n := range padKeys {
		if s.keys.has(code) {
			r.Buttons |= 1 << n
		}
	}
	// The virtual one has its D-pad as an axis of three places, and its
	// triggers as axes. On the Deck's own controls those are the touchpads.
	for _, d := range []struct {
		axis       uint16
		less, more int
	}{{absHat0X, 14, 15}, {absHat0Y, 12, 13}} {
		if a, ok := s.axes[d.axis]; ok && a.Min == -1 && a.Max == 1 {
			switch {
			case a.Value < 0:
				r.Buttons |= 1 << d.less
			case a.Value > 0:
				r.Buttons |= 1 << d.more
			}
		}
	}
	for axis, n := range map[uint16]int{absZ: padLT, absRZ: padRT} {
		if a, ok := s.axes[axis]; ok && a.Min == 0 && a.Max > 0 && float64(a.Value)/float64(a.Max) > triggerDown {
			r.Buttons |= 1 << n
		}
	}
	for i, axis := range []uint16{absX, absY, absRX, absRY} {
		a, ok := s.axes[axis]
		if !ok || a.Max <= a.Min {
			continue
		}
		mid := (float64(a.Min) + float64(a.Max)) / 2
		if t := steadyTilt((float64(a.Value) - mid) / (float64(a.Max) - mid)); max(t, -t) > max(r.Axes[i], -r.Axes[i]) {
			r.Axes[i] = t
		}
	}
}

const (
	padLT, padRT = 6, 7
	// triggerDown is how far a trigger is pulled when it counts as pressed.
	triggerDown = 0.12
)

// eventPad is a controller the kernel has under /dev/input.
type eventPad struct {
	name   string
	fd     int
	vendor uint16
	axes   []uint16 // those it has
}

func (p *eventPad) path() string { return p.name }
func (p *eventPad) valves() bool { return p.vendor == valve }

func (p *eventPad) close() {
	if p.fd >= 0 {
		_ = unix.Close(p.fd)
		p.fd = -1
	}
}

func (p *eventPad) read() (padState, bool) {
	s := padState{axes: make(map[uint16]axisInfo, len(p.axes))}
	if !ask(p.fd, 0x18, unsafe.Pointer(&s.keys), unsafe.Sizeof(s.keys)) {
		return s, false
	}
	for _, axis := range p.axes {
		var a axisInfo
		if !ask(p.fd, 0x40+uintptr(axis), unsafe.Pointer(&a), unsafe.Sizeof(a)) {
			return s, false
		}
		s.axes[axis] = a
	}
	return s, true
}

// findPads opens the controllers in dir, the kernel's folder of them. One that
// may not be opened is not there: in a Flatpak without leave to use devices,
// the folder is not.
func findPads(dir string) []padDevice {
	names, _ := filepath.Glob(filepath.Join(dir, "event*"))
	var pads []padDevice
	for _, name := range names {
		if p := openPad(name); p != nil {
			pads = append(pads, p)
		}
	}
	return pads
}

func openPad(name string) padDevice {
	if !mayBePad(name) {
		return nil
	}
	fd, err := unix.Open(name, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil
	}
	p := &eventPad{name: name, fd: fd}
	var id struct{ Bus, Vendor, Product, Version uint16 }
	var keys keyBits
	var axes [8]byte
	if !ask(fd, 0x02, unsafe.Pointer(&id), unsafe.Sizeof(id)) ||
		!ask(fd, 0x20+evKey, unsafe.Pointer(&keys), unsafe.Sizeof(keys)) ||
		!ask(fd, 0x20+evAbs, unsafe.Pointer(&axes), unsafe.Sizeof(axes)) ||
		!keys.has(btnA) || axes[0]&(1<<absX|1<<absY) != 1<<absX|1<<absY {
		p.close()
		return nil
	}
	p.vendor = id.Vendor
	for _, axis := range []uint16{absX, absY, absZ, absRX, absRY, absRZ, absHat0X, absHat0Y} {
		if axes[axis/8]&(1<<(axis%8)) != 0 {
			p.axes = append(p.axes, axis)
		}
	}
	return p
}

// mayBePad spares keyboards, mice and the rest from being opened every
// second, where the kernel's own description of them can be read.
func mayBePad(name string) bool {
	raw, err := os.ReadFile(filepath.Join("/sys/class/input", filepath.Base(name), "device/capabilities/abs"))
	if err != nil {
		return true
	}
	return strings.TrimSpace(string(raw)) != "0"
}

// ask is an ioctl that reads from an input device: _IOC(_IOC_READ, 'E', nr, size).
func ask(fd int, nr uintptr, into unsafe.Pointer, size uintptr) bool {
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), 2<<30|size<<16|'E'<<8|nr, uintptr(into))
	return errno == 0
}
