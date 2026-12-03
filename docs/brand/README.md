# Mixdive brand: the "m." mark

A bold dark lowercase **m** with an accent-blue period, on the product's
off-white surface. The glyph is one master outline (type converted to a
path), and every file here embeds it verbatim.

| Role | Hex | Source |
|------|-----|--------|
| Ink | `#1a1e24` | the m glyph |
| Accent blue | `#2a78d6` | the period, the console's `--s1` |
| Plate | `#f9f9f7` | the console's `--page` |

## Files (all 400×400 viewBox, glyph verbatim from the master)

- `mixdive-mark.svg`: transparent mark, for light surfaces only.
- `mixdive-logo-square.svg`: full-square plate, for avatars and anything
  that masks its own corners.
- `mixdive-logo-rounded.svg`: rounded plate (`rx="88"`), the favicon
  variant (identical to `web/public/favicon.svg`).
- `mixdive-logo-512.png`: 512×512 raster of the square variant.

In the console the mark appears in the sidebar and on the sign-in screens
(`web/src/components/Logo.tsx`, tight-cropped to the mark's own bounds) and
as the favicon (`web/public/favicon.svg`).

## Rules

1. Don't recolor: ink, accent and plate only.
2. Never redraw or re-set the m. The path comes from the master; any
   change to the letterform starts from the master outline.
3. The period is always the accent blue, always at the baseline.

The name and the logo are trademarks: see [NOTICE](../../NOTICE). A modified
version you distribute should carry a name and a mark of its own.
