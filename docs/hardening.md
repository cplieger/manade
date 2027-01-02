# Hardening

This page says what manade protects, what it cannot protect and what you do about it. It is for everybody who runs manade.

manade runs the code of your repositories on your own machines. Everybody who can push to a repository that manade serves can run code there.

## What to do first

1. Create your account right after the first start. Until then, somebody else in your home network could create it. From the internet and from the server itself, that needs a code.
2. Do not open a port of manade to the internet. GitHub never calls manade, so it needs none.
3. Give manade a key for GitHub that reaches only the repositories that it serves. [The rights that manade needs](github.md#the-rights-that-manade-needs) lists the rest.
4. Leave the firewall of each machine on. It is on at first, and jobs reach GitHub only.
5. Give a kind of job with [more rights](kinds-of-job.md#rights-that-make-a-job-more-dangerous) a machine of its own.
6. Put the [backups](backups.md#choose-another-folder) on another disk.

## What manade holds

Everything lies in `DATA_DIR`, which is the volume `manade-data` in the example start file.

| Where | What is in it | How it is protected |
| --- | --- | --- |
| `sqlite-live/manade.db` | Settings, finished jobs, your keys for GitHub and the key that signs the certificates of machines | The keys are sealed |
| `sqlite-live/accounts.db` | Your account, your sign-ins and the API keys | manade keeps no password and no API key, only a check value of each. The secret of the authenticator app is sealed |
| `keys/manade.key` | The key that opens everything sealed | Only the user of manade can read it |
| `tls` | The private keys of the web certificate | Only the user of manade can read it |
| `tls-public` | The certificate that your devices trust | It is public |
| `backups` | The [backups](backups.md) | They hold no secret |

Whoever has a copy of `sqlite-live` and of the key file has your keys for GitHub. So treat a copy of the whole volume like a password. To keep the two apart, put the key file on another disk with [`KEY_PATH`](configuration.md#variables-of-manade).

A backup has no password, no key and no log. It does have names: your mail address, your repositories and your finished jobs.

A machine keeps its own certificate in its volume at `/var/lib/docker`. It never gets your keys for GitHub. For each job it gets a registration that GitHub made for one runner.

## The ports, and who can reach them

| Port | What it is for | Who gets in |
| --- | --- | --- |
| 29260 | The API, over HTTPS | You with your sign-in, and programs with an API key |
| 29263 | Plain HTTP | Nobody. It only sends a caller on to HTTPS |
| 29261 | Metrics and health | Everybody who reaches the port. The example opens it for the same computer only |
| 29262 | Machines on other computers | Machines with a certificate of this manade, or with a join code. The example keeps it closed |

manade answers to an IP address, to `localhost` and to the [addresses that you give it](configuration.md#address). It refuses any other name with 403. It believes a reverse proxy only if you have [named it](configuration.md#put-a-reverse-proxy-in-front).

Its own certificate names `localhost` and those addresses. To use the API from another computer without an address, open a tunnel and keep calling `https://localhost:29260`:

```sh
ssh -L 29260:localhost:29260 you@192.0.2.10
```

If you always work this way, write `"127.0.0.1:29260:29260"` under `ports` in the start file. The API is then closed to your network.

Whoever can use Docker on the server is the owner of manade in practice. The command `manade admin` makes an API key without a password. A container that mounts the volume `manade-hosts` as root can take the place of a machine there.

## The sign-in

manade has one person, its owner. A sign-in needs the password, of at least 15 characters, and a code from your authenticator app. The recovery code replaces the app once. Once manade has an address, its API takes a passkey too. You can switch the second factor off with [`second_factor`](configuration.md#factors), but then the password alone opens manade.

A sign-in ends after 30 minutes without use, or after 7 days on a device that you marked as trusted. You can [change both times](configuration.md#stay). Some steps need a sign-in that is at most 10 minutes old, such as bringing a backup back or making a join code.

With a [mail server](configuration.md#mail), a link in a mail lets you choose a new password. manade still asks for your authenticator app. If you have switched the second factor off, your mailbox alone opens manade.

If you cannot sign in any more, `docker exec manade /manade admin temporary-password NAME` on the server prints a password that works once within a day. It removes your API keys, unless you add `--keep-keys`. With `--reset-second-factor` it also removes the authenticator app and the recovery code. [The setup page](setup-by-api.md#if-you-cannot-sign-in-any-more) shows each step.

[`auth.security_log`](api-reference.md#get-apiauthsecurity-log-authsecurity_log) lists what happened to your account. [`journal.list`](api-reference.md#get-apijournal-journallist) lists who changed what in manade.

## API keys and their rights

Give each program its own key, with only the rights that it needs. [`auth.apikeys.create`](api-reference.md#post-apiauthapikeys-authapikeyscreate) can also set a day on which the key ends. A key that you make on the server has no end.

| Right | What the key can do |
| --- | --- |
| `view` | See everything in manade, but never a stored password or key |
| `jobs` | Stop a job, and pause a machine |
| `logs` | Read the logs that GitHub's runner wrote for a failed job |
| `settings` | Change settings, kinds of job and the served repositories, start a backup, and choose the hour and the folder of the nightly one |
| `runners` | Change and remove machines, and set what their jobs can reach |
| `add_runners` | Add a machine and make its join code |
| `connections` | Change the keys for GitHub |
| `commands` | Give a kind of job the rights of its machine |
| `history` | Delete finished jobs, and set how long they stay |
| `api_keys` | Make more API keys with at most the same rights. A key from the server cannot have it |

Three rights are as good as your secrets:

- `add_runners`: your jobs run on the new machine with their secrets, so its owner can read them.
- `commands`: whoever has it can take over a machine.
- `settings`: it can serve more repositories and start their jobs on your machines.

No API key can bring a backup back, delete one or let fewer of them stay.

## What a job gets

At first, a job gets:

- a new container that nobody used before, and that manade removes after the job
- a user without root rights, and no Linux capability
- limits for processors, memory and processes, and an end after 2 hours
- a network with GitHub and nothing else

It gets no access to the Docker of the machine, to other jobs, to manade or to your home network. [What its jobs can reach](machines.md#what-its-jobs-can-reach) lists what stays closed even with the internet on. manade tests this from inside a container and stops giving jobs to a machine that fails.

A job always has what its workflow gives it, such as the secrets of the repository. manade has no part in that.

## What stays a risk

| Risk | Why it is there | What to do |
| --- | --- | --- |
| A machine runs with `privileged: true` | It needs a Docker of its own. Whoever breaks out of a job and into the machine can take over the computer | Put machines on a computer without other important things, or in a virtual machine |
| All jobs share the kernel of the computer | A container is no virtual machine. A fault in the kernel can let a job out | Install the updates of your system, and restart for a new kernel |
| Whoever can push can run code | A workflow is a part of the repository | Serve only repositories whose members you trust. Use `github-account:` with care, since it takes new repositories too |
| A job sends out what it sees | It has to reach GitHub, so it can write there, and into the storage behind GitHub's own downloads, where anybody can have a place. With `egress.internet` it reaches every public address | Give a repository only the secrets that its jobs need |
| A kind of job with full rights | With `privileged` or `docker_socket`, a job can take over the machine and reach your whole network | [A machine of its own](kinds-of-job.md#build-containers-in-a-job), for repositories that you trust fully |
| A shared folder or volume | With `mounts`, one job can leave a changed file for the next | Use `read_only`, or give each group of repositories its own kind and folder |
| The key for GitHub | On your own account it can change and delete the repositories that it reaches | Let it reach no other repository. manade seals it, and no machine gets it |
| An image of somebody else | It runs before your steps and sees what the job sees | Use images that you trust. Name one by its digest to keep it from changing |

manade never runs the jobs of a public repository, because everybody on GitHub could then propose code for your machines.

## If a secret got out

| What got out | What to do |
| --- | --- |
| An API key | Delete it with [`auth.apikeys.delete`](api-reference.md#delete-apiauthapikeysid-authapikeysdelete), or give it a new secret with [`auth.apikeys.rotate`](api-reference.md#post-apiauthapikeysidrotate-authapikeysrotate). Both need you, [signed in](setup-by-api.md#sign-in-again) |
| The key for GitHub | Make a new one at GitHub and connect it under the same name. Then delete the old one at GitHub |
| A machine | Remove it with [`hosts.delete`](api-reference.md#delete-apihostsname-hostsdelete). Its certificate then no longer works. Replace the secrets of every repository whose jobs ran there |
| The whole volume of manade | Do all of the above. Then set a new password, and set up the authenticator app again |

## Check where an image comes from

GitHub keeps a signed record of the workflow that built each image. The command line tool of GitHub checks it:

```sh
gh attestation verify oci://ghcr.io/escarcelle/manade:dev --owner escarcelle \
  --signer-workflow escarcelle/ci/.github/workflows/publish.yaml
```

The images of the machines and of the jobs are checked the same way, such as `ghcr.io/escarcelle/manade-host:dev`. manade does not check this by itself. To decide about each new version yourself, name an image by its digest, such as `manade@sha256:...`.
