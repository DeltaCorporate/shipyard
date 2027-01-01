# Changelog

The release workflow publishes the section of the version as its release notes.

## v0.1.2

`shipyard deploy` works in a pipeline without any question.

### Change in your scripts

- `deploy` no longer shows the list of registries: it uses the credentials saved for the registry of the image. A script that typed a number has to use `--registry ghcr.io`, or `--registry none`. To use a registry that is not saved yet, run `shipyard registry add` first
- An app that runs without credentials goes on without them, as long as its image stays in the same repository. A new app, or another repository, gets the ones of this machine
- `KUBECONFIG` now wins when Shipyard runs inside a cluster, for example on a runner in Kubernetes. It used the cluster around it
- A missing or invalid `paas.yaml` gives the exit code 2, and a cluster that does not answer gives 3. Everything gave 1, except `releases` and `db`, which gave 0 after an error

### New

- A GitHub Action: `uses: DeltaCorporate/shipyard@v0.1.2`
- `deploy --dry-run` shows what would change in the cluster, with the values of the secrets hidden
- `deploy --file` and `rollback --file` read another file than `paas.yaml`
- `deploy --yes` uses the registry account of this machine when the app has another one
- `registry add --password-stdin` keeps the token out of the list of processes

## v0.1.1

Deploy each app once to get the redirect to HTTPS, and deploys that lose no request. Its pods restart once for it, a few at a time.

This first deploy can still lose requests for about a second, as every deploy did until now: the pods that it stops come from the old version. For a busy app, choose a quiet moment.

### Fixed

- A deploy no longer loses requests while it replaces the pods. Kubernetes stopped the old pod while Traefik still sent it requests, for about a second. The old pod now goes on answering for 10 seconds, then has 30 seconds to stop as before. This needs Kubernetes 1.30 or later: on an older cluster, `deploy` shows a warning and works as before. A deploy that changes `app.port` still takes the domains of the app offline until the new pods are ready
- `logs`, `monitor` and `collect` leave out the pods that are stopping
- `http://` addresses redirect to `https://` on k3s. They answered "404 page not found". The deploy needs the right to manage `middlewares` of `traefik.io`: without it, it shows a warning and HTTP stays as it was
- Deploying again no longer removes the class of the ingress, which could make controllers such as nginx stop serving the domains
- `metrics` and `collect` show the memory in MB, and the CPU in percent of one core. They showed bytes and millicores under these names, in the JSON and CSV formats too
- `metrics`, `collect` and `monitor` add up all the pods of an app, and all their containers, as the dashboard does. `monitor` no longer stops at 100%
- Health checks request the `path` of `paas.yaml`. They always requested `/health`. Without a `path`, the app only has to answer without a server error
- Health checks work from any machine, and an app that does not answer no longer blocks the collection. They go through the Kubernetes API: a collector with limited rights needs `get` on `services/proxy`
- `collect` and `health` say that the health is unknown when no check could run
- The installer no longer says that it changed your shell config when it did not

- `rollback` restores the whole configuration of a version, not only its image: variables, resources, scaling, health checks, domains and registries. It also brings back the exact image, even if its tag moved, for the versions deployed from now on. Secrets stay those of `paas.yaml`
- `registry add` replaces the token of a registry that is already there. It refused it
- A new registry token reaches an app at its next deploy, even when nobody answers the question about registries. Before, the old one stayed. If this machine has another account for the registry, or an older token, the app keeps its own
- The installer on Linux finishes without a terminal, for example in a script. An email for Let's Encrypt is now optional
- The installer creates `/usr/local/bin` when a Mac does not have it

### New

- `rollback --previous` goes back to the last deployment that worked before the latest one, without questions. After a rollback that failed, it tries the same version again. In a script, `rollback` alone did nothing and claimed a success: it is now an error

### Security

- The namespace of an app only gets the registry secrets that the app uses. It got a copy of every registry secret of the `default` namespace. The next deploy of an app removes the old copies from its namespace, unless the namespace has anything else, or something there uses them. A copy made by v0.0.57 whose original changed since then stays: Shipyard cannot tell it from a secret of yours
- The installers check the CLI against the checksums of the release. A damaged download, or an error page, no longer replaces the version that you have
- The installer no longer lets every account of the server read `/etc/rancher/k3s/k3s.yaml`, which gives every right on the cluster. **If you installed k3s with an older installer, run `sudo chmod 600 /etc/rancher/k3s/k3s.yaml`.** If someone may have copied the file, their copy keeps working: `k3s certificate rotate` does not stop it, and neither does the default procedure of `rotate-ca`, which keeps trusting the old authority. Install k3s again on a clean server, or replace the authority with a new one that the old one did not sign
- The CLI and the API are built with Go 1.27 and current versions of their dependencies: the scanner of the Go project finds no known vulnerability in them any more. On a Mac, they need macOS 13 or later

## v0.1.0

This version fixes deploys that broke other apps, commands that claimed a success that did not happen, and secrets stored in plain text.

### Upgrade from v0.0.57

**Do not use `shipyard upgrade` this time:** in v0.0.57 it fails on Linux with "Text file busy". Run the installer instead. It does not touch your cluster:

```bash
curl -sSL https://github.com/DeltaCorporate/shipyard/releases/latest/download/install.sh | INSTALL_K3S=false bash
```

On Windows:

```powershell
$env:INSTALL_K3S="false"; Invoke-WebRequest -Uri "https://github.com/DeltaCorporate/shipyard/releases/latest/download/install.ps1" -OutFile "install.ps1"; .\install.ps1
```

Then:

1. **Renew your registry tokens and app secrets**, and save them again. v0.0.57 stored them on your disk in plain text, or encrypted with a key that is public. The first command that you run with this version cleans `~/.shipyard`: it removes the app secrets, and encrypts the registry tokens again with a key of your own. Your backups keep the old copies.
2. **Run `shipyard validate`** in the folder of each `paas.yaml`. An unknown key is now an error that names it, where it was silently ignored.
3. **Deploy each app once.** It moves its domains from the ingress shared between apps to its own ingress, and keeps its HTTPS certificate. Most apps restart once, one pod after the other: those with secrets, and those without both a liveness and a readiness `path`.

Upgrading from v0.0.57 is tested on a real k3s, with apps that stay online during the deploys.

### Breaking changes

- **License:** Shipyard is now under the MIT License with the Commons Clause. It stays free to use, modify and share, including inside a company, but nobody may sell it. See [LICENSE](https://github.com/DeltaCorporate/shipyard/blob/main/LICENSE). Earlier versions announced the MIT License.
- **`paas.yaml`:** unknown keys and invalid values stop the deploy before anything changes. Values of `env` are used exactly as written: remove any extra escaping. The `port` and delays of a health check count even without a `path`.
- **Health checks:** without a `path`, Kubernetes only checks that the port of the app opens. It used to request `/`, and stopped apps that answer with an error there.
- **CI/CD mode:** `deploy` keeps the image that your pipeline put online. Use `--image` to choose one.
- **`logs`:** `--tail` no longer follows the app, and needs a number of lines. Use `-f` to follow.
- **`events`:** `--type error` is now `--type warning`, the name that Kubernetes uses.
- **`alerts list`:** only shows active alerts. `alerts history` shows the others.
- **`metrics`:** no longer shows a request rate, which was always 0. The CSV and JSON formats lose that field, so the next CSV columns move.

### Fixed

- Deploying an app no longer changes the port of the other apps on the same domain
- Domains work on a standard k3s, without any option to add to Traefik
- `deploy` works from time zones east of UTC, such as Paris
- `deploy` waits for the new version to answer. When it fails, it shows why, and the previous version and its domains stay online
- `delete` really removes the app, whatever its namespace, and never the resources of another app
- `status`, `logs` and the monitoring find the apps in their own namespaces
- `alerts`, `events` and the dashboard show real data. They showed made-up apps
- `shipyard upgrade` works on Linux, and checks what it downloads
- The Next.js of the dashboard no longer lets anyone run code on the server, and its Docker image builds

### New

- `delete --forget` forgets an app on this machine, without touching the cluster
- The reason of a failed deployment is kept, and the dashboard shows it
- `shipyard validate` checks a `paas.yaml` without deploying
- `--format json` for `alerts` and `events`
- A redesigned dashboard: the pods of each app at a glance, usage over a week, health checks and alerts, in a light or dark theme and on a phone. Its new API only listens on your machine. To open it to the network, set `SHIPYARD_API_TOKEN` and use `-host`
- The installer no longer installs k3s over a cluster that `~/.kube/config` already knows, unless you set `INSTALL_K3S=true`

### Known limits

- The history of deploys and the domains stay on the machine that deploys
- The memory shown by the `metrics` command has the wrong unit. The dashboard is right
