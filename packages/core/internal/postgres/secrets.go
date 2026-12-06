package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type SecretIdentity struct {
	AgentID     string
	PrincipalID string
}

const activeRunToken = `revoked_at IS NULL AND expires_at > statement_timestamp() AND 'runs:execute' = ANY(scopes)`

var ErrSecretInvitationAccess = errors.New("grant this agent token access to the procedure version before creating an invitation")

type SecretInvitationTarget struct {
	Slug      string
	VersionID string
}

func (s Store) CreateSecretInvitation(ctx context.Context, agent, linkedAgent string, digest []byte, target SecretInvitationTarget) (time.Time, string, error) {
	var expires time.Time
	var versionID string
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var principal *string
		if err := tx.QueryRow(ctx, `SELECT secret_principal_id FROM agent_tokens WHERE id=$1 AND `+activeRunToken+` FOR UPDATE`, agent).Scan(&principal); err != nil {
			return err
		}
		if target.Slug != "" {
			var permitted bool
			err := tx.QueryRow(ctx, `
				SELECT v.id, wrapeo_can_read_version_v1(p.protected,v.id,$3)
				FROM procedures p JOIN procedure_versions v ON v.procedure_id=p.id
				WHERE p.slug=$1 AND v.id=COALESCE(NULLIF($2,'')::uuid,p.active_version_id)
				  AND v.uses_credentials`, target.Slug, target.VersionID, agent).Scan(&versionID, &permitted)
			if err != nil {
				return err
			}
			if !permitted {
				return ErrSecretInvitationAccess
			}
		}
		if linkedAgent != "" {
			var existing string
			if err := tx.QueryRow(ctx, `SELECT secret_principal_id FROM agent_tokens WHERE id=$1 AND secret_principal_id IS NOT NULL`, linkedAgent).Scan(&existing); err != nil {
				return err
			}
			if principal != nil && *principal != existing {
				return ErrRunConflict
			}
			principal = &existing
		}
		if principal == nil {
			var newID string
			if err := tx.QueryRow(ctx, `INSERT INTO secret_principals DEFAULT VALUES RETURNING id`).Scan(&newID); err != nil {
				return err
			}
			principal = &newID
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_tokens SET secret_principal_id=$2 WHERE id=$1`, agent, principal); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM secret_invitations WHERE agent_token_id=$1 OR expires_at<=statement_timestamp()`, agent); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO secret_invitations (digest,agent_token_id,expires_at)
   VALUES($1,$2,statement_timestamp()+interval '15 minutes') RETURNING expires_at`, digest, agent).Scan(&expires)
	})
	return expires, versionID, err
}

func (s Store) ExchangeSecretInvitation(ctx context.Context, invitation, session []byte) (time.Time, error) {
	var expires time.Time
	err := s.DB.QueryRow(ctx, `
  WITH consumed AS (
   DELETE FROM secret_invitations i USING agent_tokens t WHERE i.digest=$1 AND i.agent_token_id=t.id
    AND i.expires_at>statement_timestamp() AND t.revoked_at IS NULL AND t.expires_at>statement_timestamp() AND 'runs:execute'=ANY(t.scopes)
   RETURNING i.agent_token_id,t.expires_at
  )
  INSERT INTO secret_sessions (digest,agent_token_id,expires_at)
  SELECT $2,agent_token_id,LEAST(expires_at,statement_timestamp()+interval '1 hour') FROM consumed
  RETURNING expires_at`, invitation, session).Scan(&expires)
	return expires, err
}

func (s Store) SecretSession(ctx context.Context, digest []byte) (SecretIdentity, error) {
	var identity SecretIdentity
	err := s.DB.QueryRow(ctx, `
  SELECT t.id,t.secret_principal_id FROM secret_sessions s JOIN agent_tokens t ON t.id=s.agent_token_id
  WHERE s.digest=$1 AND s.expires_at>statement_timestamp() AND t.revoked_at IS NULL AND t.expires_at>statement_timestamp()
    AND 'runs:execute'=ANY(t.scopes) AND t.secret_principal_id IS NOT NULL`, digest).Scan(&identity.AgentID, &identity.PrincipalID)
	return identity, err
}

type SecretVersion struct {
	ProcedureID string
	VersionID   string
	Manifest    json.RawMessage
	Approved    bool
}

func (s Store) SecretVersion(ctx context.Context, slug, version string, agent *string) (SecretVersion, error) {
	var v SecretVersion
	err := s.DB.QueryRow(ctx, `
  SELECT p.id,v.id,v.manifest,EXISTS(SELECT 1 FROM procedure_secret_approvals a WHERE a.version_id=v.id)
  FROM procedure_versions v JOIN procedures p ON p.id=v.procedure_id
  WHERE p.slug=$1 AND v.id=COALESCE(NULLIF($2,'')::uuid,p.active_version_id)
    AND wrapeo_can_read_version_v1(p.protected,v.id,$3)`, slug, version, agent).Scan(&v.ProcedureID, &v.VersionID, &v.Manifest, &v.Approved)
	return v, err
}

func (s Store) ApproveSecretVersion(ctx context.Context, slug, version string) error {
	tag, err := s.DB.Exec(ctx, `
  INSERT INTO procedure_secret_approvals(version_id)
  SELECT v.id FROM procedure_versions v JOIN procedures p ON p.id=v.procedure_id
  WHERE p.slug=$1 AND p.deleted_at IS NULL AND v.id=$2 AND v.uses_credentials
  ON CONFLICT (version_id) DO UPDATE SET approved_at=procedure_secret_approvals.approved_at`, slug, version)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

func (s Store) SecretConfigured(ctx context.Context, procedureID string, principal *string, name, binding string) (bool, error) {
	var configured bool
	err := s.DB.QueryRow(ctx, `
  SELECT EXISTS(SELECT 1 FROM procedure_secrets WHERE procedure_id=$1 AND ($2::uuid IS NULL OR principal_id=$2)
    AND name=$3 AND binding=$4)`, procedureID, principal, name, binding).Scan(&configured)
	return configured, err
}

func (s Store) EncryptedSecret(ctx context.Context, procedureID, principal, name, binding string) (string, []byte, error) {
	var key string
	var data []byte
	err := s.DB.QueryRow(ctx, `
  SELECT key_id,ciphertext FROM procedure_secrets WHERE procedure_id=$1 AND principal_id=$2 AND name=$3 AND binding=$4`,
		procedureID, principal, name, binding).Scan(&key, &data)
	return key, data, err
}

func (s Store) WriteSecret(ctx context.Context, v SecretVersion, actor SecretIdentity, name, binding, key string, data []byte, allowInactive bool) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `
   SELECT v.id FROM procedure_versions v JOIN procedures p ON p.id=v.procedure_id
   JOIN agent_tokens t ON t.id=$3 AND t.secret_principal_id=$4
   WHERE v.id=$1 AND p.id=$2 AND ($5 OR p.active_version_id=v.id) AND v.uses_credentials
     AND wrapeo_can_read_version_v1(p.protected,v.id,t.id)
     AND t.revoked_at IS NULL AND t.expires_at>statement_timestamp() AND 'runs:execute'=ANY(t.scopes)
     AND EXISTS(SELECT 1 FROM procedure_secret_approvals a WHERE a.version_id=v.id)
   FOR SHARE OF p,t`, v.VersionID, v.ProcedureID, actor.AgentID, actor.PrincipalID, allowInactive).Scan(&id)
		if err != nil {
			return err
		}
		action := "set"
		if data == nil {
			action = "delete"
			tag, err := tx.Exec(ctx, `DELETE FROM procedure_secrets WHERE procedure_id=$1 AND principal_id=$2 AND name=$3 AND binding=$4`,
				v.ProcedureID, actor.PrincipalID, name, binding)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
		} else {
			_, err = tx.Exec(ctx, `
    INSERT INTO procedure_secrets (procedure_id,principal_id,name,binding,key_id,ciphertext)
    VALUES ($1,$2,$3,$4,$5,$6)
    ON CONFLICT (procedure_id,principal_id,name,binding) DO UPDATE
    SET key_id=excluded.key_id,ciphertext=excluded.ciphertext,updated_at=statement_timestamp()`,
				v.ProcedureID, actor.PrincipalID, name, binding, key, data)
			if err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO procedure_secret_events (procedure_id,principal_id,agent_token_id,name,action)
   VALUES ($1,$2,$3,$4,$5)`, v.ProcedureID, actor.PrincipalID, actor.AgentID, name, action)
		return err
	})
}
