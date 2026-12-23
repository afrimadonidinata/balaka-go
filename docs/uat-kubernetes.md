# Kubernetes UAT with Traefik and HTTPS

This alternative to Compose runs Balaka Go 0.5.0 on one Linux amd64
replica with PostgreSQL 18 and MailDev. Use a dedicated namespace, a CNI
that enforces NetworkPolicy, and a default StorageClass supporting RWO
and fsGroup. Restrict namespace RBAC, including port forwarding and
Secret access. Use only UAT data. Review the [manifests](../deploy/kubernetes)
and adapt the 10 GiB database and 5 GiB uploads claims before provisioning.

Use the updated manifests on main. If using the files bundled with the [v0.5.0 UAT prerelease](https://github.com/afrimadonidinata/balaka-go/releases/tag/v0.5.0), change both image tags from 0.4.0 to 0.5.0 before a fresh installation.

## DNS and TLS

Use an existing Traefik v3 controller (class and namespace `traefik`)
with ports 80 and 443 on its load balancer. Adjust the namespace selector
in app.yaml if needed. On a dedicated controller configure these static
arguments for permanent HTTP redirection. Coordinate any shared controller
change with its owner.

```text
--entryPoints.web.http.redirections.entryPoint.to=websecure
--entryPoints.web.http.redirections.entryPoint.scheme=https
--entryPoints.web.http.redirections.entryPoint.permanent=true
```

Install cert-manager with ingress-shim and a ready ClusterIssuer named
letsencrypt-prod using DNS-01, or change the issuer annotation. Point the
domain at the controller and limit ingress to testers at the load balancer
or VPN. Replace uat.example.org in both app.yaml and ingress.yaml.
Only HTTPS reaches the app. cert-manager creates and renews balaka-https.
Keep the ingress unapplied until private setup is complete.

## First install

Use Bash from the repository root. Verify the context and ensure this is
a fresh namespace. Never apply the entire directory at once. Generate
.env.uat and .uat/mail.* once using the [secret generation instructions](uat.md#deploy-040)
in a private checkout. Skip the Compose startup steps. Keep an encrypted
copy of the original key and credentials outside the cluster.

```bash
kubectl config current-context
kubectl get ingressclass traefik
kubectl get clusterissuer letsencrypt-prod
kubectl create namespace balaka-uat
k() { kubectl -n balaka-uat "$@"; }
d=deploy/kubernetes
(
  set -eu
  umask 077
  grep -E '^(POSTGRES_PASSWORD|APP_ENCRYPTION_KEY)=' .env.uat > .uat/credentials
  password=$(sed -n 's/^POSTGRES_PASSWORD=//p' .uat/credentials)
  test -n "$password"
  printf 'DATABASE_URL=postgres://postgres:%s@db/balaka\n' "$password" >> .uat/credentials
  k create secret generic credentials --from-env-file=.uat/credentials
  k create secret generic maildev-tls --from-file=.uat/mail.crt --from-file=.uat/mail.key
)
k apply -f "$d/dependencies.yaml"
k rollout status deployment/db
k rollout status deployment/maildev
k create -f "$d/init.yaml"
k wait --for=condition=complete job/balaka-init --timeout=180s
```

Stop on any error. Inspect `k logs job/balaka-init` on failure. The Job is
for an empty database only. Its name is `balaka-init` and it creates
the schema without an administrator. Both manifests pin image
`ghcr.io/afrimadonidinata/balaka-go:0.5.0`. Keep one replica and no public
ingress. The application uses [automatic setup](uat.md#automatic-setup).

```bash
k apply -f "$d/app.yaml"
k rollout status deployment/balaka --timeout=180s
k get pods,pvc
k port-forward deployment/balaka 10000:10000
```

Open http://127.0.0.1:10000/setup on the port-forward host and create
the first administrator immediately. Leave APP_SETUP_ENABLED set to
`auto`. In another terminal verify login and the setup lock without a
second rollout.

```bash
curl -fsS http://127.0.0.1:10000/login >/dev/null
test "$(curl -sS -o /dev/null -w '%{http_code}' http://127.0.0.1:10000/setup)" = 404
```

Stop the tunnel with Ctrl+C after these checks.
Publish the ingress only after these checks.

```bash
k apply -f "$d/ingress.yaml"
k wait --for=condition=Ready certificate/balaka-https --timeout=10m
k get ingress
curl -I http://uat.example.org/login
curl -fsS https://uat.example.org/login >/dev/null
k port-forward deployment/maildev 1080:1080
```

Use the real hostname. Check the redirect, certificate, MFA, uploads and
reset link at http://127.0.0.1:1080. Never expose the inbox through ingress.
If issuance stalls inspect `k describe certificate balaka-https` and
`k get challenges,orders`. For 502/504 check readiness, endpoints and the
Traefik namespace policy. Renew the separate MailDev certificate before
expiry, update maildev-tls and restart maildev and balaka.

## Recover a new installation started with setup disabled

For `no users and setup disabled`, first verify the target database and
namespace. The users table was readable and empty. A missing Job alone
does not indicate a missing schema. Do not rerun `-init`. If users were
expected, keep traffic blocked and investigate the database or restore.
For a confirmed new installation, keep ingress closed. Update the existing
Deployment manifest to image 0.5.0, APP_AUTH_MODE=local and
APP_SETUP_ENABLED=auto. Preserve namespace, secrets, volumes and site
settings. Apply that manifest once and use the private steps above.
For example, in namespace rumbia check the actual resource names with
`kubectl -n rumbia get deployment,job,ingress`. Version 0.3.0 does not
recognize auto. Use false when rolling back to it after provisioning.

## Backup, upgrade and rollback

Schedule downtime. Remove ingress with `k delete ingress balaka`, stop
writes and scale down the app. Preserve both PVCs and the original secrets.

```bash
k scale deployment/balaka --replicas=0
k wait --for=delete pod -l component=web --timeout=120s
(umask 077 && k exec deployment/db -- pg_dump -U postgres -Fc balaka > .uat/pre-upgrade.dump)
k exec -i deployment/db -- pg_restore --list < .uat/pre-upgrade.dump >/dev/null
```

Take a CSI snapshot of uploads using the cluster storage provider. Wait
for readyToUse and retain its ID, the matching dump, manifests, version
and keys securely off-cluster. Rehearse recovery before proceeding.
In the existing site-specific `app.yaml`, set the application image to
`ghcr.io/afrimadonidinata/balaka-go:0.5.0` and keep the existing secrets and volumes.
Check database permissions for [Remember Me](#remember-me) and creation of `public.balaka_login_security` before startup. For sites using [Turnstile](#cloudflare-turnstile), confirm that both legacy keys reach the first 0.5.0 pod. Missing optional Secret references can leave login unprotected.
Do not run the initialization Job during an upgrade.

```bash
k apply -f "$d/app.yaml"
k rollout status deployment/balaka --timeout=180s
k get deployment balaka -o jsonpath='{.spec.template.spec.containers[0].image}{"\n"}'
```

Startup upgrades the schema. Verify **Pengaturan → Keamanan Login** and test sign-in in a private window. Repeat private checks, compare journal totals
and attachments, then reapply ingress. Replacing the pod expires sessions.

For rollback isolate the failed instance, preserve later writes and use a
fresh namespace. Adapt the k function and recreate secrets with the original
key. Apply dependencies and wait for readiness. Restore the uploads PVC
from its matching snapshot under the name uploads (retain the restored
claim and omit the PVC document from app.yaml). Restore into the empty
balaka database without running the initialization Job.

```bash
k exec -i deployment/db -- pg_restore -U postgres -d balaka --single-transaction --exit-on-error < .uat/pre-upgrade.dump
```

Apply the previous app manifest with setup disabled. Verify balances, login,
MFA and files before switching ingress. Keep the old namespace isolated
until reconciliation is complete. Rolling back the image alone cannot
undo database migrations.

## Cloudflare Turnstile

Follow the [Turnstile setup, backup and recovery instructions](uat.md#cloudflare-turnstile). In 0.5.0, admins manage login protection from **Pengaturan → Keamanan Login** without a rollout. Keep `APP_ENCRYPTION_KEY` stable across pods and restores. Allow the database role to create the settings table on first startup.

For an upgrade, keep the existing `balaka-turnstile` Secret available through the first startup to import both legacy keys. After verification remove the legacy references and roll out the Deployment. Changing that Secret later does not override PostgreSQL. Older images including v0.4.0 still use the two Secret references and need them for protected login.

## Remember Me

For [Remember Me](remember-me.md) in 0.5.0, configure APP_REMEMBER_ME_ENABLED, APP_REMEMBER_ME_DURATION and APP_REMEMBER_ME_REQUIRE_MFA on the app Deployment. Defaults are "true", "168h" and "true". Keep a single replica. Check that the database role can create the additional table and indexes. Apply the Deployment, wait for rollout and test recovery through the HTTPS ingress.
