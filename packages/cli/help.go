package main

import (
	"fmt"
	"strings"
)

const usage = "Usage: wrapeo [--hint] COMMAND [ARGS]"

type commandHelp struct {
	name, args, summary, example, output string
}

var commands = []commandHelp{
	{"auth", "login | status | logout", "Sign in to Core or manage local credentials.", "auth login --url https://core.example.com",
		"JSON authentication status."},
	{"publish", "DIR [--parent ID]", "Publish a package or a candidate.", "publish ./weather-outlook",
		"JSON receipt with version_id and content_digest."},
	{"find", "QUERY [--json]", "Search the catalog of active versions.", `find "weather forecast"`,
		"JSON array with slug, description, and version_id for each match."},
	{"pull", "SLUG", "Download the active package into the current directory.", "pull weather-outlook",
		"JSON receipt. The command writes wrapeo.json and main.mjs."},
	{"run", "SLUG --input FILE_OR_JSON [--version ID]", "Submit a procedure to Core for server-side execution by Runner. Set WRAPEO_LEGACY_EXECUTION=1 to use local Node.js 26. An existing input file takes precedence over a JSON value.", `run weather-outlook --input '{"latitude":47.6062,"longitude":-122.3321,"days":3}'`,
		"JSON run record, or a run_id receipt if admission was refused or the outcome could not be confirmed."},
	{"activate", "SLUG ID --expect OLD_ID", "Switch the active version if the expected version is still active.", "activate weather-outlook NEW_ID --expect OLD_ID",
		"JSON receipt for the activated version."},
	{"inspect", "RUN_ID", "Read a saved run and its result.", "inspect 9f16efd3-1346-4e49-97a2-fb79802f2080",
		"JSON record with the pinned version, input, status, and result or error."},
	{"runs", "SLUG [--limit N] [--cursor CURSOR]", "List runs across all versions of a procedure.", "runs weather-outlook --limit 5",
		"JSON page with runs and, when available, next_cursor."},
}

func helpTopic(args []string) (string, bool) {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h" || args[0] == "help") {
		return "", true
	}
	if len(args) == 2 {
		if args[0] == "help" {
			return args[1], true
		}
		if args[1] == "--help" {
			return args[0], true
		}
	}
	return "", false
}

func printHelp(topic string) error {
	if topic == "auth" {
		_, err := fmt.Print(authUsage)
		return err
	}
	if topic == "" {
		var help strings.Builder
		fmt.Fprintln(&help, usage)
		help.WriteString("\nCommands:\n")
		for _, command := range commands {
			fmt.Fprintf(&help, "  %-9s %s\n", command.name, command.summary)
		}
		help.WriteString("\nRun wrapeo COMMAND --help for an example and output details.\n")
		help.WriteString("Use wrapeo --hint COMMAND [ARGS] for one next step on stderr.\n")
		_, err := fmt.Print(help.String())
		return err
	}
	for _, command := range commands {
		if command.name == topic {
			_, err := fmt.Printf("Usage: wrapeo %s %s\n\n%s\n\nExample: wrapeo %s\nOutput: %s\n",
				command.name, command.args, command.summary, command.example, command.output)
			return err
		}
	}
	return fmt.Errorf("unknown command %q. Run wrapeo --help to list commands", topic)
}

func usageError(args []string) error {
	if len(args) != 0 {
		for _, command := range commands {
			if command.name == args[0] {
				return fmt.Errorf("Usage: wrapeo %s %s\nRun wrapeo %s --help for an example", command.name, command.args, command.name)
			}
		}
	}
	return fmt.Errorf("%s\nRun wrapeo --help to list commands", usage)
}
