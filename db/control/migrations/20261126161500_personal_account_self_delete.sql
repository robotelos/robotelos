-- Self-service personal account deletion: robotelos_app may delete the signed-in user row under RLS.

GRANT DELETE ON robotelos_users TO robotelos_app;