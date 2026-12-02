# Agent SDK

`robotelos/agent` is the public Go authoring surface. It provides an `Agent`
entrypoint, a run-scoped `Context`, capability invocation, and agent-owned
checkpoint ports. Agent output is a proposal; Runtime owns authorization,
admission, effect recording, and customer-visible result commitment.

The SDK has no Runtime, database, durable-engine, Kubernetes, Substrate, or
provider dependency. The Harness consumes agents inside the selected Execution
Host. The SDK remains intentionally small until the first compiled agent
example establishes additional stable needs.
