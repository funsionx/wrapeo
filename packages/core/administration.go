package main

import (
	"net/http"

	"wrapeo/internal/procedure"
)

func (a api) deleteProcedure(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !procedure.ValidSlug(slug) {
		respondError(w, http.StatusBadRequest, "invalid procedure slug")
		return
	}
	if !reportAccessError(w, "delete procedure", a.store.DeleteProcedure(r.Context(), slug)) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a api) archiveRevokedTokens(w http.ResponseWriter, r *http.Request) {
	removed, err := a.store.ArchiveRevokedAgentTokens(r.Context())
	if err != nil {
		internalError(w, "archive revoked agent tokens", err)
		return
	}
	respond(w, http.StatusOK, map[string]int64{"removed": removed})
}
