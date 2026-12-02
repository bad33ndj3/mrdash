# Brand assets (Mr. Dash)

Brand name: Mr. Dash. The binary, CLI and paths stay `mrdash`. The 3D mark is the main logo; the flat mark is only for the favicon, where 3D does not read at 16 px.

| File | What | Used by |
| --- | --- | --- |
| `logo-3d.png` | 3D mark, square, transparent, equal margin | source for the sizes below and `web/public/logo.png` (app header) |
| `logo-3d-512.png`, `-256.png`, `-128.png` | the same, scaled | other uses (512, 256, 128) |
| `apple-touch-icon.png` | 180 px, mark on the brand dark green `#0b2a22` | `web/public/apple-touch-icon.png` |
| `lockup-light.png` | 3D mark + "Mr. Dash" wordmark, dark text, transparent (from Casper's JPG, white keyed out) | README header, light mode |
| `lockup-dark.png` | the same with the letters in `#eef0f2`; mark, mint dot and swoosh unchanged | README header, dark mode |
| `favicon-flat.png` | flat, simplified mark (no sparkles, no hat band), transparent; temporary cut-out of the flat brand sheet | `web/public/favicon-32.png`, `favicon-16.png` |

After replacing a source: `make icons && make build && make screenshots`, then commit `assets/`, `web/public/`, `web/dist/` and `docs/screenshots/`.
