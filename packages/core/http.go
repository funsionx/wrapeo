package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"wrapeo/internal/procedure"
	"wrapeo/internal/telemetry"
	"wrapeo/packages/core/internal/postgres"
	"wrapeo/packages/core/internal/secrets"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type api struct {
	store     postgres.Store
	find      func(context.Context, string, *string) ([]procedure.SearchResult, error)
	wake      *runWake
	secretBox *secrets.Box
	provider  *secrets.HTTP
	legacy    bool
}

const candidatePublicationRoute = "POST /v1/procedures/{slug}/versions/{parent}/candidate"

func (api api) publicHandler(token, candidateToken, managerToken string) http.Handler {
	mux := http.NewServeMux()
	policies := make(map[string]string)
	route := func(pattern, operation, policy string, handler http.HandlerFunc) {
		policies[pattern] = policy
		mux.HandleFunc(pattern, telemetry.Handler("wrapeo.core."+operation, handler))
	}
	route("GET /v1/procedures", "search", scopeRead, api.search)
	route("POST /v1/procedures/{slug}/versions", "publish", scopePublish, api.publish)
	route(candidatePublicationRoute, "publish_candidate", scopePublish, api.publishCandidateSource)
	route("GET /v1/procedures/{slug}/versions/{version}", "export", scopeRead, api.export)
	route("PUT /v1/procedures/{slug}/active", "activate", scopeActivate, api.activate)
	route("POST /v1/procedures/{slug}/runs", "submit_run", scopeRun, api.submitRun)
	route("GET /v1/admin/procedures/{slug}/secrets", "read_secret_metadata", policyManage, api.adminSecrets)
	route("POST /v1/admin/procedures/{slug}/secrets/approve", "approve_secrets", policyManage, api.approveSecrets)
	route("POST /v1/admin/secret-invitations", "create_secret_invitation", policyManage, api.createSecretInvitation)
	route("DELETE /v1/admin/procedures/{slug}", "delete_procedure", policyManage, api.deleteProcedure)
	route("POST /v1/runs", "register_run", scopeRun, api.registerRun)
	route("GET /v1/runs", "list_runs", scopeRun, api.listRuns)
	route("PUT /v1/runs/{id}/result", "finish_run", scopeRun, api.finishRun)
	route("GET /v1/runs/{id}", "inspect_run", scopeRun, api.inspectRun)
	route("GET /v1/auth/whoami", "whoami", policyIdentity, api.whoami)
	route("GET /v1/auth/agent-tokens", "list_agent_tokens", policyManage, api.listAgentTokens)
	route("POST /v1/auth/agent-tokens", "create_agent_token", policyManage, api.createAgentToken)
	route("DELETE /v1/auth/agent-tokens/{id}", "revoke_agent_token", policyManage, api.revokeAgentToken)
	route("DELETE /v1/auth/agent-tokens/revoked", "archive_revoked_tokens", policyManage, api.archiveRevokedTokens)
	route("GET /v1/auth/procedures/{slug}/access", "read_procedure_access", policyManage, api.procedureAccess)
	route("PUT /v1/auth/procedures/{slug}/access", "set_procedure_protection", policyManage, api.setProtection)
	route("PUT /v1/auth/procedures/{slug}/access/{version}/{token}", "grant_procedure_access", policyManage, api.changeProcedureGrant)
	route("DELETE /v1/auth/procedures/{slug}/access/{version}/{token}", "revoke_procedure_access", policyManage, api.changeProcedureGrant)
	public := http.NewServeMux()
	public.HandleFunc("POST /v1/secret-sessions", api.exchangeInvitation)
	public.HandleFunc("GET /v1/secret-sessions/procedures/{slug}", api.withSecretSession(api.sessionSecrets))
	public.HandleFunc("PUT /v1/secret-sessions/procedures/{slug}/secrets/{name}", api.withSecretSession(api.writeSecret))
	public.HandleFunc("DELETE /v1/secret-sessions/procedures/{slug}/secrets/{name}", api.withSecretSession(api.writeSecret))
	public.Handle("/", api.authorize(mux, policies, token, candidateToken, managerToken))
	return public
}

func (a api) search(w http.ResponseWriter, r *http.Request) {
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(params["q"]) != 1 {
		respondError(w, http.StatusBadRequest, "provide one q search parameter")
		return
	}
	query, err := procedure.ParseSearchQuery(params.Get("q"))
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	results, err := a.find(r.Context(), query, agentOwner(r.Context()))
	if err != nil {
		internalError(w, "search catalog", err)
		return
	}
	respond(w, http.StatusOK, results)
}

func (a api) publish(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !procedure.ValidSlug(slug) {
		respondError(w, http.StatusBadRequest, "invalid procedure slug")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, procedure.MaxBodyBytes))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			respondError(w, http.StatusRequestEntityTooLarge, "package request exceeds 8 MiB")
			return
		}
		respondError(w, http.StatusBadRequest, "could not read package request")
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var p procedure.Publication
	if !utf8.Valid(body) || !json.Valid(body) || decoder.Decode(&p) != nil {
		respondError(w, http.StatusBadRequest, "expected a JSON object with manifest, source and optional parent_version_id")
		return
	}
	if p.ParentVersionID != nil && !procedure.ValidVersionID(*p.ParentVersionID) {
		respondError(w, http.StatusBadRequest, "parent_version_id must be a UUID")
		return
	}
	a.publishVersion(w, r, slug, p)
}

func (a api) publishCandidateSource(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	parent := r.PathValue("parent")
	var id pgtype.UUID
	if !procedure.ValidSlug(slug) || id.Scan(parent) != nil || !strings.EqualFold(id.String(), parent) {
		respondError(w, http.StatusBadRequest, "expected a procedure slug and parent version UUID")
		return
	}
	var edit struct {
		Source string `json:"source"`
	}
	if !decodeRequest(w, r, &edit) {
		return
	}
	version, err := a.store.Export(r.Context(), slug, id, agentOwner(r.Context()))
	if errors.Is(err, pgx.ErrNoRows) {
		respondError(w, http.StatusNotFound, "parent version not found for this procedure")
		return
	}
	if err != nil {
		internalError(w, "read candidate parent manifest", err)
		return
	}
	a.publishVersion(w, r, slug, procedure.Publication{
		Package:         procedure.Package{Manifest: version.Manifest, Source: edit.Source},
		ParentVersionID: &version.VersionID,
	})
}

func (a api) publishVersion(w http.ResponseWriter, r *http.Request, slug string, p procedure.Publication) {
	manifestSlug, digest, err := p.Validate()
	if err != nil {
		respondError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	execution, _ := procedure.ParseExecution(p.Manifest)
	if execution.Runtime == procedure.RuntimeCoreHTTP {
		respondError(w, http.StatusUnprocessableEntity, "core-http-v1 has retired; publish a Node.js procedure version")
		return
	}
	if !a.legacy {
		if len(execution.RequiredEnv) > 0 {
			respondError(w, http.StatusUnprocessableEntity, "required_env has retired; use procedure operations")
			return
		}
	}
	if manifestSlug != slug {
		respondError(w, http.StatusUnprocessableEntity, "manifest slug must match the URL")
		return
	}
	var version procedure.Version
	var created bool
	managed := agentOwner(r.Context()) != nil
	if p.ParentVersionID == nil {
		version, created, err = a.store.PublishFirst(r.Context(), slug, digest, p.Package, managed)
	} else {
		version, created, err = a.store.PublishCandidate(r.Context(), slug, *p.ParentVersionID, digest, p.Package, managed)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		respondError(w, http.StatusNotFound, "procedure or parent version not found")
		return
	}
	if errors.Is(err, postgres.ErrAlreadyPublished) {
		respondError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "22P05" || pgErr.Code == "22003") {
			respondError(w, http.StatusUnprocessableEntity, "manifest contains a value that cannot be stored in JSONB")
			return
		}
		internalError(w, "publish package", err)
		return
	}
	if created {
		respond(w, http.StatusCreated, version)
		return
	}
	respond(w, http.StatusOK, version)
}

func (a api) activate(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var activation procedure.Activation
	if !procedure.ValidSlug(slug) {
		respondError(w, http.StatusBadRequest, "invalid procedure slug")
		return
	}
	if !decodeRequest(w, r, &activation) {
		return
	}
	if !procedure.ValidVersionID(activation.VersionID) || !procedure.ValidVersionID(activation.ExpectedVersionID) {
		respondError(w, http.StatusBadRequest, "version_id and expected_version_id must be UUIDs")
		return
	}
	version, err := a.store.Activate(r.Context(), slug, activation, agentOwner(r.Context()) != nil)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respondError(w, http.StatusNotFound, "target version not found for this procedure")
	case errors.Is(err, postgres.ErrActiveVersionChanged):
		respondError(w, http.StatusConflict, err.Error())
	case err != nil:
		internalError(w, "activate procedure version", err)
	default:
		respond(w, http.StatusOK, version)
	}
}

func (a api) export(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !procedure.ValidSlug(slug) {
		respondError(w, http.StatusBadRequest, "invalid procedure slug")
		return
	}
	var id pgtype.UUID
	if version := r.PathValue("version"); version != "active" {
		if err := id.Scan(version); err != nil || !strings.EqualFold(id.String(), version) {
			respondError(w, http.StatusBadRequest, "expected a version UUID or active")
			return
		}
	}
	exported, err := a.store.Export(r.Context(), slug, id, agentOwner(r.Context()))
	if errors.Is(err, pgx.ErrNoRows) {
		respondError(w, http.StatusNotFound, "procedure version not found")
		return
	}
	if err != nil {
		internalError(w, "export package", err)
		return
	}
	respond(w, http.StatusOK, exported)
}

func internalError(w http.ResponseWriter, operation string, err error) {
	log.Printf("%s: %v", operation, err)
	respondError(w, http.StatusInternalServerError, "internal Core error")
}

func respondError(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(body)
}
