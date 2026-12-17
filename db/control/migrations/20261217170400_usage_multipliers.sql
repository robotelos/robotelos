-- Credit multipliers (ADR 0041, plan task U3.1): how many credits one token of a model costs, as the fraction num/den.
--
--   * provider and model may be '*' for any; an exact pair beats a model wildcard, which beats a provider wildcard, which beats
--     '*'/'*' (usage.Catalog resolves it).
--   * The usage role reads the table on every forward pass, so a change applies to the next event; events already sent keep
--     their credits (an event is immutable once the meter has it, ADR 0041 consequences).
--   * The migration seeds the default of one credit per thousand tokens. An editor comes with the plan catalog (slice S2); until
--     then a platform operator changes the rows with SQL as robotelos_control.

CREATE TABLE IF NOT EXISTS usage_multipliers (
    provider text NOT NULL CHECK (provider <> ''),
    model text NOT NULL CHECK (model <> ''),
    num bigint NOT NULL CHECK (num >= 0),
    den bigint NOT NULL CHECK (den > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, model)
);

INSERT INTO usage_multipliers (provider, model, num, den) VALUES ('*', '*', 1, 1000) ON CONFLICT DO NOTHING;

GRANT SELECT, INSERT, UPDATE, DELETE ON usage_multipliers TO robotelos_control;
ALTER TABLE usage_multipliers ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_multipliers FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS control_all ON usage_multipliers;
CREATE POLICY control_all ON usage_multipliers FOR ALL TO robotelos_control USING (true) WITH CHECK (true);
