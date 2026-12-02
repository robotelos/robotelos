# Independence of the web UI from its starter kit

> Status: IMPLEMENTED | 2026-12-02 | Short note. The long migration plan of 2026-11 was replaced by this record.

## What happened

The web UI (`ui/`) started as a fork of a commercial starter kit. The kit-derived files were
rewritten independently from behaviour specs, with the public contract kept (props, routes, test ids, i18n keys). The
shadcn/ui components (MIT) are in `ui/components/ui`; Robotelos's own components are in `ui/components/app` and `ui/lib`,
each with unit tests beside it. The kit folders, the kit path aliases and the licence labels for them are gone.

The rewritten files were checked with a line-overlap scan against the kit's baseline: no run of three or more
consecutive identical lines; the remaining matches are generic imports and one-liners.

## Limits of the scan

- The baseline is the kit as of March 2026 only; later kit versions were not compared.
- Structural similarity and comments were not measured, only identical lines.
- The e2e specs (`pnpm test:e2e`) and a visual comparison with the earlier UI were not run.
- The git history of the earlier version still contains the kit files. Whether to publish a fresh history or rewrite it is
  an owner decision that this note does not settle.

## State

No file carries the unverified-origin label any more, and no licence entry for the kit remains in `REUSE.toml`. The
`ui/**` tree is Apache-2.0, except `ui/components/ui/**` and `ui/lib/hooks/use-mobile.ts`, which are generated from the
shadcn registry and labelled MIT.

## Changes to the generated files, made on purpose

Two generated components differ from the shadcn output because screens and Playwright specs depend on them. Both have a
unit test in `ui/components/ui/semantics.test.tsx`:

- `CardTitle` renders an `h3`, not a `div`. The earlier card title was a heading; with a `div` every card loses its heading
  role and its place in the outline of the page.
- `Input`, `Textarea` and `SelectTrigger` do not set `dark:bg-input/30` (and the select its `dark:hover:bg-input/50`): the
  fields keep a transparent background in the dark theme. The shadcn default is a translucent grey fill that the
  dark-theme spec reads as light.

Robotelos variants were added to generated files because the registry has none of them: `badge` has `success`, `warning`
and `info`; `alert` has `warning`. A regenerated `badge.tsx` or `alert.tsx` loses them: re-apply from git history. After each
`shadcn add`, rewrite an import of `cn` from the npm package to `~/lib/utils`, and restore `package.json` and the lock file.
Form errors are translated by `~/components/app/form-message` and `translateFormError` in `~/lib/form-error`.

Files changed this way keep the MIT label of `ui/components/ui/**`.

## Known visual differences from the earlier UI kit

Check each on screen (light and dark) when a person reviews the UI:

- `Button` size `sm` no longer sets `text-xs` (text is `text-sm`).
- `Badge`: `destructive` is a solid red fill, the earlier one was an outline; `default` and `secondary` are pill shaped
  (`rounded-full`), the earlier ones `rounded-md`.
- `Card` has its own vertical padding and gap (`py-6 gap-6`, content `px-6`); screens that added their own padding may look
  looser.
- `Table` cells use `whitespace-nowrap`; long text in a cell no longer wraps.
- `AlertTitle` uses `line-clamp-1`; a long title is cut off.
- `SelectTrigger` is `w-fit`; call sites without a width class got `className="w-full"`.
- Dropped mobile rules: menus are no longer full width on phones, and menu items no longer have `min-h-12` on touch.
- Dropped the `.site-header` and `.site-footer` gradient rules (unused).
- Dropped the markdoc prose styles (unused).
- The theme is now built from the standard shadcn Tailwind v4 structure (`@theme inline`). Dark mode is to be checked first
  in a browser.
