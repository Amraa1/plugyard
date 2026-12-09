package core

import (
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"
	"unicode"
)

// FirmwareVersion reports the installed version or the model's default.
func (s *Simulation) FirmwareVersion(modelVersion string) string {
	if s.Firmware != "" {
		return s.Firmware
	}
	return modelVersion
}

// FirmwareVersionFromLocation derives the simulated firmware version from the
// file name. A location with no file name leaves the current version in place.
func FirmwareVersionFromLocation(location string) string {
	name := location
	if u, err := url.Parse(location); err == nil && u.Host != "" {
		name = u.Path
	}
	name = path.Base(strings.TrimRight(name, "/"))
	if name == "." || name == "/" || name == "" {
		return ""
	}
	// Remove extensions such as .bin and .tar.gz while keeping the .1 of 2.4.1.
	for {
		ext := path.Ext(name)
		if len(ext) < 2 || len(ext) > 5 || ext == name || !unicode.IsLetter(rune(ext[1])) || strings.ContainsFunc(ext[1:], func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}) {
			break
		}
		name = strings.TrimSuffix(name, ext)
	}
	if len(name) > 50 {
		name = name[:50]
	}
	return name
}

// DiagnosticsLog returns the charger's log or the placeholder for an empty log.
func (cfg Config) DiagnosticsLog(from, to time.Time) ([]byte, error) {
	if cfg.Diagnostics != nil {
		data, err := cfg.Diagnostics(from, to)
		if err != nil {
			return nil, fmt.Errorf("the log could not be read: %w", err)
		}
		if len(data) != 0 {
			return data, nil
		}
	}
	return []byte("plugyard has no log lines of charger " + cfg.ID + " for the time asked for\n"), nil
}
