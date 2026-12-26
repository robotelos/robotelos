# systems42 sections graphic

`systems42-sections.svg` shows the seventeen sections of a systems42 spec: five from
req42, five from arc42 and seven shared in commons. `systems42-sections.png` is the
same picture at 2x, for slides and flyers.

![systems42 sections](systems42-sections.svg)

## Change it

Edit `generate.py`, then run it from the repository root:

```
python3 docs/sections/generate.py
rsvg-convert -w 1640 docs/sections/systems42-sections.svg -o docs/sections/systems42-sections.png
```

The script refuses to write the SVG if a drawer's id or title differs from the
framework pages in `_system/metamodel/frameworks/` (`fw-req42`, `fw-arc42`,
`fw-commons`). Those pages are the source of truth; change them first.

## Layout and colour

- Everything sits on one four-column grid. The legend uses the same columns.
- req42 and arc42 mirror each other: a wide drawer on top, the tall drawer (R2, A2)
  on the inner column, three drawers on the outer column.
- C6 Decisions spans the two middle columns, so it sits centred under both cabinets.
- Colours are the systems42.org tokens (`_sass/_tokens.scss` in the website
  repository): green for req42, blue for arc42, teal (`fuse`) for commons.
  Fill, text and border use the same shades as the section cards on the website.

## Where it is used

- Dashboard help page: `_system/apps/dashboard/static/systems42-sections.svg` in
  systems42-dashboard.
- Website home page: built from `_data/sections.yml` with the same layout in CSS,
  so it follows the site's light and dark themes.
- Slides, flyers and other material outside the repositories.
