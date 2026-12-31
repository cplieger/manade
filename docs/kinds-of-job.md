# Kinds of job

This page shows how to set the size of a job, who may use it, where it runs and which rights it has. It is for whoever sets up manade.

A kind of job says what a job runs in and how much of a machine it gets. A workflow names it in `runs-on`. The calls and codes say `profile` for it.

Each job gets a new container of its kind, and manade removes the container after the job.

## The kind that is there at first

It is called `default`. A workflow uses it like this:

```yaml
jobs:
  build:
    runs-on: default
```

It runs on every machine and for every repository that manade serves. A job of it gets 2 processors, 4 GB of memory and no rights beyond the usual.

## Add a kind for larger jobs

This command copies `default` under the name `large`, with 4 processors and 8 GB. The function `manade` comes from [Create an API key](setup-by-api.md#create-an-api-key):

```sh
manade "$API/profiles/default" \
  | jq '{name: "large", value: (.value | .container.milli_cpus = 4000 | .container.memory_bytes = 8589934592)}' \
  | manade "$API/profiles" -d @- | jq .
```

Write `runs-on: large` in the workflow. Repositories that manade serves can use the new kind at once, because `access` was copied too.

A name has 1 to 32 small letters, digits, dots, dashes or underscores. It starts with a letter or a digit.

If the machine has less room than one job needs, the job waits, and `status.get` says `profile_not_ready` with the reason `too_large`. [How much room its jobs get](machines.md#how-much-room-its-jobs-get) shows how large a machine has to be.

To change a kind of job, save it whole with [`profiles.save`](api-reference.md#put-apiprofilesname-profilessave). Jobs that run keep what they started with. To remove one, use [`profiles.delete`](api-reference.md#delete-apiprofilesname-profilesdelete). manade refuses that while a repository uses it.

## Size and time

| Key | At first | What it does |
| --- | --- | --- |
| `milli_cpus` | `2000` | Processors in thousandths, so `2000` is two |
| `memory_bytes` | 4 GB | Memory. A job that needs more is ended |
| `swap_bytes` | `0` | Swap beside the memory. `0` is none |
| `pids` | `4096` | How many processes and threads a job can have |
| `disk_bytes` | `0` | How much a job can write. `0` is no limit. It needs [a certain disk](machines.md#limits-on-the-disk) |
| `shm_bytes` | `0` | The size of `/dev/shm`. `0` is Docker's default. Raise it for a program that says it is full |
| `max_lifetime_ms` | 2 hours | How long a container can run. manade then ends the job. 5 days at most |
| `idle_timeout_ms` | 10 minutes | How long a container waits for its job before manade removes it |
| `tmpfs` | none | Folders in memory, each with a `path` and `size_bytes`. They count as memory of the job |

All of these are under `container`. Sizes are in bytes and times in milliseconds.

`max_runners` stands beside `container`. It limits how many jobs of the kind run at once on all machines together. `0` is no limit.

## Who may use it

`access` lists whose jobs the kind takes:

| Entry | Who that is |
| --- | --- |
| `github:<number>` | One repository. [`repositories.list`](api-reference.md#get-apirepositories-repositorieslist) shows its number as `id` |
| `github-account:<number>` | Every repository of a person or an organization, new ones too. [`accounts.list`](api-reference.md#get-apiaccounts-accountslist) shows the number |
| `*` | Every repository that manade serves. It stands alone |

manade still has to serve the repository. See [Choose the repositories](github.md#choose-the-repositories).

This limits `default` to one repository:

```sh
TAG=$(manade "$API/profiles/default" | jq -r .tag)
manade "$API/profiles/default" | jq '{value: (.value | .access = ["github:123456789"])}' \
  | manade -X PUT "$API/profiles/default" -H "If-Match: \"$TAG\"" -d @- | jq .
```

manade refuses this save if another repository has the kind as its usual one. Give that repository another kind first.

manade refuses `*` with the code `access_all_elevated` in two cases:

- The kind has [a right beyond the usual](#rights-that-make-a-job-more-dangerous).
- One of its machines has `egress.open` or an entry in `egress.allow`, so its jobs reach your network.

## On which machines, and in which order

`hosts` lists the machines that may run the kind. `*` stands for all machines, those that you add later too.

A job starts on the first machine in the list that has room. With `*`, the order is that of the names. If a job needs a certain processor, set `architecture` to `amd64` or `arm64`. Without it, the job can land on either.

If several jobs wait, the oldest goes first. A smaller one can pass it while the oldest finds no room. After 2 minutes, manade keeps room free for the oldest. `head_reserve_ms` in the [settings](configuration.md#pool) changes that time.

If you give a machine a fixed [room](machines.md#how-much-room-its-jobs-get) and name it in `hosts`, manade refuses a job that is larger, with the code `over_room`.

## The images

`image` says what a job runs in. One word is an image of manade:

| Image | What is in it |
| --- | --- |
| `base` | GitHub's own runner image, with Git LFS, GnuPG, an SSH client, `envsubst`, `zip`, `xz` and `zstd` |
| `build` | `base`, with a C and C++ compiler, `make`, `pkg-config` and the files to build against OpenSSL and zlib |
| `browser` | `build`, with the libraries that Playwright needs for its browsers, but not the browsers. `MANADE_PLAYWRIGHT_VERSION` names the version that fits |
| `docker` | `build`, with a Docker of its own that starts before the job. It needs full rights, see below |

No image has Go, Node.js or another language ready for your steps. Use an action such as `actions/setup-node`. If an action or a step downloads from somewhere else than GitHub, the machine needs `egress.internet`. The jobs run as a user without root rights, and `sudo` does not work without a right for it.

For an image of your own, write its full name, as [Use your own image](machines.md#use-your-own-image) shows. If its runner does not start with `/home/runner/run.sh`, put the start command into `command`. `user` runs the job as another user, by number, such as `1000:1000`.

### How images stay new

Each machine asks the registry every hour whether an image has changed, and pulls the new one. New jobs then use it. If the check fails, the machine goes on with the image that it has. [`profiles.pull`](api-reference.md#post-apiprofilesnamepull-profilespull) asks at once.

GitHub sends no jobs to a runner that is too old, and a runner in manade does not update itself. An image of manade gets the new runner with an update of the image. If you use your own image, build it again when GitHub releases a new runner. manade warns with the code [`runner_outdated`](monitoring.md#kinds-of-job) 49 days before the end.

## Rights that make a job more dangerous

At first, a job has no Linux capability, cannot become root and has no folder of the machine. Each of these fields under `container` gives it more:

| Key | What a job can do then | What manade asks for |
| --- | --- | --- |
| `allow_root` | Run as root inside its container, if the image does so | Named repositories |
| `allow_privilege_escalation` | Get more rights with `sudo` | Named repositories. Also the capabilities `SETUID` and `SETGID`, or `privileged` |
| `capabilities` | Use single rights of root, such as `NET_ADMIN` | Named repositories. For most capabilities, a machine with `egress.open` too |
| `mounts` | Use a folder of the machine or a Docker volume, and leave files there for the next job | Named repositories. The folder has to be mounted into the container of the machine first |
| `docker_socket` | Control the Docker of the machine, and so take over the machine | Named repositories, and a machine with `egress.open` |
| `privileged` | Do everything that root of the machine can do | The same |

"Named repositories" means that `access` cannot be `*`.

Keep every secret file of a machine, such as a Docker login file, outside each folder that you mount into jobs. manade refuses a folder that holds such a file, but it cannot see that two paths lead to the same file. That happens with hard links, with mergerfs and on Unraid, where `/mnt/user` and `/mnt/cache` show the same files.

manade refuses a save that breaks one of these rules, and names the field:

- `needs_open_host`: a job with this right could remove the firewall, so its machines need `egress.open`.
- `protected_path`: a job never gets the machine's own folders, such as `/var/lib/docker`.
- `writable_above`: one kind could write to a folder that holds a folder of another kind.
- `image_needs`: the image `docker` needs `privileged` and `allow_privilege_escalation`.

These capabilities do not need an open machine: `AUDIT_WRITE`, `CHOWN`, `DAC_OVERRIDE`, `FOWNER`, `FSETID`, `KILL`, `MKNOD`, `NET_ADMIN`, `NET_BIND_SERVICE`, `NET_RAW`, `SETFCAP`, `SETGID`, `SETPCAP`, `SETUID` and `SYS_CHROOT`. All of them but `NET_ADMIN` are what Docker gives a container by itself. Write `docker-default` for these 14.

An API key needs the right `commands` to give a kind of job `privileged`, `docker_socket`, a folder of the machine or any other capability.

## Build containers in a job

A job that runs `docker build` needs the image `docker`, so it needs full rights. Such a job can take over its machine and reach your whole network. Give it a machine of its own, and only repositories that you trust.

1. Add a second [machine](machines.md#a-machine-beside-manade), `containers`. Put `ALLOW_OPEN: "true"` and `HOST_NAME: "containers"` under `environment` in its start file.
2. Keep every other kind of job off it. For `default`, that is:

   ```sh
   TAG=$(manade "$API/profiles/default" | jq -r .tag)
   manade "$API/profiles/default" | jq '{value: (.value | .hosts = ["default"])}' \
     | manade -X PUT "$API/profiles/default" -H "If-Match: \"$TAG\"" -d @- | jq .
   ```

3. Switch the firewall of the new machine off:

   ```sh
   TAG=$(manade "$API/hosts/containers" | jq -r .tag)
   manade "$API/hosts/containers" | jq '{value: (.value | .network.egress.open = true | .network.egress.internet = true)}' \
     | manade -X PUT "$API/hosts/containers" -H "If-Match: \"$TAG\"" -d @- | jq .
   ```

4. Add the kind of job with the number of your repository. The API key needs the right `commands` for this step:

   ```sh
   manade "$API/profiles/default" \
     | jq '{name: "docker", value: (.value | .access = ["github:123456789"] | .hosts = ["containers"]
         | .container.image = "docker" | .container.privileged = true | .container.allow_privilege_escalation = true)}' \
     | manade "$API/profiles" -d @- | jq .
   ```

Then write `runs-on: docker` in the workflow. See also [What stays a risk](hardening.md#what-stays-a-risk).
