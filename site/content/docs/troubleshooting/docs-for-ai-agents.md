---
title: "Use the docs with AI agents"
description: "Fetch the full Robotelos documentation with llms.txt and llms-full.txt, or request an individual guide as Markdown."
weight: 4
---

The documentation is also published as plain text for AI tools. The site has two whole-document feeds and a Markdown version of each documentation page.

| File | What it holds | Use it when |
|---|---|---|
| [`/llms.txt`](/llms.txt) | One line per documentation page: title, link and description | The tool can follow links and fetch only the pages it needs |
| [`/llms-full.txt`](/llms-full.txt) | The full Markdown of every documentation page | You want to put everything in one prompt or index |
| A page's `index.md` | One rendered documentation page as Markdown, including expanded shortcodes | You want one page without fetching the full corpus |

The two feeds cover the pages under `/docs/` and are generated on every build, so they match the site.

At the top of each documentation page, **Ask ChatGPT** and **Claude** open a new chat with that page's URL and a short prompt. The links do not send the page text; the assistant must fetch the public page to read it.

## Tips

- Start with `llms.txt`. The descriptions say what each page is for, so a tool can choose.
- To fetch one page, append `index.md` to its URL path. For example, [the Control Plane API as Markdown](/docs/reference/control-plane-api/index.md). The regular page remains the canonical, human-readable version.
- Point a tool at [Specification](/docs/specification/) when it must implement the protocol. That section is normative and the rest is not.
- `llms-full.txt` is large. Prefer it for indexing, and `llms.txt` for answering a single question.
- A page's status matters. [What you can do today](/docs/overview/status/) says which features are available, experimental or planned, so tell the tool not to assume a planned feature exists.

The repository's `AGENTS.md` gives coding agents the rules for changing the code itself.

## Next steps

- [Specification](/docs/specification/)
- [Reference](/docs/reference/)
