-- +goose Up

-- Small pictures of incoming documents' files (a PDF's first page, an
-- image scaled down), shown in hover cards. A thumbnail is a render of a
-- file's bytes, kept in the file storage so it is made once: it is keyed by
-- the file's content (sha256, as incoming_document_attachments.sha256), so
-- the same bytes share one picture and it never goes stale. It is removed
-- with the last document file of that content (application/incoming).
CREATE TABLE incoming_file_thumbnails (
    tenant_id  UUID        NOT NULL,
    sha256     TEXT        NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    url        TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, sha256)
);

ALTER TABLE incoming_file_thumbnails ENABLE ROW LEVEL SECURITY;
ALTER TABLE incoming_file_thumbnails FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON incoming_file_thumbnails
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE incoming_file_thumbnails;
