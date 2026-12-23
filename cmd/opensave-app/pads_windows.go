//go:build windows

package main

import (
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// padLook is how often a controller is looked for.
	padLook = time.Second
	// padRead is how often one is read: about once a frame.
	padRead = 16 * time.Millisecond
	// padLinger is how often one is asked about in the background.
	padLinger = 250 * time.Millisecond
)

// padWatcher reads controllers while the page wants them read.
type padWatcher struct {
	reader padReader

	mu     sync.Mutex
	orders chan bool // nil until the page first wants them read
}

func newPadWatcher(tell func(padReport)) *padWatcher {
	return &padWatcher{reader: padReader{sys: windowsPads(), tell: tell}}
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

// padSystem is what the reading stands on; a test puts its own in.
type padSystem struct {
	// inFront says whether OpenSave's window is the one in use.
	inFront func() bool
	// find says what kind of controller there is, and opens none.
	find func() padKind
	// ask is what is pressed on the controller in one of XInput's places;
	// false for none there. XInput closes one that has gone here, and only
	// here; and asked about a place without one it opens all there are.
	ask func(place int) (xinputPad, bool)
}

type padKind int

const (
	noPad    padKind = iota
	xboxPad          // an Xbox controller, or one that passes for one
	otherPad         // another kind, which XInput does not read
)

// xinputPlaces is how many controllers XInput knows at once.
const xinputPlaces = 4

// padReader does the reading, all of it on one goroutine.
//
// XInput keeps a controller open from when it is first asked for, and cannot
// be unloaded: Windows 11's holds on to itself. Left alone it would keep one
// that was switched off open too, which is what a controller on the Xbox
// Wireless Adapter does not come back from. So none is looked for in the
// background, but one that is open is asked about until it has gone.
type padReader struct {
	sys  padSystem
	tell func(padReport)

	on     bool // the page wants controllers read
	open   [xinputPlaces]bool
	kind   padKind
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
	// The page says when its window is no longer in front; looking as well is
	// for a page that could not.
	reading := r.on && r.sys.inFront()
	look := reading && now.Sub(r.looked) >= padLook
	if look {
		r.looked, r.kind = now, r.sys.find()
	}

	// What is pressed on all of them together, so any can be used.
	rep := padReport{From: padsApp}
	ask := func(place int) {
		pad, ok := r.sys.ask(place)
		r.open[place] = ok
		if ok {
			rep.add(pad)
		}
	}
	all := look && r.kind == xboxPad
	for place, open := range r.open {
		if open {
			ask(place)
			// One gone may have made XInput open another.
			all = all || !r.open[place]
		}
	}
	if all {
		for place, open := range r.open {
			if !open {
				ask(place)
			}
		}
	}
	found := slices.Contains(r.open[:], true)

	switch {
	case reading && found:
		r.say(rep)
		return padRead
	case reading && r.kind == otherPad:
		r.say(padReport{From: padsBrowser})
		return padLook
	case reading:
		r.say(padReport{From: padsNone})
		return padLook
	case r.on:
		r.say(padReport{From: padsNone})
		return padLinger
	case found:
		return padLinger
	}
	return 0
}

func (r *padReader) say(rep padReport) {
	if rep != r.said {
		r.said = rep
		r.tell(rep)
	}
}

// xinputPad is XInput's XINPUT_GAMEPAD.
type xinputPad struct {
	Buttons                   uint16
	LeftTrigger, RightTrigger uint8
	LX, LY, RX, RY            int16
}

// xinputButtons is the browser's number for each of XInput's button bits,
// the lowest first; -1 for the two it does not use.
var xinputButtons = [16]int{
	12, 13, 14, 15, // the D-pad: up, down, left, right
	9, 8, // Menu, View
	10, 11, // the sticks pressed
	4, 5, // LB, RB
	-1, -1,
	0, 1, 2, 3, // A, B, X, Y
}

const (
	padLT, padRT = 6, 7
	// triggerDown is XInput's own threshold for a trigger counting as pressed.
	triggerDown = 30
	// stickRest is how far from the middle a stick at rest may lie. It is
	// below what the page takes for a movement, and keeps a stick that
	// trembles there from sending reports all the time.
	stickRest = 0.15
	// stickSteps is how finely a stick is told, for the same reason.
	stickSteps = 50
)

func (r *padReport) add(p xinputPad) {
	for bit, n := range xinputButtons {
		if n >= 0 && p.Buttons&(1<<bit) != 0 {
			r.Buttons |= 1 << n
		}
	}
	if p.LeftTrigger > triggerDown {
		r.Buttons |= 1 << padLT
	}
	if p.RightTrigger > triggerDown {
		r.Buttons |= 1 << padRT
	}
	// XInput has up as positive; browsers have down.
	for i, v := range [4]float64{tilt(p.LX), -tilt(p.LY), tilt(p.RX), -tilt(p.RY)} {
		if math.Abs(v) > math.Abs(r.Axes[i]) {
			r.Axes[i] = v
		}
	}
}

func tilt(v int16) float64 {
	t := max(float64(v)/math.MaxInt16, -1)
	if math.Abs(t) < stickRest {
		return 0
	}
	return math.Round(t*stickSteps) / stickSteps
}

func windowsPads() padSystem {
	return padSystem{inFront: windowInFront, find: padFinder(), ask: askXInput}
}

func windowInFront() bool {
	hwnd := windows.GetForegroundWindow()
	if hwnd == 0 {
		return false
	}
	var pid uint32
	_, _ = windows.GetWindowThreadProcessId(hwnd, &pid)
	return pid == uint32(os.Getpid())
}

// procXInputGetState loads XInput when it is first used.
var procXInputGetState = windows.NewLazySystemDLL("xinput1_4.dll").NewProc("XInputGetState")

func askXInput(place int) (xinputPad, bool) {
	var state struct { // XINPUT_STATE
		packet uint32
		pad    xinputPad
	}
	ret, _, _ := procXInputGetState.Call(uintptr(place), uintptr(unsafe.Pointer(&state)))
	return state.pad, ret == 0
}

// inputDevice is an input device as Windows lists it.
type inputDevice struct {
	name string
	desk bool // a keyboard or a mouse
	pad  bool // says it is a game controller
}

// inputModel finds the maker and model in a device's name: VID_045E&PID_02FF
// on a cable or an adapter, VID&02045e_PID&02e0 over Bluetooth.
var inputModel = regexp.MustCompile(`VID[_&][0-9A-F]+[_&]PID[_&][0-9A-F]+`)

// padAmong says which kind of controller there is among the devices listed.
func padAmong(devices []inputDevice) padKind {
	desk := map[string]bool{}
	for _, d := range devices {
		if d.desk {
			desk[inputModel.FindString(strings.ToUpper(d.name))] = true
		}
	}
	found := noPad
	for _, d := range devices {
		name := strings.ToUpper(d.name)
		switch model := inputModel.FindString(name); {
		case !d.pad:
		case strings.Contains(name, "IG_"):
			// What Microsoft says to tell one that XInput reads by.
			return xboxPad
		case model != "" && desk[model]:
			// Some keyboards and mice list a game controller too. Nobody plays
			// on that one, and it is always there.
		default:
			found = otherPad
		}
	}
	return found
}

var (
	procRawInputDeviceList = user32.NewProc("GetRawInputDeviceList")
	procRawInputDeviceInfo = user32.NewProc("GetRawInputDeviceInfoW")
)

// padFinder looks for a controller in Windows' own list of input devices,
// which opens none of them. The devices' names are read only when the list
// has changed.
func padFinder() func() padKind {
	var last []rawInputDevice
	kind := noPad
	return func() padKind {
		if list := rawInputDevices(); !slices.Equal(list, last) {
			devices := make([]inputDevice, len(list))
			for i, d := range list {
				devices[i] = d.describe()
			}
			last, kind = list, padAmong(devices)
			if kind == xboxPad && procXInputGetState.Find() != nil {
				kind = otherPad // no XInput on this PC: the browser engine it is
			}
		}
		return kind
	}
}

// rawInputDevice is Windows' RAWINPUTDEVICELIST.
type rawInputDevice struct {
	handle uintptr
	kind   uint32 // 0 a mouse, 1 a keyboard, 2 anything else
}

func rawInputDevices() []rawInputDevice {
	const size = unsafe.Sizeof(rawInputDevice{})
	for range 3 { // one plugged in between the two questions makes the list too short
		var n uint32
		_, _, _ = procRawInputDeviceList.Call(0, uintptr(unsafe.Pointer(&n)), size)
		if n == 0 {
			return nil
		}
		list := make([]rawInputDevice, n)
		got, _, _ := procRawInputDeviceList.Call(uintptr(unsafe.Pointer(&list[0])), uintptr(unsafe.Pointer(&n)), size)
		if got := int32(got); got >= 0 {
			return list[:got]
		}
	}
	return nil
}

const (
	ridiDeviceName = 0x20000007
	ridiDeviceInfo = 0x2000000b
)

func (d rawInputDevice) describe() inputDevice {
	dev := inputDevice{name: d.name(), desk: d.kind < 2}
	if !dev.desk {
		// RID_DEVICE_INFO, as it is for anything but a mouse or a keyboard.
		var info struct {
			size, kind              uint32
			vendor, product, number uint32
			usagePage, usage        uint16
			_                       [8]byte // up to the size of a keyboard's
		}
		info.size = uint32(unsafe.Sizeof(info))
		n := info.size
		got, _, _ := procRawInputDeviceInfo.Call(d.handle, ridiDeviceInfo, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&n)))
		// Generic desktop controls: 4 is a joystick, 5 a gamepad.
		dev.pad = int32(got) > 0 && info.usagePage == 1 && (info.usage == 4 || info.usage == 5)
	}
	return dev
}

func (d rawInputDevice) name() string {
	var n uint32
	_, _, _ = procRawInputDeviceInfo.Call(d.handle, ridiDeviceName, 0, uintptr(unsafe.Pointer(&n)))
	if n == 0 {
		return ""
	}
	name := make([]uint16, n)
	got, _, _ := procRawInputDeviceInfo.Call(d.handle, ridiDeviceName, uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&n)))
	if int32(got) <= 0 {
		return ""
	}
	return windows.UTF16ToString(name)
}
