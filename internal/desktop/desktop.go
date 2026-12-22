// Package desktop reads and writes freedesktop Desktop Entry files while
// preserving their layout (comments, blank lines, key order).
package desktop

import (
	"errors"
	"strings"
)

// MainGroup is the mandatory group of a Desktop Entry file.
const MainGroup = "Desktop Entry"

type line struct {
	text  string // raw line, used for comments, blanks and group headers
	group string // group the line belongs to
	key   string // non-empty for key=value lines
	value string
}

// File is a parsed Desktop Entry file.
type File struct {
	lines []line
}

// Parse parses data. It fails if there is no [Desktop Entry] group.
func Parse(data []byte) (*File, error) {
	f := &File{}
	group := ""
	hasMain := false
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" {
		return nil, errors.New("desktop: missing [Desktop Entry] group")
	}
	for _, raw := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(raw)
		l := line{text: raw}
		switch {
		case strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]"):
			group = trimmed[1 : len(trimmed)-1]
			if group == MainGroup {
				hasMain = true
			}
			l.group = group
		case trimmed == "" || strings.HasPrefix(trimmed, "#"):
			l.group = group
		default:
			k, v, ok := strings.Cut(raw, "=")
			l.group = group
			if ok {
				l.key = strings.TrimSpace(k)
				l.value = strings.TrimSpace(v)
			}
		}
		f.lines = append(f.lines, l)
	}
	if !hasMain {
		return nil, errors.New("desktop: missing [Desktop Entry] group")
	}
	return f, nil
}

func (f *File) find(group, key string) int {
	for i, l := range f.lines {
		if l.key != "" && l.group == group && l.key == key {
			return i
		}
	}
	return -1
}

// Get returns the value of key in group.
func (f *File) Get(group, key string) (string, bool) {
	if i := f.find(group, key); i >= 0 {
		return f.lines[i].value, true
	}
	return "", false
}

// Set replaces key in place, or appends it after the last entry of group.
// The group is created at the end of the file if it does not exist.
func (f *File) Set(group, key, value string) {
	nl := line{text: key + "=" + value, group: group, key: key, value: value}
	if i := f.find(group, key); i >= 0 {
		f.lines[i] = nl
		return
	}
	last := -1
	for i, l := range f.lines {
		if l.group == group && (l.key != "" || isHeader(l)) {
			last = i
		}
	}
	if last < 0 {
		f.lines = append(f.lines, line{text: "[" + group + "]", group: group}, nl)
		return
	}
	f.lines = append(f.lines[:last+1], append([]line{nl}, f.lines[last+1:]...)...)
}

func isHeader(l line) bool {
	t := strings.TrimSpace(l.text)
	return l.key == "" && strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]")
}

// Delete removes key from group.
func (f *File) Delete(group, key string) {
	if i := f.find(group, key); i >= 0 {
		f.lines = append(f.lines[:i], f.lines[i+1:]...)
	}
}

// Keys returns the keys of group, in order.
func (f *File) Keys(group string) []string {
	var keys []string
	for _, l := range f.lines {
		if l.key != "" && l.group == group {
			keys = append(keys, l.key)
		}
	}
	return keys
}

// Groups returns the group names in file order.
func (f *File) Groups() []string {
	var gs []string
	for _, l := range f.lines {
		if isHeader(l) {
			gs = append(gs, l.group)
		}
	}
	return gs
}

// Bytes serializes the file.
func (f *File) Bytes() []byte {
	var b strings.Builder
	for _, l := range f.lines {
		b.WriteString(l.text)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}
