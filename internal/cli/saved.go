package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/logfile"
	"github.com/Amraa1/plugyard/internal/names"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/runner"
	"github.com/Amraa1/plugyard/internal/site"
	"github.com/Amraa1/plugyard/internal/sitefile"
	"github.com/Amraa1/plugyard/internal/store"
)

// siteNameFromFlags works out which site a site command is about: the one
// named with -s, or the one the site file declares.
func siteNameFromFlags(file, siteName string) (string, error) {
	if siteName != "" {
		return siteName, nil
	}
	name, err := sitefile.Name(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && file == sitefile.DefaultName {
			return "", &UsageError{Err: fmt.Errorf("there is no %s in this directory; name a site with -s or a site file with -f", sitefile.DefaultName)}
		}
		return "", &UsageError{Err: err}
	}
	return name, nil
}

// stdin and stdinIsTerminal are variables so that tests can answer prompts.
var (
	stdin            io.Reader = os.Stdin
	stdinIsTerminal            = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
	stdoutIsTerminal           = func() bool { return term.IsTerminal(int(os.Stdout.Fd())) }
)

// confirmReset asks before saved state is lost. With yes it does not ask;
// with nobody to ask it refuses.
func confirmReset(out io.Writer, yes bool, confirm []operations.StateLoss) error {
	if len(confirm) == 0 {
		return nil
	}
	fmt.Fprintln(out, "The files no longer match the saved state of these chargers:")
	rows := make([][]cell, 0, len(confirm))
	for _, c := range confirm {
		rows = append(rows, []cell{plain("  " + c.ID), plain(c.Reason)})
	}
	writeTable(out, rows)
	if yes {
		return nil
	}

	if !stdinIsTerminal() {
		return fmt.Errorf("%s would lose saved state; run again with --yes to allow it", countChargers(len(confirm)))
	}
	what := "these " + countChargers(len(confirm))
	if len(confirm) == 1 {
		what = "this charger"
	}
	fmt.Fprintf(out, "Reset %s? [y/N] ", what)
	answer, _ := bufio.NewReader(stdin).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return errors.New("nothing was changed and nothing was started")
}

// nonePoweredOn says that a site came up with nothing running.
func nonePoweredOn(siteName string, chargers int) string {
	return fmt.Sprintf("Site %s has %s, all declared stopped: none was powered on\n", siteName, countChargers(chargers))
}

// serveSaved runs a site from its saved state in this process until ctx is
// cancelled, a command asks it to shut down, or its last powered charger is
// stopped. It answers other commands on the site's socket meanwhile, and
// closes the store when done. The log of every charger is printed to out,
// unless that is nil, and with keepLog written to the site's log files too.
// password gives the CSMS password of a charger.
func serveSaved(ctx context.Context, dir string, st *store.Store, out io.Writer, keepLog bool, password func(chargePointID string) string) error {
	defer st.Close()

	saved, err := st.Load()
	if err != nil {
		return err
	}
	var members []site.Member
	powered := map[string]bool{}
	for _, c := range saved.Chargers {
		m := site.Member{
			ID:       c.ID,
			Name:     c.Name,
			Model:    c.Spec.Model,
			CSMS:     charger.CSMS{URL: c.Spec.CSMSURL, InsecureSkipVerify: c.Spec.InsecureSkipVerify},
			EV:       c.Spec.EV,
			Declared: c.Spec.Declared,
		}
		if c.Spec.HasPassword && password != nil {
			m.CSMS.Password = password(c.ID)
		}
		members = append(members, m)
		if c.Power {
			powered[c.ID] = true
		}
	}
	if len(powered) == 0 {
		return errors.New("the site has no charger to start")
	}
	if err := checkFileLimit(len(powered)); err != nil {
		return err
	}

	var sinks []func(charger.Entry)
	if out != nil {
		sinks = append(sinks, newLogPrinter(out))
	}
	// The log is also what a charger uploads when the CSMS asks for
	// diagnostics.
	var diagnostics func(id string, from, to time.Time) ([]byte, error)
	var logWriter *logfile.Writer
	if keepLog {
		logPath := store.LogPath(dir, saved.Meta.Name)
		diagnostics = func(id string, from, to time.Time) ([]byte, error) {
			return diagnosticsLog(logPath, id, from, to)
		}
		logWriter, err = logfile.Open(store.LogPath(dir, saved.Meta.Name), saved.Meta.LogMaxSize, saved.Meta.LogFiles)
		if err != nil {
			return fmt.Errorf("cannot open the site's log: %w", err)
		}
		defer logWriter.Close()
		sinks = append(sinks, newLogPrinter(logWriter))
	}

	s, err := site.New(site.Config{
		Name:        saved.Meta.Name,
		Speed:       saved.Meta.Speed,
		ConnectRate: saved.Meta.ConnectRate,
		Presets:     saved.Meta.EVs,
		Log: func(e charger.Entry) {
			for _, sink := range sinks {
				sink(e)
			}
		},
		Diagnostics:  diagnostics,
		AllowUploads: saved.Meta.AllowUploads,
		Store:        st,

		UploadsInsecureSkipVerify: saved.Meta.UploadsInsecureSkipVerify,
	}, members)
	if err != nil {
		return err
	}

	ctx, shutdown := context.WithCancel(ctx)
	defer shutdown()
	runs := runner.New(ctx, saved.Meta.Name, s.Hold)
	server, err := control.Serve(dir, s, shutdown, runs)
	if err != nil {
		return err
	}
	runErr := s.Run(ctx, func(id string) bool { return powered[id] })
	// The runs end first, so that whoever follows one hears of it.
	runs.Close()
	server.Close()

	// A site whose last charger was removed leaves nothing behind.
	if left, err := st.Chargers(); err == nil && len(left) == 0 {
		st.Close()
		if logWriter != nil {
			logWriter.Close()
		}
		_ = store.Delete(dir, saved.Meta.Name)
	}
	return runErr
}

// savedPasswords works out the CSMS passwords of a saved site's chargers.
// Passwords are never saved, so they are read again from where they came
// from: the environment for a charger started with "plugyard run", and the
// site file otherwise.
func savedPasswords(saved store.Site) (func(string) string, error) {
	needed := ""
	for _, c := range saved.Chargers {
		if c.Spec.HasPassword && c.Power {
			needed = c.ID
			break
		}
	}
	if needed == "" {
		return nil, nil
	}

	if saved.Meta.Implicit {
		password := os.Getenv(passwordEnv)
		if password == "" {
			return nil, fmt.Errorf("charger %s connects with a password, which is not saved; set %s and try again", needed, passwordEnv)
		}
		return func(string) string { return password }, nil
	}

	sf, err := sitefile.Load(saved.Meta.File)
	if err != nil {
		return nil, fmt.Errorf("charger %s connects with a password, which is not saved and could not be read from the site file: %w", needed, err)
	}
	passwords := filePasswords(sf)
	return func(id string) string { return passwords[id] }, nil
}

func filePasswords(sf *sitefile.Site) map[string]string {
	passwords := map[string]string{}
	for _, c := range sf.Chargers() {
		passwords[c.ID] = c.CSMS.Password
	}
	return passwords
}

// reportBackground says where a site started in the background runs.
func reportBackground(out io.Writer, dir string, info control.Info) {
	fmt.Fprintf(out, "Site %s is running in the background with %s (process %d)\n", info.Site, countChargers(info.Powered), info.PID)
	fmt.Fprintf(out, "Follow its log with: plugyard site logs -s %s -f\n", info.Site)
}

func countChargers(n int) string {
	if n == 1 {
		return "1 charger"
	}
	return fmt.Sprintf("%d chargers", n)
}

func confirmChanges(out io.Writer, yes bool) func([]operations.StateLoss) error {
	return func(losses []operations.StateLoss) error { return confirmReset(out, yes, losses) }
}

func reportStopped(out io.Writer, p *operations.Prepared, def operations.Definition) error {
	if err := p.Store.Close(); err != nil {
		return err
	}
	subject := fmt.Sprintf("site %s with %s", p.Site, countChargers(len(def.Chargers)))
	siteArg := siteArgument(p.Site)
	start := "plugyard site start -s " + siteArg
	if def.Meta.Implicit {
		subject = "charger " + p.Site
		start = "plugyard start -s " + siteArg + " " + literalSelector(p.Chargers)
	}
	switch {
	case p.Restored:
		fmt.Fprintf(out, "Restored %s (stopped)\n", subject)
	case p.Existing:
		fmt.Fprintf(out, "The %s already exists (stopped)\n", subject)
	default:
		fmt.Fprintf(out, "Created %s (stopped)\n", subject)
	}
	for _, c := range def.Chargers {
		if c.Spec.HasPassword {
			if def.Meta.Implicit {
				fmt.Fprintf(out, "The password is not saved. Set %s before starting.\n", passwordEnv)
			} else {
				fmt.Fprintln(out, "Passwords are read from the original site file at startup.")
			}
			break
		}
	}
	if !def.Meta.Implicit && def.StartCount() == 0 {
		selector := literalSelector(p.Chargers)
		if selector == "" {
			fmt.Fprintf(out, "All chargers are declared stopped. Start all with: plugyard start -s %s '*'\n", siteArg)
			return nil
		}
		fmt.Fprintln(out, "All chargers are declared stopped. You can start one individually.")
		start = "plugyard start -s " + siteArg + " " + selector
	}
	fmt.Fprintf(out, "Start with: %s\n", start)
	return nil
}

// A selector matches both IDs and names. Prefer an ID when it is a
// literal, unambiguous shell argument, otherwise use the saved name.
func literalSelector(chargers []store.Charger) string {
	counts := make(map[string]int)
	for _, c := range chargers {
		counts[c.ID]++
		if c.Name != c.ID {
			counts[c.Name]++
		}
	}
	for _, c := range chargers {
		for _, arg := range []string{c.ID, c.Name} {
			if counts[arg] == 1 && names.Validate(arg) == nil {
				return arg
			}
		}
	}
	return ""
}

func siteArgument(site string) string {
	if names.Validate(site) == nil {
		return site
	}
	escape := "'\\''"
	if runtime.GOOS == "windows" {
		escape = "''"
	}
	return "'" + strings.ReplaceAll(site, "'", escape) + "'"
}
