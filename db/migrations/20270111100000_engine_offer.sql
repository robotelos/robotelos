-- What the engine can do (robotelos/robotelos#886): the ids of the capabilities it offers, written when it starts. The gateway shows them to the
-- interpreter for orientation, so that it does not name an ability that has no source in this installation. One row for the installation, no
-- account: the list is the same for all of them, and it grants nothing.

CREATE TABLE IF NOT EXISTS robotelos_engine_offer (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    capabilities jsonb NOT NULL CHECK (jsonb_typeof(capabilities) = 'array'),
    offered_at timestamptz NOT NULL DEFAULT now()
);

GRANT SELECT, INSERT, UPDATE ON robotelos_engine_offer TO robotelos_engine;
GRANT SELECT ON robotelos_engine_offer TO robotelos_app;

ALTER TABLE robotelos_engine_offer ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_engine_offer FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS engine_all ON robotelos_engine_offer;
CREATE POLICY engine_all ON robotelos_engine_offer FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS app_reads ON robotelos_engine_offer;
CREATE POLICY app_reads ON robotelos_engine_offer FOR SELECT TO robotelos_app USING (true);
