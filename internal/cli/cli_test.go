package cli

import (
	"bytes"
	"strings"
	"testing"
)

func run(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = Run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestVersion(t *testing.T) {
	code, stdout, stderr := run("version")

	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d (stderr: %q)", code, ExitOK, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	// The version and nothing else, so that a script can use it as it is.
	if stdout != "dev\n" {
		t.Errorf("stdout = %q, want %q", stdout, "dev\n")
	}
}

func TestNoArgsPrintsHelp(t *testing.T) {
	code, stdout, _ := run()

	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d", code, ExitOK)
	}
	if !strings.Contains(stdout, "version") {
		t.Errorf("help does not list the version command:\n%s", stdout)
	}
}

func TestHelpIntroductions(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		first string
	}{
		{[]string{"help"}, "Plugyard simulates EV chargers so you can develop and test a CSMS without hardware."},
		{[]string{"api"}, "Use the HTTP API to remotely control and inspect simulated chargers."},
	} {
		if got := mustRun(t, tc.args...); !strings.HasPrefix(got, tc.first+"\n") {
			t.Errorf("%v help should begin with %q:\n%s", tc.args, tc.first, got)
		}
	}
}

func TestUsageErrorsExitWithTwo(t *testing.T) {
	cases := map[string][]string{
		"unknown command":     {"nosuchcommand"},
		"unknown flag":        {"version", "--nosuchflag"},
		"unexpected argument": {"version", "extra"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := run(args...)

			if code != ExitUsage {
				t.Errorf("exit code = %d, want %d", code, ExitUsage)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if !strings.HasPrefix(stderr, "plugyard: ") {
				t.Errorf("stderr = %q, want it to start with %q", stderr, "plugyard: ")
			}
		})
	}
}
