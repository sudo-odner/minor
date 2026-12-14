BEGIN;

CREATE TABLE attachment_permission_migration (
    role_id UUID PRIMARY KEY REFERENCES roles(id) ON DELETE CASCADE
);

-- The old @everyone preset had view, send, voice connect and voice speak.
WITH updated AS (
    UPDATE roles
    SET permissions = permissions | (1::bigint << 6)
    WHERE id = server_id AND permissions = 3105
    RETURNING id
)
INSERT INTO attachment_permission_migration (role_id)
SELECT id FROM updated;

COMMIT;
