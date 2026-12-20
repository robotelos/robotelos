-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the rules of delivery of a destination (migration 20261222100000).

BEGIN;

SELECT plan(10);

SELECT has_column('robotelos_notification_destinations', 'priority');
SELECT has_column('robotelos_notification_destinations', 'quiet_from');
SELECT col_has_check('robotelos_notification_destinations', 'zone', 'a zone must be a known one');

INSERT INTO robotelos_notification_destinations (destination_id, account_id, principal_id, channel, address)
VALUES ('dst_1', 'acct_1', 'p_1', 'whatsapp', '+49');

SELECT throws_ok(
  $$ INSERT INTO robotelos_notification_destinations (destination_id, account_id, principal_id, channel, address, zone) VALUES ('dst_z', 'acct_1', 'p_1', 'sms', '+49', 'Mars/Olympus') $$,
  '23514', NULL, 'an unknown zone is refused, so that a claim never fails on it'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_notification_destinations (destination_id, account_id, principal_id, channel, address, quiet_from) VALUES ('dst_q', 'acct_1', 'p_1', 'sms', '+49', '22:00') $$,
  '23514', NULL, 'a quiet window has both ends'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_notification_destinations (destination_id, account_id, principal_id, channel, address, max_per_period) VALUES ('dst_l', 'acct_1', 'p_1', 'sms', '+49', 3) $$,
  '23514', NULL, 'a limit has its period'
);
SELECT column_privs_are('robotelos_notification_destinations', 'priority', 'robotelos_app', ARRAY['INSERT', 'SELECT'], 'the application sets the rules when it registers a destination and cannot change them');
SELECT column_privs_are('robotelos_notification_destinations', 'quiet_until', 'robotelos_app', ARRAY['INSERT', 'SELECT'], 'the quiet window cannot be changed by the application');
SELECT column_privs_are('robotelos_notification_destinations', 'max_per_period', 'robotelos_app', ARRAY['INSERT', 'SELECT'], 'the limit cannot be changed by the application');
SELECT column_privs_are('robotelos_notification_destinations', 'revoked_at', 'robotelos_app', ARRAY['INSERT', 'SELECT', 'UPDATE'], 'the application can still revoke');

SELECT * FROM finish();
ROLLBACK;
