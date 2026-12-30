package desktop

import "testing"

func TestSignInFollowsTheSystemsRegistration(t *testing.T) {
	s := testSignIn(t)
	want := func(on bool) {
		t.Helper()
		if got, err := s.Registered(); err != nil || got != on {
			t.Fatalf("registered = %v, %v; want %v", got, err, on)
		}
	}
	want(false)
	for range 2 { // Each choice can be repeated.
		if err := s.Set(true); err != nil {
			t.Fatal(err)
		}
		want(true)
	}
	// Turned off outside Plugyard.
	turnOffInSystem(t, s)
	want(false)
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	want(true)
	for range 2 {
		if err := s.Set(false); err != nil {
			t.Fatal(err)
		}
		want(false)
	}
}
