package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"

	"github.com/spf13/cobra"

	"github.com/Amraa1/plugyard/internal/api"
	"github.com/Amraa1/plugyard/internal/datadir"
)

// AgentGuide is the guide "plugyard agents" prints: llms.txt at the root of
// the repository, which the main package builds in.
var AgentGuide string

// agentsHint is the last line of "plugyard --help". An AI agent reads the
// help first, and this sends it to the guide.
const agentsHint = `AI agents: run "plugyard agents guide" for a guide written for you.`
const agentGuidePaths = "plugyard agents guide, plugyard agents"

// Where the skill for AI agents lives, and the command of the skills tool
// (https://skills.sh) that installs it into a project.
const (
	skillSource = "Amraa1/plugyard"
	skillURL    = "https://github.com/Amraa1/plugyard/tree/main/skills/plugyard"
)

func newAgents() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "agents",
		Short:       "Show the agent guide, install the skill, or find MCP setup instructions",
		Long:        "Set up AI agents to use Plugyard. Run this command without arguments to print the guide.",
		Annotations: map[string]string{aliasPathsAnnotation: agentGuidePaths},
		Args:        cobra.NoArgs,
		RunE:        printAgentGuide,
	}
	cmd.AddCommand(&cobra.Command{
		Use:         "guide",
		Short:       "Print the guide for this version of Plugyard",
		Annotations: map[string]string{aliasPathsAnnotation: agentGuidePaths},
		Args:        cobra.NoArgs,
		RunE:        printAgentGuide,
	}, newAgentsSkills(), newAgentsMCP())
	return cmd
}

func printAgentGuide(cmd *cobra.Command, _ []string) error {
	if AgentGuide == "" {
		return errors.New("this build of plugyard has no guide built in; read https://github.com/Amraa1/plugyard/blob/main/llms.txt")
	}
	_, err := io.WriteString(cmd.OutOrStdout(), AgentGuide)
	return err
}

func newAgentsSkills() *cobra.Command {
	return &cobra.Command{
		Use:   "skills [directory]",
		Short: "Install the Plugyard skill for AI agents",
		Long:  "Install the Plugyard skill into the given project directory or the current directory. The installer requires Node.js.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) > 0 {
				dir = args[0]
			}
			npx, err := findNpx()
			if err != nil {
				return errNoNpx()
			}
			return installSkill(cmd.Context(), npx, dir, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
}

func newAgentsMCP() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Show MCP availability and how to connect an agent",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := datadir.Path()
			if err != nil {
				return err
			}
			status, _ := readAPIStatus(cmd.Context(), dir)
			out := cmd.OutOrStdout()
			endpoint := "http://" + api.DefaultListen + api.MCPPath
			if status.Running {
				fmt.Fprintf(out, "Local API: running (%s)\n", status.authSummary())
				fmt.Fprintln(out, "MCP listener:", status.MCPURL)
				endpoint = status.MCPURL
				if status.network {
					endpoint = "https://plugyard.example.com" + api.MCPPath
					fmt.Fprintln(out, "Replace the example HTTPS URL with the URL exposed to your client.")
				} else if status.TLS {
					fmt.Fprintln(out, "Use the hostname on the TLS certificate in the client URL.")
				}
				if status.Auth == apiAuthUnavailable {
					fmt.Fprintln(out, "Create a token with \"plugyard api token create <name>\".")
				}
			} else {
				fmt.Fprintln(out, "Local API: stopped")
				fmt.Fprintln(out, "Start it with: plugyard api up -d")
			}

			fmt.Fprintln(out, "\nCodex")
			fmt.Fprintf(out, "  codex mcp add plugyard --url %q", endpoint)
			if status.TokenNeeded {
				fmt.Fprint(out, " --bearer-token-env-var PLUGYARD_API_TOKEN")
			}
			fmt.Fprintln(out, "\n\nClaude Code")
			fmt.Fprintf(out, "  claude mcp add --transport http plugyard %q", endpoint)
			if status.TokenNeeded {
				fmt.Fprint(out, ` --header "Authorization: Bearer YOUR_PLUGYARD_TOKEN"`)
			}
			fmt.Fprintln(out, "\n\nOther clients")
			fmt.Fprintln(out, "  Use Streamable HTTP with", endpoint)
			fmt.Fprintln(out, "  When a token is required, send Authorization: Bearer YOUR_PLUGYARD_TOKEN.")
			fmt.Fprintln(out, "\nFor a shared API, use its HTTPS URL ending in /mcp and an API token.")
			fmt.Fprintln(out, "In Codex, set PLUGYARD_API_TOKEN and pass --bearer-token-env-var PLUGYARD_API_TOKEN.")
			return nil
		},
	}
}

// These are variables so that tests can stand in for Node.js.
var (
	// findNpx reports where npx is, the program of Node.js that runs a
	// package without installing it.
	findNpx = func() (string, error) { return exec.LookPath("npx") }

	// runSkillsTool runs the skills tool in a folder, on the terminal of
	// the user, who it may ask which agents to install the skill for.
	runSkillsTool = func(ctx context.Context, npx, dir string, args []string, out, errOut io.Writer) error {
		tool := exec.CommandContext(ctx, npx, args...)
		tool.Dir = dir
		tool.Stdin, tool.Stdout, tool.Stderr = os.Stdin, out, errOut
		return tool.Run()
	}
)

// skillsArgs is what npx is given to install the skill. With nobody to
// answer, neither npx nor the skills tool may ask.
func skillsArgs(interactive bool) []string {
	if interactive {
		return []string{"skills", "add", skillSource}
	}
	return []string{"--yes", "skills", "add", skillSource, "--yes"}
}

// errNoNpx says what to do on a machine without Node.js.
func errNoNpx() error {
	return fmt.Errorf("npx was not found, and it is what installs the skill; nothing was written. "+
		"Install Node.js (https://nodejs.org) and run this again, or copy the skill by hand from %s", skillURL)
}

// installSkill installs the skill for AI agents into a folder.
func installSkill(ctx context.Context, npx, dir string, out, errOut io.Writer) error {
	args := skillsArgs(stdinIsTerminal())
	fmt.Fprintf(out, "Running: npx")
	for _, a := range args {
		fmt.Fprintf(out, " %s", a)
	}
	fmt.Fprintln(out)
	if err := runSkillsTool(ctx, npx, dir, args, out, errOut); err != nil {
		return fmt.Errorf("the skill was not installed: %w. Run \"npx skills add %s\" yourself to see why", err, skillSource)
	}
	return nil
}
