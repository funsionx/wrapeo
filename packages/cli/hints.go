package main

import (
	"errors"
	"fmt"
	"net/http"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
)

// A trailing flag is only removed when the preceding arguments form a command.
// This keeps literal values, such as an input file named --hint, usable.
func takeHintFlag(args []string) ([]string, bool) {
	if len(args) > 0 && args[0] == "--hint" {
		return args[1:], true
	}
	last := len(args) - 1
	if last < 2 || args[last] != "--hint" || !validCommand(args[:last]) {
		return args, false
	}
	if args[0] == "runs" && last > 2 {
		switch args[last-1] {
		case "--limit", "-limit", "--cursor", "-cursor":
			return args, false
		}
	}
	return args[:last], true
}

func withFailureHint(err error, command, target string) error {
	if hint := recoveryStep(err, command, target); hint != "" {
		return fmt.Errorf("%w\nHint: %s", err, hint)
	}
	return err
}

func recoveryStep(err error, command, target string) string {
	var unconfirmed *unconfirmedRunError
	if errors.As(err, &unconfirmed) {
		return fmt.Sprintf("Check the journal with wrapeo inspect %s before starting another run.", unconfirmed.runID)
	}
	var response *coreResponseError
	if !errors.As(err, &response) {
		return ""
	}
	switch {
	case response.status == http.StatusUnauthorized && response.source == sourceEnv:
		return "Replace WRAPEO_TOKEN with a token for this Core, or unset it and use the hidden prompt in wrapeo auth login --url URL."
	case response.status == http.StatusUnauthorized:
		return "Use a token for this Core with wrapeo auth login --url URL. You can issue a new agent token in Analytics."
	case response.status == http.StatusConflict && command == "activate":
		return fmt.Sprintf("Check the current version_id with wrapeo find %s before retrying.", target)
	case response.status == http.StatusConflict && command == "publish":
		return "To publish a candidate, pass --parent ID from the same procedure."
	case response.status == http.StatusNotFound && command == "pull":
		return "Find the correct slug with wrapeo find QUERY."
	case response.status == http.StatusUnprocessableEntity && command == "run" && response.method == http.MethodPost:
		return "Match the input file to input_schema for the selected version."
	default:
		return ""
	}
}

func nextStep(args []string, target string, result any) string {
	switch args[0] {
	case "publish":
		if len(args) == 4 {
			id := result.(procedure.Version).VersionID
			if !procedure.ValidVersionID(id) {
				return ""
			}
			return fmt.Sprintf("Try the candidate with wrapeo run %s --input INPUT.json --version %s.", target, id)
		}
		return fmt.Sprintf("Find the procedure with wrapeo find %s.", target)
	case "find":
		hits := result.([]procedure.SearchResult)
		if len(hits) == 0 {
			return "Try a broader query or the exact procedure slug."
		}
		return "Choose a result's slug and run it with wrapeo run SLUG --input INPUT.json."
	case "pull":
		return fmt.Sprintf("Check input_schema in wrapeo.json, then use wrapeo run %s --input INPUT.json.", target)
	case "activate":
		return fmt.Sprintf("Run the active version with wrapeo run %s --input INPUT.json.", target)
	case "run":
		return fmt.Sprintf("Read the saved result with wrapeo inspect %s.", result.(runlog.Record).RunID)
	case "inspect":
		record := result.(runlog.Record)
		switch record.Status {
		case runlog.Running:
			return fmt.Sprintf("Wait for the executor, then check again with wrapeo inspect %s.", record.RunID)
		case runlog.Unknown:
			return "Check for external effects before starting another run."
		case runlog.Failed:
			return "Use error.code and error.message to investigate the failure."
		default:
			return "Use the saved output to continue the workflow."
		}
	case "runs":
		page := result.(runlog.Page)
		if page.NextCursor != "" {
			return fmt.Sprintf("Pass next_cursor to wrapeo runs %s --cursor CURSOR for the next page.", target)
		}
		if len(page.Runs) == 0 {
			return fmt.Sprintf("Create a run with wrapeo run %s --input INPUT.json.", target)
		}
		return "Read any listed run with wrapeo inspect RUN_ID."
	default:
		return ""
	}
}
