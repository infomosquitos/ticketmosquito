# Changelog

All notable changes to this project. Format based on [Keep a Changelog](https://keepachangelog.com/).

## [Unreleased]

## [0.2.2] - 2026-12-14

### Fixed

- Single-issue refresh/compare when multiple servers are configured.

### Changed

- Dependency bumps: modernc.org/sqlite 1.63.0, @types/chrome.

## [0.2.1] - 2026-11-06

### Added

- Signed Firefox `.xpi` on Releases via AMO unlisted signing (same path as SpaceMosquito).

### Changed

- Homebrew caveats and install docs point at the `.xpi` for Firefox.

## [0.2.0] - 2026-11-06

### Added

- Homebrew cask on `infomosquitos/homebrew-tap` (`brew install --cask infomosquitos/tap/ticketmosquito`), with release automation that bumps version/sha256.
- Chrome/Firefox 3-tab extension (Issue / Projects / Settings) with session capture, crawl, and cron controls.
- Extension Build CI workflow; release packages Chrome and Firefox extension zips.

### Changed

- Extension toolchain: esbuild + TypeScript 7 (`tsc --noEmit`).
- Popup accent color to blue.

### Fixed

- Jira session capture/validate (CHIPS cookies, identity dedupe).
- Extension project detection and null-safe popup text.
- Crawl project URL / key parsing and progress reporting.
- Server start crash.

## [0.1.0] - 2026-10-18

### Added

- Initial version copied from spacemosquito
