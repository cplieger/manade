# Backups

This page shows what manade backs up, where the backups lie, how to bring one back and how to move manade to another computer. It is for everybody who runs manade.

manade makes a backup every night, without any setup. The backups lie on the same disk as the data at first, so [choose another folder](#choose-another-folder) soon.

## When, and how many

| Backup | When | How many stay |
| --- | --- | --- |
| Nightly | At 2 o'clock by the clock of the container, unless you set a [time zone](configuration.md#general). If manade was off then, at its next start | 7 |
| By hand | When you ask for one with [`backups.make`](api-reference.md#post-apibackupsmake-backupsmake) | 7 |
| By an API key | When a program asks with the same call, at most once in 5 minutes | 3 |

You change these numbers in the [settings](configuration.md#backups). If nothing changed since the night before, the new backup takes the place of the old one. So 7 nightly backups can reach back further than 7 days.

While nobody can sign in, manade removes no backup, whatever the numbers say. That is so when the accounts or the key file are missing, and before somebody has finished the setup. It goes on for 24 hours after that, so you have time to take an older one back.

A backup is two files from the same time:

```text
manade-20260131T020000Z.db
manade-accounts-20260131T020000Z.db
```

The first has the settings and the finished jobs, the second the people. The time in the name is UTC.

[`backups.runs`](api-reference.md#get-apibackupsruns-backupsruns) lists the backups. If one fails or is late, manade says so with a [code](monitoring.md#data-and-backups).

## Choose another folder

At first the backups are in `DATA_DIR/backups`, in the volume of the data. If that disk breaks, both are gone. Use a folder on another disk or on a network drive:

1. Make a folder on that disk, and give it to the user of manade:

   ```sh
   sudo mkdir -p /path/to/backups/manade
   sudo chown 65532:65532 /path/to/backups/manade
   sudo chmod 700 /path/to/backups/manade
   ```

2. Mount the folder above it in the start file of manade, under `volumes`. The example has the line as a comment:

   ```yaml
         - "/path/to/backups:/backups"
   ```

3. Run `docker compose up -d`.
4. Choose the folder by its name, with an [API key](setup-by-api.md#create-an-api-key) that has the right `settings`:

   ```sh
   manade "$API/backups/move" -d '{"folder": "manade"}'
   manade "$API/backups/folders" | jq .
   ```

The second command shows the folder under `chosen`. You can choose `/backups` itself with the name `.`, or a folder directly in it.

The backups from before stay where they are, and the list no longer shows them. manade puts a small file, `.backups-of-manade`, into the new folder. Leave it there. Without it, manade takes the folder for a drive that is not mounted, makes no backup and says `backup_folder_gone`.

## What is not in a backup

A backup holds no secret, so nobody can sign in or reach GitHub with a stolen one. Some other things are left out too, because they would be wrong later.

| Not in a backup | What you do after you lost the data |
| --- | --- |
| The text of your keys for GitHub | Connect each key again under the same name |
| Your password, the authenticator app, the recovery code, sign-ins and API keys | Set up your account again, then make new API keys |
| The certificates of machines and the join codes | Make a new code for each machine on another computer. A machine beside manade needs none |
| The logs that GitHub's runner wrote for failed jobs | Nothing. They are gone |
| What manade last saw of each machine, and its network tests | Nothing. manade learns it again |
| The key file `KEY_PATH` | Nothing. manade makes a new one |
| The folder that you chose for the backups | Choose it again |

This list is for a new start without the old data. If the old data is still there, you lose none of this, as the next section says.

A backup does have all settings, with the machines and the kinds of job. It also has the finished jobs, and the names of people, repositories and keys. Keep it where only you can read it.

## Bring back a backup

Do this if a change went wrong or a file is damaged.

The backup brings back the kinds of job, the repositories and accounts that manade serves, and the sections `general`, `pool` and `history` of the settings.

What stays as it is today:

- your account, your password and the API keys
- the address of manade, the trusted proxies and the other [settings of the sign-in](configuration.md#the-sign-in-and-the-way-in). When you read one of their sections, `offered` has the values of the backup, and you save them if you want them
- the keys for GitHub
- the machines and their settings
- the list of who did what, and the finished jobs
- the sections `installation`, `log` and `backups` of the settings

Running jobs go on. New ones wait until you have [looked at the settings](#look-at-the-settings-afterwards).

### In the app

This takes no API key. [Sign in from a terminal](setup-by-api.md#sign-in-again) first. Then list the backups, and bring one back by its `run`:

```sh
person "$API/backups/runs" | jq -r '.runs[] | [.run, .made] | @tsv'
person "$API/backups/restore" -H "Account-Expect: $WHO" -d '{"run": "20260131T020000Z-0123456789ab"}' | jq .
```

manade then restarts by itself, which needs a `restart` line in the start file, such as `restart: unless-stopped`. Afterwards, `change` in [`backups.state`](api-reference.md#get-apibackupsstate-backupsstate) says how it went. If it has `refused`, nothing changed. manade forgets the request if it does not start within an hour.

To bring back the settings alone, without a restart, use [`backups.settings`](api-reference.md#post-apibackupssettings-backupssettings).

### If the data of today is damaged

You can still sign in, since your account is in a file of its own. manade starts no job, and `status.get` has the code `store_unreadable` with the name of the file in `id` and the reason `damaged`.

`backups.runs` then has `today_unreadable:manade` in `asks`, because what only the file of today has would be lost. That is what happened since the backup. The restore above is refused until you agree to that in `agreed`:

```sh
person "$API/backups/restore" -H "Account-Expect: $WHO" \
  -d '{"run": "20260131T020000Z-0123456789ab", "agreed": ["today_unreadable:manade"]}' | jq .
```

If the file `accounts` is damaged, nobody can sign in. Use the commands on the server then.

### On the server

This also works if manade does not start. Run the commands in the folder of the start file:

1. Stop manade with `docker compose stop manade`.
2. List the backups:

   ```sh
   docker compose run --rm manade store backups
   ```

3. Bring back both files of one time:

   ```sh
   docker compose run --rm manade store restore manade-20260131T020000Z.db manade-accounts-20260131T020000Z.db
   ```

4. Start manade with `docker compose up -d`.

If you moved the backups to another folder later, the older ones are in the first one. Add `--from=/data/backups` to both commands.

If a file of today is damaged, the command says that it cannot read it and stops. It names what you would lose, and the option to go on without that file, such as `--without-today=manade`.

`docker compose run --rm manade store check` reads the files of today and says whether they are in order.

### Look at the settings afterwards

The backup can serve a repository that you have switched off since, or keep your history for fewer days than you want today. So after a restore manade starts no job, changes nothing at GitHub and deletes no finished job until you say that the settings are right. Meanwhile [`status.get`](api-reference.md#get-apistatus-statusget) has the codes `jobs_held` and `settings_unconfirmed`.

1. Look at the repositories that manade serves, and at the section `history`. Change what is wrong.
2. Say that they are right. This takes no API key, and you have to have signed in within the last 10 minutes:

   ```sh
   TAG=$(person "$API/settings/sections" | jq .tag)
   person -X POST "$API/settings/confirm" -H "Account-Expect: $WHO" -H "If-Match: $TAG"
   ```

   It prints nothing when manade has accepted it. If somebody has changed a setting between the two calls, the second one is refused with `stale_version`. Look again then.

### Go back again

What a restore replaced stays for 30 days. This returns to it, also with manade stopped:

```sh
docker compose run --rm manade store back
```

In the app, use [`backups.back`](api-reference.md#post-apibackupsback-backupsback). [`backups.replaced`](api-reference.md#get-apibackupsreplaced-backupsreplaced) lists what you can go back to. An update of manade can leave such a state too. Afterwards, [look at the settings](#look-at-the-settings-afterwards) as after a restore.

## Move manade to another computer

Stop the old manade for good before you start the new one. If both run, only one of them gets the jobs of a repository.

### With the whole volume

This keeps everything, so you do not have to sign up, connect or join again.

1. If machines on other computers connect to manade and its address changes, set the new [`host_address`](machines.md#a-machine-on-another-computer) first, while they are connected.
2. Run `docker compose down` on the old computer. It waits for the running jobs of the machine beside manade.
3. Copy the volume `manade-data` to the new computer, with the owners and the rights of its files. If you set `KEY_PATH`, copy that file too.
4. Copy the start file, and start manade there.

Copy the volume only while manade is stopped. manade refuses the copy of a file that was in use. Keep the copy safe, because it has the keys that a backup leaves out.

You do not have to copy the volume `manade-docker` for manade itself. The new machine pulls its images again. If a kind of job has a Docker volume or a folder under `mounts`, its files lie in `manade-docker` or in that folder, so copy those that you want to keep.

### With a backup alone

Use this way if the old computer is broken.

1. Copy the start file to the new computer. Mount the folder with the backups at `/backups`, as [above](#choose-another-folder).
2. Do not start manade yet. List what is in the folder. Here it has the name `manade`:

   ```sh
   docker compose run --rm manade store backups --from=/backups/manade
   ```

3. Bring back both files of the newest time:

   ```sh
   docker compose run --rm manade store restore --from=/backups/manade \
     manade-20260131T020000Z.db manade-accounts-20260131T020000Z.db
   ```

4. Run `docker compose up -d`.
5. [Create your account](setup-by-api.md#create-your-account) again, with the code from the server. You can use the same name.
6. [Connect GitHub](setup-by-api.md#connect-github) again, with the same name for each key.
7. Look at the sections `installation`, `log` and `backups` of the [settings](configuration.md#settings-in-the-app). manade does not take them over. It shows the old values as `offered`, and you save those that still fit.
8. Set `host_address` if you have machines on other computers. Make a [join code](machines.md#a-machine-on-another-computer) for each, and start the machine again with it.
9. Choose the folder for the backups again.
10. [Look at the settings, and say that they are right](#look-at-the-settings-afterwards). No job starts before.

`status.get` says what is still missing.

## If the data is gone

manade does not start empty when one of its backups or its key file is still there, also in a folder below `/backups`. `/healthz` answers `unhealthy`, and the line `store.files.open_failed` in the log says in `help` what you can do:

1. Check that the right disk or volume is mounted at `/data`. If it was not, mount it and start manade again.
2. If the data is really gone, [bring back a backup](#on-the-server). The same line names the folder in `error`. If it is below `/backups`, add it to both commands, such as `--from=/backups/manade`.
3. To begin with nothing instead, run this with manade stopped, and start manade. Do the same if the backups belong to another manade that runs somewhere else, and leave its folder where it is:

   ```sh
   docker compose run --rm manade store reset manade accounts
   ```

## If the key file is lost

Without the file at `KEY_PATH`, manade cannot open its secrets. It goes on, but it starts no job, and it is unhealthy with the code [`key_file_missing`](monitoring.md#sign-in-and-certificates). Stop manade, put the file back from a copy, and start manade again. Then everything works as before.

If you have no copy, make a new key file:

1. Run `docker exec manade /manade admin new-key`. It says how many secrets are lost.
2. Restart manade.
3. Sign in with your password and your recovery code, and set up your authenticator app again. [If you cannot sign in any more](setup-by-api.md#if-you-cannot-sign-in-any-more) shows both, and what to do without a recovery code.
4. [Connect GitHub](setup-by-api.md) again under the same names.
5. Make a [new join code](machines.md#a-machine-on-another-computer) for each machine on another computer.

Your settings, the finished jobs and the backups stay. If the old file turns up later, keep it. Put in the place of the new one, it gives the code [`key_file_older`](monitoring.md#sign-in-and-certificates), and what you connected since does not work with it.

## If the key file cannot be used

manade says `key_file_unusable` if the file at `KEY_PATH` is there and it cannot read a key out of it. Stop manade before you change the file, and start it again afterwards.

| `reason` | What it means | What to do |
| --- | --- | --- |
| `damaged` | The file is empty, or it holds something else | Put a good copy in its place. If you have none, take the file away, start manade and [make a new key file](#if-the-key-file-is-lost) |
| `wrong_owner` | The file or its folder belongs to another user, such as `root` after a copy | Give both to the user that manade runs as, `65532` in the example start file |
| `no_access` | manade may not read the file, or not write in its folder | Allow the user that manade runs as to do both |
| `other` | Something else, such as a disk that fails | Read `store.key_file.unusable` in manade's log |
