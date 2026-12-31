# manade

[![Image Size](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/cplieger/manade/badges/size.json)](https://github.com/cplieger/manade/pkgs/container/manade) [![Platforms](https://img.shields.io/badge/platforms-amd64%20%7C%20arm64-blue)](https://github.com/cplieger/manade/pkgs/container/manade) [![base: Distroless](https://img.shields.io/badge/base-Distroless_nonroot-4285F4?logo=google)](https://github.com/cplieger/manade/blob/main/Dockerfile) [![Mutation](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/cplieger/manade/badges/mutation.json)](https://github.com/cplieger/manade/issues?q=label%3Agremlins-tracker) [![SBOM](https://img.shields.io/badge/SBOM-SPDX-1D4ED8)](https://github.com/cplieger/manade/releases)

<!-- hub-overview BEGIN -->
manade runs the GitHub Actions jobs of your private repositories on your own computers. Each job gets a new container that is removed when the job ends. It does not run jobs from public repositories.

## What it does

manade gives your private repositories runners that cost no Actions minutes and appear only while jobs wait.

- Serves your own account and your organizations from one queue, the oldest job first.
- Runs jobs on one computer or on several, and says for every waiting job why it waits.
- Keeps jobs away from your home network with a firewall that it checks by itself.
- Lets each job pick its size, its image and its rights by one name in `runs-on`.
- Keeps a history of the jobs, with what each one used and why it failed.

## Who it is for

manade is built for a person with private repositories and a Linux computer to spare. It asks GitHub for jobs, so you need no public address and no webhook.

You need a Linux host with Docker, a kernel with nftables, at least 6 GB of memory for one job at a time, and a GitHub App or a token that you create for manade.

Consider [Actions Runner Controller](https://github.com/actions/actions-runner-controller) if you run Kubernetes and want runners as pods that it scales.

manade is free software under the GPL-3.0-or-later license.
<!-- hub-overview END -->

## Quick start

manade has no stable version yet. Its current development build is on GitHub Container Registry under the `dev` tag, for `amd64` and `arm64`. The example below is the [`compose.yaml`](compose.yaml) in this repository.

```yaml
services:
  manade:
    image: ghcr.io/cplieger/manade:dev
    container_name: manade
    command: ["control-plane"]
    restart: unless-stopped
    # A stop gives idle runners back to GitHub and waits for the last saves.
    stop_grace_period: 60s
    environment:
      ALLOWED_HOSTS: "manade"  # the name a program that reads the metrics uses
    ports:
      - "29260:29260"  # HTTPS
      - "29263:29263"  # plain HTTP, which only sends a caller on to HTTPS
      - "127.0.0.1:29261:29261"  # metrics and health, without a sign-in
    volumes:
      - "manade-data:/data"
      # A folder on another disk or on a network drive. Below it you choose one for the
      # nightly backups, which lie on the disk of the data until then.
      # - "/path/to/backups:/backups"
      - "manade-hosts:/run/manade-hosts"
    healthcheck:
      test: ["CMD", "/manade", "control-plane", "health"]
      interval: 30s
      timeout: 10s
      start_period: 2m

  # The machine that runs the jobs, with a Docker of its own inside. manade has no access to
  # the Docker of this computer, and neither has a job.
  manade-host:
    image: ghcr.io/cplieger/manade-runner:host-dev
    container_name: manade-host
    restart: unless-stopped
    privileged: true  # for the Docker inside
    # What all jobs may have together, and about 0.5 GB for the machine itself. A job of the
    # kind that is there at first takes 4 GB, so 9g lets two run at once, and 5g one.
    # The computer has to have that much itself. Without a limit the machine takes no job.
    mem_limit: 9g
    depends_on:
      - manade  # so that a stop ends this one first, and its last jobs are still written down
    # A stop waits for the running jobs, up to three hours. A restart of the computer does not.
    stop_grace_period: 3h5m
    volumes:
      - "manade-hosts:/run/manade-hosts:ro"
      - "manade-docker:/var/lib/docker"

volumes:
  manade-data:
  manade-hosts:
  manade-docker:
```

1. Save the example as `compose.yaml` and run `docker compose up -d`.
2. Create your account at once, since until then somebody else in your home network could create it. Then connect GitHub and choose a repository. [Set up manade without a web page](docs/setup-by-api.md) shows each step. manade has no web page yet, so you do this in a terminal.
3. Set `runs-on: default` on a job in that repository, and push.

Run `docker logs manade`. You should see `controlplane.service.started`. `docker logs manade-host` shows the log of the machine that runs the jobs.

## Configuration reference

You change the settings while manade runs, over its [API](docs/api-reference.md). The start file has only what manade needs before that.

| Variable | Description | Default |
| --- | --- | --- |
| `ALLOWED_HOSTS` | Names by which a program may call the port for metrics and health, with a comma between. An IP address and `localhost` always work | _(unset)_ |
| `HTTPS_PROXY` | The proxy on the way to GitHub. See [Use a proxy](docs/github.md#use-a-proxy) | _(unset)_ |

| Mount | Description |
| --- | --- |
| `/data` | The settings, the account, the history and the keys of manade |
| `/backups` | A folder on another disk for the nightly backups, if you want one |
| `/run/manade-hosts` | Where a machine on the same computer finds manade |
| `/var/lib/docker` | In the machine: the images, the running jobs and its own certificate |

| Port | Description |
| --- | --- |
| `29260` | The API over HTTPS |
| `29263` | Plain HTTP, which only sends a caller on to HTTPS |
| `29261` | Metrics and health, without a login |
| `29262` | Machines on other computers |

Every other variable and every setting is in [Settings](docs/configuration.md).

## Security

manade itself runs without root and without access to your Docker. The machine runs privileged, because it has a Docker of its own inside. A job runs in a container as a user without root, reaches GitHub and nothing in your home, and gets more only where you allow it.

Whoever can push to a served repository runs code on the machine. So serve only repositories of people you trust, and keep port `29261` on your own network. [Hardening](docs/hardening.md) says what manade holds, what each right allows and which risks stay.

## Troubleshooting

[`status.get`](docs/api-reference.md#get-apistatus-statusget) lists what is wrong now, each with a code. [What each code means](docs/monitoring.md#what-each-code-means) says what to do about it.

- A job stays queued. Its `runs-on` must be exactly the name of one kind of job. [`jobs.list`](docs/api-reference.md#get-apijobs-jobslist) says why each job waits.
- The machine takes no job and the code is `host_without_memory_limit`. Its start file needs `mem_limit`.
- You cannot sign in any more. `docker exec manade /manade admin temporary-password NAME --keep-keys` prints a password for one sign-in. Without `--keep-keys` it also deletes your API keys.

## Monitoring

manade serves Prometheus metrics on port `29261` and writes its log as JSON. Alert rules ship in [`alerts/`](alerts/). [Monitoring and alerts](docs/monitoring.md) lists the codes, the rules and the series, and says how to notice that manade has stopped.

## Documentation

- [Set up manade without a web page](docs/setup-by-api.md) goes from the first start to the first job.
- [Connecting to GitHub](docs/github.md) creates the key and names its rights.
- [Machines](docs/machines.md) adds a computer, and says what jobs can reach.
- [Kinds of job](docs/kinds-of-job.md) sets the size, the image and the rights of a job.
- [Settings](docs/configuration.md) lists every setting and variable.
- [How manade works](docs/how-it-works.md) explains the queue, restarts and updates.
- [Hardening](docs/hardening.md) covers what manade holds and which risks stay.
- [Backups](docs/backups.md) covers the nightly backups and how to bring one back.
- [Monitoring and alerts](docs/monitoring.md) lists what can be wrong and what to do.
- [API reference](docs/api-reference.md) lists every call.

## Credits

manade registers runners through [actions/scaleset](https://github.com/actions/scaleset), GitHub's scale set client, and its runner images build on GitHub's [runner image](https://github.com/actions/runner). The machine runs [Docker Engine](https://github.com/moby/moby). Pooling Docker runners across a personal account's repositories follows [gharp](https://github.com/muhac/actions-runner-pool).

## Contributing

Issues and pull requests are welcome. The [shared contributing rules](https://github.com/cplieger/.github/blob/main/CONTRIBUTING.md) apply.

## Disclaimer

This project is built with care and follows security best practices, but it is intended for personal / self-hosted use. No guarantees of fitness for production environments. Use at your own risk.

This project was built with AI assistance. The human maintainer defines architecture, supervises implementation, and makes all final decisions.

## License

GPL-3.0-or-later. See [LICENSE](LICENSE). The image carries the license text of every bundled component under `/usr/share/licenses/`. Third-party attributions are in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
