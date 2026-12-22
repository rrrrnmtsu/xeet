# xeet as an agent tool

How AI agents (Claude Code, Codex, scripts) use xeet for X. All of these read
through the same browser session the TUI uses, so there are no API keys: run
`xeet auth` once on the machine, per saved account.

The commands below are one-shot and exit when done, so agents can run them
without owning a terminal session. Nothing here writes unless the command is
one of `post`, `mcp ... --allow-write`, or the TUI's compose flow.

## Reading a shared URL

When someone drops an x.com or twitter.com status link, read it:

```bash
xeet read https://x.com/alice/status/1234567890
xeet read 1234567890 --pages 3      # walk further into a busy thread
xeet read https://x.com/alice/status/123 --json   # for scripted parsing
```

Text output is one block per post:

```
Alice (@alice) · 2026-12-20 15:04 · https://x.com/alice/status/123
  the post text
  [photo https://pbs.twimg.com/media/x.jpg — alt: a cat]
  ♡ 12 · 3 reposts · 4 replies · 1,234 views

  ↳ Bob (@bob) · 2026-12-20 15:06 · https://x.com/bob/status/124
    a reply
```

The header line carries the canonical URL and an absolute timestamp, so an
agent can cite the post in its own output without re-deriving either. When the
post is a reply, the chain it answers is printed first with a `↰` marker, so a
shared URL is never read out of context; when X omits the parent post, xeet
walks the reply links upward itself (`--no-ancestors` skips those requests). t.co shortenings in the text are
rewritten to their real destinations, and media links are printed as their own
`[photo …]` / `[video …]` lines with alt text. A trailing `more replies
available` note means the thread continued past the page budget; raise
`--pages` (max 5) rather than re-running blind.

`--json` emits the conversation with snake_case keys (`posts`, `ancestors`,
`replies`, `depth`, …).

## Research

```bash
xeet search "go bubbletea" --limit 40
xeet search "from:alice tui" --json
```

`search` follows X's cursor automatically until `--limit` posts are collected
(capped by `--pages`, max 5). `--latest` switches from X's Top ranking to the
chronological Latest feed. Its note at the bottom tells you when more results
exist beyond the page budget. Under the hood search POSTs to the GraphQL
endpoint: the GET form needed a signed `x-client-transaction-id` header whose
generator depends on a bundle reference X stopped serving on some accounts'
pages, and the POST form works without it. For interactive browsing and
scrolling the timeline by hand, the TUI is still the better surface:
`xeet timeline` (the in-TUI search toggles Top/Latest with tab).

```bash
xeet search "go bubbletea" --latest
xeet bookmarks --limit 40          # the active account's bookmarks
xeet list 1234567890               # a list's timeline (id or /i/lists/ URL)
```

## Profiles

```bash
xeet user @alice                 # profile summary + recent posts
xeet user alice --limit 40
xeet user "https://x.com/alice" --json
```

Resolves the handle (or profile URL), prints the profile (bio, counts,
location/website) and its recent original posts in the same block format as
`read`/`search`; `--pages` (1-5, default 2) controls how deep the timeline
goes. Operation ids are discovered when missing: classic webpack-bundle
discovery first, then the relay operation records embedded in the profile
page itself for x-web accounts (no setup needed on either frontend).
`XEET_USERBYSCREENNAME_QID` / `XEET_USERTWEETS_QID` still override discovery.

## Writing

```bash
xeet post "hello"                    # or: echo "hello" | xeet post
xeet post "a reply" --reply 1234567890
xeet post "hi" --account @alice      # post as a saved account
```

Likes belong to the TUI or MCP; there is no one-shot like command, because a
scripted like is exactly the kind of write that should stay behind a visible
surface.

## Multi-account

Every command takes `--account <handle-or-id>` and resolves it inside that
one invocation, so a script cannot have the active account swapped under it.
Omitting the flag uses the active account.

## MCP instead of CLI

If the calling side speaks MCP (ChatGPT connectors, editor integrations),
`xeet mcp serve` exposes the same reads (`search_x_posts`, `get_x_bookmarks`,
`get_x_post` for reading a post/replies/ancestor chain, `get_x_user` for a
profile and its recent posts, `get_x_session_health`)
and opt-in writes (`post_x_post`, `set_x_post_like`) over stdio; see
`docs/mcp.md` and `xeet mcp --help`. The CLI and the MCP server share one
session store, so both work right after `xeet auth`.

## Session health

```bash
xeet whoami     # active account and session state
xeet doctor     # deeper diagnostics
```
