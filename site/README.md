# Robotelos documentation site

The documentation site for Robotelos, built with [Hugo](https://gohugo.io/) and the [Docsy](https://www.docsy.dev/) theme, the same stack as the [Agent Substrate site](https://github.com/agent-substrate/substrate/tree/main/site). It is published to GitHub Pages by `.github/workflows/site.yaml`.

## Build locally

You need:

- [Hugo](https://gohugo.io/installation/) 0.170.0 or later (`module.hugoVersion.min` in `hugo.yaml`)
- Dart Sass on `PATH` (installed automatically by `make docs-deps` into `.cache/dart-sass/`)
- Go, which Hugo uses to fetch Docsy as a Hugo module
- Node.js 22 or later and npm, for the PostCSS step of production builds

From the repository root:

```bash
make docs-deps    # once: npm ci + Dart Sass
make docs-serve   # live-reloading preview at http://localhost:1313/
make docs-preview # production CSS/minify at http://127.0.0.1:1313/
make docs         # production build into site/public/
```

After `make docs-serve` the site updates as you edit files.

**If the site looks unstyled:** asset URLs must match how you serve the site.

| How you open it | Use this URL |
|-----------------|--------------|
| `make docs-serve` | http://localhost:1313/enterprise/ |
| `make docs-preview` | http://127.0.0.1:1313/enterprise/ |
| Published site (canonical) | `https://robotelos.dev/enterprise/` |

Do **not** open `site/public/` with a plain static server (`python -m http.server`, “Open in Browser”) after `make docs`: absolute asset URLs must match how the host is served. Use `make docs-serve` or `make docs-preview` instead.

The marketing home is `/`; the interactive platform tour (OpenHands-style stack explorer
and pipeline) is at `/tour/`.

The header and homepage use the Robotelos Robotics-R logo, Robotelos app icons, and the supplied robotic Gopher in `static/design/brand/` and `static/images/`. The site's colors, typography, and layout continue to use the existing design tokens. Existing homepage architecture diagrams are intentionally unchanged. Interactive demo remains a labeled simulation—not live cluster telemetry.

After `make docs-serve`, run `npm run design-review` (DOM assertions + viewport PNGs) and `npm run screenshots` (full-page captures) from `site/`.

For design reference, shallow clones of [OpenHands/OpenHands](https://github.com/OpenHands/OpenHands)
and [OpenHands/enterprise](https://github.com/OpenHands/enterprise) are useful: the in-app
**setup guide tour** lives under `src/components/features/setup-guide/tour/` (driver.js).
The [enterprise marketing page](https://www.openhands.dev/enterprise) is Webflow, not in those repos.

`make docs-serve` serves the site at http://localhost:1313/ with live reload on save. Production builds use the base URL of the host they are published on (see Publishing).

## Pages

Pages are Markdown files under `content/docs/`:

```text
content/
  _index.md                 home page (layouts/index.html renders it)
  docs/
    _index.md               docs section; cascades type "docs" to every page below
    overview/               what is Robotelos, why, surfaces, what works today
    getting-started/        requirements, quickstart, production notes
    build/                  write an agent, Go client, examples
    deploy/                 run the gateway, database migrations
    operate/                ship an agent, release gradually, fleets, observability, security
    concepts/               architecture, conversations, approvals, goals, execution model, fleets
    reference/              CLI (one page per command group), protocol, APIs, configuration, permissions, glossary
    specification/          the normative protocol
    troubleshooting/        common problems, FAQ, get help, docs for AI agents
    project/                vision, contributing, license, how to write documentation
```

Front matter:

```markdown
---
title: "Page title"
linkTitle: "Short title for the sidebar"
description: "One sentence shown under the title, in the search index and in llms.txt."
weight: 3
---
```

- Each folder has an `_index.md` that sets the section title and its position in the sidebar (`weight`).
- Link to other pages with site-absolute paths, for example `[Quickstart](/docs/getting-started/quickstart/)`. A render hook (`layouts/_markup/render-link.html`) adds the base URL path, so the links work under the GitHub Pages sub-path.
- Create a page from an archetype, from `site/`: `bash build.sh new content docs/operate/my-guide.md --kind guide` (`tutorial`, `guide`, `concept` or `reference`). The page types and the front matter are explained in [Write documentation](content/docs/project/docs-style-guide.md).
- `node scripts/docs-lint.mjs` checks the sources (titles, descriptions, weights, orphans, a final "Next steps" section, maturity keys, aliases). `make docs` and CI run it.
- A moved or renamed page keeps its old URL as an `aliases:` entry, and the old URL goes into `scripts/data/docs-legacy-urls.json`. `node scripts/docs-redirect-check.mjs DIR` and `node scripts/link-check.mjs DIR` check a build in DIR. Both read Hugo's canonical URL from the root page to handle root hosting and a mounted path such as GitHub Pages `/robotelos/`; `node scripts/lib/base-path.test.mjs` covers both modes.
- Keep the facts accurate: a page describes what is built, marks what is designed, and names the file or flag it refers to.

## Layout

| Path | Purpose |
|---|---|
| `hugo.yaml` | Site configuration: menus, Docsy UI options, outputs (`llms.txt`, `llms-full.txt`, and Markdown for docs) |
| `hugo-go.mod`, `hugo-go.sum`, `package.json` | Pinned Docsy dependencies, PostCSS tooling and the Mermaid script for the architecture diagrams. `bash build.sh` gives Hugo temporary module files for the build. |
| `layouts/index.html` | Landing page |
| `layouts/index.llms.txt`, `layouts/index.llmsfull.txt` | Index and full text for language models |
| `layouts/docs/single.markdown` | Rendered Markdown output for individual documentation pages |
| `layouts/robots.txt` | Crawler access and sitemap location |
| `layouts/_td-content-after-header.html` | Documentation page maturity and Ask AI links |
| `layouts/_markup/render-link.html` | Link rendering with the base URL path |
| `assets/scss/_variables_project.scss` | Docsy variable overrides (colors, fonts) |
| `assets/scss/_styles_project.scss` | Landing page styles |
| `assets/icons/logo.svg`, `static/design/brand/logo-*.svg` | Robotelos Robotics-R product mark and wordmark |
| `static/images/robotelos-icon-*.png`, `static/favicon.*` | Robotelos browser and app icons |
| `../design/robotelos/mascot-source/` | Robotelos Gopher source art with a pose for each page role |
| `static/images/robotelos-gopher/` | Responsive images for the role specific mascot poses |
| `data/gopher_assets.yaml` | Maps page poses to the matching Gopher illustration |
| `layouts/partials/marketing/robotelos-gopher.html` | Renders the selected Gopher pose |
| `content/` | The pages |
| `diagram-design/robotelos-profile.md` | Token roles for architecture SVGs ([diagram-design](https://github.com/cathrynlavery/diagram-design)) |
| `layouts/_partials/diagrams/` | Inline SVG partials; `dd-styles.inc.html` shared defs |
| `layouts/_partials/diagrams/exploded-robotelos.html` | Existing homepage architecture diagram. Intentionally unchanged during the brand update |
| `layouts/_partials/diagrams/venn-robotelos.html` | Existing homepage Venn diagram. Intentionally unchanged during the brand update |
| `layouts/partials/marketing/steps.html` | Numbered steps rail with one focal step (homepage platform, developers quickstart) |
| `scripts/spacing-audit.mjs` | Flags cramped spacing (button rows under text, buttons that almost touch, text on text) at 1440 and 390 wide: `BASE_URL=… node scripts/spacing-audit.mjs` |
| `scripts/strip-figure-chrome.mjs` | Removes the in-image title and footnote from illustration SVGs and crops the view box: `node scripts/strip-figure-chrome.mjs <file.svg>...` |
| `layouts/shortcodes/diagram.html` | `{{< diagram name="ownership" >}}` in docs |
| `scripts/capture-marketing-screenshots.mjs` | Playwright full-page captures into `site/.screenshots/` (gitignored) |

### Visual review (Playwright)

With `make docs-serve` running:

```bash
cd site && npm ci && npx playwright install chromium
BASE_URL=http://127.0.0.1:1313 npm run screenshots
```

Opens `site/.screenshots/report.json` with page errors and paths to desktop/mobile PNGs.

Architecture diagrams that use the **diagram-design** profile carry the `dd` class (dark paper, cyan accent, orthogonal connectors). Docs concept pages and the `/tour/` chapter 1 use `platform-overview`, `ownership`, and `architecture`. Other flow diagrams still use the older `.dg` CSS classes until migrated.

## Relation to `docs/`

`docs/` in the repository root holds the internal design documents: the product requirements, architecture decision records, protocol proposal and plans. They are the sources of truth for decisions. The pages in `content/docs/` are the user-facing documentation and link to those documents where the design detail is needed.

## Publishing

The site is published with GitHub Pages: `.github/workflows/site.yaml` builds pull requests that touch `site/` and deploys from `main`. In the GitHub repo: **Settings → Pages → Build and deployment → Source: GitHub Actions**. Push `site/` changes to `main` (or merge a PR); the `site` workflow uploads `site/public/` and the `deploy` job publishes it. The canonical public URL is **https://robotelos.dev/** (`baseURL` in `hugo.yaml`); CI sets `--baseURL` from Pages when deploying (point the custom domain at GitHub Pages when ready).

The workflow installs Hugo 0.170.0, Dart Sass, and Node 22.

## Home page structure

The marketing layer mirrors [openhands.dev](https://www.openhands.dev/) navigation patterns:

| OpenHands | Robotelos |
|-----------|--------|
| **Products** dropdown (`/product`, Canvas, CLI, SDK…) | **Products** dropdown → [`/product/`](/product/) and per-surface pages under `content/product/` (same top nav on every marketing page) |
| **Resources** dropdown (docs, blog, …) | **Resources** dropdown → [`/resources/`](/resources/) hub plus deep links into `/docs/` |
| **Community** | [`/community/`](/community/) |
| **Enterprise** + interactive tour | [`/tour/`](/tour/) (platform tour; governance story) |
| **Run locally / Get started** CTA in nav | **Run locally** pill button → quickstart |

The home page section order matches OpenHands marketing bands; implementation is `layouts/index.html` and `layouts/partials/home/`. Docs remain **Docsy** under `/docs/`.

## Languages

The site is built in English, German (`/de/`), Simplified Chinese (`/zh/`) and Japanese (`/ja/`). English is the source; the docs and the blog are English only for now. How translations are organised, what not to translate and the glossary are in [TRANSLATING.md](TRANSLATING.md).
