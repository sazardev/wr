# Changelog

## [0.14.0](https://github.com/sazardev/wr/compare/v0.13.1...v0.14.0) (2026-12-10)


### Features

* page notes, link precaching, more search engines and a performance pass ([6ad26f1](https://github.com/sazardev/wr/commit/6ad26f119d8c9df2408843147e21b0aaf99f8a2c))


### Bug Fixes

* **extract:** replace invalid UTF-8 instead of leaking it ([9b7537c](https://github.com/sazardev/wr/commit/9b7537cfc2094f6665cf58e3d0399e78f5d45f95))

## [0.13.1](https://github.com/sazardev/wr/compare/v0.13.0...v0.13.1) (2026-11-17)


### Bug Fixes

* **web:** add MP4 fallback and aspect hints to media ([#52](https://github.com/sazardev/wr/issues/52)) ([61ce0f8](https://github.com/sazardev/wr/commit/61ce0f8c25bf61b4012770a4800b2948e27501cf))

## [0.13.0](https://github.com/sazardev/wr/compare/v0.12.0...v0.13.0) (2026-11-17)


### Features

* **web:** configurable images and video in the reader ([#50](https://github.com/sazardev/wr/issues/50)) ([fb8458b](https://github.com/sazardev/wr/commit/fb8458b36a1c15675f33fd0a15d2206a3366890e))

## [0.12.0](https://github.com/sazardev/wr/compare/v0.11.0...v0.12.0) (2026-11-17)


### Features

* **web:** rebuild the site as the reader's TUI ([#47](https://github.com/sazardev/wr/issues/47)) ([e4ac20a](https://github.com/sazardev/wr/commit/e4ac20af8b78fee4f9664cf1b1fdc21da2a276c9))

## [0.11.0](https://github.com/sazardev/wr/compare/v0.10.0...v0.11.0) (2026-11-17)


### Features

* keyboard copy, grouped menu and in-memory page/render caches ([#45](https://github.com/sazardev/wr/issues/45)) ([17fc2e3](https://github.com/sazardev/wr/commit/17fc2e3d2a9339947b4c622c49f6d66d8a4f43e9))

## [0.10.0](https://github.com/sazardev/wr/compare/v0.9.1...v0.10.0) (2026-11-17)


### Features

* **mcp:** speak the 2026-07-28 stateless protocol ([#44](https://github.com/sazardev/wr/issues/44)) ([402c807](https://github.com/sazardev/wr/commit/402c807d66b0887ba040573cf442132613236a1e))


### Bug Fixes

* **deps:** bump the go-dependencies group across 1 directory with 3 updates ([#36](https://github.com/sazardev/wr/issues/36)) ([71eee79](https://github.com/sazardev/wr/commit/71eee794f884bd924b50190f4dd71b1f26b09bc4))
* **security:** stop remote pages from reading local files ([#43](https://github.com/sazardev/wr/issues/43)) ([dbf8c5a](https://github.com/sazardev/wr/commit/dbf8c5a45f1ab48941b4d16923ba2319f6646af4))
* **web:** upgrade Astro to 7 and clear every open Dependabot alert ([1311032](https://github.com/sazardev/wr/commit/13110322a12fdf1b12580f398f1bc91ad7c40fed))

## [0.9.1](https://github.com/sazardev/wr/compare/v0.9.0...v0.9.1) (2026-10-29)


### Bug Fixes

* show a pre-rendered <noscript> article with its structure and ignore llms.txt as an alternate ([c31567b](https://github.com/sazardev/wr/commit/c31567ba707c9c5660a876d56f4e5fe748819c12))

## [0.9.0](https://github.com/sazardev/wr/compare/v0.8.0...v0.9.0) (2026-10-12)


### Features

* move between search matches while typing with up/down, tab or ctrl+n/p ([3f866f3](https://github.com/sazardev/wr/commit/3f866f38320abeec4aee07e2629941f38f6bd829))

## [0.8.0](https://github.com/sazardev/wr/compare/v0.7.0...v0.8.0) (2026-10-12)


### Features

* find options with / in the menu, Settings, shortcuts and the index; drop the footer version ([eff7897](https://github.com/sazardev/wr/commit/eff78978b402c4be9d99408c2fc02e890874c7a0))

## [0.7.0](https://github.com/sazardev/wr/compare/v0.6.0...v0.7.0) (2026-10-12)


### Features

* check for new versions, update from inside wr and show what's new ([9b41589](https://github.com/sazardev/wr/commit/9b41589e430bf4ee87a2b2b0135c21f78a178b9c))

## [0.6.0](https://github.com/sazardev/wr/compare/v0.5.1...v0.6.0) (2026-10-12)


### Features

* **mcp:** agent harness — MCP server, headless sessions and eval ([670841b](https://github.com/sazardev/wr/commit/670841b54f0348a783893645f08ae2652c72e066))
* read script-drawn pages, guess code languages and polish extraction ([9420c56](https://github.com/sazardev/wr/commit/9420c56ed71bea90c6f63402739bf53426a34c29))
* **web:** blueprint redesign of the docs site (DS-2.0) ([29db8e3](https://github.com/sazardev/wr/commit/29db8e3b51e5b70db359cba9e3792ac811ccb990))


### Performance Improvements

* faster extraction, search and render in three single-pass rewrites ([98e23e9](https://github.com/sazardev/wr/commit/98e23e9f6de2e5c2a297fd2d2684de83184e952e))

## [0.5.1](https://github.com/sazardev/wr/compare/v0.5.0...v0.5.1) (2026-10-12)


### Bug Fixes

* **deps:** bump github.com/yuin/goldmark ([#3](https://github.com/sazardev/wr/issues/3)) ([1cc95bb](https://github.com/sazardev/wr/commit/1cc95bbae1747ed870be305e2542b5677a7f97d5))

## [0.5.0](https://github.com/sazardev/wr/compare/v0.4.0...v0.5.0) (2026-10-11)


### Features

* **web:** command palette for the docs site ([#20](https://github.com/sazardev/wr/issues/20)) ([d9bb4c0](https://github.com/sazardev/wr/commit/d9bb4c0919fc06ad787183bd02825963eb53ed3c))

## [0.4.0](https://github.com/sazardev/wr/compare/v0.3.0...v0.4.0) (2026-10-10)


### Features

* give the accent a partner color and name the status colors ([6e5397d](https://github.com/sazardev/wr/commit/6e5397d3f46b05b41c841c3aa0fc96031644e91d))

## [0.3.0](https://github.com/sazardev/wr/compare/v0.2.1...v0.3.0) (2026-10-09)


### Features

* give --help the reader's look, driven by one flag table ([f4df27d](https://github.com/sazardev/wr/commit/f4df27d8bf085cb2f2a379cd9539a74284a37579))

## [0.2.1](https://github.com/sazardev/wr/compare/v0.2.0...v0.2.1) (2026-10-09)


### Bug Fixes

* stop losing pages and rewriting code during extraction ([6327651](https://github.com/sazardev/wr/commit/6327651d5a8603d7ba0b127161d898f550d5e452))

## [0.2.0](https://github.com/sazardev/wr/compare/v0.1.0...v0.2.0) (2026-10-09)


### Features

* add the installer, guide and automated releases ([edc2be8](https://github.com/sazardev/wr/commit/edc2be802abea3b8f6cee0a74181b24569902321))

## v0.1.0

First tagged release.

- Reader: formatted Markdown, per-language code highlighting, search, section
  index, select-and-copy (code copies without its frame), a one-row footer.
- Browsing: clickable links (mouse, Tab/Enter, `f` hint labels), back/forward
  that restore the scroll position, an address bar that also searches the web,
  persistent history and bookmarks, a start page, Markdown/text/JSON support.
- Customization from inside the program: a Settings panel (~30 options, applied
  live and saved) and rebindable key bindings.
- Motion: spring-physics scrolling, page reveal, shutter panels, loading wave,
  quick notices; each animation has its own switch and nothing runs at rest.
- Disk cache with background refresh, written atomically.
