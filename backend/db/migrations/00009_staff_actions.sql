-- +goose Up
-- Staff can now move orders on and answer customers (db.StaffActions).
-- Shops made before this get the same grants here.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON p.tenant_id = r.tenant_id AND p.deleted_at IS NULL
WHERE r.slug = 'staff' AND r.deleted_at IS NULL
  AND p.code IN ('orders.manage', 'conversations.reply')
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions rp
USING roles r, permissions p
WHERE rp.role_id = r.id AND rp.permission_id = p.id
  AND r.slug = 'staff' AND p.code IN ('orders.manage', 'conversations.reply');
