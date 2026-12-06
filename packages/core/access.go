package main

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"wrapeo/internal/procedure"
	"wrapeo/packages/core/internal/postgres"
)

const grantPageSize = 50

func (a api) procedureAccess(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !procedure.ValidSlug(slug) {
		respondError(w, http.StatusBadRequest, "invalid procedure slug")
		return
	}
	params, err := url.ParseQuery(r.URL.RawQuery)
	var cursor *postgres.GrantCursor
	if raw := params.Get("cursor"); len(params["cursor"]) == 1 {
		cursor = parseGrantCursor(slug, raw)
	}
	if err != nil || len(params) != 0 && (len(params) != 1 || cursor == nil) {
		respondError(w, http.StatusBadRequest, "expected an optional grant cursor for this procedure")
		return
	}
	access, err := a.store.ProcedureAccess(r.Context(), slug, cursor, grantPageSize+1)
	if reportAccessError(w, "read procedure access", err) {
		return
	}
	page := struct {
		postgres.ProcedureAccess
		NextCursor string `json:"next_cursor,omitempty"`
	}{ProcedureAccess: access}
	if len(access.Grants) > grantPageSize {
		page.Grants = access.Grants[:grantPageSize]
		last := page.Grants[grantPageSize-1]
		page.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(strings.Join([]string{
			slug, last.VersionID, last.AgentTokenID, strconv.FormatInt(access.Revision, 10),
		}, "/")))
	}
	respond(w, http.StatusOK, page)
}

func parseGrantCursor(slug, raw string) *postgres.GrantCursor {
	if len(raw) > 256 {
		return nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil
	}
	parts := strings.Split(string(decoded), "/")
	if len(parts) != 4 || parts[0] != slug || !procedure.ValidVersionID(parts[1]) || !procedure.ValidVersionID(parts[2]) {
		return nil
	}
	revision, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil || revision < 0 {
		return nil
	}
	return &postgres.GrantCursor{VersionID: parts[1], AgentID: parts[2], Revision: revision}
}

func (a api) setProtection(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !procedure.ValidSlug(slug) {
		respondError(w, http.StatusBadRequest, "invalid procedure slug")
		return
	}
	var request struct {
		Protected        *bool  `json:"protected"`
		ExpectedRevision *int64 `json:"expected_revision,omitempty"`
	}
	if !decodeRequestLimit(w, r, &request, 4096, "request exceeds 4 KiB") {
		return
	}
	if request.Protected == nil {
		respondError(w, http.StatusBadRequest, "protected must be a boolean")
		return
	}
	if (!*request.Protected && request.ExpectedRevision == nil) || (request.ExpectedRevision != nil && *request.ExpectedRevision < 0) {
		respondError(w, http.StatusBadRequest, "a nonnegative expected_revision is required to make a procedure public")
		return
	}
	if reportAccessError(w, "update procedure protection", a.store.SetProcedureProtection(r.Context(), slug, *request.Protected, request.ExpectedRevision)) {
		return
	}
	respond(w, http.StatusOK, map[string]bool{"protected": *request.Protected})
}

func (a api) changeProcedureGrant(w http.ResponseWriter, r *http.Request) {
	slug, version, token := r.PathValue("slug"), r.PathValue("version"), r.PathValue("token")
	if !procedure.ValidSlug(slug) || !procedure.ValidVersionID(version) || !procedure.ValidVersionID(token) {
		respondError(w, http.StatusBadRequest, "expected a procedure slug, version UUID and agent token UUID")
		return
	}
	var err error
	if r.Method == http.MethodPut {
		err = a.store.GrantProcedureAccess(r.Context(), slug, version, token)
	} else {
		err = a.store.RevokeProcedureAccess(r.Context(), slug, version, token)
	}
	if !reportAccessError(w, "change procedure grant", err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func reportAccessError(w http.ResponseWriter, operation string, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, pgx.ErrNoRows):
		respondError(w, http.StatusNotFound, "procedure, version or eligible agent token not found")
	case errors.Is(err, postgres.ErrProcedurePublic), errors.Is(err, postgres.ErrEmbeddingInProgress), errors.Is(err, postgres.ErrAccessChanged):
		respondError(w, http.StatusConflict, err.Error())
	default:
		internalError(w, operation, err)
	}
	return true
}
