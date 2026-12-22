# Browser SSO with OpenID Connect

One deployment trusts one operator-selected HTTPS issuer. Use a confidential
web client with discovery, authorization code, PKCE S256, RS256 ID tokens,
JWKS and client_secret_basic (or client_secret_post). Register the exact
APP_BASE_URL plus /auth/oidc/callback as a GET redirect. No wildcard or
forwarded Host is used. Request openid by default. Additional scopes are
optional. The provider must supply a stable subject. No email, group,
tenant-specific claim or vendor API grants access.

| APP_AUTH_MODE | Login | Password reset | Outage |
|---|---|---|---|
| local (default) | Password only, no discovery | Existing SMTP policy | Independent of issuer |
| hybrid | Password or SSO | Existing SMTP policy | Password remains available |
| sso | SSO only | Disabled | Fail closed until operator recovery |

Start with private local setup and keep a tested administrator password
in a vault. Complete local setup and verify that `/setup` returns 404 before enabling SSO. Use `auto` on 0.3.1 and later or `false`. Begin in hybrid. Approve
the administrator first and verify login and MFA in another browser before
switching to sso. Leave Balaka MFA and financial roles under local control.
Local logout ends only the Balaka session. Sign out at the provider too
on shared devices. An upstream session may otherwise log the user in again.

Set APP_BASE_URL to the external HTTPS origin without trailing slash,
APP_OIDC_ISSUER to the exact issuer including any realm path,
APP_OIDC_CLIENT_ID and APP_OIDC_CLIENT_SECRET from client registration.
APP_OIDC_PROVIDER_NAME is optional display text. APP_OIDC_SCOPES is
space-separated and must include openid. APP_OIDC_CLIENT_AUTH defaults
to client_secret_basic. Allow egress only to trusted provider endpoints.
Protect discovery metadata and TLS trust roots as administrative configuration.
Keep callback queries, cookies, credentials and token bodies out of access
logs, traces and error pages. Use the same secure origin for all browsers.

Links use the exact issuer and subject. Never transfer by matching email.
Changing issuer or pairwise subject requires new approval in hybrid mode.
Revoke old links before retiring the old issuer. Restart on configuration
changes to clear local sessions. For recovery restrict ingress to operators,
restore hybrid or local mode, restart, authenticate with the vaulted
password and Balaka MFA, repair links, then repeat acceptance checks.

## Identity approval

On first sign-in the provider verifies the identity and Balaka shows a
single-use code valid for ten minutes. No local account or session is
created. Give the code privately to a known administrator. Verify ownership
of both accounts over a separate trusted channel. Do not accept unsolicited
codes. On the dashboard select **Identitas SSO** or open
`/settings/identities`. Enter the existing username, code and administrator
password, then select **Setujui**. Check the subject in the list and repeat
sign-in. Each local user has one link per issuer. Resolve mandatory initial
password changes in hybrid mode before cutover.

Use **Cabut** and the administrator password to revoke another user's link.
Use a second administrator to replace your own link. Linked sessions lose
access on their next request. Disable the Balaka user for immediate local
offboarding and revoke API devices separately. Disabling an upstream account
alone cannot terminate a live Balaka session. Sessions expire after 30
minutes and remain process-local. Browser login does not authorize provider
tokens for the Balaka bearer API.

## Registration examples

| Setting | Dex | Keycloak |
|---|---|---|
| Issuer | https://dex.example.org | https://id.example.org/realms/finance |
| Registration | Confidential static client with redirectURIs | OpenID Connect client with client authentication and standard flow enabled |
| Redirect URI | https://uat.example.org/auth/oidc/callback | https://uat.example.org/auth/oidc/callback |
| Scope | openid | openid |
| Authentication | client_secret_basic | client_secret_basic |

Use an independent secret for each registration. Check the issuer's
`/.well-known/openid-configuration` for an exact issuer match, reachable
HTTPS authorization, token and key endpoints, and RS256 support. Confirm
S256 support and stable subjects with the provider. Casdoor and other
issuers must meet the same contract. No vendor-specific setting is required.

## UAT operations

The v0.1.0 image ignores SSO settings. Use a reviewed build containing
this feature and confirm the login choices before exposing the service.
Back up PostgreSQL and uploads together. Initial activation creates
oidc_links and oidc_requests in PostgreSQL without modifying Flyway history.
Restrict database DDL access to the application schema. Invalidate pending
requests after a restore before opening ingress. Keep Balaka encryption
keys separate from OIDC client credentials.

* [Compose](uat.md) — set BALAKA_VERSION, APP_BASE_URL and the authentication
  variables in private .env.uat. Use a single-quoted secret if it contains
  dollar signs. Keep permissions at 0600. Run `uat config --quiet`, then
  `uat up -d --wait --force-recreate app` with the HTTPS overlay. Use
  the public HTTPS address, since SSO cookies require TLS.
* [Kubernetes](uat-kubernetes.md) — set the reviewed image, mode, issuer,
  origin, display name and client ID in app.yaml. In the selected namespace
  create the optional oidc-client Secret before enabling SSO. Use a private
  file containing only the secret value without a trailing newline.
  Run the following with the k function from the cluster guide.

```bash
k create secret generic oidc-client --from-file=APP_OIDC_CLIENT_SECRET=/secure/client-secret
k apply -f deploy/kubernetes/app.yaml
k rollout status deployment/balaka
```

Caddy forwards the registered callback without rewrites. Keep access logs
disabled or strip query strings on Caddy, Traefik, load balancers and
monitoring agents. Never log Authorization, Cookie or Set-Cookie headers.
Verify the provider TLS chain from inside the app network. When changing a
secret, allow overlapping client secrets where available, update the secret
store and recreate the app (Kubernetes rollout restart), verify a fresh
login, then retire the old secret. A restart clears outstanding callbacks.

Check local, hybrid and SSO-only modes with separate browser profiles.
Confirm denial of direct password POST and reset in SSO-only mode. Test
the provider outage procedure with the public route isolated. If a binary
rollback is needed, first block traffic, preserve later changes, restore
the previous database and uploads together and recheck local login before
reopening the service. An old binary can re-enable password access.
