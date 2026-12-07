-- The workspace audience becomes the account kind (ADR 0038, point 8).
--
-- "Audience" already means the OAuth2 and OIDC audience claim in this codebase (ROBOTELOS_API_OIDC_AUDIENCE, the token checks).
-- The column says what kind of workspace an account is: 'members' (its own people use the agents) or 'customers' (its customers do).
-- The values, the default and the rule that it cannot change stay as they were.

-- The chain may run again from its start (every file twice): the earlier migration then adds `audience` once more next
-- to `kind`. The column that holds the truth is `kind`, so a returning `audience` is dropped, not renamed.
DROP TRIGGER IF EXISTS accounts_audience_immutable ON accounts;
DO $$
DECLARE
    has_audience boolean := EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = 'accounts'::regclass AND attname = 'audience' AND NOT attisdropped);
    has_kind boolean := EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = 'accounts'::regclass AND attname = 'kind' AND NOT attisdropped);
BEGIN
    IF has_audience AND has_kind THEN
        ALTER TABLE accounts DROP COLUMN audience;
    ELSIF has_audience THEN
        ALTER TABLE accounts RENAME COLUMN audience TO kind;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'accounts_audience_check' AND conrelid = 'accounts'::regclass) THEN
        ALTER TABLE accounts RENAME CONSTRAINT accounts_audience_check TO accounts_kind_check;
    END IF;
END
$$;

CREATE OR REPLACE FUNCTION robotelos_accounts_kind_immutable() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.kind IS DISTINCT FROM OLD.kind THEN
        RAISE EXCEPTION 'the kind of an account cannot change' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;
DROP TRIGGER IF EXISTS accounts_kind_immutable ON accounts;
CREATE TRIGGER accounts_kind_immutable BEFORE UPDATE OF kind ON accounts
    FOR EACH ROW EXECUTE FUNCTION robotelos_accounts_kind_immutable();
DROP FUNCTION IF EXISTS robotelos_accounts_audience_immutable();

-- A function body is read when it runs, so the function that names the column is made again.
CREATE OR REPLACE FUNCTION robotelos_usage_member_budgets_in_force()
    RETURNS TABLE (account_id uuid, member_id uuid, credits bigint)
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT
AS $$
    SELECT b.account_id, b.member_id, b.credits
      FROM usage_member_budgets b
      JOIN accounts a ON a.id = b.account_id AND a.kind = 'members'
      JOIN accounts_memberships m ON m.account_id = b.account_id AND m.user_id = b.member_id
     ORDER BY b.account_id, b.member_id
$$;
