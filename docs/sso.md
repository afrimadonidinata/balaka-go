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
in a vault. Disable setup before enabling SSO. Begin in hybrid. Approve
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
