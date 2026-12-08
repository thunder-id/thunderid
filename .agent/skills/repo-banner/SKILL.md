---
name: repo-banner
description: Create or update a ThunderID banner image, such as a repository README banner, an SDK package banner, or a sample banner. Use in any thunder-id repository when adding a banner, renaming or re-describing what a banner covers, adding a technology logo, or changing the banner design.
allowed-tools: Bash(*) Read(*) Edit(*) Write(*)
---

# Repo Banner

Every ThunderID repository renders its banners from the one design in this skill, so a
sample's banner matches the banner of the SDK it uses and of the repository it lives in.
The design follows [thunderid.dev](https://thunderid.dev).

The skill holds the design and the renderer. Each repository holds its own banners under
`.github`: the list of them, and the PNGs rendered from it.

| Where | Path | What it is |
|---|---|---|
| This skill | `template/banner.css` | The banner design, shared by every banner |
| This skill | `scripts/render.sh`, `render.cjs` | Builds each banner page and screenshots it |
| This skill | `assets/thunderid-mark.svg` | The ThunderID mark. Do not redraw or recolor it |
| This skill | `assets/logos/*`, `logos.json` | Technology logos, and each logo's glow color and source |
| The repository | `.github/banners.json` | One entry per banner |
| The repository | `.github/assets/banners/*.png` | The rendered banners |

## Where each banner lives

A banner lives in the repository whose README shows it, so it is added, reviewed and
changed together with what it describes. That holds for a repository banner, for the banner
of each package in a monorepo such as `javascript-sdks`, and for each sample in `samples`.

This repository renders one banner, for the `npx thunderid` CLI in `tools/npx`.

Two sets of PNGs in `docs/static/assets/images/readme/` are not rendered by this skill:

- `repo-banner.png` is the ThunderID logo banner on this repository's README.
- The other `repo-banner-*.png` files are the earlier SDK banners. READMEs of package
  versions that are already published link to them, so they stay.

## Use it from another repository

This skill lives in `thunder-id/thunderid`. To render the banners of another repository,
install it there first:

```bash
npx skills add thunder-id/thunderid --skill repo-banner
```

Do not copy the template or the logos into the other repository. A design change is made
here once, and every repository picks it up by rendering again.

## What a banner shows

A banner has a label, a title, a description and a logo. It has no install command and no
tags, because those grow with the package and stop fitting.

A repository that spans several technologies, such as `javascript-sdks`, puts their logos
on the ring around its main logo with `orbit`.

## Add or update a banner

1. **Edit `.github/banners.json`** in the repository the banner lives in. Create it if the
   repository has none.

   ```json
   {
     "banners": [
       {
         "name": "repo",
         "file": "repo-banner.png",
         "alt": "ThunderID JavaScript SDKs",
         "eyebrow": "Official SDKs",
         "title": "JavaScript <accent>SDKs</accent>",
         "desc": "Developer resources for building JavaScript-based applications with ThunderID.",
         "logo": "javascript",
         "orbit": ["react", "nextjs", "vue", "nuxt", "node", "express", "browser"]
       }
     ]
   }
   ```

   - `name`: what you pass to the renderer. Use `repo` for the repository banner and the
     path of the package or sample for the others, for example `quickstarts/quickstart-react`.
   - `file`: the PNG file name. It defaults to the last segment of `name` plus `.png`.
   - `alt`: the image alt text, `ThunderID <what it is>`.
   - `eyebrow`: the kind of thing this is, in sentence case: `Official SDK`, `Official SDKs`,
     `Official samples`, `Quickstart`, `Integration`, `Pattern`. The design sets it in capitals.
   - `title`: short, with the emphasized part wrapped in `<accent>`. It may wrap to two
     lines. The accent is always ThunderID blue. Name the thing as people say it, not by
     its package name: `React <accent>SDK</accent>`, never `@thunderid/react`.
   - `desc`: one sentence, at most three lines, saying what this is.
   - `logo`: a key in `logos.json`, or `thunderid` for the ThunderID mark.
   - `orbit`: optional. Up to eight logo keys to place on the ring around `logo`.

2. **Render.** From anywhere inside the repository the banner lives in:

   ```bash
   <path to this skill>/scripts/render.sh repo
   ```

   Pass one or more banner names. With none it renders every banner in the repository. To
   render for a repository other than the one you are in, add `--repo <repository root>`.
   Add `--html <dir>` to also write the banner pages there for a browser preview. If
   Playwright has no Chromium yet, run `npx -y playwright@1.60.0 install chromium` first.

   `render.sh` fetches Playwright and the fonts through `npx`, pinned to a version, so a
   banner renders the same on every machine and no font file is committed. The script
   screenshots at a device scale factor of 2 with a transparent background, so every PNG is
   2000 by 840 with alpha around the rounded corners.

3. **Look at every PNG you rendered.** Open it and check that the title takes two lines at
   most, the description takes three lines at most, and the logo is centered in its tile.
   Fix `banners.json` or the logo and render again until it does.

4. **Reference it from the README.** The banner is the first line of the `README.md`,
   followed by a blank line and the existing `#` heading:

   ```markdown
   ![ThunderID JavaScript SDKs](https://raw.githubusercontent.com/thunder-id/javascript-sdks/main/.github/assets/banners/repo-banner.png)
   ```

   Always use the absolute `raw.githubusercontent.com` URL on `main`, never a relative path. A relative path breaks on package registries and inside a downloaded release
   archive. The URL resolves once the pull request merges.

Commit the PNG, the `banners.json` entry and the README change together.

## Technology logos

Use a logo that is already in `assets/logos/` when the technology has one. A banner that
is about a feature rather than a platform uses the logo of the framework it is built with.

A new logo is a change to this skill, so it goes to `thunder-id/thunderid`:

1. Take the official mark from the project's own brand or press page. If it has none, use
   [Simple Icons](https://simpleicons.org), pinned to a version through jsDelivr, for example
   `https://cdn.jsdelivr.net/npm/simple-icons@15.22.0/icons/<slug>.svg`. Simple Icons are
   single color, so set the `fill` to the brand color.
2. Save it as `assets/logos/<key>.svg` with an explicit `width`, `height` and `viewBox` on
   the `<svg>` element. The renderer resizes it to fit. Prefix any `id` inside it so it
   cannot collide with another inline SVG. A project that publishes its mark only as a
   bitmap takes a square PNG of about 208 pixels instead.
3. Add `<key>` to `logos.json` with `glow`, the brand color as `r,g,b`, which lights the
   area behind the tile. Use `255,255,255` for a monochrome brand. A logo that only reads
   on a light background, such as Apple's, also takes `"light": true`.
4. Record the exact `source` URL, and the license when it is not the project's own mark.

## Changing the design

Edit `template/banner.css` or the markup in `scripts/render.cjs` here in
`thunder-id/thunderid`. Every repository shares the design, so render the banners of at
least one repository with no names and review all of them before raising the change. Each
repository then renders again to pick the change up.

## Copy rules

- Always write `ThunderID`, never a bare `Thunder` as a short form.
- No em dashes and no double hyphens in a title or description. Use a comma or a period.
