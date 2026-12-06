package main

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
)

func (a api) listRuns(w http.ResponseWriter, r *http.Request) {
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || !validHistoryParams(params) {
		respondError(w, http.StatusBadRequest, "provide procedure slug and optional limit and cursor")
		return
	}
	slug := params.Get("procedure")
	limit := runlog.DefaultPageSize
	if params.Has("limit") {
		limit, err = strconv.Atoi(params.Get("limit"))
		if err != nil || limit < 1 || limit > runlog.MaxPageSize {
			respondError(w, http.StatusBadRequest, "limit must be an integer between 1 and 100")
			return
		}
	}
	var cursor *runlog.Cursor
	if params.Has("cursor") {
		cursor = parseCursor(slug, params.Get("cursor"))
		if cursor == nil {
			respondError(w, http.StatusBadRequest, "invalid cursor for this procedure")
			return
		}
	}
	runs, err := a.store.ListRuns(r.Context(), slug, cursor, limit+1, agentOwner(r.Context()))
	if errors.Is(err, pgx.ErrNoRows) {
		respondError(w, http.StatusNotFound, "procedure not found")
		return
	}
	if err != nil {
		internalError(w, "list runs", err)
		return
	}
	page := runlog.Page{Runs: runs}
	if len(runs) > limit {
		page.Runs = runs[:limit]
		last := page.Runs[limit-1]
		sortTime := last.StartedAt
		if last.QueuedAt != nil {
			sortTime = *last.QueuedAt
		}
		page.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(slug + "/" + sortTime.UTC().Format(time.RFC3339Nano) + "/" + last.RunID))
	}
	respond(w, http.StatusOK, page)
}

func validHistoryParams(params url.Values) bool {
	for key, values := range params {
		if len(values) != 1 || (key != "procedure" && key != "limit" && key != "cursor") {
			return false
		}
	}
	return procedure.ValidSlug(params.Get("procedure"))
}

func parseCursor(slug, raw string) *runlog.Cursor {
	if len(raw) > 256 {
		return nil
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil
	}
	cursorSlug, rest, ok := strings.Cut(string(data), "/")
	if !ok || cursorSlug != slug {
		return nil
	}
	timestamp, id, ok := strings.Cut(rest, "/")
	started, err := time.Parse(time.RFC3339Nano, timestamp)
	if !ok || err != nil || !procedure.ValidVersionID(id) {
		return nil
	}
	return &runlog.Cursor{StartedAt: started, RunID: id}
}
