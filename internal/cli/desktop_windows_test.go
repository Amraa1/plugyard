package cli

import (
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func TestAddToUserPathKeepsTheRest(t *testing.T) {
	old := userEnvironmentKey
	userEnvironmentKey = `Software\PlugyardPathTest`
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, userEnvironmentKey)
		userEnvironmentKey = old
	})
	const dir = `C:\Users\me\AppData\Local\Programs\plugyard`
	check := func(want string) {
		t.Helper()
		if got, kind, err := userPath(); got != want || kind != registry.EXPAND_SZ || err != nil {
			t.Fatalf("PATH = %q (%d), %v; want %q", got, kind, err, want)
		}
	}
	for range 2 {
		if err := addToUserPath(dir); err != nil {
			t.Fatal(err)
		}
		check(dir)
	}
	if err := setUserPath(`%USERPROFILE%\bin;C:\tools`, registry.EXPAND_SZ); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := addToUserPath(dir); err != nil {
			t.Fatal(err)
		}
		check(`%USERPROFILE%\bin;C:\tools;` + dir)
	}
	if err := removeFromUserPath(dir); err != nil {
		t.Fatal(err)
	}
	check(`%USERPROFILE%\bin;C:\tools`)
}

func isolatePath(t *testing.T) {
	old := userEnvironmentKey
	userEnvironmentKey = `Software\PlugyardPathTest2`
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, userEnvironmentKey)
		userEnvironmentKey = old
	})
}

// otherName returns the short name of a folder.
func otherName(t *testing.T, folder string) string {
	long, err := windows.UTF16PtrFromString(folder)
	if err != nil {
		t.Fatal(err)
	}
	buffer := make([]uint16, windows.MAX_LONG_PATH)
	if _, err := windows.GetShortPathName(long, &buffer[0], uint32(len(buffer))); err != nil {
		t.Fatal(err)
	}
	short := windows.UTF16ToString(buffer)
	if short == folder {
		t.Skip("this drive has no short names")
	}
	return short
}
