# Reading the weekly plan quota with the one-year token alone

Story mw-gq6.1902. Asked 2026-12-07: can the factory read the weekly plan quota
(percent used and reset time) with `CLAUDE_CODE_OAUTH_TOKEN` (the one-year
token in `~/.config/mw/claude.env`) and no ordinary claude.ai login on the host?

**Verdict: yes, in part.** A headless `claude -p` run under the token alone
emits a `rate_limit_event` line (with `--output-format stream-json --verbose`)
that names the seven-day window's reset time exactly and its utilization
coarsely. The screen `mw usage read` drives (/usage) shows no quota under the
token. A direct API call gets no rate-limit headers.

Run on the Laptop, 2026-12-07 ~13:45Z, Claude Code 2.1.337. The Laptop's
ordinary login was back by then (`claude auth status`: `authMethod claude.ai`,
max_20x), so every token run used an empty `CLAUDE_CONFIG_DIR` (a fresh
`mktemp -d`, removed afterwards) to keep the stored login out of it. There,
`claude auth status` said `"authMethod": "oauth_token"`, `"loggedIn": true`, no
subscription fields: the token alone. The token was loaded with
`set -a; . ~/.config/mw/claude.env; set +a` and never printed or written.

Reference reading at the time (`mw usage show`, from the /usage screen under
the ordinary login): 21.0% used at 13:34:36Z, week resets 2026-12-11T13:00:00Z.

<!-- toc -->

- [Route (a): rate-limit headers on a direct API reply](#route-a-rate-limit-headers-on-a-direct-api-reply)
- [Route (b): headless `claude -p` under the token](#route-b-headless-claude--p-under-the-token)
- [Route (c): Claude Code docs on usage and rate limits for setup-token tokens](#route-c-claude-code-docs-on-usage-and-rate-limits-for-setup-token-tokens)
- [What this means for `mw usage read`](#what-this-means-for-mw-usage-read)

<!-- /toc -->

## Route (a): rate-limit headers on a direct API reply

```
curl -sS -D - -o <body> https://api.anthropic.com/v1/messages \
  -H "authorization: Bearer $CLAUDE_CODE_OAUTH_TOKEN" \
  -H "anthropic-version: 2023-06-01" \
  -H "anthropic-beta: oauth-2025-04-20" \
  -H "content-type: application/json" \
  -d '{"model":"claude-haiku-5-5","max_tokens":1,"messages":[{"role":"user","content":"hi"}]}'
```

Came back: `HTTP/2 429`, headers `content-type`, `x-should-retry: true`,
`x-robots-tag: none`; body `{"type":"error","error":{"type":"rate_limit_error","message":"Error"}}`.
No `anthropic-ratelimit-*` header, no `retry-after`. This reproduces the
Mayor's probe. The 429 is not the plan being used up (the same token answers
fine through `claude -p` below); the API refuses an OAuth bearer that does not
present itself as Claude Code.

The Mayor's second probe, adding Claude Code's system line, was refused by the
Mayor's harness. I did not try it: it would pass a call off as Claude Code's own,
and the story says to stop there. Not tried, not routed around.

**Verdict: no.** Nothing to read.

## Route (b): headless `claude -p` under the token

Each run: `CLAUDE_CONFIG_DIR=<empty dir> claude -p ... ` with the token in the
environment.

1. `claude -p "say ok" --output-format json --max-turns 1`: replied `ok`. The
   result JSON has `usage`, `modelUsage`, `total_cost_usd`, `terminal_reason`
   and others, and **no** rate-limit or quota field. No.

2. `claude -p "say ok" --output-format stream-json --verbose --max-turns 1`:
   **yes**. Between the assistant message and the result line comes:

   ```json
   {"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1796994000,"rateLimitType":"seven_day","overageStatus":"rejected","overageDisabledReason":"org_level_disabled","isUsingOverage":false,"unifiedWindows":{"seven_day":{"utilization":0.2,"resetsAt":1796994000,"status":"allowed"}}},"uuid":"…","session_id":"…","written_at":"…"}
   ```

   `resetsAt` 1796994000 is 2026-12-11T13:00:00Z, the same instant `mw usage
   show` holds from /usage ("Dec 11, 7:59am (America/New_York)" on the screen,
   which rounds the minute). `utilization` 0.2 against the screen's 21%: it
   reads as a fraction, shown here to one decimal, so it is coarse (21% came out
   as 0.2). Four runs, three under the token and one under the ordinary login
   (`env -u CLAUDE_CODE_OAUTH_TOKEN`), gave the identical event, 0.2 every time,
   so the token and the login see the same number. I have one data point on the
   week, so I do not know whether the step is 0.1 or finer, or rounds down or to
   nearest. Only the `seven_day` window appeared (no `five_hour`, no Fable
   window). Each such run spends a tiny request on the plan (about $0.02 listed
   cost for the 2 runs with the prompt "say ok", mostly cached system prompt).

3. `claude -p "/usage"` (text and `--output-format json`) under the token: costs
   nothing but prints only the session cost block ("Estimated cost: $0.0000 ...
   Usage: 0 input, 0 output ..."), no quota. This is the same screen
   `ParseUsageScreen` already names as the logged-out case. No.

4. For contrast, `env -u CLAUDE_CODE_OAUTH_TOKEN claude -p "/usage"` under the
   ordinary login prints, as plain text with no tmux:
   `Current week (all models): 21% used · resets Dec 11, 7:59am (America/New_York)`
   and `Current week (Fable): 2% used ...`. So a login can already be read
   without tmux, but that is not the token alone.

Not tried: the `statusLine` setting's `rate_limits.*.used_percentage` JSON (the
issue linked below says the status line receives it; print mode does not run a
status line, so it needs an interactive session, and an interactive session
under the token is the same /usage question).

**Verdict: a partial yes.** Reset time exact; percent only to about a tenth of
the week (21% read as 0.2). Enough to tell the guard the week and roughly where
it stands, not enough to replace the screen's whole percent for the pause line
(mw usage show computes a pause that trips at 94.36%).

## Route (c): Claude Code docs on usage and rate limits for setup-token tokens

One web search (2026-12-07). No official Anthropic page found that says
anything about `claude setup-token` tokens and quota, or that documents
`rate_limit_event`. Third-party pages and GitHub issues describe the event (a
`rate_limit_info` with `rateLimitType` of `five_hour`, `seven_day` or
`overage`, and a `unifiedWindows` map), and several report that `utilization`
is missing when `status` is `allowed`; a July 2026 issue
(claudeissues.com/issue/77018) asks for the used percentage in headless
stream-json. So this field is unofficial and the fields can change or go away
between Claude Code versions; on 2.1.337, `status: allowed` does carry it. I
did not read the Claude Code docs site page by page: this route is a thin
check, not a finding that nothing exists.

## What this means for `mw usage read`

- A reading from the token alone is possible: run `claude -p "..."` with
  `--output-format stream-json --verbose` and an empty or any config dir, take
  the `rate_limit_event`'s `unifiedWindows.seven_day`. It gives reset time exact
  and utilization coarse, for one tiny request (not free, unlike /usage).
- It fits as a fallback when the screen reads "not logged in to the subscription"
  (the case `ParseUsageScreen` meets), and not as a replacement, because of the
  coarse percent. If the coarse percent is not good enough for the guard, the
  guard should treat it as an estimate that errs high.
- Open before building: how fine the `utilization` step is (watch it across a
  week's use against /usage), whether the field survives `status` other than
  `allowed`, and whether the field is there on every Claude Code version the hosts run.

Follow-up for the Mayor to file (held): "mw usage read takes the
`rate_limit_event` from a `claude -p` run under the token when /usage shows no
quota, the screen as the first source". Acceptance: with `claude auth status`
not logged in to claude.ai but the token set, `mw usage read` sets a reading
(percent, reset) instead of failing.
