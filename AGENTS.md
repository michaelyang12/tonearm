# Using tonearm

tonearm plays music through Spotify Soloist, a headless Spotify Connect
device on this machine, and keeps radio stations going. spindle supplies
the music data (`spindle help agents`); you supply the judgment; tonearm
plays it. `tonearm help agents` prints this file.

## Ground rules

- Start with `tonearm doctor`. Every check must be ok or warn before
  playing; a failing check prints the command that fixes it.
- Write the command first and its flags after it: `tonearm doctor --json`.
- Pass `--json` when you parse output. Errors go to stderr; with `--json`
  they are `{error, fix, note, exit_code}`.
- Exit codes match spindle: 1 error; 2 usage; 3 not found or not running;
  4 configuration needed (API key, expired Soloist build); 69 unsupported;
  75 try again later.
- Never print, echo or read the Soloist API key. Only the user sets it.

## Working on tonearm itself

- `go build ./... && go vet ./... && go test ./...`; gofmt everything.
- Mirror spindle's conventions (~/Source/spindle): command-first argv,
  JSON envelopes, exit codes, embedded docs.
- tonearm never opens spindle's database; it runs the spindle CLI.
