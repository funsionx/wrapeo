package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"wrapeo/internal/runlog"
)

func TestExchangeBrokersOperationAndFetch(t *testing.T) {
	stream := strings.NewReader(
		"{\"type\":\"request\",\"operation\":\"recentActivity\",\"params\":{\"limit\":3}}\n" +
			"{\"type\":\"request\",\"url\":\"https://example.com/weather\",\"method\":\"GET\",\"redirect\":\"error\"}\n" +
			"{\"type\":\"result\",\"result\":{\"status\":\"succeeded\",\"output\":null}}\n",
	)
	var replies bytes.Buffer
	var calls []outboundRequest
	result := exchange(t.Context(), &replies, stream, json.RawMessage(`"test"`),
		func(_ context.Context, req outboundRequest) (outboundResponse, error) {
			calls = append(calls, req)
			return outboundResponse{Status: 200, Body: json.RawMessage(`{"count":3}`)}, nil
		})
	if len(calls) != 2 || calls[0].Operation != "recentActivity" || string(calls[0].Params) != `{"limit":3}` ||
		calls[1].URL != "https://example.com/weather" || calls[1].Method != "GET" || calls[1].Redirect != "error" {
		t.Fatalf("incorrect broker calls: %+v", calls)
	}
	if result.Status != runlog.Succeeded || string(result.Output) != "null" {
		t.Fatalf("unexpected result: %+v", result)
	}
	expected := "{\"input\":\"test\"}\n" +
		strings.Repeat("{\"response\":{\"status\":200,\"body\":{\"count\":3}}}\n", 2)
	if replies.String() != expected {
		t.Fatalf("IPC replies = %s, want %s", replies.String(), expected)
	}
}

func TestExchangeDeniesOutOfContractFetch(t *testing.T) {
	stream := strings.NewReader(
		"{\"type\":\"request\",\"url\":\"http://example.com\",\"method\":\"GET\"}\n" +
			"{\"type\":\"request\",\"url\":\"https://example.com\",\"method\":\"PUT\"}\n" +
			"{\"type\":\"result\",\"result\":{\"status\":\"failed\",\"error\":{\"code\":\"procedure_error\",\"message\":\"untrusted message\"}}}\n",
	)
	var replies bytes.Buffer
	result := exchange(t.Context(), &replies, stream, json.RawMessage(`null`),
		func(context.Context, outboundRequest) (outboundResponse, error) {
			t.Error("attempted to broker a request outside the allowed shape")
			return outboundResponse{}, nil
		})
	if replies.String() != "{\"input\":null}\n{}\n{}\n" {
		t.Fatalf("unexpected replies: %s", replies.String())
	}
	if result.Error == nil || result.Error.Message != "JavaScript procedure threw an error" {
		t.Fatalf("result did not use generic error: %+v", result)
	}
}

func testFixture() job {
	return job{
		Manifest: json.RawMessage(`{}`), Input: json.RawMessage(`null`),
		Source: "export function run() { return null }",
	}
}

func TestRunscIntegration(t *testing.T) {
	if os.Getenv("WRAPEO_RUNNER_TEST_RUNSC") != "1" {
		t.Skip("runs inside the bundled Runner image")
	}
	engine := bundledSandbox()
	engine.workspace = t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := engine.check(ctx); err != nil {
		t.Fatal(err)
	}
	fixture := testFixture()
	fixture.Source = `
		export async function run(input, ctx) {
			console.log('discard this');
			const operation = await ctx.request('operation', {first: true});
			const weather = await (await fetch('https://example.com/weather', {
				headers: {Accept: 'application/geo+json', 'User-Agent': 'Weather Demo'},
				redirect: 'error', signal: AbortSignal.timeout(10_000),
			})).json();
			return {input, operation, weather};
		}`
	result := engine.execute(ctx, fixture, func(_ context.Context, req outboundRequest) (outboundResponse, error) {
		switch {
		case req.Operation == "operation" && string(req.Params) == `{"first":true}`:
			return outboundResponse{Status: 200, Body: json.RawMessage(`[1,2]`)}, nil
		case req.URL == "https://example.com/weather" && req.Method == "GET" && req.Redirect == "error":
			return outboundResponse{Status: 200, Body: json.RawMessage(`{"temperature":26}`)}, nil
		default:
			return outboundResponse{}, errors.New("unexpected request")
		}
	})
	const want = `{"input":null,"operation":[1,2],"weather":{"temperature":26}}`
	if result.Status != runlog.Succeeded || string(result.Output) != want {
		t.Fatalf("execution returned %s %s (%+v), want %s", result.Status, result.Output, result.Error, want)
	}
	fixture.Source = `export function run() { while (true) {} }`
	running, stop := context.WithTimeout(ctx, 500*time.Millisecond)
	defer stop()
	result = engine.execute(running, fixture, nil)
	if running.Err() != context.DeadlineExceeded || result.Status == runlog.Succeeded {
		t.Fatalf("execution ignored its deadline: %+v", result)
	}
	if entries, err := os.ReadDir(engine.workspace); err != nil || len(entries) != 0 {
		t.Fatalf("sandbox state left in the Runner workspace: %v (%v)", entries, err)
	}
}

func TestExchangeKeepsResultUnknownIfSandboxExits(t *testing.T) {
	var sent bytes.Buffer
	result := exchange(t.Context(), &sent, strings.NewReader(""), json.RawMessage(`null`), nil)
	if result.Status != runlog.Unknown || result.Error == nil || result.Error.Code != "execution_unconfirmed" {
		t.Fatalf("sandbox exited before reporting an outcome: %+v", result)
	}
}
