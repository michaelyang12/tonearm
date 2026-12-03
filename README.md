# tonearm

An agent-driven jukebox. You ask Claude for music, "play Kerala by Bonobo",
"put on my Sunday Slow playlist", "start a late-night radio from what I've
been into", and it plays on a speaker attached to a headless machine.

```
 you / Claude ──► tonearm ──(local WebSocket)──► Spotify Soloist ──► speaker
                    │
                    └──► spindle (your library, taste, song name → URI)
```

- **[spindle](https://github.com/michaelyang12/spindle)** keeps your Spotify
  library in SQLite. tonearm runs the installed `spindle` CLI to look things
  up; it never touches spindle's database.
- **[Spotify Soloist](https://developer.spotify.com/documentation/soloist)**
  is Spotify's headless Connect device. tonearm runs it, talks to it over
  its loopback WebSocket, and records what plays.
- **Stations** keep themselves going: you (or Claude) write a brief and
  seed tracks; when the queue runs low, the daemon asks a sandboxed
  `claude -p` for more, under a budget.

tonearm is built to be driven by an agent, like spindle: commands come
first, `--json` everywhere, errors carry the command that fixes them, and
`tonearm help agents` holds the playbooks.

## Requirements

- Linux with PipeWire or PulseAudio (macOS works for everything but
  `tonearm service`), and a speaker.
- Spotify Premium and a Soloist API key from Spotify for Developers.
- The Soloist binary for your machine, from Spotify's
  [Downloads page](https://developer.spotify.com/documentation/soloist/reference/downloads-and-updates).
  tonearm does not bundle it: Spotify does not allow redistributing it.
  Builds expire 90 days after they are built; `tonearm doctor` warns two
  weeks ahead.
- [spindle](https://github.com/michaelyang12/spindle), set up and synced.
- [Claude Code](https://claude.com/claude-code) (`claude`) for station
  refills. Everything else works without it.
- Go 1.26 to build.

## Setup

```sh
go install github.com/michaelyang12/tonearm@latest
tonearm config path                  # where the binary, key and database go
tonearm config set soloist_path ~/Downloads/soloist   # or put it at the default path
```

Put the API key in its own file, readable only by you. In a terminal:

```sh
mkdir -p ~/.config/tonearm && (umask 077; ${EDITOR:-nano} ~/.config/tonearm/soloist-api-key)
```

(Or set `SOLOIST_API_KEY` in the daemon's environment.) Then:

```sh
tonearm doctor                       # every check ok or warn
tonearm service install              # systemd user service: starts now and at boot
```

The first time only, open Spotify on a phone or computer on the same
network and pick the device **tonearm**. Soloist stores the login and
restores it on every restart.

To run without systemd, use `tonearm daemon` in a terminal instead of
`tonearm service install`. On a server nobody logs in to, enable lingering
(`loginctl enable-linger $USER`) so user services start at boot.

## Usage

```sh
tonearm play "kerala bonobo"                    # your library (spindle find), any word order
tonearm play "a song you don't have yet"        # not in it: a headless Claude searches the web
tonearm play spotify:album:<id>
tonearm play --playlist "Sunday Slow" --shuffle # one of your playlists, by name
tonearm play <uri> <uri> <uri>                  # first plays, the rest are queued
tonearm queue add "Khruangbin - Maria También"
tonearm now
tonearm queue ls
tonearm pause
tonearm resume
tonearm skip
tonearm volume 40
tonearm history --since 24h                     # completed, skipped or stopped
tonearm stop                                    # end the station and pause
```

## Stations

A station is a JSON spec:

```json
{
  "name": "Late Night Haze",
  "brief": "slow, smoky, warm low end; trip-hop drifting into neo-soul; nothing upbeat",
  "seed_tracks": ["spotify:track:...", "Massive Attack - Teardrop"],
  "rules": {"avoid_artists": ["Moby"], "artist_gap": 3, "new_ratio": 0.2, "notes": "no live versions"}
}
```

```sh
tonearm station start late-night.json           # plays the seeds; --queue to append instead
tonearm station show                            # brief, spend, refills, plays, what's queued
tonearm station ls
tonearm station stop                            # stop refilling; what's queued plays on
```

When fewer than 3 queued tracks remain, the daemon runs one `claude -p` with
the brief, the station's plays so far (completed or skipped) and what is
already queued. That run may only use read-only spindle commands,
`spindle resolve`, web search and web fetch; it picks new music from its
own knowledge and the web, and finds each track's URI as AGENTS.md's
"Finding a track" says (library first, then the web, `spindle resolve`
last). It has no MCP servers, no project settings and a per-call
budget. It answers with 8 tracks in a JSON schema; tonearm drops
repeats, avoided artists and artists played too recently, then queues the
rest.

A station stops itself when:

| Trigger | Default | Change with |
|---|---|---|
| its refills have cost | $2.00 | `--budget`, `station_budget_usd` |
| all refills today have cost | $5.00 | `daily_budget_usd` |
| it has run for | 4 hours | `--hours`, `station_hours` |
| playback moves to another device | | |
| it has been paused or idle for | 15 minutes | |
| skips in a row | 5 | |
| refills in a row failed | 3 | |

Each refill may spend at most `refill_budget_usd` (default $0.30) and uses
`refill_model` (default sonnet). `tonearm station stop` or `tonearm stop`
cancels a refill in flight by killing its process group.

## Configuration

`tonearm config show` lists every key, its value and where it came from;
`tonearm config set <key> <value>` writes `~/.config/tonearm/config.json`.
Each key has a `TONEARM_*` environment override.

| Key | Default |
|---|---|
| `soloist_path` | `soloist` on PATH, then `~/.local/share/tonearm/bin/soloist` |
| `spindle_path` | `spindle` on PATH |
| `claude_path` | `claude` on PATH |
| `device_name` | `tonearm` |
| `refill_model` | `sonnet` |
| `refill_budget_usd` | `0.30` |
| `station_budget_usd` | `2.00` |
| `daily_budget_usd` | `5.00` |
| `station_hours` | `4` |
| `log_remote_plays` | `false`: also record what your other devices play |

## Files

| Path | What |
|---|---|
| `~/.config/tonearm/config.json` | settings |
| `~/.config/tonearm/soloist-api-key` | the API key, mode 0600 |
| `~/.local/share/tonearm/tonearm.db` | stations, plays, queued tracks, refills (SQLite) |
| `~/.local/share/tonearm/soloist/` | Soloist's stored login and WebSocket endpoint |
| `~/.local/share/tonearm/events.log` | every Soloist event, for debugging |
| `~/.config/systemd/user/tonearm.service` | the service, after `tonearm service install` |

Logs: `journalctl --user -u tonearm -f`.

## Security notes

- Soloist's WebSocket has no authentication. tonearm binds it to
  `127.0.0.1` only; anything running as any user on the machine can still
  connect to it.
- Soloist takes the API key only as a command-line argument, so it is
  visible in the process list to other users of the machine. Run tonearm
  on a machine you do not share.
- tonearm never prints or logs the key, and `doctor` refuses a key file
  others can read.

## Exit codes

Same as spindle: 0 ok, 1 error, 2 usage, 3 not found or not running, 4
setup needed (API key, login, expired Soloist build), 69 unsupported on
this platform, 75 try again later.

## License

MIT
