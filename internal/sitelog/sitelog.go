// Package sitelog reads the log of a site while the site may be writing it.
package sitelog

import (
	"bytes"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/logfile"
)

// TimeLayout is how a log line shows its time.
const TimeLayout = "2006-01-02T15:04:05.000Z07:00"

// Parse reads a line as the log printer writes it.
func Parse(line string) (charger.Entry, bool) {
	stamp, rest, ok := strings.Cut(line, " ")
	if !ok {
		return charger.Entry{}, false
	}
	when, err := time.Parse(TimeLayout, stamp)
	if err != nil {
		return charger.Entry{}, false
	}
	// The marker is the first of " | ", " > " and " < " in the line.
	at, kind := -1, charger.Event
	for marker, k := range map[string]charger.EntryKind{" | ": charger.Event, " > ": charger.MessageSent, " < ": charger.MessageReceived} {
		if i := strings.Index(rest, marker); i >= 0 && (at < 0 || i < at) {
			at, kind = i, k
		}
	}
	if at < 0 {
		return charger.Entry{}, false
	}
	return charger.Entry{Time: when, ChargePointID: rest[:at], Kind: kind, Text: rest[at+3:]}, true
}

// Source reads the log at Path.
type Source struct {
	Path string
	// Wanted chooses entries. Nil means all of them.
	Wanted func(charger.Entry) bool
	// Offset is how far the current file has been read.
	Offset int64
}

// read returns the wanted lines of a file from offset on, and the offset
// after the last whole line. The file is not kept open, so that the site can
// rotate it meanwhile.
func (s *Source) read(path string, offset int64) ([]charger.Entry, int64) {
	f, err := os.Open(path)
	if err != nil {
		return nil, offset
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, offset
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, offset
	}
	end := bytes.LastIndexByte(data, '\n')
	if end < 0 {
		return nil, offset
	}

	var out []charger.Entry
	for _, line := range strings.Split(string(data[:end]), "\n") {
		if e, ok := Parse(strings.TrimSuffix(line, "\r")); ok && (s.Wanted == nil || s.Wanted(e)) {
			out = append(out, e)
		}
	}
	return out, offset + int64(end) + 1
}

// All returns the wanted lines of every file of the log, oldest first.
func (s *Source) All() []charger.Entry {
	var out []charger.Entry
	for _, path := range logfile.Paths(s.Path) {
		lines, end := s.read(path, 0)
		out = append(out, lines...)
		if path == s.Path {
			s.Offset = end
		}
	}
	return out
}

// Recent returns the wanted lines in about the last limit bytes of the log,
// and whether it left out older ones.
func (s *Source) Recent(limit int64) (lines []charger.Entry, more bool) {
	size := fileSize(s.Path)
	// A read that starts within a line drops that line, as Parse refuses it.
	lines, s.Offset = s.read(s.Path, max(0, size-limit))
	rotated := logfile.Rotated(s.Path)
	before := fileSize(rotated)
	if size >= limit {
		return lines, size > limit || before > 0
	}
	rest := limit - size
	older, _ := s.read(rotated, max(0, before-rest))
	return append(older, lines...), before > rest || len(logfile.Paths(s.Path)) > 2
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

// More returns the wanted lines written since the last read.
func (s *Source) More() []charger.Entry {
	var out []charger.Entry
	info, err := os.Stat(s.Path)
	if err != nil {
		return nil
	}
	if info.Size() < s.Offset {
		// The file was rotated: the rest of what was being read is in the
		// file it was renamed to.
		lines, _ := s.read(logfile.Rotated(s.Path), s.Offset)
		out = append(out, lines...)
		s.Offset = 0
	}
	lines, end := s.read(s.Path, s.Offset)
	s.Offset = end
	return append(out, lines...)
}

// Behind is how many bytes More would read from the current file.
func (s *Source) Behind() int64 { return fileSize(s.Path) - s.Offset }
