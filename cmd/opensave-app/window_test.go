package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v2/pkg/options"
)

func TestWindowOpensAtTheUsualSizeWhenNothingIsKept(t *testing.T) {
	for name, content := range map[string]string{
		"no file": "", "not JSON": "{", "nothing in it": "{}", "no sense": `{"width":-4,"height":0}`,
	} {
		file := filepath.Join(t.TempDir(), windowFileName)
		if content != "" {
			if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		m := newWindowMemory(file)
		if w, h := m.size(); w != windowWidth || h != windowHeight || m.startState() != options.Normal {
			t.Errorf("%s: opens at %dx%d, state %v", name, w, h, m.startState())
		}
	}
}

func TestWindowIsKeptAndReadBack(t *testing.T) {
	file := filepath.Join(t.TempDir(), windowFileName)
	left := windowPlace{X: -1200, Y: 40, Width: 1500, Height: 900, DPI: 120}
	newWindowMemory(file).note(left)

	m := newWindowMemory(file)
	if m.left() != left {
		t.Fatalf("read back %+v, left as %+v", m.left(), left)
	}
	// Wails is told the size at 100%, whatever the screen's scale was.
	if w, h := m.size(); w != 1200 || h != 720 {
		t.Errorf("opens at %dx%d, want 1200x720", w, h)
	}
}

func TestWindowKeepsTheSizeToGoBackToWhileMaximised(t *testing.T) {
	file := filepath.Join(t.TempDir(), windowFileName)
	m := newWindowMemory(file)
	small := windowPlace{X: 10, Y: 20, Width: 1100, Height: 700, DPI: 96}
	m.note(small)
	m.note(windowPlace{Maximised: true}) // Linux: what is under it is not known

	m = newWindowMemory(file)
	want := small
	want.Maximised = true
	if m.left() != want || m.startState() != options.Maximised {
		t.Fatalf("kept %+v, want %+v", m.left(), want)
	}
	if w, h := m.size(); w != 1100 || h != 700 {
		t.Errorf("made %dx%d under the maximised window, want 1100x700", w, h)
	}
}

func TestWindowIsWrittenOnlyWhenItChanged(t *testing.T) {
	file := filepath.Join(t.TempDir(), windowFileName)
	m := newWindowMemory(file)
	p := windowPlace{Width: 1000, Height: 700, DPI: 96}
	m.note(p)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	m.note(p)
	if _, err := os.Stat(file); err == nil {
		t.Error("written again though nothing changed")
	}
	p.X = 5
	m.note(p)
	if _, err := os.Stat(file); err != nil {
		t.Error("a move was not kept:", err)
	}
}

func TestWindowNeverSmallerThanItCanBe(t *testing.T) {
	m := newWindowMemory("")
	m.note(windowPlace{Width: 300, Height: 200, DPI: 96})
	m.kept = windowPlace{Width: 300, Height: 200, DPI: 96}
	if w, h := m.size(); w != windowMinWide || h != windowMinHigh {
		t.Errorf("opens at %dx%d", w, h)
	}
}

func TestFitOn(t *testing.T) {
	screen := box{0, 0, 1920, 1040} // a 1080p screen without its taskbar
	left := box{-1920, 0, 0, 1040}  // one to the left of it
	place := func(x, y, w, h int) windowPlace {
		return windowPlace{X: x, Y: y, Width: w, Height: h, DPI: 96}
	}
	for _, c := range []struct {
		name string
		p    windowPlace
		area box
		dpi  int
		want box
	}{
		{"where it was", place(200, 100, 1280, 800), screen, 96, box{200, 100, 1480, 900}},
		{"on the screen to the left", place(-1800, 100, 1280, 800), left, 96, box{-1800, 100, -520, 900}},
		{"partly off the side, still in reach", place(1500, 100, 1280, 800), screen, 96, box{1500, 100, 2780, 900}},
		{"snapped to an edge, a few pixels over", place(-7, -7, 974, 1047), screen, 96, box{-7, -7, 967, 1033}},
		{"off the right edge", place(1900, 100, 1280, 800), screen, 96, box{640, 100, 1920, 900}},
		{"its screen is gone", place(2500, 300, 1280, 800), screen, 96, box{640, 240, 1920, 1040}},
		{"title bar above the screen", place(100, -300, 1280, 800), screen, 96, box{100, 0, 1380, 800}},
		{"title bar under the taskbar", place(100, 1030, 1280, 800), screen, 96, box{100, 240, 1380, 1040}},
		{"larger than the screen now", place(0, 0, 3000, 1800), screen, 96, box{0, 0, 1920, 1040}},
		{"the screen's scale went up", place(100, 100, 1000, 640), screen, 144, box{100, 100, 1600, 1060}},
		{"the first time, in the middle of a small screen", place(43, -40, 1280, 800), box{0, 0, 1366, 720}, 96, box{43, 0, 1323, 720}},
		{"the same on a handheld at 150%", windowPlace{X: 0, Y: -96, Width: 1920, Height: 1200, DPI: 144}, box{0, 0, 1920, 1008}, 144, box{0, 0, 1920, 1008}},
		{"a screen smaller than the least size", place(0, 0, 1280, 800), box{0, 0, 800, 560}, 96, box{0, 0, 800, 560}},
	} {
		if got := fitOn(c.p, c.area, c.dpi); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
