# End-to-end specs

Each `*.json` file here is one scenario. `robotelos-e2e`, `robotelos test` and the integration tests of `runtime/dataplane` run them.

## Specs that need the test capabilities

Five specs need capabilities that exist for tests only. The engine offers them only when `ROBOTELOS_ENGINE_TEST_CAPABILITIES=true`.

| Spec | Needs |
|---|---|
| `approval-yes.json` | `test.ride`, `test.walk` |
| `approval-no-fallback.json` | `test.ride`, `test.walk` |
| `approval-repeat.json` | `test.ride`, `test.walk` |
| `replan-while-waiting.json` | `test.ride`, `test.walk` |
| `cancel-while-running.json` | `test.hold` |

Set the variable before you start the local stack:

```sh
export ROBOTELOS_ENGINE_TEST_CAPABILITIES=true   # PowerShell: $env:ROBOTELOS_ENGINE_TEST_CAPABILITIES = "true"
robotelos dev up
```

Without it the result of these five specs says nothing about the agent: it was not offered what the spec asks for.

For another stack, set the variable in the environment of the engine.
