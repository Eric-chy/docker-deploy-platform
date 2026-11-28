INSERT OR IGNORE INTO route_permissions(code, name, path)
VALUES ('project:terminal', 'Project Terminal', '/deploy/projects');

DELETE FROM route_permissions WHERE code = 'node:terminal';
