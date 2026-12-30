package cli

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Amraa1/plugyard/internal/desktop"
)

type launcher interface {
	Exists() bool
	Add() error
	Remove() error
}

// newLauncher is a variable so that tests leave the desktop of the user alone.
var newLauncher = func(exe string) launcher {
	return desktop.Launcher{Exe: exe, Version: currentVersion()}
}

func newDesktop() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "desktop",
		Short: "Add Plugyard to your applications, or take it away",
		Long: "Add a launcher that opens the Web UI: a Start menu shortcut on Windows, an\n" +
			"application in your Applications folder on macOS, or a menu entry on Linux.\n" +
			"The installers do this for you. It needs no administrator rights.",
		Example: "  plugyard desktop add\n  plugyard desktop remove",
		Args:    cobra.NoArgs,
	}
	var path bool
	add := &cobra.Command{
		Use: "add", Short: "Add the launcher, or point it at this program", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			exe, launcher, err := launcherOfThisProgram()
			if err != nil {
				return err
			}
			if err := launcher.Add(); err != nil {
				return fmt.Errorf("cannot add the launcher: %w", err)
			}
			if path {
				if err := addToUserPath(filepath.Dir(exe)); err != nil {
					return fmt.Errorf("the launcher is added, but not the PATH entry: %w", err)
				}
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Plugyard is in your applications.")
			return nil
		},
	}
	add.Flags().BoolVar(&path, "path", false, "on Windows, also add the program's folder to your PATH")
	remove := &cobra.Command{
		Use: "remove", Short: "Take the launcher away and keep the program", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, launcher, err := launcherOfThisProgram()
			if err != nil {
				return err
			}
			if !launcher.Exists() {
				fmt.Fprintln(cmd.OutOrStdout(), "There is no launcher for this program.")
				return nil
			}
			if err := launcher.Remove(); err != nil {
				return fmt.Errorf("cannot remove the launcher: %w", err)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Plugyard is no longer in your applications. The program stays.")
			return nil
		},
	}
	cmd.AddCommand(add, remove, newDesktopInstall())
	return cmd
}

func launcherOfThisProgram() (string, launcher, error) {
	if inContainer() {
		return "", nil, errors.New("plugyard runs from a container image here, which has no desktop")
	}
	exe, err := executablePath()
	return exe, newLauncher(exe), err
}
