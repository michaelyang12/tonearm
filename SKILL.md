---
name: tonearm
description: Use when the user wants music played (a song, an album, one of their playlists, something with a given vibe, a radio station built from their taste), wants to control or stop what is playing, or asks what is playing or what they skipped. Plays through the local tonearm CLI (Spotify Soloist) and picks music with spindle. Not for writing music-related software.
---

# tonearm

Run `tonearm help agents` and follow it: what to ask the user first,
ground rules, and playbooks for setting up, playing something specific,
playing a vibe, starting and stopping stations, and reading history. For
picking music, also follow `spindle help agents`.

Start with `tonearm doctor`. Write flags after the command
(`tonearm now --json`).

Prefer track URIs. When you pass a song by name to `tonearm play` or
`tonearm queue add`, pass only its title words and, if needed, the artist's
name: no "by", "feat.", bracketed parts, version suffixes, quotes or emoji.
spindle needs every word to match.

Never without the user's OK: `tonearm service install`,
`tonearm service uninstall`, `tonearm config set`, `tonearm config unset`,
or a station with `--budget` above 2 or `--hours` above 4. Never read or
print the Soloist API key.

To stop everything: `tonearm stop`.

If `tonearm` is not installed, tell the user:
`go install github.com/michaelyang12/tonearm@latest`.
