-- The engine stops work whose arrangement the other side undid (robotelos/robotelos#1006).
--
--   * A booking that is cancelled while its goal is still worked on stops the run that reached it. The engine asks for that stop the way a
--     person does, with an ABANDON command, so it needs INSERT on the commands. Row level security: the engine_all policy.

GRANT INSERT ON robotelos_engine_commands TO robotelos_engine;
