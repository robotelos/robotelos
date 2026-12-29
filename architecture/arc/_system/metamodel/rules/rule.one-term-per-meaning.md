---
type: metamodel
construct: rule
name: one-term-per-meaning
aliases: [rule-one-term-per-meaning]
applies-to: {type: domain-term}
check: "Review terms that share a title or alias within one bounded context."
confidence: medium
action: ask
derived-from: "[[type.domain-term]]: one canonical term per meaning and bounded context"
---

# Rule: one term per meaning

Review terms that share a title or alias within one bounded context.
