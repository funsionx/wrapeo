package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"wrapeo/internal/procedure"
	"wrapeo/packages/core/internal/postgres"
)

const (
	scopeRead           = "catalog:read"
	scopeRun            = "runs:execute"
	scopePublish        = "versions:publish"
	scopeActivate       = "versions:activate"
	policyManage        = "manage agent tokens"
	policyIdentity      = "credential identity"
	agentTokenPrefix    = "wea_"
	agentTokenByteCount = 32
	agentTokenPageSize  = 50
)

type agentContextKey struct{}

func (a api) authorize(mux *http.ServeMux, policies map[string]string, installation, candidate, manager string) http.Handler {
	installationHash := sha256.Sum256([]byte(installation))
	candidateHash := sha256.Sum256([]byte(candidate))
	managerHash := sha256.Sum256([]byte(manager))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/auth/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		scheme, value, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || value == "" {
			rejectCredential(w)
			return
		}
		digest := sha256.Sum256([]byte(value))
		_, pattern := mux.Handler(r)
		policy := policies[pattern]
		switch {
		case subtle.ConstantTimeCompare(installationHash[:], digest[:]) == 1:
			if policy == policyManage {
				break
			}
			mux.ServeHTTP(w, r)
			return
		case candidate != "" && subtle.ConstantTimeCompare(candidateHash[:], digest[:]) == 1:
			if pattern != candidatePublicationRoute {
				break
			}
			mux.ServeHTTP(w, r)
			return
		case manager != "" && subtle.ConstantTimeCompare(managerHash[:], digest[:]) == 1:
			if policy != policyManage {
				break
			}
			mux.ServeHTTP(w, r)
			return
		case validAgentToken(value):
			agent, err := a.store.ValidAgentToken(r.Context(), digest[:])
			if errors.Is(err, pgx.ErrNoRows) {
				rejectCredential(w)
				return
			}
			if err != nil {
				internalError(w, "verify agent token", err)
				return
			}
			if policy != policyIdentity && !slices.Contains(agent.Scopes, policy) {
				break
			}
			ctx := context.WithValue(r.Context(), agentContextKey{}, &agent)
			mux.ServeHTTP(w, r.WithContext(ctx))
			return
		default:
			rejectCredential(w)
			return
		}
		respondError(w, http.StatusForbidden, "credential does not allow this operation")
	})
}

func rejectCredential(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="wrapeo"`)
	respondError(w, http.StatusUnauthorized, "invalid or expired credential")
}

func validAgentToken(value string) bool {
	raw, ok := strings.CutPrefix(value, agentTokenPrefix)
	if !ok || len(raw) != base64.RawURLEncoding.EncodedLen(agentTokenByteCount) {
		return false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	return err == nil && len(decoded) == agentTokenByteCount
}

func agentOwner(ctx context.Context) *string {
	if agent, ok := ctx.Value(agentContextKey{}).(*postgres.AgentToken); ok {
		return &agent.ID
	}
	return nil
}

func (a api) whoami(w http.ResponseWriter, r *http.Request) {
	agent, ok := r.Context().Value(agentContextKey{}).(*postgres.AgentToken)
	if !ok {
		respond(w, http.StatusOK, map[string]string{"kind": "installation"})
		return
	}
	respond(w, http.StatusOK, struct {
		Kind      string    `json:"kind"`
		ID        string    `json:"id"`
		Name      string    `json:"name"`
		Scopes    []string  `json:"scopes"`
		ExpiresAt time.Time `json:"expires_at"`
	}{"agent", agent.ID, agent.Name, agent.Scopes, agent.ExpiresAt})
}

func (a api) listAgentTokens(w http.ResponseWriter, r *http.Request) {
	params, err := url.ParseQuery(r.URL.RawQuery)
	var cursor *string
	if raw := params.Get("cursor"); len(params["cursor"]) == 1 && procedure.ValidVersionID(raw) {
		cursor = &raw
	}
	if err != nil || len(params) != 0 && (len(params) != 1 || cursor == nil) {
		respondError(w, http.StatusBadRequest, "expected an optional cursor UUID")
		return
	}
	tokens, err := a.store.ListAgentTokens(r.Context(), cursor, agentTokenPageSize+1)
	if err != nil {
		internalError(w, "list agent tokens", err)
		return
	}
	page := struct {
		Tokens     []postgres.AgentToken `json:"tokens"`
		NextCursor string                `json:"next_cursor,omitempty"`
	}{Tokens: tokens}
	if len(tokens) > agentTokenPageSize {
		page.Tokens = tokens[:agentTokenPageSize]
		page.NextCursor = page.Tokens[agentTokenPageSize-1].ID
	}
	respond(w, http.StatusOK, page)
}

func (a api) createAgentToken(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Name    string   `json:"name"`
		Scopes  []string `json:"scopes"`
		TTLDays int      `json:"ttl_days"`
	}
	if !decodeRequestLimit(w, r, &request, 4096, "request exceeds 4 KiB") {
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" || utf8.RuneCountInString(request.Name) > 80 || strings.ContainsFunc(request.Name, unicode.IsControl) {
		respondError(w, http.StatusBadRequest, "name must contain 1 to 80 characters without control characters")
		return
	}
	if request.TTLDays < 1 || request.TTLDays > 90 || !validAgentScopes(request.Scopes) {
		respondError(w, http.StatusBadRequest, "provide distinct supported scopes and ttl_days between 1 and 90")
		return
	}
	raw := make([]byte, agentTokenByteCount)
	rand.Read(raw)
	token := agentTokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	credential, err := a.store.CreateAgentToken(r.Context(), digest[:], request.Name, request.Scopes, request.TTLDays)
	if err != nil {
		internalError(w, "create agent token", err)
		return
	}
	respond(w, http.StatusCreated, struct {
		Credential postgres.AgentToken `json:"credential"`
		Token      string              `json:"token"`
	}{credential, token})
}

func validAgentScopes(scopes []string) bool {
	allowed := [...]string{scopeRead, scopeRun, scopePublish, scopeActivate}
	if len(scopes) == 0 || len(scopes) > len(allowed) {
		return false
	}
	for i, scope := range scopes {
		if !slices.Contains(allowed[:], scope) || slices.Contains(scopes[:i], scope) {
			return false
		}
	}
	return true
}

func (a api) revokeAgentToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !procedure.ValidVersionID(id) {
		respondError(w, http.StatusBadRequest, "agent token ID must be a UUID")
		return
	}
	revoked, err := a.store.RevokeAgentToken(r.Context(), id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respondError(w, http.StatusNotFound, "agent token not found")
	case err != nil:
		internalError(w, "revoke agent token", err)
	default:
		respond(w, http.StatusOK, struct {
			ID        string    `json:"id"`
			RevokedAt time.Time `json:"revoked_at"`
		}{strings.ToLower(id), revoked})
	}
}
