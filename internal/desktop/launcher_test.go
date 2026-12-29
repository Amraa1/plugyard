package desktop

import "testing"

func TestLauncherBelongsToOneProgram(t *testing.T) {
	l := testLauncher(t)
	other := Launcher{Exe: l.Exe + "2", Version: l.Version}
	want := func(l Launcher, there bool) {
		t.Helper()
		if got := l.Exists(); got != there {
			t.Fatalf("%s: exists = %v, want %v", l.Exe, got, there)
		}
	}
	want(l, false)
	if err := l.Remove(); err != nil {
		t.Fatal(err)
	}
	for range 2 { // An update adds it again.
		if err := l.Add(); err != nil {
			t.Fatal(err)
		}
	}
	want(l, true)
	checkLauncher(t, l)
	// Another copy of Plugyard leaves it alone.
	want(other, false)
	if err := other.Remove(); err != nil {
		t.Fatal(err)
	}
	want(l, true)
	if err := l.Remove(); err != nil {
		t.Fatal(err)
	}
	want(l, false)
}

func TestSignInOfAnotherProgramStays(t *testing.T) {
	s := testSignIn(t)
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	if err := (SignIn{Exe: s.Exe + "2"}).Forget(); err != nil {
		t.Fatal(err)
	}
	if on, err := s.Registered(); !on || err != nil {
		t.Fatal("another program removed it", err)
	}
	if err := s.Forget(); err != nil {
		t.Fatal(err)
	}
	if on, err := s.Registered(); on || err != nil {
		t.Fatal("still registered", err)
	}
}
