# KaNtemba360 design system

The seller dashboard should feel like a sharp local business tool: calm,
confident, friendly, and fast on a phone. Pine carries the brand, lime is the
spark, and everything else stays quiet so orders and money stand out.

The tokens live in `tailwind.config.js` and `src/index.css`. Use the Tailwind
classes below rather than hex values in components.

## Colour

| Token | Hex | Tailwind | Use |
| --- | --- | --- | --- |
| Pine | `#16302B` | `bg-pine`, `text-pine`, `bg-primary` | Main brand colour: sidebar, primary buttons, headings |
| Lime | `#B8D432` | `bg-lime`, `bg-secondary`, `text-lime` | Highlights: active nav, key callouts, accents on pine |
| Deep lime | `#5F7D10` | `text-lime-deep`, `ring` | Readable green: links, small labels, focus rings |
| Background | `#FAFBF6` | `bg-background` | Page background (warm off-white) |
| Card | `#FFFFFF` | `bg-card` | Cards, inputs, dialogs |
| Muted text | `#5B6B63` | `text-muted-foreground` | Hints, captions, secondary text |
| Border | `#D8DFCB` (approx.) | `border-border` | Hairlines and input borders |
| Error | `#B42318` (approx.) | `text-destructive`, `bg-destructive` | Errors and destructive actions only |

Tints for soft backgrounds: `pine-50/100` and `lime-50/100/300`.

Rules:

- **No blue and no purple**, anywhere, including charts and focus states.
- Lime is a highlight, not a surface. Use it for at most one element per view
  (the active item, the key number, the main call to action on a pine panel).
- Never put lime text on a light background; it fails contrast. Use deep lime.
- Body text is pine on background or card.

Contrast (WCAG): pine on background 13:1, lime on pine 8.4:1, deep lime on
background 4.6:1 (AA for normal text), muted text on background 5.2:1.

## Type

- **Baloo 2** (`font-display`) for headings, the wordmark and big numbers.
  Weights 600 to 800. `h1` to `h3` use it by default.
- **Figtree** (`font-sans`, the default) for everything else. Weights 400 to 700.

Both load from Google Fonts in `index.html`.

| Role | Classes |
| --- | --- |
| Page title | `text-3xl md:text-4xl` (h1) |
| Section title | `font-display text-xl` |
| Body | `text-base` |
| Hint or caption | `text-xs text-muted-foreground` or `text-sm text-muted-foreground` |
| Eyebrow | `text-sm font-medium text-lime-deep` |

## Shape and spacing

- Radius: `--radius` is 0.75rem (`rounded-lg`); inputs and buttons use `rounded-md`.
- Spacing on the 4px scale. Page padding `p-5` on phones, `md:p-10` on desktop.
- Forms: one column, `space-y-4` between fields, full-width primary button.

## Components

The `src/components/ui` folder holds shadcn/ui components, themed through the
CSS variables above. Brand pieces live in `src/components/brand`:

- `Logo`: the KaNtemba360 wordmark (`tone="light"` on pine).
- `AuthShell`: the two-panel layout for sign-in pages.
- `Field` and `FormError`: label, input, hint and error message.

Buttons: `variant="default"` (pine) for the main action, `variant="lime"` for
the main action on a pine panel, `outline` or `ghost` for the rest.

## Writing in the interface

Short, plain and friendly, written to the shop owner as "you". Name the next
step ("Open my shop", "Send reset link"), not the system ("Submit"). Amounts
are in kwacha, shown like `K1,250.50`; the API stores them in ngwee.

## Layout

Design for a phone first: most shop owners will use the dashboard on a phone
between customers. The dashboard sidebar becomes a top bar under the `md`
breakpoint.
