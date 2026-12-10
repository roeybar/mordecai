# Mordecai MCP

Mordecai is a provider-free MCP mechanism for private, expiring wordsets and
deterministic locked-term checks. Create a wordset, prepare the text and rules,
translate in the calling session, then check the result. If the check reports
`applicable_missing` indexes, the calling session revises its translation and
checks again. Mordecai never calls a model and never repairs text.

## Languages

- English (`en`) and Hebrew (`he`) behave exactly as the Python reference and are checked against vectors generated from it (Python 3.12.13, Unicode 15.0.0).
- Every other language tag runs on generic rules: NFC, removal of Hebrew points only, case-sensitive matching, no prefix letters, and a generic rules text. Generic lock matching is also checked against reference vectors (Greek, Russian, an unknown tag and en-US); Hebrew-point removal and multi-lock checks under other tags, the generic rules text, the prompt block and the tool workflow for other languages are covered by Go unit tests only.
- Only the exact tags `en` and `he` get the reference behaviour; `en-US` runs on generic rules.
- Tags are case-insensitive: `EN` and `HE` work as `en` and `he`.
- `auto` direction works only for English/Hebrew wordsets.
- Generic matching finds a locked term only when each side has a non-word character (such as a space or punctuation) or the start or end of the text. In unspaced Chinese, Japanese or Thai text, a term surrounded by word characters is not found: a source term leaves its lock inapplicable; a target term is reported missing even when present, and its lock's index appears in `applicable_missing` if the source term was found.

## Tools

- `make-wordset`: save an expiring wordset of locked pairs, with optional `languages` (default `["en","he"]`).
- `translate`: prepare source text, fixed rules and private locked terms for the calling session to translate.
- `check-translation`: check locked-term presence and return `applicable_missing` indexes for the session's repair loop.
- `list-wordsets`: list live wordsets and their metadata, without terms.
- `read-wordset`: read one live wordset's metadata and pairs in stored order.

The check measures term presence. It does not judge the meaning of a translation
and does not store the submitted translation. See [SETUP.md](SETUP.md) for a
synthetic repair loop and an example with another language pair.

## Build and test

Use Go 1.26.10. Run these commands from this directory:

```sh
go build ./cmd/mordecai-mcp
go test ./...
```

On a fresh clone, run `./check deps` once before `./check all`: it is the only command that uses the network, and it may tidy go.mod. `go build` and `go test` need no such step.

The project wrapper also runs the checks:

```sh
./check all
```

The executable is `mordecai-mcp` (`mordecai-mcp.exe` on Windows).

## Transports

Stdio is the default and needs no HTTP key. Stdout carries MCP frames; diagnostics
go to stderr. A malformed JSON line ends the session after one fixed, sanitized
parse-error frame.

Streamable HTTP serves `/mcp` on loopback only, by default at
`http://127.0.0.1:8410/mcp`. It accepts only `127.0.0.1`, `::1` or `localhost` as
listener hosts. HTTP requires a bearer key from `MORDECAI_HTTP_KEY`, with at least
32 characters in `0x21-0x7E`. There is no server key flag. `GET /health` needs no
key; Host and Origin checks still apply. HTTP has no TLS or OAuth routes.

Missing or wrong HTTP credentials give a 401 before any MCP method, including
tool listing.

[SETUP.md](SETUP.md) covers Claude Code, Claude Desktop, HTTP keys and flags.

## Storage and filtering

Wordsets are stored as individual JSON files in the `mordecai-mcp` folder under
your user config folder. `--data-dir` selects a different absolute folder.
Records survive restarts. Expired records remain on disk but cannot be read or
used through the tools.

One server process owns each data folder through `mordecai-mcp.owner/`. Give each
client its own `--data-dir`, or have clients share one HTTP server. Clients of
that server share its wordsets and key. Several hosts or containers sharing one
data folder are not supported. See SETUP before clearing a stale owner directory.

The content filter is on by default. Its four embedded public English/Hebrew
floor lists are applied to all scanned text, whatever its language. There are no
floor lists of their own for other languages. `--content-filter off` disables
all scanning, including the floor lists.
The first line of each embedded floor list file describes the lists as not
bypassable, but in this server `--content-filter off` turns the floor lists off
too.

## Intentional differences from the reference

- Translation and repair happen in the calling session; this server makes no model calls.
- No API keys, tenants, metering, usage events, abuse logging or abuse counters. stdio needs no key. HTTP runs on loopback only with one bearer key, no OAuth, no TLS.
- Wordsets use flat JSON files instead of the reference's database storage.
- Turning the content filter off disables it completely.
- The reference's three tools are joined by `list-wordsets` and `read-wordset` for the server's saved wordsets.
- There is no lexicon or frame-document store.
- There is no direct `/wordsets` HTTP route.
- Only `127.0.0.1`, `::1` and `localhost` listeners are accepted. Allowed Host authorities follow the bound address and port, with `localhost` as an alias.
- Boundary errors do not capture request ids.
- JSON-RPC errors use the fixed message `PROTOCOL_ERROR` on stdio as well as HTTP.
- Tool input schemas and their property descriptions are declared explicitly.
- The rules text uses ASCII arrows and dashes (-> and -) where the reference uses Unicode ones; the wording is unchanged.
- Creation validation failures use `INVALID_ARGUMENTS`.
- Lone JSON surrogates are rejected even inside a duplicate key that a later value overwrites.
- Tool arguments are capped at 128 KiB on stdio too; stdio frames are capped at 1 MiB.
- A non-object `arguments` value produces an `INVALID_ARGUMENTS` tool error.
- Wordset ids use cryptographic randomness in the same `ws_` plus 32 lowercase hex format. The clock is injectable for tests.
- Other language pairs accept tagged entries and explicit directions with generic rules; list and read include the language tags.
- Upper-case `EN`/`HE` keys and tags are accepted and folded to lower case; the reference rejects them.

## Reference and licence

[docs/EXPOSITION.md](docs/EXPOSITION.md) describes the Python reference behavior.
[vectors/README.md](vectors/README.md) explains the generated reference vectors
and their provenance.

This Go implementation is licensed under
[PolyForm Noncommercial 1.0.0](https://polyformproject.org/licenses/noncommercial/1.0.0/).
