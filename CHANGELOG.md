# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
Every pull request with a user-visible change adds an entry under
**[Unreleased]**; a release moves those entries under its version.

## [Unreleased]

## [1.0.1] - 2026-12-22

### Fixed

- `GetPollVoters` now resolves `@lid` voters to canonical phone JIDs and looks
  up contact names from the whatsmeow store / session SQLite DB
  (`whatsmeow_lid_map` and `whatsmeow_contacts`) instead of returning raw LID
  numbers. Incoming poll votes also normalize own votes to `"me"` and `@lid`
  senders to canonical JIDs.

## [1.0.0] - 2026-12-22

### Added

- Newsletters (`@newsletter`), community hierarchy (`LinkedParentJID`), group
  events (`EventMessage`), call log events (`CallLogMessage`), and read-only
  `status@broadcast` capture (`ListStatuses`).
- Group creation/editing, invite links, interactive messages, contact blocking,
  and own profile bio editing.
- Rich media metadata (dimensions, duration, normalized waveform, PTT/voice,
  GIF/sticker), view-once wrapping (`ViewOnceMessageV2`), and outgoing
  location/contact sharing.
- Chat organization via WhatsApp app state: archive, mute (with the end
  timestamp converted to milliseconds), pin, mark read/unread and delete chat.
  Disappearing timer is reported as unsupported by whatsmeow.
- Messaging parity: multi-account session files (`session-<account>.db`),
  `account_id` on emitted events, reaction sender resolution with
  `from_me`/`participant_id`, admin revoke with the original author, outgoing
  chat actions (`SendChatAction` via chat presence) and incoming typing and
  presence events.
- `SendPoll` (BuildPollCreation), `ClosePoll` (reports that WhatsApp cannot
  close polls) and `GetPollVoters`; polls and votes persist in the session
  database (`conduit_wa_polls`) across restarts and voting emits a local
  `message.poll_update`. Declare the `poll_create` capability.

### Changed

- Updated `github.com/cestila/ConduitOmniChat/sdk` to `v1.0.0`.

### Fixed

- Fix mutex deadlock during `Connect()` by initializing the persistent poll
  store through `ensurePollStoreLocked` when `p.mu` is already held.
- Reject `DeleteConversation(ClearOnly=true)` explicitly instead of deleting
  the entire chat via `BuildDeleteChat`.
- Read `p.client` under mutex in unlocked WhatsApp helper paths.
- `Connect` reports `Pairing: true` while a QR scan is pending and handles QR
  channel timeout and error events instead of only new codes.
- Interactive messages (buttons, templates, lists) keep their text instead of
  being dropped when the conversation field is empty.
- Polls created by the account emit `message.sent` with sender `me`, and votes
  on the account's own polls set `IsFromMe` correctly.

## [0.1.5] - 2026-12-02

### Added

- `GetGroupInfo`: report a group's title, topic, avatar, members with their
  role (owner/admin/member) and the caller's own role, for the desktop group
  information panel.
- Declare the `group_info` capability.
- `GroupAdmin`: add a member, remove one, promote or demote an admin and leave
  the group, answering with the refreshed snapshot and reporting a provider
  refusal as a message instead of an error.
- `SearchDirectory`: search the device's own contact store with a bounded
  result set, so the add-member picker can offer provider contacts.
- Declare the `group_admin` and `contact_directory` capabilities.


## [0.1.4] - 2026-11-19

### Added

- Publish `plugin-metadata.json` as a GoReleaser release asset so `conduitd` can read plugin compatibility metadata directly from this repository's releases.

## [0.1.3] - 2026-11-19

### Added

- Implemented `SyncContacts` RPC returning 1:1 person contacts with `@lid` canonical JID resolution, deterministic canonical name preference, and bounded-concurrency avatar lookup, with unit tests.

### Fixed

- Avoid negative-caching empty avatars in `resolveAvatarURL` when the lookup fails or runs with a canceled context.

## [0.1.2] - 2026-11-19

### Added

- Outgoing delivery (`message.delivered`) and read (`message.read`) receipt events from recipient receipts.
- `channel.disconnected` event emission on WhatsApp `Disconnected` and `LoggedOut` socket events.
- Updated `github.com/cestila/ConduitOmniChat/sdk` to `v0.2.0`.

## [0.1.0] - 2026-11-13

First public release. Requires a `conduitd` that speaks plugin protocol
version 1 (SDK `v0.1.0`).

### Added

- WhatsApp multi-device login by QR code, built on whatsmeow.
- Text messages, media and voice notes, replies, reactions, polls, edit,
  delete, pin and read receipts.
- Plugin manifest (`GetManifest`) so the desktop app renders the account form
  and QR instructions.

[Unreleased]: https://github.com/cestila/conduit-plugin-whatsapp/compare/v1.0.1...HEAD
[1.0.1]: https://github.com/cestila/conduit-plugin-whatsapp/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/cestila/conduit-plugin-whatsapp/compare/v0.1.5...v1.0.0
[0.1.5]: https://github.com/cestila/conduit-plugin-whatsapp/compare/v0.1.4...v0.1.5
[0.1.4]: https://github.com/cestila/conduit-plugin-whatsapp/compare/v0.1.3...v0.1.4
[0.1.3]: https://github.com/cestila/conduit-plugin-whatsapp/compare/v0.1.2...v0.1.3
[0.1.2]: https://github.com/cestila/conduit-plugin-whatsapp/compare/v0.1.0...v0.1.2
[0.1.0]: https://github.com/cestila/conduit-plugin-whatsapp/releases/tag/v0.1.0
