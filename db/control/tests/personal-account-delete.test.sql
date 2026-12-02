-- pgTAP: personal account self-delete grants DELETE on robotelos_users for robotelos_app.

BEGIN;
SELECT plan(1);

SELECT ok(
    has_table_privilege('robotelos_app', 'robotelos_users', 'DELETE'),
    'robotelos_app can delete robotelos_users rows under RLS'
);

SELECT * FROM finish();
ROLLBACK;