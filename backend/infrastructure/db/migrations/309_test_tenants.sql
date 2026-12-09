-- +goose Up

-- A throwaway shop made by the end-to-end tests. Only such a shop can be
-- purged (cmd/purgetenant). The flag is set by cmd/e2etenant, which connects
-- as the table owner; the trigger below refuses any other session, so the
-- application role (and so the API) can never mark or unmark a shop.
ALTER TABLE tenant_settings ADD COLUMN is_test BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose StatementBegin
CREATE FUNCTION tenant_settings_guard_is_test() RETURNS trigger AS $$
DECLARE
    owner_name TEXT;
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NOT NEW.is_test THEN
            RETURN NEW;
        END IF;
    ELSIF NEW.is_test IS NOT DISTINCT FROM OLD.is_test THEN
        RETURN NEW;
    END IF;
    SELECT tableowner INTO owner_name FROM pg_tables
     WHERE schemaname = TG_TABLE_SCHEMA AND tablename = TG_TABLE_NAME;
    IF session_user::text IS DISTINCT FROM owner_name THEN
        RAISE EXCEPTION 'TEST_TENANT_FLAG_OWNER_ONLY: only the table owner may set tenant_settings.is_test'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER tenant_settings_guard_is_test
    BEFORE INSERT OR UPDATE OF is_test ON tenant_settings
    FOR EACH ROW EXECUTE FUNCTION tenant_settings_guard_is_test();

-- +goose Down
DROP TRIGGER tenant_settings_guard_is_test ON tenant_settings;
DROP FUNCTION tenant_settings_guard_is_test();
ALTER TABLE tenant_settings DROP COLUMN is_test;
