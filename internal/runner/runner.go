package runner

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
)

//go:embed runner.mjs
var entrypoint []byte

func Execute(ctx context.Context, pkg procedure.Package, input json.RawMessage, observeJS func(started, ended time.Time, succeeded bool)) runlog.Result {
	if ctx.Err() != nil {
		return interrupted(ctx.Err())
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return failureResult("runtime_missing", "Node.js 26 was not found on PATH")
	}
	env, failure := executionEnvironment(pkg.Manifest)
	if failure != nil {
		return runlog.Result{Status: runlog.Failed, Error: failure}
	}
	dir, err := os.MkdirTemp("", "wrapeo-run-")
	if err != nil {
		return failureResult("local_io", "could not create the temporary execution directory")
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "runner.mjs")
	inputPath, output := filepath.Join(dir, "input.json"), filepath.Join(dir, "result.json")
	if os.WriteFile(filepath.Join(dir, procedure.SourceFile), []byte(pkg.Source), 0o600) != nil ||
		os.WriteFile(inputPath, input, 0o600) != nil ||
		os.WriteFile(script, entrypoint, 0o600) != nil {
		return failureResult("local_io", "could not prepare the procedure files")
	}
	cmd := exec.CommandContext(ctx, node, script, inputPath, output, strconv.Itoa(runlog.MaxValueBytes))
	cmd.Env = env
	cmd.WaitDelay = time.Second
	setupProcess(cmd)
	err = cmd.Run()
	if ctx.Err() != nil {
		return interrupted(ctx.Err())
	}
	if err != nil {
		return failureResult("runtime_error", "Node.js exited before returning a result")
	}
	file, err := os.Open(output)
	if err != nil {
		return failureResult("missing_result", "the procedure did not return a result")
	}
	defer file.Close()
	const envelopeLimit = runlog.MaxValueBytes + 1024
	data, err := io.ReadAll(io.LimitReader(file, envelopeLimit+1))
	var envelope struct {
		Result runlog.Result `json:"result"`
		Timing *struct {
			StartedMS float64 `json:"started_ms"`
			ElapsedMS float64 `json:"elapsed_ms"`
			Succeeded bool    `json:"succeeded"`
		} `json:"timing"`
	}
	if err != nil || len(data) > envelopeLimit || json.Unmarshal(data, &envelope) != nil || envelope.Result.Validate() != nil {
		return failureResult("invalid_output", "the procedure returned an invalid result")
	}
	if timing := envelope.Timing; timing != nil && observeJS != nil && timing.StartedMS > 0 && timing.ElapsedMS >= 0 {
		started := time.Unix(0, int64(timing.StartedMS*float64(time.Millisecond)))
		observeJS(started, started.Add(time.Duration(timing.ElapsedMS*float64(time.Millisecond))), timing.Succeeded)
	}
	result := envelope.Result
	if result.Status == runlog.Succeeded {
		result.Output, err = procedure.CanonicalRunValue(result.Output, runlog.MaxValueBytes)
		if err != nil {
			return failureResult("invalid_output", err.Error())
		}
		if err := procedure.ValidateRunValue(pkg.Manifest, "output_schema", result.Output); err != nil {
			return failureResult("invalid_output", err.Error())
		}
	}
	return result
}

func executionEnvironment(manifest json.RawMessage) ([]string, *runlog.Error) {
	var settings struct {
		Required []string `json:"required_env"`
	}
	if err := json.Unmarshal(manifest, &settings); err != nil {
		return nil, &runlog.Error{Code: "invalid_environment", Message: "could not read required variables"}
	}
	env := make([]string, 0, len(settings.Required))
	for _, name := range settings.Required {
		if procedure.ReservedRunEnv(name) {
			return nil, &runlog.Error{Code: "invalid_environment", Message: "procedure requires a reserved variable " + name}
		}
		value, exists := os.LookupEnv(name)
		if !exists {
			return nil, &runlog.Error{Code: "missing_environment", Message: fmt.Sprintf("set required environment variable %.128s", name)}
		}
		env = append(env, name+"="+value)
	}
	return env, nil
}

func failureResult(code, message string) runlog.Result {
	return runlog.Result{Status: runlog.Failed, Error: &runlog.Error{Code: code, Message: message}}
}

func interrupted(err error) runlog.Result {
	result := failureResult("interrupted", "procedure execution was interrupted")
	if errors.Is(err, context.DeadlineExceeded) {
		result = failureResult("timeout", "procedure execution exceeded its time limit")
	}
	result.Status = runlog.Unknown
	return result
}
