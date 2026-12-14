BEGIN;

UPDATE roles
SET permissions = permissions & ~(1::bigint << 6)
WHERE permissions = 3169
  AND id IN (SELECT role_id FROM attachment_permission_migration);

DROP TABLE attachment_permission_migration;

COMMIT;
