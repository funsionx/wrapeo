package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
	"wrapeo/internal/telemetry"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	wantHint := len(args) > 0 && args[0] == "--hint"
	if wantHint {
		args = args[1:]
	}
	var runArgs *runArguments
	if len(args) > 0 && args[0] == "run" {
		runArgs = parseRunArguments(args[1:], wantHint)
		if runArgs != nil {
			wantHint = runArgs.hint
		}
	} else if !wantHint {
		args, wantHint = takeTrailingHintFlag(args)
	}
	if topic, ok := helpTopic(args); ok {
		return printHelp(topic)
	}
	if len(args) > 0 && args[0] == "auth" {
		return runAuth(ctx, args[1:])
	}
	if runArgs == nil && !validCommand(args) {
		return usageError(args)
	}
	client, err := newClient()
	if err != nil {
		return err
	}
	defer telemetry.Setup("wrapeo")()
	var result any
	var executionError error
	hintTarget := args[1]
	switch args[0] {
	case "publish":
		var parent *string
		if len(args) == 4 {
			parent = &args[3]
		}
		result, hintTarget, err = publish(ctx, client, args[1], parent)
	case "pull":
		result, err = pull(ctx, client, args[1])
	case "find":
		result, err = find(ctx, client, args[1])
	case "activate":
		result, err = activate(ctx, client, args[1], procedure.Activation{VersionID: args[2], ExpectedVersionID: args[4]})
	case "run":
		version := "active"
		if runArgs.version != nil {
			version = *runArgs.version
			if !procedure.ValidVersionID(version) {
				return fmt.Errorf("version ID must be a UUID")
			}
		}
		var record runlog.Record
		record, err = executeRun(ctx, client, runArgs.slug, runArgs.input, version)
		result = record
		var unconfirmed *unconfirmedRunError
		if errors.As(err, &unconfirmed) {
			result = struct {
				RunID string `json:"run_id"`
			}{RunID: unconfirmed.runID}
			executionError, err = err, nil
		} else if err == nil && record.Status != runlog.Succeeded {
			executionError = fmt.Errorf("run %s %s: %s", record.RunID, record.Status, record.Error.Message)
		}
	case "inspect":
		result, err = inspectRun(ctx, client, args[1])
	case "runs":
		result, err = listRuns(ctx, client, args[1], args[2:])
	}
	if err != nil {
		return withFailureHint(err, args[0], hintTarget)
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		return err
	}
	if wantHint && executionError == nil {
		if hint := nextStep(args, hintTarget, result); hint != "" {
			fmt.Fprintln(os.Stderr, "Hint:", hint)
		}
	}
	return withFailureHint(executionError, args[0], hintTarget)
}

func validCommand(args []string) bool {
	if len(args) >= 2 && args[0] == "runs" {
		return true
	}
	if len(args) == 5 {
		return args[0] == "activate" && args[3] == "--expect"
	}
	if len(args) == 4 {
		return args[0] == "publish" && args[2] == "--parent"
	}
	if len(args) == 3 {
		return args[0] == "find" && args[1] != "--json" && args[2] == "--json"
	}
	if len(args) != 2 {
		return false
	}
	switch args[0] {
	case "publish", "pull", "inspect":
		return true
	case "find":
		return args[1] != "--json"
	default:
		return false
	}
}

func find(ctx context.Context, client client, rawQuery string) ([]procedure.SearchResult, error) {
	query, err := procedure.ParseSearchQuery(rawQuery)
	if err != nil {
		return nil, err
	}
	var results []procedure.SearchResult
	params := url.Values{"q": {query}}
	if err := client.request(ctx, http.MethodGet, params, nil, &results, "v1", "procedures"); err != nil {
		return nil, err
	}
	if results == nil {
		return nil, fmt.Errorf("invalid Core search response: expected a JSON array")
	}
	for _, result := range results {
		if !procedure.ValidSlug(result.Slug) || !procedure.ValidVersionID(result.VersionID) {
			return nil, fmt.Errorf("invalid Core search response: expected a slug and version UUID")
		}
	}
	return results, nil
}

func publish(ctx context.Context, client client, dir string, parent *string) (procedure.Version, string, error) {
	var version procedure.Version
	if parent != nil && !procedure.ValidVersionID(*parent) {
		return version, "", fmt.Errorf("parent version ID must be a UUID")
	}
	manifest, err := readFile(filepath.Join(dir, procedure.ManifestFile), procedure.MaxBodyBytes)
	if err != nil {
		return version, "", err
	}
	source, err := readFile(filepath.Join(dir, procedure.SourceFile), procedure.MaxSourceBytes)
	if err != nil {
		return version, "", err
	}
	p := procedure.Package{Manifest: manifest, Source: string(source)}
	slug, _, err := p.Validate()
	if err != nil {
		return version, "", err
	}
	err = client.request(ctx, http.MethodPost, nil, procedure.Publication{Package: p, ParentVersionID: parent}, &version, "v1", "procedures", slug, "versions")
	return version, slug, err
}

func pull(ctx context.Context, client client, slug string) (procedure.Version, error) {
	exported, err := fetchPackage(ctx, client, slug, "active")
	if err != nil {
		return exported.Version, err
	}
	if err := writeNewFile(procedure.SourceFile, []byte(exported.Source)); err != nil {
		return exported.Version, err
	}
	if err := writeNewFile(procedure.ManifestFile, append(exported.Manifest, '\n')); err != nil {
		_ = os.Remove(procedure.SourceFile)
		return exported.Version, err
	}
	return exported.Version, nil
}

func activate(ctx context.Context, client client, slug string, activation procedure.Activation) (procedure.Version, error) {
	var version procedure.Version
	if !procedure.ValidSlug(slug) {
		return version, fmt.Errorf("invalid procedure slug %q", slug)
	}
	if !procedure.ValidVersionID(activation.VersionID) || !procedure.ValidVersionID(activation.ExpectedVersionID) {
		return version, fmt.Errorf("version and expected IDs must be UUIDs")
	}
	err := client.request(ctx, http.MethodPut, nil, activation, &version, "v1", "procedures", slug, "active")
	if err == nil && !strings.EqualFold(version.VersionID, activation.VersionID) {
		err = fmt.Errorf("invalid Core activation response: expected version %s", activation.VersionID)
	}
	return version, err
}

func fetchPackage(ctx context.Context, client client, slug, version string) (procedure.Export, error) {
	var exported procedure.Export
	if !procedure.ValidSlug(slug) {
		return exported, fmt.Errorf("invalid procedure slug %q", slug)
	}
	if err := client.request(ctx, http.MethodGet, nil, nil, &exported, "v1", "procedures", slug, "versions", version); err != nil {
		return exported, err
	}
	if err := exported.Validate(slug); err != nil {
		return exported, fmt.Errorf("invalid Core export: %w", err)
	}
	if version != "active" && !strings.EqualFold(exported.VersionID, version) {
		return exported, fmt.Errorf("invalid Core export: expected version %s", version)
	}
	return exported, nil
}

func readFile(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds %d MiB", path, limit>>20)
	}
	return data, nil
}

func writeNewFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
