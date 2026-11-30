CREATE UNIQUE INDEX procedure_versions_candidate_content
    ON procedure_versions (procedure_id, parent_version_id, content_digest);
