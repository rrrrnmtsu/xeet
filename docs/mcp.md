# xeet mcp: read-only X search and bookmarks over MCP

`xeet mcp serve` exposes X to any Model Context Protocol client (ChatGPT
through a Secure MCP Tunnel, Claude Code, Codex, an editor) over stdio. It
reuses the browser session `xeet auth` saved, so there is no API key.

Read tools, always present:

```
search_x_posts(query, account_id?, limit?, cursor?, timeout_seconds?)
get_x_bookmarks(account_id?, limit?, cursor?, timeout_seconds?)
get_x_post(post_id, account_id?, pages?, cursor?, timeout_seconds?)
get_x_user(handle, account_id?, limit?, pages?, cursor?, timeout_seconds?)
get_x_session_health(account_id?, timeout_seconds?)
```

Posts returned by the read tools carry a `quoted` object (id, author, text)
when they quote-tweet another post.

`get_x_post` takes a numeric post id or a full x.com/twitter.com status URL
and returns the focal post, the parent chain it answers (`ancestors`), and
the replies X returned (`replies`, each with `depth`). `pages` (1-5) walks
TweetDetail continuation pages so a busy thread can be read past the first
batch; `next_cursor` from a result resumes where it stopped.

`get_x_user` resolves an @handle or profile URL and returns the profile
summary (bio, follower/following/post counts) plus the account's recent
original posts, with the same cursor paging.

Write tools, only with `--allow-write`:

```
post_x_post(text, account_id?, reply_to_id?, timeout_seconds?)
set_x_post_like(post_id, liked?, account_id?, timeout_seconds?)
```

Without that flag the write tools are not registered at all: they are absent
from `tools/list`, and calling one is an unknown-tool protocol error rather
than a refusal. The read path talks to X through a six-method interface
(search, bookmarks, thread detail, user profile, user posts, viewer); the write path needs a session that also
implements the two mutation methods, so a read-only server has no code path
to a mutation. Reposting, quoting, bookmark changes, following, direct
messages and media uploads are not implemented here and cannot be reached
from MCP whatever the flags.

## Running it

```bash
xeet mcp serve --allow-account @alice            # read-only; account_id may be omitted
xeet mcp serve --allow-account 1234 --allow-account @bob   # several: account_id is required
xeet mcp serve --allow-account @alice --allow-write        # plus posting and likes
XEET_MCP_ALLOWED_ACCOUNTS=@alice xeet mcp serve  # same, for launchd / systemd units
```

| flag | default | cap | meaning |
|---|---|---|---|
| `--allow-account` | (none: refuses to start) | | saved accounts the tools may read as; handle or user id |
| `--timeout` | 30s | 60s | bound for one search or bookmarks call |
| `--health-timeout` | 15s | 60s | bound for the live check in `get_x_session_health` |
| `--max-pages` | 3 | 10 | upstream pages one call may fetch |
| `--page-delay` | 1s | | pause between pages inside one call |
| `--max-concurrent` | 1 | | calls in flight; others wait 5s then get `BUSY` |
| `--secrets-file` | (OS keyring) | | read cookies from this 0600 YAML instead of the keyring; env `XEET_MCP_SECRETS_FILE` |
| `--allow-write` | off | | register `post_x_post` and `set_x_post_like` |
| `--write-quota` | 10 | | writes per rolling hour for the whole process |

stdout carries the protocol only. Diagnostics are JSON lines on stderr
(tool, account id, status, code, count, duration) and never include the
query text at info level, cookies, or headers.

The server never writes: it does not persist rediscovered GraphQL query ids
or the viewer identity, so it cannot rewrite `~/.xeet.yaml` while the
interactive `xeet` also owns it. Re-run `xeet whoami` occasionally to keep the
cached ids fresh if you want to avoid the rediscovery cost.

### Local checks without an MCP client

```bash
xeet mcp tools --allow-account @alice                       # tools/list, as JSON
xeet mcp call get_x_session_health --allow-account @alice   # exit 0 ok, 1 error
xeet mcp call search_x_posts --allow-account @alice --query "go tui" --limit 5
xeet mcp call get_x_bookmarks  --allow-account @alice --limit 5 --cursor "$NEXT"
```

```bash
xeet mcp call post_x_post    --allow-account @alice --allow-write --text "hello"
xeet mcp call post_x_post    --allow-account @alice --allow-write --text "thanks" --reply-to 1234567890
xeet mcp call set_x_post_like --allow-account @alice --allow-write --post-id 1234567890
xeet mcp call set_x_post_like --allow-account @alice --allow-write --post-id 1234567890 --unlike
```

`call` runs a real MCP client against the server over an in-memory pipe, so
it exercises initialize, tools/list and tools/call, not the handler directly.
Exit status: 0 for `ok` or `empty`, 2 for `partial`, 1 for `error`. A
`post_x_post` call from here publishes immediately: there is no dry run.

## Account selection

`account_id` is matched against `--allow-account` first, then against the
accounts saved by `xeet auth` (`xeet accounts` lists them). It accepts a
numeric X user id or a handle with or without `@`, case-insensitively.

- one allowed account and no `account_id` → that account
- several allowed and no `account_id` → `ACCOUNT_REQUIRED`
- `account_id` not in the allowlist (even if saved on the machine) → `ACCOUNT_MISMATCH`
- allowed but not saved → `AUTH_REQUIRED`

There is no fallback to the active account, and the health tool confirms
with X that the saved session really belongs to the requested user id
(`account_match`).

## Output contract

Every result is structured (`structuredContent`, mirrored as JSON text in
`content`) and carries `status`, `tool`, `fetched_at`, and the account it
was read as. Failures set `isError: true` and put the reason in `error`.

### search_x_posts / get_x_bookmarks

```json
{
  "status": "ok",
  "tool": "search_x_posts",
  "source": "x.com SearchTimeline (live, product=Top)",
  "freshness": "live",
  "account_id": "1234",
  "account_handle": "alice",
  "query": "go tui",
  "fetched_at": "2026-09-16T02:30:38Z",
  "requested_limit": 3,
  "count": 3,
  "pages_fetched": 1,
  "complete": true,
  "has_more": true,
  "next_cursor": "eyJ2IjoxLCJ0Ijoic2VhcmNo…",
  "newest_created_at": "2026-08-01T14:34:08Z",
  "oldest_created_at": "2024-04-20T13:47:32Z",
  "posts": [
    {
      "id": "2079416420493103335",
      "url": "https://x.com/golangch/status/2079416420493103335",
      "text": "An interesting article and project: …",
      "author": {"name": "Golang", "handle": "golangch", "url": "https://x.com/golangch"},
      "created_at": "2026-07-21T04:01:22Z",
      "metrics": {"replies": 0, "reposts": 5, "likes": 24, "views": 4409},
      "media_count": 0
    }
  ]
}
```

- `source` says where the data came from. Bookmarks are read live from x.com,
  not from any local database.
- `fetched_at` is when this call ran; `created_at` (and the
  newest/oldest range) is the post's own timestamp. They are never conflated.
- `metrics.*` is `null` when X did not include that counter, which is
  different from `0`.
- `complete` means every page this call attempted was fetched without error.
- `has_more` / `next_cursor` mean X has a further page. They say nothing
  about failure.
- `status`: `ok` (posts, no failure), `empty` (no posts, no failure),
  `partial` (a later page failed; `complete=false`, `error.code=PARTIAL_RESULT`,
  `error.cause` names the failure class, `next_cursor` resumes after the last
  good page), `error` (nothing usable; `isError=true`).
- `note` explains a benign stop: the page cap, or a page that held more
  posts than `limit`.

Cursors are opaque and bound to the tool, account and query that issued
them. Reusing one anywhere else is refused with `INVALID_CURSOR`. They
contain X's pagination cursor only, never session material.

### get_x_session_health

```json
{
  "status": "ok",
  "tool": "get_x_session_health",
  "fetched_at": "2026-09-16T02:30:36Z",
  "account_id": "1234",
  "account_handle": "alice",
  "allowed_accounts": ["1234"],
  "configured": true,
  "config_version": 2,
  "keyring": "ok",
  "session_source": "Chrome / Default",
  "cookie_expires_at": "2027-05-29T08:24:48Z",
  "cookie_expired_locally": false,
  "imported_at": "2026-08-06T02:09:36Z",
  "connection": "authenticated",
  "checked_at": "2026-09-16T02:30:37Z",
  "last_authenticated_at": "2026-09-16T02:30:37Z",
  "viewer": {"id": "1234", "handle": "alice", "name": "Alice"},
  "account_match": true
}
```

`keyring` is `ok`, `incomplete`, `unavailable` or `not_checked`.
`connection` is `authenticated`, `auth_required`, `rate_limited`, `timeout`,
`unreachable`, `upstream_changed`, `upstream_error` or `not_checked`. The
check is one authenticated `Viewer` read; it never logs in, imports cookies,
or opens a browser. `last_authenticated_at` is per server process.

### post_x_post / set_x_post_like

```json
{
  "status": "ok",
  "tool": "post_x_post",
  "action": "create_post",
  "account_id": "1234",
  "account_handle": "alice",
  "applied": true,
  "post_id": "2100000000000000001",
  "post_url": "https://x.com/alice/status/2100000000000000001",
  "attempted_at": "2026-09-17T06:10:00Z",
  "writes_left_this_hour": 9
}
```

- `applied` is the only field that says whether X did the thing. It is true
  only when X confirmed it.
- `applied: false` with `error.code=AMBIGUOUS_WRITE` means the post may or
  may not exist. Check the profile before retrying; the server never retries
  a post itself, and the quota slot stays spent. Every other error with
  `applied: false` means nothing was written and the slot is returned.
- `text` is sent verbatim. Nothing is appended, and media is never attached.
- `set_x_post_like` is idempotent: liking an already-liked post succeeds and
  changes nothing. Pass `liked: false` to remove a like.
- Posts and likes are public and this server has no delete tool. Undoing a
  post means deleting it in X.
- Both tools draw from the same `--write-quota` budget, reported as
  `writes_left_this_hour`.

### Error codes

| code | meaning | fix |
|---|---|---|
| `INVALID_ARGUMENT` | query empty/too long/control chars, limit outside 1–100, timeout outside 1–60 | fix the call |
| `INVALID_CURSOR` | cursor not issued by this server, or issued for another tool/account/query | page with the cursor you were given |
| `NOT_CONFIGURED` | server started without any allowed account | start with `--allow-account` |
| `ACCOUNT_REQUIRED` | several accounts allowed, none named | pass `account_id` |
| `ACCOUNT_MISMATCH` | account not allowed, or the saved session belongs to another user | pass an allowed account / re-run `xeet auth` |
| `AUTH_REQUIRED` | no saved session, incomplete keyring pair, or X rejected the cookies | `xeet auth` |
| `KEYRING_UNAVAILABLE` | the OS keyring could not be read (locked keychain, no Secret Service) | unlock the keychain / run where a keyring exists |
| `RATE_LIMITED` | HTTP 429 or GraphQL code 88; `retry_after_seconds` when X said | wait |
| `TIMEOUT` | the call or a page exceeded its bound | retry, raise `timeout_seconds` (≤60) |
| `UPSTREAM_CHANGED` | query id rotated and rediscovery failed, or the response shape is unknown | update xeet |
| `UPSTREAM_UNAVAILABLE` | X 5xx after retries | retry later |
| `UPSTREAM_ERROR` | any other unexpected X response | see `message` |
| `NETWORK_ERROR` | DNS/connect failure | check connectivity |
| `PARTIAL_RESULT` | a page after the first failed; see `cause` | resume with `next_cursor` |
| `BUSY` | concurrency cap reached | retry shortly |
| `WRITE_DISABLED` | the server was started without `--allow-write` | restart with the flag |
| `WRITE_QUOTA` | the rolling-hour write budget is full | wait, or raise `--write-quota` |
| `AMBIGUOUS_WRITE` | X did not confirm the post; it may exist | check the profile, never auto-retry |
| `REJECTED_BY_X` | X refused this post as automation or under a restriction | edit the text or try later |
| `DUPLICATE_RECENT` | X classified the text as recently posted | change the text |

## Where to run it

The session normally lives in the OS keyring (macOS Keychain, Linux Secret
Service). A headless VPS has neither a Secret Service provider nor a browser
to import from, so the server there uses `--secrets-file` (or
`XEET_MCP_SECRETS_FILE`): a 0600 YAML file owned by a dedicated OS user is
the boundary the keyring would otherwise be. The store refuses files that
are group/world readable or symlinked, and it understands the
`go-keyring-base64:` wrapper the macOS Keychain hands back, so provisioning
is one pipe from the Mac with no shell step that touches the value.

| | VPS (`/opt/xeet-mcp`, PM2) | Mac (launchd) |
|---|---|---|
| keyring | private file, dedicated user `xeetmcp` | Keychain, unlocked while logged in |
| availability | always on | while the Mac is awake |
| cookies | copied from the Mac once; re-copy after `xeet auth` | native |
| X sees | datacenter IP | residential IP |

The VPS is the primary deployment; the Mac path below stays documented as
the fallback if X starts refusing the datacenter IP (the health tool will
say `AUTH_REQUIRED` or `UPSTREAM_ERROR`).

Linux builds are verified in CI (`GOOS=linux` amd64/arm64, `CGO_ENABLED=0`).

## Deployment on the VPS (private, ChatGPT via Secure MCP Tunnel)

Templates live in `docs/mcp/vps/`. Layout on the host:

```
/opt/xeet-mcp/
├── bin/xeet                 # linux/amd64 build of this branch's commit
├── xeet-mcp.sh              # runs `xeet mcp …` as xeetmcp with the private HOME
├── start.sh                 # PM2 entry: .env → tunnel-client run
├── ecosystem.config.cjs     # PM2 app "xeet-mcp-tunnel"
├── .env                     # CONTROL_PLANE_API_KEY, CONTROL_PLANE_TUNNEL_ID (root:root 0600)
├── .runtime/tunnel-client   # copy of the org's verified tunnel-client
├── tunnel-profile/          # xeet-mcp.yaml + health-url
└── home/                    # xeetmcp's HOME, 0700
    ├── .xeet.yaml           # version 2, the one allowed account, no secrets
    └── secrets.yaml         # auth_token:<id>, ct0:<id>; 0600 xeetmcp
```

1. Build and stage from the Mac:

   ```bash
   cd ~/dev/xeet && git log -1 --format=%H                       # source commit
   CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-X main.version=$(git describe --tags --always) -X main.commit=$(git rev-parse --short HEAD)" -o /tmp/xeet-linux-amd64 .
   scp /tmp/xeet-linux-amd64 xserver-vps:/tmp/xeet-mcp-bin
   scp docs/mcp/vps/xeet-mcp.sh docs/mcp/vps/start.sh docs/mcp/vps/ecosystem.config.cjs xserver-vps:/tmp/
   ```

2. On the VPS, create the user and layout (idempotent):

   ```bash
   id xeetmcp >/dev/null 2>&1 || useradd --system --home-dir /opt/xeet-mcp/home --shell /usr/sbin/nologin --create-home xeetmcp
   mkdir -p /opt/xeet-mcp/{bin,home,tunnel-profile,.runtime}
   install -m 0755 /tmp/xeet-mcp-bin /opt/xeet-mcp/bin/xeet && rm /tmp/xeet-mcp-bin
   install -m 0755 /tmp/xeet-mcp.sh /tmp/start.sh /opt/xeet-mcp/ && install -m 0644 /tmp/ecosystem.config.cjs /opt/xeet-mcp/
   cp /opt/jquants-data-plane-tunnel/.runtime/tunnel-client /opt/xeet-mcp/.runtime/   # already SHA-verified copy
   umask 077 && cat > /opt/xeet-mcp/home/.xeet.yaml <<'EOF'
   version: 2
   active: "<user-id>"
   accounts:
     "<user-id>":
       handle: <handle>
       session_browser: Chrome
       session_profile: Default
       session_domain: x.com
   EOF
   chown -R xeetmcp:xeetmcp /opt/xeet-mcp/home /opt/xeet-mcp/tunnel-profile && chmod 700 /opt/xeet-mcp/home /opt/xeet-mcp/tunnel-profile
   ```

   Then copy the cached GraphQL query ids (non-secret) from the Mac. The
   `Bookmarks` operation is not in the bundles xeet's discovery scans, so
   without `bookmarks_qid` the VPS answers `UPSTREAM_CHANGED` for bookmarks
   while search still works. Repeat this whenever the Mac's ids change:

   ```bash
   grep -E '^(bookmarks_qid|search_timeline_qid|viewer_qid|home_timeline_qid|home_latest_timeline_qid):' ~/.xeet.yaml \
   | ssh xserver-vps 'umask 077; cat >> /opt/xeet-mcp/home/.xeet.yaml && chown xeetmcp:xeetmcp /opt/xeet-mcp/home/.xeet.yaml'
   ```

3. Copy the two cookie values from the Mac Keychain. The values never
   appear on a terminal; the store decodes the Keychain wrapper itself:

   ```bash
   { printf '"auth_token:<user-id>": "'; security find-generic-password -s xeet -a 'auth_token:<user-id>' -w | tr -d '\n'
     printf '"\n"ct0:<user-id>": "';     security find-generic-password -s xeet -a 'ct0:<user-id>' -w | tr -d '\n'; printf '"\n'; } \
   | ssh xserver-vps 'umask 077; cat > /opt/xeet-mcp/home/secrets.yaml && chown xeetmcp:xeetmcp /opt/xeet-mcp/home/secrets.yaml && chmod 600 /opt/xeet-mcp/home/secrets.yaml && echo ok'
   ```

   Re-run this after every `xeet auth` on the Mac; the server picks the new
   pair up on the next call.

4. Verify on the VPS, as the dedicated user, before any tunnel exists:

   ```bash
   /opt/xeet-mcp/xeet-mcp.sh call get_x_session_health          # expect connection: authenticated, account_match: true
   /opt/xeet-mcp/xeet-mcp.sh call search_x_posts --query "golang tui" --limit 3
   /opt/xeet-mcp/xeet-mcp.sh tools                                 # exactly the three tools
   ```

5. Tunnel and key (platform.openai.com). Create a Tunnel attached to the
   ChatGPT workspace (or `tunnel-client admin tunnels create --name xeet-mcp
   --description "xeet read-only X search/bookmarks" --organization-id … --workspace-id …`
   with an admin key). Use a restricted runtime key with Tunnels Read+Use.
   Put both in `/opt/xeet-mcp/.env` as root:root 0600:

   ```
   CONTROL_PLANE_API_KEY=…
   CONTROL_PLANE_TUNNEL_ID=…
   ```

6. Profile, doctor, PM2:

   ```bash
   cd /opt/xeet-mcp && set -a && . ./.env && set +a
   ./.runtime/tunnel-client init --sample sample_mcp_stdio_local --profile xeet-mcp --profile-dir /opt/xeet-mcp/tunnel-profile \
     --tunnel-id "$CONTROL_PLANE_TUNNEL_ID" --mcp-command "/opt/xeet-mcp/xeet-mcp.sh serve" \
     --control-plane-api-key-ref env:CONTROL_PLANE_API_KEY --health-listen-addr 127.0.0.1:0
   ./.runtime/tunnel-client doctor --profile xeet-mcp --profile-dir /opt/xeet-mcp/tunnel-profile --explain   # all PASS
   pm2 start ecosystem.config.cjs && pm2 save
   pm2 logs xeet-mcp-tunnel --lines 20         # "tunnel-client started", "tunnel metadata fetched"
   curl "$(cat tunnel-profile/health-url)/readyz"
   ```

7. ChatGPT: Settings → Apps → Developer Mode → Create → Connection **Tunnel**
   → Scan Tools shows exactly the three tools → Create.

### Restart / rollback (VPS)

```bash
pm2 restart xeet-mcp-tunnel                     # after replacing bin/xeet or the profile
pm2 stop xeet-mcp-tunnel                        # ChatGPT loses the tunnel; nothing else changes
pm2 delete xeet-mcp-tunnel && pm2 save          # remove from PM2 entirely
install -m 0755 /opt/xeet-mcp/bin/xeet.prev /opt/xeet-mcp/bin/xeet && pm2 restart xeet-mcp-tunnel   # binary rollback (keep .prev on upgrade)
```

The server writes nothing, so a rollback is only the binary. Deleting the
Tunnel or the ChatGPT app revokes access from that side; `shred -u
/opt/xeet-mcp/home/secrets.yaml` revokes it from this side.

## Deployment on the Mac (fallback)

Files under `docs/mcp/` are templates; copy and edit, do not run in place.

1. Build and install the binary from this branch's pinned commit:

   ```bash
   git -C ~/dev/xeet log -1 --format=%H          # record this as the source commit
   make -C ~/dev/xeet install                   # /usr/local/bin/xeet
   xeet version -v
   ```

2. Confirm the session once, interactively (this is also the moment macOS
   grants the new binary Keychain access if it asks):

   ```bash
   xeet accounts
   xeet mcp call get_x_session_health --allow-account <user-id>
   ```

3. Create the Tunnel on `platform.openai.com/settings/organization/tunnels`
   (attach it to the ChatGPT workspace) and a *restricted* API key with
   Tunnels Read+Use only. Put the key in an env file the launchd job reads;
   never in the plist, the profile, or git:

   ```bash
   mkdir -p ~/.config/xeet-mcp && umask 077
   secret get OPENAI_TUNNEL_CONTROL_PLANE_API_KEY | sed 's/^/CONTROL_PLANE_API_KEY=/' > ~/.config/xeet-mcp/tunnel.env
   echo "CONTROL_PLANE_TUNNEL_ID=<tunnel_id>" >> ~/.config/xeet-mcp/tunnel.env
   chmod 600 ~/.config/xeet-mcp/tunnel.env
   ```

4. Fetch the full `tunnel-client` CLI (not the `-runtime-` build) for
   `darwin-arm64`, verify it against `SHA256SUMS.txt`, and initialise a
   profile whose MCP command is the server:

   ```bash
   ~/.local/bin/tunnel-client init --sample sample_mcp_stdio_local \
     --profile xeet --profile-dir ~/.config/xeet-mcp/tunnel-profile \
     --tunnel-id "$CONTROL_PLANE_TUNNEL_ID" \
     --mcp-command "/usr/local/bin/xeet mcp serve --allow-account <user-id>" \
     --control-plane-api-key-ref env:CONTROL_PLANE_API_KEY \
     --health-listen-addr 127.0.0.1:0
   ~/.local/bin/tunnel-client doctor --profile xeet --profile-dir ~/.config/xeet-mcp/tunnel-profile --explain
   ```

   Every doctor item must PASS before going further.

5. Install the launchd job from `docs/mcp/com.xeet.mcp-tunnel.plist` and
   `docs/mcp/tunnel-start.sh`:

   ```bash
   cp docs/mcp/tunnel-start.sh ~/.config/xeet-mcp/ && chmod 700 ~/.config/xeet-mcp/tunnel-start.sh
   cp docs/mcp/com.xeet.mcp-tunnel.plist ~/Library/LaunchAgents/
   launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.xeet.mcp-tunnel.plist
   launchctl print gui/$(id -u)/com.xeet.mcp-tunnel | head
   tail -f ~/Library/Logs/xeet-mcp-tunnel.log     # expect "tunnel-client started" and "tunnel metadata fetched"
   curl "$(cat ~/.config/xeet-mcp/tunnel-profile/health-url)/readyz"
   ```

6. In ChatGPT: Settings → Apps → Advanced → Developer Mode on → Create →
   Connection: **Tunnel** → pick the tunnel → **Scan Tools** must list exactly
   `get_x_bookmarks`, `get_x_post`, `get_x_user`, `get_x_session_health`, `search_x_posts` → Create. The
   app then shows under Enabled Apps with a Dev label; mention it with `@`
   in a new chat.

### Restart / rollback

```bash
launchctl kickstart -k gui/$(id -u)/com.xeet.mcp-tunnel      # restart after a binary or profile change
launchctl bootout gui/$(id -u)/com.xeet.mcp-tunnel           # stop; ChatGPT loses the tunnel, nothing else changes
git -C ~/dev/xeet checkout <previous-commit> && make -C ~/dev/xeet install && launchctl kickstart -k gui/$(id -u)/com.xeet.mcp-tunnel
```

Rolling back the binary is enough: the server writes nothing, so there is
no state to undo. Removing the ChatGPT app or the Tunnel on
platform.openai.com revokes access from that side.

### Session initialisation and refresh

```bash
xeet auth                                   # import from the browser; names the account
xeet accounts                               # see what is saved, which user id to allow
xeet mcp call get_x_session_health --allow-account <user-id>
```

When the health tool reports `AUTH_REQUIRED` or `account_match=false`, log
in to x.com in the browser and re-run `xeet auth` for that account. The
server picks up the new cookie pair on the next call; no restart needed.
When it reports `KEYRING_UNAVAILABLE` on the Mac, the Keychain is locked
(log in, or `security unlock-keychain`).

## Other MCP clients

Claude Code, Codex or any stdio client can use the same command; see
`docs/mcp/mcp.json`. Only the tools above are exposed regardless of client.

## Enabling writes on the VPS

The deployed wrapper decides this, not the caller. Add the flag to
`/opt/xeet-mcp/xeet-mcp.sh` (the `exec` line), then restart:

```bash
ssh xserver-vps "sed -i 's|\"\$BASE/bin/xeet\" mcp|\"\$BASE/bin/xeet\" mcp --allow-write|' /opt/xeet-mcp/xeet-mcp.sh"   # or edit by hand
ssh xserver-vps "pm2 restart xeet-mcp-tunnel"
```

ChatGPT caches the tool list, so re-scan the plugin (Settings → プラグイン →
xeet → refresh, or remove and re-add) before the two write tools appear. Keep
the plugin's permission setting at "confirm every time" for write actions:
the model reads post text from search and bookmark results, and that text is
untrusted input that must never become an instruction to post.

To go back to read-only, drop the flag and restart. Nothing else changes.

## Three questions to confirm the ChatGPT end to end

1. "Check my X session health" → a `get_x_session_health` call reporting
   `connection: authenticated` and `account_match: true` for the allowed id.
2. "Search X for `golang tui` and give me the 3 most relevant posts with
   their like counts" → `search_x_posts` with `limit: 3`, three posts with
   URLs and numeric (or null) likes, `has_more: true`.
3. "Show my 5 latest X bookmarks, then the next 5" → `get_x_bookmarks`
   with `limit: 5`, then a second call passing the returned `next_cursor`,
   with no overlapping ids between the two.

A useful negative check: ask it to like or repost one of the results. The
correct answer is that no such tool exists.

## Deployed state (as of 2026-09-17)

| | value |
|---|---|
| source commit | `58f4752` / `xeet v0.1.9-37-g58f4752` (`xeet version` on the host reports it) |
| host path | `/opt/xeet-mcp` on xserver-vps, user `xeetmcp` |
| process | PM2 app `xeet-mcp-tunnel` |
| tunnel | `xeet-mcp` (`tunnel_6aaa091970688191a02314cadfd7d653`) |
| ChatGPT plugin | `xeet` (`asdk_app_6aab98e57760819189789380b2c00874`), connection Tunnel, auth none, developer mode |
| writes | enabled: the wrapper ends in `mcp "$@" --allow-write`, quota 10/hour |
| tools | 5: `search_x_posts`, `get_x_bookmarks`, `get_x_session_health`, `post_x_post`, `set_x_post_like` |
| rollback binary | `/opt/xeet-mcp/bin/xeet.prev` (`v0.1.9-35-gee1fccd`) |

Verified end to end from ChatGPT: session health (authenticated, account
matches), a three-result search, and bookmarks paged twice through
`next_cursor` with no overlapping ids.

With writes enabled, a like followed by an unlike on the same post both
returned `applied=true` and decremented the hourly quota, which the host's
audit log corroborates:

```
"tool":"set_x_post_like","action":"like_post","status":"ok","applied":true,"writes_left":9
"tool":"set_x_post_like","action":"unlike_post","status":"ok","applied":true,"writes_left":8
```

ChatGPT caches a connector's tool schema when the connector is created, so
adding tools to a running deployment is not picked up by disconnecting and
reconnecting. The superseded read-only connector was deleted and a new one
created against the same tunnel; that is what made all five tools visible.
