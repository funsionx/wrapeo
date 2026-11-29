CREATE FUNCTION wrapeo_search_terms(configuration regconfig, document text)
RETURNS text[]
LANGUAGE sql STABLE STRICT PARALLEL SAFE
RETURN CASE
    WHEN octet_length(document) <= 65536
        THEN tsvector_to_array(to_tsvector(configuration, document))
    -- A valid manifest may contain more terms than a tsvector can store.
    -- Use the same parser and dictionary directly for long descriptions.
    ELSE ARRAY(
        SELECT DISTINCT word
        FROM ts_debug(configuration, document) AS parsed
        CROSS JOIN LATERAL unnest(parsed.lexemes) AS terms(word)
    )
END;
