package main

import (
	"math"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseRunArguments(t *testing.T) {
	const slug = "example"
	version := "83c9e6d9-95f9-47fc-9b38-056de3f2578a"
	empty := ""
	for _, tc := range []struct {
		name        string
		args        []string
		leadingHint bool
		want        *runArguments
	}{
		{"default version", []string{slug, "--input", "null"}, false, &runArguments{slug: slug, input: "null"}},
		{"version last", []string{slug, "--input", "{}", "--version", version}, false, &runArguments{slug: slug, input: "{}", version: &version}},
		{"version first", []string{slug, "--version", version, "--input", "{}"}, false, &runArguments{slug: slug, input: "{}", version: &version}},
		{"leading hint", []string{slug, "--input", "null"}, true, &runArguments{slug: slug, input: "null", hint: true}},
		{"trailing hint", []string{slug, "--version", version, "--input", "null", "--hint"}, false, &runArguments{slug: slug, input: "null", version: &version, hint: true}},
		{"literal hint input", []string{slug, "--input", "--hint"}, false, &runArguments{slug: slug, input: "--hint"}},
		{"literal hint input with trailing hint", []string{slug, "--input", "--hint", "--hint"}, false, &runArguments{slug: slug, input: "--hint", hint: true}},
		{"empty explicit values", []string{slug, "--input", "", "--version", ""}, false, &runArguments{slug: slug, version: &empty}},
		{"missing input", []string{slug, "--version", version}, false, nil},
		{"duplicate input", []string{slug, "--input", "null", "--input", "{}"}, false, nil},
		{"extra argument", []string{slug, "--input", "null", "extra"}, false, nil},
		{"duplicated hint", []string{slug, "--input", "null", "--hint"}, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseRunArguments(tc.args, tc.leadingHint); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("run arguments = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestRunHelpAndArgumentDiagnostics(t *testing.T) {
	t.Setenv("WRAPEO_URL", "http://127.0.0.1:8080")
	t.Setenv("WRAPEO_TOKEN", "test-token")
	if err := run(t.Context(), []string{"--hint", "run", "--help"}); err != nil {
		t.Fatalf("run help failed: %v", err)
	}
	if err := run(t.Context(), []string{"run", "example", "--version", "invalid", "--input", "{}"}); err == nil ||
		err.Error() != "version ID must be a UUID" {
		t.Fatalf("invalid version diagnostic = %v", err)
	}
	if err := run(t.Context(), []string{"run", "example", "--input", "{}", "--unknown", "value"}); err == nil ||
		!strings.HasPrefix(err.Error(), "Usage: wrapeo run SLUG --input FILE_OR_JSON [--version ID]") {
		t.Fatalf("invalid flag diagnostic = %v", err)
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		value string
		delay time.Duration
		valid bool
	}{
		{"", 0, false},
		{" 5 ", 5 * time.Second, true},
		{"0", 0, true},
		{now.Add(3 * time.Second).Format(http.TimeFormat), 3 * time.Second, true},
		{now.Add(-3 * time.Second).Format(http.TimeFormat), 0, true},
		{"1.5", 0, false},
		{"-1", 0, false},
		{"+1", 0, false},
		{"99999999999999999999999999", time.Duration(math.MaxInt64), true},
	} {
		delay, valid := parseRetryAfter(tc.value, now)
		if delay != tc.delay || valid != tc.valid {
			t.Errorf("Retry-After %q = %s, %v; want %s, %v", tc.value, delay, valid, tc.delay, tc.valid)
		}
	}
}
