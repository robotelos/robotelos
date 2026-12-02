-- Local development only. The password is a disposable, published credential.
DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_web') THEN
        ALTER ROLE robotelos_web LOGIN PASSWORD 'local-only-web';
    ELSE
        CREATE ROLE robotelos_web LOGIN PASSWORD 'local-only-web';
    END IF;
END
$$;

GRANT robotelos_app TO robotelos_web;

DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_gateway_worker') THEN
        ALTER ROLE robotelos_gateway_worker LOGIN PASSWORD 'local-only-worker';
    ELSE
        CREATE ROLE robotelos_gateway_worker LOGIN PASSWORD 'local-only-worker';
    END IF;
END
$$;

GRANT robotelos_worker TO robotelos_gateway_worker;
