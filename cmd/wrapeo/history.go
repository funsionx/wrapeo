package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
)

func listRuns(ctx context.Context, client client, slug string, args []string) (runlog.Page, error) {
	var page runlog.Page
	if !procedure.ValidSlug(slug) {
		return page, fmt.Errorf("invalid procedure slug %q", slug)
	}
	flags := flag.NewFlagSet("runs", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	limit := flags.Int("limit", runlog.DefaultPageSize, "")
	cursor := flags.String("cursor", "", "")
	if err := flags.Parse(args); err != nil {
		return page, err
	}
	if flags.NArg() != 0 {
		return page, fmt.Errorf("%s", usage)
	}
	params := url.Values{"procedure": {slug}, "limit": {strconv.Itoa(*limit)}}
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "cursor" {
			params.Set("cursor", *cursor)
		}
	})
	if err := client.request(ctx, http.MethodGet, params, nil, &page, "v1", "runs"); err != nil {
		return page, err
	}
	if page.Runs == nil {
		return page, fmt.Errorf("invalid Core run history response: expected a runs array")
	}
	return page, nil
}
