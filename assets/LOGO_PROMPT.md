# kernelward logo prompt

The mark is a graphite hexagon ring around an amber diamond with a round aperture. It reads as a watch post over the kernel, which matches a server that only observes. The hexagon and the flat vector style follow CNCF project conventions, and the palette stays in the graphite and amber family used across the owner's projects. The mark avoids Cilium's seven-hexagon cluster and Tetragon's shield with a letter T, and it uses no Tetragon or Cilium hue other than a single ember facet.

## Prompt

```
Flat vector logo icon for "kernelward", an open-source security observability tool. A single pointy-top regular hexagon ring with slightly rounded corners and a thick uniform stroke in deep graphite (#14181F). Centered inside, a rounded square rotated 45 degrees (a diamond) filled with solid amber (#FFB000); its lower-right half is a flat darker ember (#FF6A13) forming a two-tone facet with a crisp straight edge. In the exact center of the diamond, a small perfectly round aperture cut out in graphite (#14181F) with a tiny off-center teal (#19C3B1) dot highlight. The hexagon ring has one narrow gap at the upper right, like an open scan window. Strong geometric symmetry, generous padding, equal visual weight, mathematically precise angles, minimal detail, three flat colors plus one accent, no gradients. Clean geometric mark in the style of CNCF project logos, readable at 16 pixels, centered on a transparent background, square 1:1 composition, vector illustration, high contrast, sharp edges.
```

## Negative prompt

```
text, letters, wordmark, watermark, signature, 3D, bevel, emboss, chrome, metallic, glossy, glow, neon, drop shadow, gradient, photorealistic, texture, noise, bee, insect, honeycomb cluster, seven hexagons, rainbow colors, shield with letter T, letter T, Kubernetes wheel, ship helm, crosshair, magnifying glass, globe, animal, beast, wolf, eye with eyelashes, circuit board lines, clutter, thin hairlines, busy background, cropped edges, off-center, asymmetry, low contrast, blurry
```

## Palette

| Role | Hex | Use |
| --- | --- | --- |
| Graphite | `#14181F` | Ring, aperture, dark background, wordmark on light backgrounds |
| Slate | `#2B3340` | Secondary dark surface, alternate-concept fills |
| Steel | `#8A96A8` | Secondary text, disabled states |
| Amber | `#FFB000` | Primary accent, diamond |
| Ember | `#FF6A13` | Facet on the diamond, one per mark |
| Teal | `#19C3B1` | Single observation dot |
| Mist | `#F2F5F9` | Light background, wordmark on dark backgrounds |

Amber on white has a contrast ratio of about 1.8:1. On a light background the graphite ring carries the shape, and the wordmark uses Graphite.

## Shape grammar

- Canvas 1024 by 1024 px. The mark fills 80%, which leaves a 10% margin.
- Outer hexagon: pointy-top, regular, circumradius 400 px, stroke 56 px, corner radius 28 px. A 40 px gap sits at the upper-right edge.
- Core: a square of side 330 px rotated 45 degrees, corner radius 40 px. Four sides stand for the "tetra" in Tetragon.
- Facet: the lower-right half of the diamond in Ember, split along the diagonal.
- Aperture: a Graphite circle of 110 px diameter at the center, with a 28 px Teal dot at its upper left.
- Angles at 0, 30, 60 and 90 degrees only. Gaps and strokes sit on an 8 px grid.
- Favicon: no ring gap and no teal dot. The ring, diamond and aperture stay, and the stroke widens to 12% of the width.
- Wordmark: lowercase `kernelward` in a geometric sans with an open licence (Space Grotesk, Sora or Outfit). Set it in a vector tool, because image generators misspell text.

## Deliverables

All files go under `assets/`.

| File | Specification |
| --- | --- |
| `icon.svg`, `icon-1024.png` | Square 1024 by 1024 px, transparent background, full colour |
| `logo-horizontal.svg`, `logo-horizontal.png` | Icon at left, wordmark at right, with a light-background version (Graphite text) and a dark-background version (Mist text) |
| `logo-mono-dark.svg`, `logo-mono-light.svg` | One colour (Graphite or Mist), no facet, no teal dot |
| `favicon.svg`, `favicon-32.png`, `favicon-16.png`, `favicon.ico` | Simplified mark from the shape grammar |
| `social-card-1280x640.png` | Optional: icon and the line "MCP server for Cilium Tetragon" |

Each file gets a check on `#FFFFFF`, on `#14181F` and at 16 px before it is committed.

## Alternate A: layer stack

```
Flat vector logo icon for "kernelward". A single pointy-top regular hexagon cell with a thick graphite (#14181F) stroke and rounded corners. Inside, four horizontal rounded bars stacked evenly, decreasing in width from top to bottom like layers of a kernel stack; the second bar from the top is solid amber (#FFB000), the other three are slate (#2B3340). Symmetric, minimal, flat colors only, no gradients, CNCF project logo style, readable at 16 pixels, centered on a transparent background, square 1:1, vector illustration, sharp edges.
```

## Alternate B: process tree

```
Flat vector logo icon for "kernelward". A single pointy-top regular hexagon ring with a thick graphite (#14181F) stroke and rounded corners. Inside, a minimal process-tree diagram of four circular nodes: one root node at the top, two child nodes below it, one grandchild node below the right child, joined by thick straight lines at 60 and 90 degree angles. The grandchild node is solid amber (#FFB000) with a teal (#19C3B1) center dot; the other nodes and lines are slate (#2B3340). Flat colors only, no gradients, no text, geometric, CNCF project logo style, readable at 16 pixels, centered on a transparent background, square 1:1, vector illustration, sharp edges.
```

Both alternates use the negative prompt above.
