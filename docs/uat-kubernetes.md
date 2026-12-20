# Kubernetes UAT with Traefik and HTTPS

This alternative to Compose runs Balaka Go 0.1.0 on one Linux amd64
replica with PostgreSQL 18 and MailDev. Use a dedicated namespace, a CNI
that enforces NetworkPolicy, and a default StorageClass supporting RWO
and fsGroup. Restrict namespace RBAC, including port forwarding and
Secret access. Use only UAT data. Review the [manifests](../deploy/kubernetes)
and adapt the 10 GiB database and 5 GiB uploads claims before provisioning.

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
.env.uat and .uat/mail.* once using the [secret generation instructions](uat.md#deploy-010)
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
for an empty database only. Temporarily enable setup without an ingress.

```bash
sed '/name: APP_SETUP_ENABLED/{n;s/"false"/"true"/;}' "$d/app.yaml" | k apply -f -
k rollout status deployment/balaka
k port-forward deployment/balaka 10000:10000
```

Create the first administrator at http://127.0.0.1:10000/setup immediately.
Stop port forwarding with Ctrl+C. Apply the original file to disable setup.

```bash
k apply -f "$d/app.yaml"
k rollout status deployment/balaka
k get pods,pvc
k port-forward deployment/balaka 10000:10000
```

Verify locally that /login works and /setup returns 404. Stop the tunnel.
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
Update the image tag in app.yaml, apply it and check rollout as above.
Startup upgrades the schema. Repeat private checks, compare journal totals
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
