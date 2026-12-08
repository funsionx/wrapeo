package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"

	_ "embed"
)

//go:embed bootstrap.mjs
var bootstrap string

type runscSandbox struct {
	binary    string
	rootfs    string
	workspace string
}

func bundledSandbox() runscSandbox {
	return runscSandbox{
		binary:    "/usr/local/bin/runsc",
		rootfs:    "/opt/wrapeo/node-root",
		workspace: "/tmp",
	}
}

func (s runscSandbox) check(ctx context.Context) error {
	probe := job{Manifest: json.RawMessage(`{}`), Input: json.RawMessage(`null`), Source: `
		import {readFileSync, writeFileSync} from 'node:fs';
  export function run(input) {
   if (input !== null || process.getuid() !== 65532 ||
				process.env.WRAPEO_RUNNER_TOKEN || process.env.WRAPEO_RUNNER_TOKEN_FILE ||
     readFileSync('/package/wrapeo.json', 'utf8') !== '{}') return false;
   try { writeFileSync('/package/probe', 'test'); return false; } catch {}
			try { readFileSync('/run/secrets/runner-token'); return false; } catch {}
   try { readFileSync('/etc/passwd'); return false; } catch {}
   writeFileSync('/work/probe', 'test');
   return readFileSync('/work/probe', 'utf8') === 'test';
  }`}
	var diagnostic bytes.Buffer
	result := s.run(ctx, probe, func(context.Context, outboundRequest) (outboundResponse, error) {
		return outboundResponse{}, errors.New("readiness probe may not make requests")
	}, &diagnostic)
	if result.Status != runlog.Succeeded || string(result.Output) != "true" {
		if diagnostic.Len() > 0 {
			return fmt.Errorf("bundled gVisor readiness check failed: %.512s", diagnostic.String())
		}
		return fmt.Errorf("bundled gVisor readiness check failed: %s (%v)", result.Status, result.Error)
	}
	return nil
}

func (s runscSandbox) execute(ctx context.Context, job job, request broker) runlog.Result {
	return s.run(ctx, job, request, io.Discard)
}

func (s runscSandbox) run(ctx context.Context, job job, request broker, stderr io.Writer) runlog.Result {
	unavailable := failed("sandbox_unavailable", "procedure sandbox is unavailable")
	if ctx.Err() != nil {
		return unavailable
	}
	dir, err := os.MkdirTemp(s.workspace, "wrapeo-job-")
	if err != nil {
		return unavailable
	}
	defer os.RemoveAll(dir)
	pkg := filepath.Join(dir, "package")
	// The temporary parent is private. The rootless gofer may map the package
	// owner differently inside the guest, so the read-only package is readable
	// independent of the guest's UID mapping.
	if err := os.Mkdir(pkg, 0755); err != nil {
		return unavailable
	}
	for _, file := range []struct {
		name     string
		contents []byte
	}{
		{procedure.SourceFile, []byte(job.Source)},
		{procedure.ManifestFile, job.Manifest},
	} {
		if err := os.WriteFile(filepath.Join(pkg, file.name), file.contents, 0444); err != nil {
			return unavailable
		}
	}
	if err := writeSpec(dir, s.rootfs, pkg); err != nil {
		return unavailable
	}

	// Every run owns its runtime state. Explicit deletion also covers a canceled
	// runsc command while the Sentry process is still alive.
	state := filepath.Join(dir, "state")
	proc, cancel := context.WithCancel(ctx)
	defer cancel()
	defer s.cleanup(state)
	cmd := s.command(proc, state, "run", "--bundle="+dir, "procedure")
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return unavailable
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return unavailable
	}
	if err = cmd.Start(); err != nil {
		return unavailable
	}
	result := exchange(proc, stdin, stdout, job.Input, request)
	cancel()
	_ = cmd.Wait()
	return result
}

func (s runscSandbox) command(ctx context.Context, root string, args ...string) *exec.Cmd {
	options := []string{"--root=" + root, "--rootless=true", "--directfs=false", "--network=none", "--ignore-cgroups"}
	cmd := exec.CommandContext(ctx, s.binary, append(options, args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/tmp", "TMPDIR=/tmp"}
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	return cmd
}

func (s runscSandbox) cleanup(state string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = s.command(ctx, state, "delete", "--force", "procedure").Run()
}

func writeSpec(dir, rootfs, pkg string) error {
	// A dedicated image root keeps all mounts and files of the Runner out of the
	// guest, including its Core credential and the state of neighboring jobs.
	const spec = `{
  "ociVersion":"1.0.2",
  "process":{
   "user":{"uid":65532,"gid":65532},
   "args":[
    "/usr/local/bin/node","--permission","--allow-fs-read=/package","--allow-fs-read=/work","--allow-fs-write=/work",
    "--max-old-space-size=96","--input-type=module","-e",%s
   ],
   "env":["HOME=/work","PATH=/usr/local/bin:/usr/bin","TMPDIR=/work"],
   "cwd":"/work","noNewPrivileges":true,
   "capabilities":{"bounding":[],"permitted":[],"effective":[],"inheritable":[],"ambient":[]},
   "rlimits":[
    {"type":"RLIMIT_NOFILE","hard":64,"soft":64},
    {"type":"RLIMIT_FSIZE","hard":16777216,"soft":16777216},
    {"type":"RLIMIT_CORE","hard":0,"soft":0}
   ]
  },
  "root":{"path":%s,"readonly":true},
  "mounts":[
   {"destination":"/package","type":"bind","source":%s,"options":["bind","ro","nodev","nosuid","noexec"]},
   {"destination":"/work","type":"tmpfs","source":"tmpfs","options":["nosuid","noexec","nodev","size=16777216","mode=1777"]}
  ],
  "linux":{"namespaces":[{"type":"pid"},{"type":"network"},{"type":"ipc"},{"type":"uts"},{"type":"mount"}]}
 }`
	quoted := func(s string) string {
		data, _ := json.Marshal(s)
		return string(data)
	}
	data := fmt.Sprintf(spec, quoted(bootstrap), quoted(rootfs), quoted(pkg))
	return os.WriteFile(filepath.Join(dir, "config.json"), []byte(data), 0600)
}
