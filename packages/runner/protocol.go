package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"

	"wrapeo/internal/runlog"
)

const maxRequests = 32

type sandboxFrame struct {
	Type   string          `json:"type"`
	Result json.RawMessage `json:"result"`
	outboundRequest
}

func exchange(ctx context.Context, stdin io.Writer, stdout io.Reader, input json.RawMessage, request broker) runlog.Result {
	broken := failed("sandbox_protocol", "procedure sandbox did not return a valid result")
	encoder := json.NewEncoder(stdin)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(struct {
		Input json.RawMessage `json:"input"`
	}{Input: input}); err != nil {
		return broken
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 32<<10), runlog.MaxValueBytes+1024)
	remaining := maxRequests
	for scanner.Scan() {
		if ctx.Err() != nil {
			break
		}
		var frame sandboxFrame
		if err := json.Unmarshal(scanner.Bytes(), &frame); err != nil {
			return broken
		}
		switch frame.Type {
		case "request":
			if remaining == 0 {
				return broken
			}
			remaining--
			var reply struct {
				Response *outboundResponse `json:"response,omitempty"`
			}
			if validRequest(frame.outboundRequest) {
				response, err := request(ctx, frame.outboundRequest)
				if err == nil && response.Status >= 200 && response.Status <= 599 &&
					len(response.Body) <= runlog.MaxValueBytes && json.Valid(response.Body) {
					reply.Response = &response
				}
			}
			if err := encoder.Encode(reply); err != nil {
				return broken
			}
		case "result":
			var result runlog.Result
			if err := json.Unmarshal(frame.Result, &result); err != nil {
				return broken
			}
			if result.Status == runlog.Succeeded && len(result.Output) <= runlog.MaxValueBytes && json.Valid(result.Output) && result.Error == nil {
				return result
			}
			if result.Status == runlog.Failed && len(result.Output) == 0 && result.Error != nil {
				return sandboxFailure(result.Error.Code)
			}
			return broken
		default:
			return broken
		}
	}
	if scanner.Err() != nil {
		return broken
	}
	return runlog.Result{
		Status: runlog.Unknown,
		Error:  &runlog.Error{Code: "execution_unconfirmed", Message: "sandbox exited before reporting a result"},
	}
}

func sandboxFailure(code string) runlog.Result {
	switch code {
	case "runtime_version":
		return failed(code, "procedure requires Node.js 26")
	case "missing_entrypoint":
		return failed(code, "main.mjs must export a run function")
	case "procedure_error":
		return failed(code, "JavaScript procedure threw an error")
	case "invalid_output":
		return failed(code, "result must be a serializable JSON value")
	case "output_limit":
		return failed(code, "serialized result exceeds the size limit")
	default:
		return failed("sandbox_protocol", "procedure sandbox did not return a valid result")
	}
}

func validRequest(req outboundRequest) bool {
	if req.Operation != "" && req.URL == "" && req.Method == "" && req.Redirect == "" {
		var params map[string]json.RawMessage
		return len(req.Operation) <= 128 && len(req.Params) <= runlog.MaxValueBytes &&
			json.Unmarshal(req.Params, &params) == nil && params != nil
	}
	return req.Operation == "" && len(req.Params) == 0 && req.Method == "GET" &&
		len(req.URL) <= 8192 && strings.HasPrefix(req.URL, "https://") &&
		(req.Redirect == "" || req.Redirect == "error" || req.Redirect == "follow")
}
