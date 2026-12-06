package claudecfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"
)

// StopHookTimeout is the timeout, in seconds, of the handler setup writes.
const StopHookTimeout = 10

// shellHookRe recognises a hand-written shell-form handler (D6).
var shellHookRe = regexp.MustCompile(`(^|[\s/\\'"])agent-bus(\.exe)?['"]?\s+hook\s+stop(\s|$)`)

// StopHook describes one agent-bus handler found under hooks.Stop.
type StopHook struct {
	Command string
	Args    []string
	// Exec is true for the exec form (args given), false for a shell string.
	Exec bool
}

type handlerShape struct {
	Type    string   `json:"type"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// recognise reports whether raw is an agent-bus Stop handler (D6).
func recognise(raw json.RawMessage) (StopHook, bool) {
	var h handlerShape
	if err := json.Unmarshal(raw, &h); err != nil {
		return StopHook{}, false
	}
	if h.Type != "" && h.Type != "command" {
		return StopHook{}, false
	}
	if h.Args != nil {
		base := h.Command
		if i := strings.LastIndexAny(base, `/\`); i >= 0 {
			base = base[i+1:]
		}
		if (base == "agent-bus" || base == "agent-bus.exe") && len(h.Args) == 2 && h.Args[0] == "hook" && h.Args[1] == "stop" {
			return StopHook{Command: h.Command, Args: h.Args, Exec: true}, true
		}
		return StopHook{}, false
	}
	if shellHookRe.MatchString(h.Command) {
		return StopHook{Command: h.Command}, true
	}
	return StopHook{}, false
}

type stopGroup struct {
	raw      json.RawMessage // the group as found
	obj      *Object         // nil when the group isn't an object
	handlers []json.RawMessage
}

// loadStop reads settings and returns its root object, the hooks object (nil
// when absent) and the Stop groups.
func loadStop(settings []byte) (root, hooks *Object, groups []stopGroup, err error) {
	root, err = ParseObject(settings)
	if err != nil {
		return nil, nil, nil, err
	}
	hv, ok := root.Get("hooks")
	if !ok || isNull(hv) {
		return root, nil, nil, nil
	}
	hooks, err = ParseObject(hv)
	if err != nil || bytes.HasPrefix(bytes.TrimSpace(hv), []byte("[")) {
		return nil, nil, nil, errors.New(`"hooks" is not a JSON object`)
	}
	sv, ok := hooks.Get("Stop")
	if !ok || isNull(sv) {
		return root, hooks, nil, nil
	}
	var rawGroups []json.RawMessage
	if err := json.Unmarshal(sv, &rawGroups); err != nil {
		return nil, nil, nil, errors.New(`"hooks.Stop" is not a JSON array`)
	}
	for _, g := range rawGroups {
		sg := stopGroup{raw: g}
		if obj, err := ParseObject(g); err == nil && !bytes.HasPrefix(bytes.TrimSpace(g), []byte("null")) {
			sg.obj = obj
			if hv, ok := obj.Get("hooks"); ok {
				_ = json.Unmarshal(hv, &sg.handlers) // not an array: no handlers we can see
			}
		}
		groups = append(groups, sg)
	}
	return root, hooks, groups, nil
}

func isNull(raw json.RawMessage) bool { return string(bytes.TrimSpace(raw)) == "null" }

// FindStopHooks lists the agent-bus handlers under hooks.Stop. A file that is
// not valid JSON, or whose hooks are mis-shaped, is an error.
func FindStopHooks(settings []byte) ([]StopHook, error) {
	_, _, groups, err := loadStop(settings)
	if err != nil {
		return nil, err
	}
	var out []StopHook
	for _, g := range groups {
		for _, h := range g.handlers {
			if sh, ok := recognise(h); ok {
				out = append(out, sh)
			}
		}
	}
	return out, nil
}

// Changes ApplyStopHook reports.
const (
	ChangeNone    = "none"
	ChangeAdded   = "added"
	ChangeUpdated = "updated"
)

func wantedHandler(exe string) map[string]any {
	return map[string]any{"type": "command", "command": exe, "args": []any{"hook", "stop"}, "timeout": float64(StopHookTimeout)}
}

// ShellHookCommand is the shell string of the shell-form handler for exe.
func ShellHookCommand(exe string) string { return ShellQuote(exe) + " hook stop" }

func wantedShellHandler(exe string) map[string]any {
	return map[string]any{"type": "command", "command": ShellHookCommand(exe), "timeout": float64(StopHookTimeout)}
}

// ApplyStopHook makes hooks.Stop hold exactly one agent-bus handler, the exec
// form for exe: the first recognised handler is replaced in place, further
// ones are removed (and a group left empty with them), and with none a new
// group is appended. When nothing needs to change the input bytes come back
// as they are.
func ApplyStopHook(settings []byte, exe string) (out []byte, change string, err error) {
	return applyStopHook(settings, exe, false)
}

// ApplyStopHookShell is ApplyStopHook for a Claude Code whose version is not
// known: an older one runs an exec-form handler without its arguments, so a
// new handler is the shell form (which every version runs), and an existing
// handler, in either form, is kept as it is. Duplicates are still dropped.
func ApplyStopHookShell(settings []byte, exe string) (out []byte, change string, err error) {
	return applyStopHook(settings, exe, true)
}

func applyStopHook(settings []byte, exe string, shellForm bool) (out []byte, change string, err error) {
	root, hooks, groups, err := loadStop(settings)
	if err != nil {
		return nil, "", err
	}
	wanted := wantedHandler(exe)
	if shellForm {
		wanted = wantedShellHandler(exe)
	}
	wantedRaw, err := Marshal(wanted)
	if err != nil {
		return nil, "", err
	}

	changed := false
	found := false
	var newGroups []json.RawMessage
	for _, g := range groups {
		if g.obj == nil {
			newGroups = append(newGroups, g.raw)
			continue
		}
		var kept []json.RawMessage
		touched := false
		for _, h := range g.handlers {
			if _, ok := recognise(h); !ok {
				kept = append(kept, h)
				continue
			}
			touched = true
			if found {
				changed = true // a duplicate is dropped
				continue
			}
			found = true
			if shellForm { // version unknown: keep what is there
				kept = append(kept, h)
				continue
			}
			var cur map[string]any
			if json.Unmarshal(h, &cur) != nil || !reflect.DeepEqual(cur, wanted) {
				changed = true
			}
			kept = append(kept, wantedRaw)
		}
		if !touched {
			newGroups = append(newGroups, g.raw)
			continue
		}
		if len(kept) == 0 {
			changed = true // the group is dropped
			continue
		}
		if len(kept) == len(g.handlers) && !changed {
			newGroups = append(newGroups, g.raw)
			continue
		}
		hr, err := marshalArray(kept)
		if err != nil {
			return nil, "", err
		}
		g.obj.Set("hooks", hr)
		gr, err := g.obj.Compact()
		if err != nil {
			return nil, "", err
		}
		newGroups = append(newGroups, gr)
	}
	change = ChangeUpdated
	if !found {
		g := NewObject()
		hr, err := marshalArray([]json.RawMessage{wantedRaw})
		if err != nil {
			return nil, "", err
		}
		g.Set("hooks", hr)
		gr, err := g.Compact()
		if err != nil {
			return nil, "", err
		}
		newGroups = append(newGroups, gr)
		change = ChangeAdded
	} else if !changed {
		return settings, ChangeNone, nil
	}

	if hooks == nil {
		hooks = NewObject()
	}
	sr, err := marshalArray(newGroups)
	if err != nil {
		return nil, "", err
	}
	hooks.Set("Stop", sr)
	hr, err := hooks.Compact()
	if err != nil {
		return nil, "", err
	}
	root.Set("hooks", hr)
	out, err = root.Encode()
	return out, change, err
}

// RemoveStopHooks deletes every agent-bus handler under hooks.Stop, other
// handlers and events stay, and groups (then the Stop key, then hooks) left
// empty by the removal are dropped. With nothing to remove the input comes
// back as it is and removed is 0.
func RemoveStopHooks(settings []byte) (out []byte, removed int, err error) {
	root, hooks, groups, err := loadStop(settings)
	if err != nil {
		return nil, 0, err
	}
	var newGroups []json.RawMessage
	for _, g := range groups {
		if g.obj == nil {
			newGroups = append(newGroups, g.raw)
			continue
		}
		var kept []json.RawMessage
		n := 0
		for _, h := range g.handlers {
			if _, ok := recognise(h); ok {
				n++
				continue
			}
			kept = append(kept, h)
		}
		if n == 0 {
			newGroups = append(newGroups, g.raw)
			continue
		}
		removed += n
		if len(kept) == 0 {
			continue
		}
		hr, err := marshalArray(kept)
		if err != nil {
			return nil, 0, err
		}
		g.obj.Set("hooks", hr)
		gr, err := g.obj.Compact()
		if err != nil {
			return nil, 0, err
		}
		newGroups = append(newGroups, gr)
	}
	if removed == 0 {
		return settings, 0, nil
	}
	if len(newGroups) == 0 {
		hooks.Delete("Stop")
	} else {
		sr, err := marshalArray(newGroups)
		if err != nil {
			return nil, 0, err
		}
		hooks.Set("Stop", sr)
	}
	if hooks.Len() == 0 {
		root.Delete("hooks")
	} else {
		hr, err := hooks.Compact()
		if err != nil {
			return nil, 0, err
		}
		root.Set("hooks", hr)
	}
	out, err = root.Encode()
	return out, removed, err
}

func marshalArray(items []json.RawMessage) (json.RawMessage, error) {
	if items == nil {
		items = []json.RawMessage{}
	}
	return Marshal(items)
}

// WriteResult says what WriteSettings did.
type WriteResult struct {
	Path    string // the file written (a symlink's target)
	Changed bool
	Backup  string // the backup of the previous content, "" for a new file
}

// WriteSettings writes data to path. Equal bytes are a no-op. A symlink is
// followed and its target written. An existing file is first copied to
// <file>.agent-bus-backup-YYYYMMDD-HHMMSS (mode 0600, never overwritten), then
// the new content goes through a temp file renamed over the target, keeping
// its mode. A missing file is created with mode 0600.
func WriteSettings(path string, data []byte, now time.Time) (WriteResult, error) {
	target := path
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		t, err := filepath.EvalSymlinks(path)
		if err != nil {
			return WriteResult{}, fmt.Errorf("%s is a symlink that cannot be followed: %w", path, err)
		}
		target = t
	}
	res := WriteResult{Path: target}
	mode := os.FileMode(0o600)
	old, err := os.ReadFile(target)
	switch {
	case err == nil:
		if bytes.Equal(old, data) {
			return res, nil
		}
		if fi, err := os.Stat(target); err == nil {
			mode = fi.Mode().Perm()
		}
		b, err := writeBackup(target, old, now)
		if err != nil {
			return res, err
		}
		res.Backup = b
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return res, err
		}
	default:
		return res, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".agent-bus-settings-*")
	if err != nil {
		return res, err
	}
	name := tmp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return res, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return res, err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return res, err
	}
	if err := os.Chmod(name, mode); err != nil {
		cleanup()
		return res, err
	}
	if err := os.Rename(name, target); err != nil {
		cleanup()
		return res, err
	}
	res.Changed = true
	return res, nil
}

func writeBackup(target string, content []byte, now time.Time) (string, error) {
	base := target + ".agent-bus-backup-" + now.Format("20060102-150405")
	for i := 0; i < 100; i++ {
		name := base
		if i > 0 {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := f.Write(content); err != nil {
			_ = f.Close()
			return "", err
		}
		return name, f.Close()
	}
	return "", errors.New("cannot find a free backup name")
}
