# Claude (MCP) connector

A clinic owner adds Treatment Plus to Claude as a custom connector, clicks **Connect**, signs in once and
presses **Authorize**. After that Claude can build treatment plans for the clinic.

Connector URL to paste into Claude: `https://<APP_URL host>/mcp` (APP_URL must be the public https URL of this API).

## Endpoints (server root, not /v1)

| Path | Purpose |
| --- | --- |
| `/.well-known/oauth-protected-resource` | RFC 9728 discovery (also `/…/mcp`) |
| `/.well-known/oauth-authorization-server` | RFC 8414 metadata |
| `POST /oauth/register` | Dynamic client registration (redirect hosts allowlisted) |
| `GET/POST /oauth/authorize` | Login + consent page (PKCE S256 required, CSRF cookie, not frameable) |
| `POST /oauth/token`, `/oauth/revoke` | Code exchange, refresh rotation, revocation |
| `POST /mcp` | Streamable HTTP JSON-RPC (initialize, ping, tools/list, tools/call) |
| `GET/DELETE /v1/mcp/connections` | Owner (normal JWT) lists / cuts all Claude connections |

## Tools (the complete list)

`get_account_status` (read-only credits), `list_treatments`, `list_plans`, `get_plan`,
`create_treatment_plan_draft` (free), `finalize_treatment_plan` (uses ONE of the clinic's own credits, needs `confirm=true`),
`create_share_link`.

## Security guarantees

* **No credit-raising capability exists.** No tool, scope or code path reaches subscribe / change tier / add-on / bonus quota / reset usage.
  `internal/arch/mcp_guard_test.go` fails the build if such a symbol or call appears in the connector or its wiring.
* **Credits are enforced by the existing services**, not by the connector: draft → `CanCreateDraft`, finalize → `SetReady`
  (`CanUsePDFQuota` + `RecordPDFUsage`). When credits are gone finalize is refused (`TestMCPCannotExceedClinicCredits`).
* **Hard daily caps per clinic** (drafts 25, finalizations 15, share links 50 by default) plus 60 calls/minute per token.
  Failed attempts count; the caps are checked under a per-clinic lock and recorded before it is released.
* **Tokens are opaque 256-bit secrets stored as SHA-256 hashes**, bound to client, clinic and resource. Access 1 h, refresh 30 d with
  rotation and replay detection (replay revokes the whole family). A normal login JWT is rejected on `/mcp`, and an MCP token is
  rejected on every `/v1` route.
* Only **clinic owners** can authorize (staff and admin are refused). Accounts are re-checked on every call; disabling a user cuts access at once.
* Authorization codes: 60 s, single use, bound to client, redirect URI, PKCE challenge and resource. Redirect URIs must be https on
  `MCP_REDIRECT_HOSTS` (default claude.ai, claude.com). Login attempts are throttled per e-mail and per IP.
* Every tool call is audited (`tp_mcp_audit`: tool, outcome, no patient data). Tool errors never leak internals.
* Strict input limits (items, visits, field lengths, price ceiling); unknown fields are rejected.

## Configuration

| Env | Default | |
| --- | --- | --- |
| `MCP_ENABLED` | `true` | Kill switch |
| `MCP_REDIRECT_HOSTS` | `claude.ai,claude.com` | Allowed OAuth redirect hosts (https) |
| `MCP_ALLOW_LOOPBACK_REDIRECT` | true only in local/dev/test | `http://localhost` redirects |
| `MCP_DAILY_DRAFT_CAP` / `MCP_DAILY_FINALIZE_CAP` / `MCP_DAILY_SHARE_CAP` | 25 / 15 / 50 | Per clinic, 24 h |
| `MCP_TOOL_CALLS_PER_MIN` | 60 | Per token |
| `MCP_EXTRA_ORIGINS` | empty | Extra allowed browser Origins on `/mcp` |

Rate limiters are in-memory per instance; run a single API instance or put the limits at the edge when scaling out.
