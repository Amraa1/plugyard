package desktop

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

func testSignIn(t *testing.T) SignIn {
	const root = `Software\PlugyardTest`
	oldRun, oldApproved := runKey, approvedKey
	runKey, approvedKey = root+`\Run`, root+`\Approved`
	t.Cleanup(func() {
		for _, key := range []string{runKey, approvedKey, root} {
			_ = registry.DeleteKey(registry.CURRENT_USER, key)
		}
		runKey, approvedKey = oldRun, oldApproved
	})
	return SignIn{Exe: `C:\Program Files\Plugyard\plugyard.exe`}
}

// Task Manager and Settings leave the entry and mark it as disabled.
func turnOffInSystem(t *testing.T, s SignIn) {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	command, _, err := key.GetStringValue(runValue)
	key.Close()
	if want := `"` + s.Exe + `" ui --background --no-open`; err != nil || command != want {
		t.Fatalf("command = %q, %v; want %q", command, err, want)
	}
	approved, _, err := registry.CreateKey(registry.CURRENT_USER, approvedKey, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer approved.Close()
	if err := approved.SetBinaryValue(runValue, []byte{3, 0, 0, 0, 1, 2, 3, 4, 5, 6, 7, 8}); err != nil {
		t.Fatal(err)
	}
}
