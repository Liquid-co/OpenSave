package main

// Two interfaces ship in this build: the new one, which everyone starts on,
// and the classic one, which OpenSave shipped before it. Settings leads from
// either to the other.
//
// They are two faces of the same app. Both talk to the same daemon, so games,
// saves, devices and every setting kept there are the same in either; and
// what each keeps in the window's own storage (appearance, the library's
// view, the language, what notifications were seen) is kept under the same
// names, so a choice made in one is there in the other. Switching changes how
// OpenSave looks and nothing else.
//
// Which one is in use is kept in a file in OpenSave's folder rather than in
// the database or the window's storage: the window asks for its page before
// the daemon has opened the database, and the page served decides which
// interface that is.
//
// Under `wails dev` the page comes from Vite's dev server, not from here, so
// the switch there changes nothing: run `npm run dev:classic` to work on the
// classic one in a browser.

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/opensave/opensave/internal/config"
)

//go:embed all:frontend/dist
var newAssets embed.FS

//go:embed all:frontend/dist-classic
var classicAssets embed.FS

const (
	interfaceClassic = "classic"
	interfaceNew     = "new"
	// defaultInterface is the one a new install, or one that never chose,
	// starts on. A choice made in Settings is kept through updates.
	defaultInterface = interfaceNew
	// interfaceFileName holds the interface chosen, one word, in OpenSave's
	// folder (.opensave), beside last-version.
	interfaceFileName = "interface"
)

// interfaces is the page the window is served: the files of whichever
// interface is in use. It is the asset server's fs.FS, so a switch takes
// effect at the window's next request, which the reload after it makes.
type interfaces struct {
	mu      sync.RWMutex
	current string
	// file is where the choice is kept; "" when OpenSave's folder could not
	// be found, and then a choice lasts until the app closes.
	file string
	// files is each interface's built files, rooted at its index.html.
	files map[string]fs.FS
	// built is the interfaces this build has. A build made without one (a
	// plain `go build` with only a stub folder) offers only the other.
	built map[string]bool
}

// loadInterfaces finds OpenSave's folder the way the daemon does and reads
// the interface chosen there.
func loadInterfaces() *interfaces {
	file := ""
	if paths, err := config.Resolve(); err == nil {
		file = filepath.Join(paths.HomeDir, interfaceFileName)
	}
	return newInterfaces(file, map[string]fs.FS{
		interfaceNew:     subOrEmpty(newAssets, "frontend/dist"),
		interfaceClassic: subOrEmpty(classicAssets, "frontend/dist-classic"),
	})
}

func subOrEmpty(f embed.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		return f
	}
	return sub
}

func newInterfaces(file string, files map[string]fs.FS) *interfaces {
	ui := &interfaces{file: file, files: files, built: map[string]bool{}}
	for name, f := range files {
		if _, err := fs.Stat(f, "index.html"); err == nil {
			ui.built[name] = true
		}
	}
	ui.current = ui.pick(readInterfaceFile(file))
	return ui
}

// pick is the interface to show when `wanted` was asked for: it, if this
// build has it; else the default; else whichever this build does have.
func (ui *interfaces) pick(wanted string) string {
	if ui.built[wanted] {
		return wanted
	}
	if ui.built[defaultInterface] {
		return defaultInterface
	}
	for _, name := range []string{interfaceNew, interfaceClassic} {
		if ui.built[name] {
			return name
		}
	}
	// Neither is built: serve the new one's folder, so the asset server
	// fails the way it always has, saying index.html is missing.
	return interfaceNew
}

// readInterfaceFile is the interface kept in file, or "" when there is none
// or it holds something else.
func readInterfaceFile(file string) string {
	if file == "" {
		return ""
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	switch name := strings.TrimSpace(string(raw)); name {
	case interfaceClassic, interfaceNew:
		return name
	}
	return ""
}

// Open serves a file of the interface in use.
func (ui *interfaces) Open(name string) (fs.File, error) {
	ui.mu.RLock()
	f := ui.files[ui.current]
	ui.mu.RUnlock()
	if f == nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return f.Open(name)
}

// Current is the interface in use.
func (ui *interfaces) Current() string {
	ui.mu.RLock()
	defer ui.mu.RUnlock()
	return ui.current
}

// Available is the interfaces this build has, classic first.
func (ui *interfaces) Available() []string {
	out := []string{}
	for _, name := range []string{interfaceClassic, interfaceNew} {
		if ui.built[name] {
			out = append(out, name)
		}
	}
	return out
}

// errNoSuchInterface is a switch to an interface this build does not have.
var errNoSuchInterface = errors.New("this build of OpenSave does not have that interface")

// Use switches to the interface named and keeps the choice. The choice is
// written before it takes effect, so a window that reloads into it is never
// on one the next launch would not show; if it cannot be written, nothing
// changes.
func (ui *interfaces) Use(name string) error {
	if !ui.built[name] {
		return errNoSuchInterface
	}
	ui.mu.Lock()
	defer ui.mu.Unlock()
	if ui.file != "" {
		if err := writeFileAtomic(ui.file, []byte(name+"\n")); err != nil {
			return fmt.Errorf("could not keep the choice of interface: %w", err)
		}
	}
	ui.current = name
	return nil
}

// writeFileAtomic replaces file with data, never leaving it half written.
func writeFileAtomic(file string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(file), "."+filepath.Base(file)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}
