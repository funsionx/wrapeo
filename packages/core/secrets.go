package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"wrapeo/internal/procedure"
	"wrapeo/packages/core/internal/postgres"
)

type secretSlot struct {
	Name       string `json:"name"`
	Configured bool   `json:"configured"`
}
type secretMetadata struct {
	Slots      []secretSlot          `json:"slots"`
	VersionID  string                `json:"version_id"`
	Approved   bool                  `json:"approved"`
	Operations []procedure.Operation `json:"operations"`
}

func (a api) adminSecrets(w http.ResponseWriter, r *http.Request) {
	a.describeSecrets(w, r, nil, r.URL.Query().Get("version_id"))
}

func (a api) sessionSecrets(w http.ResponseWriter, r *http.Request, identity postgres.SecretIdentity) {
	a.describeSecrets(w, r, &identity, r.URL.Query().Get("version_id"))
}

func (a api) describeSecrets(w http.ResponseWriter, r *http.Request, identity *postgres.SecretIdentity, version string) {
	slug := r.PathValue("slug")
	if !procedure.ValidSlug(slug) || (version != "" && !procedure.ValidVersionID(version)) {
		respondError(w, http.StatusBadRequest, "expected a procedure slug and optional version UUID")
		return
	}
	var agent, principal *string
	if identity != nil {
		agent, principal = &identity.AgentID, &identity.PrincipalID
	}
	v, err := a.store.SecretVersion(r.Context(), slug, version, agent)
	if err != nil {
		runStoreError(w, "read procedure credential metadata", err)
		return
	}
	ops, err := procedure.ParseOperations(v.Manifest)
	if err != nil {
		internalError(w, "parse procedure operations", err)
		return
	}
	meta := secretMetadata{VersionID: v.VersionID, Approved: v.Approved, Slots: []secretSlot{}, Operations: append([]procedure.Operation{}, ops...)}
	for _, name := range procedure.RequiredSecrets(ops) {
		configured, err := a.store.SecretConfigured(r.Context(), v.ProcedureID, principal, name, procedure.SecretBinding(ops, name))
		if err != nil {
			internalError(w, "inspect procedure credential slot", err)
			return
		}
		meta.Slots = append(meta.Slots, secretSlot{Name: name, Configured: configured})
	}
	respond(w, http.StatusOK, meta)
}

func (a api) approveSecrets(w http.ResponseWriter, r *http.Request) {
	var request struct {
		VersionID string `json:"version_id"`
	}
	if !decodeRequestLimit(w, r, &request, 1024, "request exceeds 1 KiB") {
		return
	}
	slug := r.PathValue("slug")
	if !procedure.ValidSlug(slug) || !procedure.ValidVersionID(request.VersionID) {
		respondError(w, http.StatusBadRequest, "expected a procedure slug and version UUID")
		return
	}
	if err := a.store.ApproveSecretVersion(r.Context(), slug, request.VersionID); err != nil {
		runStoreError(w, "approve procedure credential operations", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func issueCredential(prefix string) (string, [32]byte) {
	var entropy [32]byte
	rand.Read(entropy[:])
	value := prefix + base64.RawURLEncoding.EncodeToString(entropy[:])
	return value, sha256.Sum256([]byte(value))
}

func (a api) createSecretInvitation(w http.ResponseWriter, r *http.Request) {
	if a.secretBox == nil {
		respondError(w, http.StatusServiceUnavailable, "procedure secrets need an installation encryption key")
		return
	}
	var request struct {
		AgentID          string `json:"agent_token_id"`
		PrincipalTokenID string `json:"principal_token_id"`
		ProcedureSlug    string `json:"procedure_slug"`
		VersionID        string `json:"version_id"`
	}
	if !decodeRequestLimit(w, r, &request, 1024, "request exceeds 1 KiB") {
		return
	}
	if !procedure.ValidVersionID(request.AgentID) || (request.PrincipalTokenID != "" && !procedure.ValidVersionID(request.PrincipalTokenID)) {
		respondError(w, http.StatusBadRequest, "expected agent token UUIDs")
		return
	}
	if (request.ProcedureSlug != "" && !procedure.ValidSlug(request.ProcedureSlug)) ||
		(request.VersionID != "" && (request.ProcedureSlug == "" || !procedure.ValidVersionID(request.VersionID))) {
		respondError(w, http.StatusBadRequest, "expected an optional procedure slug and version UUID")
		return
	}
	value, digest := issueCredential("wei_")
	target := postgres.SecretInvitationTarget{Slug: request.ProcedureSlug, VersionID: request.VersionID}
	expires, versionID, err := a.store.CreateSecretInvitation(r.Context(), request.AgentID, request.PrincipalTokenID, digest[:], target)
	switch {
	case errors.Is(err, postgres.ErrSecretInvitationAccess):
		respondError(w, http.StatusForbidden, err.Error())
		return
	case errors.Is(err, pgx.ErrNoRows):
		respondError(w, http.StatusNotFound, "agent token or credential procedure version not found")
		return
	case err != nil:
		runStoreError(w, "create credential setup invitation", err)
		return
	}
	respond(w, http.StatusCreated, struct {
		Invitation string    `json:"invitation"`
		ExpiresAt  time.Time `json:"expires_at"`
		VersionID  string    `json:"version_id,omitempty"`
	}{value, expires, versionID})
}

func (a api) exchangeInvitation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if a.secretBox == nil {
		respondError(w, http.StatusServiceUnavailable, "procedure secrets need an installation encryption key")
		return
	}
	var request struct {
		Invitation string `json:"invitation"`
	}
	if !decodeRequestLimit(w, r, &request, 1024, "request exceeds 1 KiB") {
		return
	}
	if !validSetupCredential(request.Invitation, "wei_") {
		respondError(w, http.StatusUnauthorized, "invalid, used, or expired invitation")
		return
	}
	invite := sha256.Sum256([]byte(request.Invitation))
	session, digest := issueCredential("wes_")
	expires, err := a.store.ExchangeSecretInvitation(r.Context(), invite[:], digest[:])
	if errors.Is(err, pgx.ErrNoRows) {
		respondError(w, http.StatusUnauthorized, "invalid, used, or expired invitation")
		return
	}
	if err != nil {
		internalError(w, "exchange credential setup invitation", err)
		return
	}
	respond(w, http.StatusCreated, struct {
		Session   string    `json:"session"`
		ExpiresAt time.Time `json:"expires_at"`
	}{session, expires})
}

func validSetupCredential(value, prefix string) bool {
	raw, ok := strings.CutPrefix(value, prefix)
	if !ok || len(raw) != base64.RawURLEncoding.EncodedLen(32) {
		return false
	}
	_, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	return err == nil
}

func (a api) withSecretSession(fn func(http.ResponseWriter, *http.Request, postgres.SecretIdentity)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		scheme, value, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || !validSetupCredential(value, "wes_") {
			rejectCredential(w)
			return
		}
		digest := sha256.Sum256([]byte(value))
		identity, err := a.store.SecretSession(r.Context(), digest[:])
		if errors.Is(err, pgx.ErrNoRows) {
			rejectCredential(w)
			return
		}
		if err != nil {
			internalError(w, "validate credential setup session", err)
			return
		}
		fn(w, r, identity)
	}
}

func secretSlotID(procedureID, principal, name, binding string) string {
	return strings.Join([]string{procedureID, principal, name, binding}, "/")
}

func (a api) writeSecret(w http.ResponseWriter, r *http.Request, identity postgres.SecretIdentity) {
	if a.secretBox == nil {
		respondError(w, http.StatusServiceUnavailable, "procedure secrets need an installation encryption key")
		return
	}
	slug, name := r.PathValue("slug"), r.PathValue("name")
	version := r.URL.Query().Get("version_id")
	if !procedure.ValidSlug(slug) || !procedure.ValidVersionID(version) {
		respondError(w, http.StatusBadRequest, "expected a procedure slug and version UUID")
		return
	}
	allowInactive := r.URL.Query().Get("allow_inactive") == "true"
	selection := ""
	if allowInactive {
		selection = version
	}
	v, err := a.store.SecretVersion(r.Context(), slug, selection, &identity.AgentID)
	if err != nil {
		runStoreError(w, "read credential slot", err)
		return
	}
	if !strings.EqualFold(v.VersionID, version) {
		respondError(w, http.StatusConflict, "the active version changed; reopen the procedure to review its operations")
		return
	}
	if !v.Approved {
		respondError(w, http.StatusConflict, "this procedure version requires credential approval in Analytics")
		return
	}
	ops, err := procedure.ParseOperations(v.Manifest)
	if err != nil || !slices.Contains(procedure.RequiredSecrets(ops), name) {
		respondError(w, http.StatusNotFound, "credential slot not found")
		return
	}
	binding := procedure.SecretBinding(ops, name)
	var data []byte
	if r.Method == http.MethodPut {
		var request struct {
			Value string `json:"value"`
		}
		if !decodeRequestLimit(w, r, &request, 16<<10, "request exceeds 16 KiB") {
			return
		}
		if len(request.Value) < 1 || len(request.Value) > 4096 || strings.ContainsFunc(request.Value, func(ch rune) bool { return ch < '!' || ch > '~' }) {
			respondError(w, http.StatusUnprocessableEntity, "provide a bearer credential with 1 to 4096 characters and no spaces")
			return
		}
		value := []byte(request.Value)
		data, err = a.secretBox.Seal(secretSlotID(v.ProcedureID, identity.PrincipalID, name, binding), value)
		clear(value)
		if err != nil {
			respondError(w, http.StatusInternalServerError, "could not save the credential")
			return
		}
	}
	if err := a.store.WriteSecret(r.Context(), v, identity, name, binding, a.secretBox.KeyID(), data, allowInactive); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			respondError(w, http.StatusConflict, "procedure access or the active version changed")
			return
		}
		respondError(w, http.StatusInternalServerError, "could not update the credential")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a api) brokerRequest(w http.ResponseWriter, r *http.Request) {
	var request struct {
		AttemptID string          `json:"attempt_id"`
		Operation string          `json:"operation"`
		Params    json.RawMessage `json:"params"`
		URL       string          `json:"url"`
		Method    string          `json:"method"`
		Redirect  string          `json:"redirect"`
	}
	if !decodeRequestLimit(w, r, &request, 32<<10, "request exceeds 32 KiB") {
		return
	}
	id := r.PathValue("id")
	if !validAttempt(w, id, request.AttemptID) {
		return
	}
	credentialed := request.Operation != ""
	if (credentialed && (request.URL != "" || request.Method != "" || request.Redirect != "")) ||
		(!credentialed && (request.URL == "" || (request.Method != "" && request.Method != http.MethodGet) ||
			(request.Redirect != "" && request.Redirect != "follow" && request.Redirect != "error"))) {
		respondError(w, http.StatusBadRequest, "expected an approved operation or a public HTTPS GET")
		return
	}
	manifest, procedureID, principal, deadline, err := a.store.AttemptContext(r.Context(), id, request.AttemptID, credentialed)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			respondError(w, http.StatusForbidden, "run access expired or the request quota was reached")
			return
		}
		internalError(w, "authorize provider request", err)
		return
	}
	ctx, stop := context.WithDeadline(r.Context(), deadline)
	defer stop()
	if !credentialed {
		result, err := a.provider.Fetch(ctx, request.URL, request.Redirect != "error")
		if err != nil {
			respondError(w, http.StatusBadGateway, "the public HTTPS request failed")
			return
		}
		respond(w, http.StatusOK, result)
		return
	}
	operations, err := procedure.ParseOperations(manifest)
	index := slices.IndexFunc(operations, func(op procedure.Operation) bool { return op.Name == request.Operation })
	if err != nil || index < 0 || principal == nil || a.secretBox == nil {
		respondError(w, http.StatusForbidden, "the operation is unavailable on this version")
		return
	}
	params := map[string]any{}
	if len(request.Params) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(request.Params))
		decoder.UseNumber()
		if err := decoder.Decode(&params); err != nil {
			respondError(w, http.StatusBadRequest, "operation parameters must be an object")
			return
		}
	}
	op := operations[index]
	name := strings.TrimPrefix(op.Secret, "$")
	binding := procedure.SecretBinding(operations, name)
	key, data, err := a.store.EncryptedSecret(ctx, procedureID, *principal, name, binding)
	if err != nil {
		respondError(w, http.StatusConflict, "configure "+name+" in Analytics")
		return
	}
	secret, err := a.secretBox.Open(key, secretSlotID(procedureID, *principal, name, binding), data)
	if err != nil {
		respondError(w, http.StatusConflict, "the operation credential must be configured again")
		return
	}
	defer clear(secret)
	result, err := a.provider.Perform(ctx, op, params, secret)
	if err != nil {
		respondError(w, http.StatusBadGateway, "the credentialed provider request failed")
		return
	}
	respond(w, http.StatusOK, result)
}
