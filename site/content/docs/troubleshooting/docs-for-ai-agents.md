---
title: "Use the docs with AI agents"
description: "Give a coding assistant or an AI tool the whole Robotelos documentation as plain text through llms.txt and llms-full.txt."
weight: 4
---

The documentation is also published as plain text for AI tools. There are two files at the root of the site.

| File | What it holds | Use it when |
|---|---|---|
| [`/llms.txt`](/llms.txt) | One line per documentation page: title, link and description | The tool can follow links and fetch only the pages it needs |
| [`/llms-full.txt`](/llms-full.txt) | The full Markdown of every documentation page | You want to put everything in one prompt or index |

Both files cover the pages under `/docs/` and are generated on every build, so they match the site.

## Tips

- Start with `llms.txt`. The descriptions say what each page is for, so a tool can choose.
- Point a tool at [Specification](/docs/specification/) when it must implement the protocol. That section is normative and the rest is not.
- `llms-full.txt` is large. Prefer it for indexing, and `llms.txt` for answering a single question.
- A page's status matters. [What you can do today](/docs/overview/status/) says which features are available, experimental or planned, so tell the tool not to assume a planned feature exists.

The repository's `AGENTS.md` gives coding agents the rules for changing the code itself.

## Next steps

- [Specification](/docs/specification/)
- [Reference](/docs/reference/)
