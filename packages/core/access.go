package main

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"wrapeo/internal/procedure"
	"wrapeo/packages/core/internal/postgres"
)

func (a api) procedureAccess(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !procedure.ValidSlug(slug) {
		respondError(w, http.StatusBadRequest, "invalid procedure slug")
		return
	}
	access, err := a.store.ProcedureAccess(r.Context(), slug)
	if reportAccessError(w, "read procedure access", err) {
		return
	}
	respond(w, http.StatusOK, access)
}

func (a api) setProtection(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !procedure.ValidSlug(slug) {
		respondError(w, http.StatusBadRequest, "invalid procedure slug")
		return
	}
	var request struct {
		Protected *bool `json:"protected"`
	}
	if !decodeRequestLimit(w, r, &request, 4096, "request exceeds 4 KiB") {
		return
	}
	if request.Protected == nil {
		respondError(w, http.StatusBadRequest, "protected must be a boolean")
		return
	}
	if reportAccessError(w, "update procedure protection", a.store.SetProcedureProtection(r.Context(), slug, *request.Protected)) {
		return
	}
	respond(w, http.StatusOK, request)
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
	case errors.Is(err, postgres.ErrProcedurePublic), errors.Is(err, postgres.ErrEmbeddingInProgress):
		respondError(w, http.StatusConflict, err.Error())
	default:
		internalError(w, operation, err)
	}
	return true
}
