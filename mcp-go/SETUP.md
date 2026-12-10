# Setup

All tool examples below use synthetic terms. Non-ASCII characters are written
as JSON `\u` escapes. Replace path and wordset-id placeholders before use.

## Build

Use Go 1.26.10. From this directory:

```sh
go build ./cmd/mordecai-mcp
```

This produces `mordecai-mcp`, or `mordecai-mcp.exe` on Windows. Use the full
executable path in client configuration. `<path-to>` below stands for its
containing folder; it is not a literal path to copy.

## Claude Code over stdio

```sh
claude mcp add mordecai -- <path-to>/mordecai-mcp --transport stdio
```

On Windows, use the executable's `.exe` name. You may select the registration
scope with `-s local`, `-s user` or `-s project` before the server name.

Stdio does not read `MORDECAI_HTTP_KEY`. The client starts a server process;
give each independently started client its own absolute `--data-dir`:

```sh
claude mcp add mordecai -- <path-to>/mordecai-mcp --transport stdio --data-dir <absolute-data-folder>
```

## Claude Desktop over stdio

Add this entry to `claude_desktop_config.json`, replacing `<path>` with the
full executable path (including `.exe` on Windows):

```json
{"mcpServers":{"mordecai":{"command":"<path>","args":["--transport","stdio"]}}}
```

Restart the client after saving its configuration. If another client also
starts a server, append `"--data-dir","<absolute-data-folder>"` to `args`, using
a separate folder for each server process. JSON backslashes in a Windows path
must be escaped.

## Local HTTP

The server reads its bearer key only from `MORDECAI_HTTP_KEY`, never from a
command-line flag. It requires at least 32 characters, each in `0x21-0x7E`
(printable ASCII without spaces). The following examples generate 32 random
bytes as 64 hexadecimal characters without printing the key.

In a POSIX shell, generate the key with `openssl rand -hex 32`, register the
client using environment expansion, then start the server in the foreground:

```sh
export MORDECAI_HTTP_KEY="$(openssl rand -hex 32)"
claude mcp add --transport http mordecai http://127.0.0.1:8410/mcp --header "Authorization: Bearer $MORDECAI_HTTP_KEY"
./mordecai-mcp --transport http --listen 127.0.0.1:8410
```

PowerShell equivalent:

```powershell
$keyBytes = New-Object byte[] 32
$keyGenerator = [System.Security.Cryptography.RandomNumberGenerator]::Create()
try { $keyGenerator.GetBytes($keyBytes) } finally { $keyGenerator.Dispose() }
$env:MORDECAI_HTTP_KEY = -join ($keyBytes | ForEach-Object { $_.ToString("x2") })
claude mcp add --transport http mordecai http://127.0.0.1:8410/mcp --header "Authorization: Bearer $env:MORDECAI_HTTP_KEY"
.\mordecai-mcp.exe --transport http --listen 127.0.0.1:8410
```

Claude Code stores the header in its own MCP configuration, so treat that file
like the key and give each client its own key. Separate keys require separate
HTTP server processes with separate data folders. Clients deliberately sharing
one HTTP server use its one configured key and share its wordsets.

The variable must be set in the shell that starts the server. Keep the configured
key available for restarts; generating a replacement also requires updating the
client's saved header. The server does not persist the key.

Accepted listener forms are `127.0.0.1:PORT`, `[::1]:PORT` and `localhost:PORT`.
The default port is 8410; `localhost` binds to `127.0.0.1`. The HTTP URL uses the
bound address and port, or `localhost` with that port. Wildcards and all other
addresses are refused before binding.

`POST /mcp` requires the bearer key before any MCP method is processed.
`GET /health` needs no key but still checks Host and Origin. An Origin, when
present, must be exactly one allowed `http://` authority for the listener.
There is no TLS, OAuth discovery, `resource_metadata` challenge or
`/.well-known/oauth-*` route.

## Flags

The command's help text is:

```text
Usage: mordecai-mcp [flags]
  --transport stdio|http    Transport (default stdio).
  --data-dir PATH           Data folder (default mordecai-mcp in your user config folder).
  --listen HOST:PORT        HTTP listener (default 127.0.0.1:8410).
  --content-filter on|off   Content filter (default on).
  --version                 Print version (default false).
  -h, --help                Print help (default false).
HTTP requires MORDECAI_HTTP_KEY from the environment: at least 32 bytes in 0x21-0x7E.
The key is never read from a flag.
```

`--listen` applies only to HTTP. `--content-filter off` turns every content scan
off, including the embedded floor lists. With the default `on`, the four
English/Hebrew floor lists apply to all scanned text, including other languages.

## Verify the repair loop

Use the connected client's tool interface. The JSON blocks are tool arguments,
not shell commands. Confirm that it lists `make-wordset`, `translate`,
`check-translation`, `list-wordsets` and `read-wordset`.

Call `make-wordset`:

```json
{
  "job_id": "Lumenprobe",
  "entries": [{"en": "Lumenprobe", "he": "\u05d6\u05e7\u05d6\u05e7"}],
  "expires_in": 86400
}
```

Keep the returned `wordset_id`. In the following calls, replace `<wordset_id>`
with that exact value. Call `translate`:

```json
{
  "wordset_id": "<wordset_id>",
  "text": "Lumenprobe",
  "direction": "en2he"
}
```

The result contains the source, fixed rules and `private_locked_terms` for the
calling session. It does not contain a model-generated translation. The session
uses those instructions to write its translation.

To exercise a missing lock deliberately, call `check-translation` with an empty
translation:

```json
{
  "wordset_id": "<wordset_id>",
  "text": "Lumenprobe",
  "translation": "",
  "direction": "en2he"
}
```

Expect `applicable_missing: [0]`: the source term is present and its target is
missing. Revise the translation in the calling session and call again:

```json
{
  "wordset_id": "<wordset_id>",
  "text": "Lumenprobe",
  "translation": "\u05d6\u05e7\u05d6\u05e7",
  "direction": "en2he"
}
```

Expect `applicable_missing: []` and the entry status `landed`. Indexes are
zero-based. Repeat this repair loop whenever an applicable index is missing;
Mordecai never repairs the translation for you. These checks establish locked
term presence, not translation quality.

Call `list-wordsets` with `{}` to see live metadata without terms. Call
`read-wordset` with `{"wordset_id":"<wordset_id>"}` to read the saved pairs.

## Verify another language pair

Create a synthetic Greek/Russian wordset with explicit language tags:

```json
{
  "job_id": "Lumen",
  "languages": ["el", "ru"],
  "entries": [{
    "el": "\u03b6\u03bf\u03c1\u03b2\u03ac\u03ba",
    "ru": "\u043b\u044e\u043c\u0435\u043d\u043f\u0440\u043e\u0431"
  }]
}
```

Use its returned id as `<wordset_id>` below. Call `translate` with explicit
direction `el2ru`; `auto` is invalid for this pair:

```json
{
  "wordset_id": "<wordset_id>",
  "text": "\u03b6\u03bf\u03c1\u03b2\u03b1\u0301\u03ba",
  "direction": "el2ru"
}
```

The decomposed Greek source matches the stored term after NFC. The returned
rules are generic. Call `check-translation` with a capitalized target:

```json
{
  "wordset_id": "<wordset_id>",
  "text": "\u03b6\u03bf\u03c1\u03b2\u03ac\u03ba",
  "translation": "\u041b\u044e\u043c\u0435\u043d\u043f\u0440\u043e\u0431",
  "direction": "el2ru"
}
```

Expect `applicable_missing: [0]`, because generic matching is case-sensitive.
Revise `translation` to `"\u043b\u044e\u043c\u0435\u043d\u043f\u0440\u043e\u0431"`
and check again; expect `applicable_missing: []`. Other language tags use generic
rules. Generic lock matching is also checked against Python reference vectors
(Greek, Russian, an unknown tag and en-US); Hebrew-point removal and multi-lock
checks under other tags, the generic rules text, the prompt block and the tool
workflow for other languages are covered by Go unit tests only.

## Data folder and retention

The default is the `mordecai-mcp` folder under your operating system's user
config folder. `--data-dir` must be an absolute path. Wordsets are plain JSON
files under `wordsets/`; keep that folder private. Restarts preserve records.

Wordsets expire after 86400 seconds by default. `expires_in` accepts 60 through
604800 seconds. At expiry the tools stop returning or using the record; expiry
does not delete its file. Expired records remain on disk.

One server process owns each folder through `mordecai-mcp.owner/`. That directory
contains an owner record named `<32 lowercase hex token>.json`, holding the
process id and matching token. The record is complete before the directory is
published. Clean shutdown releases ownership. Startup recovers an old owner
only when it can prove the recorded process is dead; otherwise it refuses the
folder. Several hosts or containers sharing a folder are not supported.

Give each client its own absolute `--data-dir`, or share one HTTP server. Starting
multiple servers against the default folder does not share one server.

## Troubleshooting

### Folder in use

The diagnostic names the data folder and its `mordecai-mcp.owner` directory.
First disconnect clients that could restart the server, and stop any server
that owns that folder cleanly. Check for remaining processes in Task Manager,
or in PowerShell:

```powershell
Get-Process -Name mordecai-mcp -ErrorAction SilentlyContinue | Select-Object Id, ProcessName
```

On POSIX systems:

```sh
pgrep -fl mordecai-mcp
```

Also check the owner record's process id, including any renamed server binary.
Only after confirming that no `mordecai-mcp` process is still running for that
folder, open the data folder in a file manager, remove the stale owner record
inside `mordecai-mcp.owner`, then remove the empty owner directory by hand. Leave
`wordsets/` intact. If you cannot establish that the owner is stale, leave it
untouched. Malformed or unrecognizable owner records are left in place by the
server rather than removed automatically.

An abandoned `.claim-*` directory left by a crash is harmless and may be deleted
by hand after confirming no server is running or starting. Startup may remove
old empty claim directories; it does not recursively remove non-empty ones.

### HTTP 401

The client must send `Authorization: Bearer` followed by the exact configured
key. Missing, wrong or too-short client keys receive 401 before any MCP method.
Check that the client header and the server's environment refer to the same
generated value. A missing or too-short server environment key prevents startup
instead of starting an unauthenticated listener. Key characters must all be in
`0x21-0x7E`; spaces and newlines are invalid.

### Bind refusal or rejected Host

Only `127.0.0.1`, `::1` and `localhost` are allowed. Use `[::1]:8410` for IPv6.
`0.0.0.0`, `::`, LAN addresses and other hostnames are refused. If an accepted
listener cannot bind, check whether its port is already in use or IPv6 is
unavailable. Use the bound address or `localhost`, with the bound port, in the
client URL. Host mismatches receive 421; disallowed Origin headers receive 403.

### More than one client

For independent stdio clients, set a different absolute `--data-dir` in each
client's server arguments. For shared wordsets, start one HTTP server and point
the clients at it with its configured key. Do not start a second server against
the first server's folder.

See [README.md](README.md) for language support, filtering, reference links and
the PolyForm Noncommercial 1.0.0 licence.
