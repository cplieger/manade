# Machines

This page shows how to add a machine that runs your jobs, how much room it gives them, and what its jobs can reach. It is for whoever sets up manade.

A machine is a container that you start beside manade or on another computer. It has a Docker of its own inside and starts one new container for each job. This page says "machine". The app calls it a runner, and the calls and codes say `host`. A kind of job is what a workflow names in `runs-on`, which they call `profile`.

## What a machine needs

- `privileged: true` in its start file, for the Docker inside. A machine gets no access to the Docker of your computer, and neither do its jobs.
- A memory limit, `mem_limit`. Without one the machine takes no job.
- A volume at `/var/lib/docker` for images, jobs and the settings of the machine. Its disk has to support the storage driver overlay2 or btrfs, so a network share does not work.
- A Linux kernel with nftables, its `reject` rule and CPU limits (CFS bandwidth control). If one is missing, the machine stops, and its log names what the kernel lacks.
- cgroup v1 or v2. On cgroup v2 the container needs a cgroup namespace of its own. If the log asks for it, add `cgroup: private`.

## A machine beside manade

The example start file already has one. It is the service `manade-host`:

```yaml
  manade-host:
    image: ghcr.io/cplieger/manade-runner:host-dev
    container_name: manade-host
    restart: unless-stopped
    privileged: true  # for the Docker inside
    mem_limit: 9g
    depends_on:
      - manade
    stop_grace_period: 3h5m
    volumes:
      - "manade-hosts:/run/manade-hosts:ro"
      - "manade-docker:/var/lib/docker"
```

The volume `manade-hosts` holds the socket over which the two talk. The machine needs no code and no open port. It connects under the name `default`, which manade knows from the start.

For a second machine on the same computer, add it with [`hosts.create`](api-reference.md#post-apihosts-hostscreate). Then add a second service to the start file: a copy of `manade-host` with another service name and `container_name`, the name of the machine in `HOST_NAME`, and a volume of its own at `/var/lib/docker`.

## A machine on another computer

The machine connects to manade, so only manade needs an open port.

1. In the start file of manade, add the port `"29262:29262"`, then run `docker compose up -d`.
2. Set `host_address` with [`settings.installation.save`](api-reference.md#put-apisettingsinstallation-settingsinstallationsave). It is the address of manade as the other computer sees it, by number or by name, with the port. Examples are `192.0.2.10:29262` and `manade.example:29262`.
3. Add the machine with `hosts.create`.
4. Make a join code with [`hosts.join`](api-reference.md#post-apihostsnamejoin-hostsjoin). You see it once. It works once and for 10 minutes.
5. On the other computer, use the service from above without `depends_on` and without the volume `manade-hosts`. Add the code:

```yaml
    environment:
      JOIN_CODE: "manade-join-1..."
```

6. Start it. The log says `host.join.finished`.

The first kind of job runs on every machine, so the new one takes jobs at once.

The code also holds the name of the machine, so leave out `HOST_NAME`. After the join, the machine keeps a certificate in its volume at `/var/lib/docker` and renews it by itself. You can take the code out of the file. If you delete the volume, the machine needs a new code.

If the log says `host.join.failed`, read `problem`, then make a new code. If it says `host.join.no_answer`, the machine did not reach the address. Check the address, the port and your firewall.

To move manade to another address, change `host_address` while the machines are connected. Each machine saves the new address and tries it first. If it gets no answer there, it tries the last one that worked.

## How much room its jobs get

Without a setting, the jobs get all processors and all memory that the container of the machine has, and never more than the computer has, less a part for the machine itself. That part is 352 MB, and 16 MB more for each job that fits. The first kind of job takes 2 processors and 4 GB. So a machine with `mem_limit: 9g` and 4 processors runs two such jobs at once, and `mem_limit: 5g` is enough for one.

To give the jobs less, set `room` with [`hosts.save`](api-reference.md#put-apihostsname-hostssave): processors, memory, disk and the number of jobs. If the room is more than the machine has, it takes no job, and `status.get` says `host_room_too_large`.

`hosts.get` shows the room as `capacity`, and what running jobs have of it as `reserved`.

### Limits on the disk

A job without a disk limit can fill the disk of the machine. The machine then starts no job until a running one has ended or space is free again.

`disk_bytes` limits what one job writes. It works only with the storage driver overlay2 on an XFS disk that is mounted with `pquota`. On any other disk, a kind of job with this limit does not run. To protect the rest of your computer, put the volume on a disk or partition of its own.

The machine deletes the images that it pulled and that no kind of job uses any more.

## What its jobs can reach

The machine puts a firewall around its jobs. It checks the rules every 5 seconds and puts them back if something changed them. At first, jobs reach GitHub and nothing else.

You change this with `hosts.save`, under `network`:

| Setting | What it does |
| --- | --- |
| `egress.internet` | Jobs reach public addresses too |
| `egress.allow` | Jobs reach one private address or range, on the ports that you name |
| `egress.ipv6` | Jobs have IPv6 |
| `egress.open` | The machine has no firewall. Its jobs reach your whole network |
| `dns` | The DNS servers for lookups, `1.1.1.1` and `8.8.8.8` at first |
| `subnet` | The addresses of the jobs, if the ones that the machine picks do not fit |

With the firewall, jobs never reach:

- each other
- the machine itself and the public address of your router
- the address at which their machine connects to manade over the network
- private addresses, except those in `egress.allow`

The start file of a machine sets the outer limit, so nobody can open more over the API. `ALLOW_PRIVATE` lists the private addresses that `egress.allow` may name. `egress.ipv6` needs `ALLOW_IPV6=true`, and `egress.open` needs `ALLOW_OPEN=true`. `ALLOW_INTERNET=false` forbids the internet, and `BLOCK` lists addresses that stay closed.

manade tests the firewall from inside a container when a machine connects, after each change and every 10 minutes. If the test fails, the machine takes no job, and `status.get` says `host_test_failed`.

A machine with internet asks `https://cloudflare.com/cdn-cgi/trace` every 10 minutes for its public address, to close that address to jobs. `ADDRESS_ECHO` names another service. If you set it to `none`, list your public addresses in `BLOCK`.

manade refuses `egress.allow` and `egress.open` on a machine while a kind of job that serves every repository runs there. The first kind of job does. So name its repositories in `access` first.

A kind of job with `privileged`, with `docker_socket` or with certain Linux capabilities could remove the firewall. manade runs it only on a machine with `egress.open`. This includes the image `docker`, which needs `privileged`.

If a job fails on a machine without internet, [`runs.blocked`](api-reference.md#get-apirunsidblocked-runsblocked) lists the names that the machine refused.

## Use your own image

A kind of job names its image. One word is an image of manade: `base`, `build`, `browser` or `docker`. For your own image, write its full name, such as `ghcr.io/owner/my-runner:latest`.

- Any image with GitHub's runner works. It starts `/home/runner/run.sh`, unless the kind of job has a `command`.
- Its user is not root, unless the kind of job has `allow_root`.
- The runner writes its own logs to `/home/runner/_diag`. If your image has them elsewhere, name the folder in the label `manade.agent-diagnostics`.

An image that you built on your computer is not on the machine, because the machine has a Docker of its own. Push it to a registry first. For a private registry, give the machine a Docker login file in `REGISTRY_AUTH_FILE`.

If you have no registry, load the image into the machine by hand. This needs a machine with `internet` on. Name the image `localhost/my-runner:1` in the kind of job:

```sh
docker save localhost/my-runner:1 | docker exec -i manade-host docker load
```

Load it again after each change. New jobs use it within an hour. manade cannot look for newer versions of such an image, so you get the alert `ManadeImageStale`.

A machine without internet pulls from GitHub's registry `ghcr.io`, and from registries whose address is in `egress.allow`. It cannot pull from Docker Hub.

Each machine looks for newer images every hour, unless you change `image_refresh_ms`. An image that you name by its digest never changes.

## Pause, stop and update a machine

[`hosts.pause`](api-reference.md#post-apihostsnamepause-hostspause) keeps new jobs away, and running jobs go on. [`hosts.resume`](api-reference.md#post-apihostsnameresume-hostsresume) ends the pause.

When you stop or update a machine, it takes no new job and waits up to 3 hours for the running ones. This needs `stop_grace_period: 3h5m`, or Docker ends the jobs after 10 seconds. A second stop signal ends the jobs at once. A restart of the computer does not wait.

You can stop or update manade while jobs run. They go on, and the machine connects again by itself.

Some settings wait until the running jobs have ended: a change of `internet`, `ipv6`, `open`, `dns` or `subnet`, and a wider `allow`. The machine takes no new job meanwhile, and some of these changes restart it. `status.get` then says `host_waits_for_jobs`.

If manade and a machine no longer fit together after an update, the machine does not connect. The line `link.host.version_refused` in manade's log says under `update` which side to update.

## Look into a machine

A machine beside manade or on another computer has a Docker of its own inside its container. Your usual `docker ps` shows the machine alone. To see its jobs, ask the Docker inside:

```sh
docker exec manade-host docker ps
```

`docker exec manade-host docker logs NAME` shows what GitHub's runner writes about one of them.

## Why a machine does not start a job

The code `profile_not_ready` gives the first of these reasons.

| Reason | What it means | What to do |
| --- | --- | --- |
| `no_host` | The kind of job names no machine | Name one, or `*` for all |
| `no_host_ready` | None of its machines takes jobs now | Look at the state of each in [`hosts.list`](api-reference.md#get-apihosts-hostslist) |
| `too_large` | One job needs more than any of its machines has | Make the job smaller or the room larger |
| `other_architecture` | It needs another processor, such as `arm64` | Add such a machine, or change `architecture` |
| `pulling`, `image_missing` | The machine has no usable image yet | Wait. If it stays, `profiles.get` says what failed |
| `refused` | The machine may not reach the registry of the image | Use an image on `ghcr.io`, or open the registry |
| `data_full` | The disk of the machine is full | Free some space |
| `own_address_unknown` | The machine does not know its public address yet | Let it reach the service in `ADDRESS_ECHO` |
| `egress_change_pending`, `restart_pending` | A change of its settings waits for running jobs | Wait, or use `hosts.apply_now` |
| `egress_change_failed` | A change of its settings failed, and it tries again | Read the log of the machine |
| `disk_limit_unsupported`, `swap_limit_unsupported` | The machine cannot limit the disk or the swap of a job | Set that limit to 0, or use another machine |
| `stopping` | The machine was told to stop | Start it again |

## What happened to a machine

Jobs waited all night, and in the morning every machine is ready. [`hosts.events`](api-reference.md#get-apihostsnameevents-hostsevents) lists what happened to one, newest first:

```sh
manade "$API/hosts/default/events" | jq -r '.items[] | [.at, .kind, .is, .detail] | @tsv'
```

| `kind` | What happened |
| --- | --- |
| `state` | From then on the machine took jobs (`ready` in `is`), or it did not, and `is` and `detail` say why. Without `is`, manade itself was stopped |
| `restarted` | Its container started again |
| `tested` | A test of its network had another result than the one before |
| `network_changed`, `network_restored` | It loaded other network rules, or the same ones once more |
| `image_changed` | It has another image for a kind of job |

[`hosts.tests`](api-reference.md#get-apihostsnametests-hoststests) lists its network tests and says why one did not pass. [`hosts.tests.get`](api-reference.md#get-apihostsnametestsid-hoststestsget) has the checks of one: what a job tried to reach, and what came of it.

manade keeps both lists for 30 days. If you take the machine away, they go with it.
