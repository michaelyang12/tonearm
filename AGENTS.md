# Using tonearm

tonearm plays music through Spotify Soloist, a headless Spotify Connect
device on this machine, and keeps radio stations going. You choose the
music: from the user's library through spindle (`spindle help agents` covers
its commands), and from your own knowledge and the web for anything new.
tonearm plays it. `tonearm help agents` prints this file.

## Ask the user first

- `tonearm service install` and `tonearm service uninstall`: they change
  what runs at boot.
- `tonearm config set` and `tonearm config unset`.
- A station that costs more than the defaults: `--budget` above 2 or
  `--hours` above 4. Asking for a station is consent to the defaults;
  say what they are when you start one.
- Never read, print or write the Soloist API key. Only the user puts it in
  its file (`tonearm doctor` prints the command).

Playing, pausing, skipping, queueing and stopping need no permission: the
user asked for music.

## Ground rules

- Start with `tonearm doctor`. Every check must be ok or warn; a failing
  check prints the command that fixes it. Relay fixes that need the user
  (API key, pairing, sudo) rather than working around them.
- Write the command first and its flags after it: `tonearm now --json`.
  tonearm refuses flags placed before the command name.
- Pass `--json` when you parse output; show the user plain words or a
  table. Lists are `{items, total, shown, hint}`.
- Errors go to stderr; with `--json` they are `{error, fix, note, exit_code}`.
  Exit codes match spindle: 1 error; 2 usage; 3 not found, not running or
  ambiguous; 4 setup needed (API key, login, expired Soloist build);
  69 unsupported here; 75 try again later.
- Playing takes over from whatever device the user was listening on. That
  is what they asked for; mention it if they seemed to be listening
  elsewhere (`tonearm now` shows "on this device: no").
- Prefer track URIs: find them as "Finding a track" says. When you pass a
  song by name instead (`tonearm play` or `tonearm queue add`), tonearm hands
  the text unchanged to `spindle find`, where every word must appear in the
  track's title, artist or album. So clean it first: only the title's words
  and, if needed, the artist's name, as one argument. Leave out "by",
  "song", "feat." credits, bracketed parts, " - Remastered" style suffixes,
  quotes and emoji; keep the names' own spelling. A name the library lacks
  goes to a headless Claude that searches the web: a few cents and up to a
  minute or two.

## Finding a track

Turn each song into a `spotify:track:<id>` URI, cheapest way first.

1. The user's library, local and free:
   `spindle find <title words> --type track --json`. Search the title
   alone; add a word of the artist's name only when `total` is more than
   `shown`. A row with `"exact": true` is the song asked for (spindle
   compares the title, or artist and title, for you); otherwise check that
   the row's `artists` names are the artist you mean. Use the row's `uri`.
2. The web, for songs outside the library: search for the artist and title
   with "open.spotify.com/track". The link ends in the track's 22-character
   ID: `https://open.spotify.com/track/<id>`. Before using it, fetch
   `https://open.spotify.com/oembed?url=https://open.spotify.com/track/<id>`;
   its `title` must be the song you meant (it does not name the artist).
   The URI is `spotify:track:<id>`.
3. Last resort: `spindle resolve "Artist - Title" --json`. It checks the
   library, then searches Spotify, which spends the small quota every
   spindle command shares. Use only `exact` or `close` matches. On exit 75,
   skip the song.

Never guess an ID: a song you cannot find this way is left out.

## Playbook: set up

1. `tonearm doctor`. Typical fixes, in order:
   - spindle missing: `go install github.com/michaelyang12/spindle@latest`.
   - soloist missing: the user downloads the build for this machine from
     Spotify's Downloads page and runs
     `tonearm config set soloist_path <path>`; or puts it at the default
     path `tonearm config path` shows.
   - API key: the user runs the command doctor prints, in a terminal.
   - audio warn: the default output is a dummy; a speaker must be
     connected (Bluetooth: `bluetoothctl connect <MAC>`).
2. Start the daemon: `tonearm service install` (asks first; runs at boot),
   or `tonearm daemon` in a terminal.
3. First login only: the user opens Spotify on a phone or computer on the
   same network and picks the device (default name tonearm). The login is
   stored; later restarts log in by themselves.

## Playbook: play something specific

- A song: find its URI ("Finding a track"), then
  `tonearm play spotify:track:<id>`.
- One of their playlists or albums: `tonearm play --playlist "<name>"`,
  `tonearm play --album "<name>"`. Add `--shuffle` when asked. An
  ambiguous name fails with exit 3 and lists the matches: pick one and
  pass its URI.
- Several songs: `tonearm play <uri> <uri> ...` plays the first and queues
  the rest; `tonearm queue add <uri>...` appends without interrupting.

## Playbook: play a vibe

For "play something hazy", "something to cook to":

1. Read their taste: `spindle profile`, then candidates from
   `spindle tag ls <mood or context> --type track --json`,
   `spindle find <words> --type track --json`,
   `spindle top tracks --range short --json`.
2. Pick 5 to 10 tracks that fit, sequenced (gentle start, no two by the
   same artist in a row). Mix in new music from your own knowledge if they
   want it, and find each URI as "Finding a track" says.
3. `tonearm play <uri> <uri> ...`, then tell them what is playing and why
   in a line or two.

For anything open-ended or longer than half an hour, start a station
instead.

## Playbook: discover

For "find me something new", "more like this", "who sounds like X":

1. Read their taste: `spindle profile` (including "Your notes") and
   `spindle top artists --range medium --json`.
2. Pick candidates from your own knowledge of the music, and search the web
   for what you know less well: new releases, a scene, an artist's recent
   work, who an artist is often compared with.
3. Drop what they already have: `spindle find <artist> --type artist --json`
   finds artists in their library.
4. Present a short list, each with why it fits (the artists or notes of
   theirs it follows from, what the web said). Say where a claim came from;
   never claim to have listened.
5. To hear them, find a track or two per artist ("Finding a track") and
   `tonearm play` them, or start a station with the brief. To keep them, offer
   a spindle playlist (spindle's "Build a playlist" playbook).

## Playbook: start a station

A station plays seed tracks you choose, then refills itself: when fewer
than 3 queued tracks remain, the daemon runs a headless `claude -p` that
may run read-only spindle commands and `spindle resolve`, search the web
and fetch pages, finds tracks as "Finding a track" says, and queues 8 more.

1. Pin down the brief: mood, energy, context, how much new music.
2. Choose 10 to 15 seed tracks, as in "play a vibe".
3. Write the spec to `~/.local/share/tonearm/stations/<name>.json`
   (create the folder):

   ```json
   {
     "name": "Late Night Haze",
     "brief": "slow, smoky, warm low end; trip-hop drifting into neo-soul; nothing upbeat",
     "seed_tracks": ["spotify:track:...", "spotify:track:..."],
     "rules": {
       "avoid_artists": ["..."],
       "artist_gap": 3,
       "new_ratio": 0.2,
       "notes": "no live versions"
     }
   }
   ```

   The brief is what every refill follows: make it specific. `rules` are
   optional (defaults: artist_gap 3, new_ratio 0.2). Unknown fields are
   refused.
4. `tonearm station start <file>`. It plays the first seed now; add
   `--queue` to queue the seeds after what is playing instead.
5. Tell the user the limits: it stops by itself after 4 hours or $2 of
   refills (`--hours`, `--budget`), $5 a day across stations, when they
   move playback to another device, after 15 minutes paused, after 5 skips
   in a row, or after 3 failed refills; `tonearm stop` ends it at once.

To change direction, write a new spec and start it: it replaces the active
station.

## Playbook: what is playing, what did they skip

- `tonearm now --json`: track, artist, position, whether this device is
  the one playing.
- `tonearm queue ls --json`: what comes next (`source` is context, queue
  or autoplay).
- `tonearm station show --json`: the active station's brief, spend,
  refills (with errors), plays and pending tracks.
- `tonearm history --since 24h --json`, `tonearm history --skipped`:
  each play is completed, skipped, stopped or playing.
- To keep what they learned, offer to record it in spindle
  (`spindle note`, `spindle tag`), following spindle's own rules.

## Playbook: stop

- "Stop" or "turn it off": `tonearm stop` (ends the station and pauses).
- "Stop the radio but finish this song": `tonearm station stop`.
- `tonearm pause`, `tonearm resume`, `tonearm skip`, `tonearm prev`,
  `tonearm volume 30`.
- The daemon itself costs nothing while idle; leave it running.

## Working on tonearm itself

- `go build ./... && go vet ./... && go test -race ./...`; gofmt
  everything. `internal/fakesoloist` stands in for Soloist's WebSocket;
  CLI tests put fake spindle, soloist, pactl and systemctl scripts on PATH.
- Mirror spindle's conventions (~/Source/spindle): command-first argv,
  JSON envelopes, exit codes, embedded docs. Every `tonearm ...` command
  in README.md, AGENTS.md and SKILL.md must parse (docs_test.go).
- "Finding a track" above is also the refill prompt's lookup guide
  (`cli.NewDocs` cuts it out of this file): keep it self-contained, and
  keep its heading, or refills lose it (docs_test.go checks).
- tonearm never opens spindle's database; it runs the spindle CLI.
- Never commit a Soloist binary (Spotify forbids redistributing it) or an
  API key.
- Layout: `internal/cli` (commands), `internal/daemon` (supervision, play
  log wiring, station loop), `internal/soloist` (binary, WebSocket client,
  supervisor), `internal/playlog` (events to plays), `internal/station`
  (spec, auto-stop policy, refill prompt and runner), `internal/store`
  (SQLite), `internal/spindle` (spindle CLI wrapper).
