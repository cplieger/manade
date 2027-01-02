# Settings

This page lists what you can set in manade, where you set it and what it is at first. It is for everybody who runs manade.

You set things in two places:

- **The start file** has the variables of a container, such as its addresses and folders. Restart the container after a change.
- **The app** has everything else. You change it with calls of the [API](api-reference.md), and manade takes a change without a restart.

[Machines](machines.md) explains the settings of a machine, and [Kinds of job](kinds-of-job.md) those of a kind of job.

## Variables of manade

You need none of them to start. The container of manade reads these:

| Variable | Description | Default |
| --- | --- | --- |
| `DATA_DIR` | The folder for all data. It needs a local disk, not a network share | `/data` |
| `KEY_PATH` | The file with the key that seals your secrets. Set it to keep the key away from the data | `DATA_DIR/keys/manade.key` |
| `LISTEN_ADDR` | The address and port of the API, over HTTPS | `:29260` |
| `PLAIN_LISTEN_ADDR` | The port for plain HTTP. It only sends a caller on to HTTPS | `:29263` |
| `OPS_LISTEN_ADDR` | The address and port for `/metrics` and `/healthz` | `:29261` |
| `HOSTS_LISTEN_ADDR` | The address and port to which machines on other computers connect. Set it to nothing to close the port | `:29262` |
| `HOSTS_SOCKET` | The socket for machines on the same computer. Give each of them the same path in `CONTROL_PLANE` | `/run/manade-hosts/hosts.sock` |
| `ADMIN_SOCKET` | The socket that `manade admin` uses | `admin/admin.sock` in `DATA_DIR` |
| `HTTPS_PROXY` | The proxy on the way to GitHub. See [Use a proxy](github.md#use-a-proxy) | _(unset)_ |
| `HTTP_PROXY` | The proxy for plain HTTP | _(unset)_ |
| `NO_PROXY` | Names that need no proxy | _(unset)_ |

To change a port on your computer, change the number before the colon under `ports`. The variables change the port inside the container.

`DATA_DIR` and `KEY_PATH` have to be absolute paths, and two ports cannot be the same. If a value is wrong, manade does not start. Its log then says `app.start.failed` and names the variable.

manade has no variables for its log. How much it logs, and in which form, are [settings in the app](#log).

## Variables of a machine

The container of a machine reads these. A machine beside manade needs none.

| Variable | Description | Default |
| --- | --- | --- |
| `HOST_NAME` | The name of the machine in manade. Leave it out if the machine joins with a code | `default` |
| `JOIN_CODE` | The code that a machine on another computer joins with | _(unset)_ |
| `JOIN_CODE_FILE` | A file with that code, by its absolute path | _(unset)_ |
| `CONTROL_PLANE` | Another path of the socket of manade, as `unix:///path/to/hosts.sock` | _(unset)_ |
| `LOG_LEVEL` | How much the machine logs: `debug`, `info`, `warn` or `error` | `info` |
| `LOG_FORMAT` | The form of the log: `json`, or `text` for lines of `name=value` | `json` |
| `REGISTRY_AUTH_FILE` | A Docker login file for a private registry, by its absolute path. The machine reads it again at each pull | _(unset)_ |
| `REGISTRY_AUTH` | The text of such a file. If both are set, the file counts | _(unset)_ |
| `ADDRESS_ECHO` | The service that tells the machine its public address, or `none` | `https://cloudflare.com/cdn-cgi/trace` |
| `ALLOW_INTERNET` | `false` forbids the internet for its jobs, whatever the app says | `true` |
| `ALLOW_IPV6` | `true` lets the app give its jobs IPv6 | `false` |
| `ALLOW_OPEN` | `true` lets the app switch its firewall off | `false` |
| `ALLOW_PRIVATE` | Private addresses that the app may open, with a comma between | _(unset)_ |
| `BLOCK` | Addresses that stay closed to its jobs, with a comma between | _(unset)_ |

The variables from `ADDRESS_ECHO` on set the outer limit for the network. [What its jobs can reach](machines.md#what-its-jobs-can-reach) explains them. A switch takes only `true` or `false`, and the machine reads any other value as `false`.

Never give a machine your key for GitHub. If it finds `GITHUB_TOKEN` or `GITHUB_APP_PRIVATE_KEY`, it does not start.

## Settings in the app

These settings come in sections, and you save a section whole. The example uses the function `manade` from [Create an API key](setup-by-api.md#create-an-api-key). It reads the tag of the section, then saves:

```sh
TAG=$(manade "$API/settings/general" | jq -r .tag)
manade -X PUT "$API/settings/general" -H "If-Match: \"$TAG\"" \
  -d '{"value": {"time_zone": "Europe/Paris"}}' | jq .
```

If manade refuses a value, the answer names the field and its limits. [`settings.changes`](api-reference.md#get-apisettingschanges-settingschanges) lists who changed what.

A time that ends in `_ms` is in milliseconds. One minute is `60000` and one hour is `3600000`.

### General

| Key | Default | Description |
| --- | --- | --- |
| `time_zone` | _(empty)_ | The time zone for the statistics by day and for the hour of the nightly backup, by its name, such as `Europe/Paris`. Empty means the clock of the container, which `TZ` in the start file sets. Without `TZ` that is UTC |

### Pool

| Key | Default | Description |
| --- | --- | --- |
| `name` | `manade` | How the names of the runners at GitHub begin. It has 1 to 14 small letters, digits or dashes and starts with a letter |
| `runner_variable` | `MANADE_RUNNER` | The name of the [runner variable](github.md#the-runner-variable) at GitHub. It cannot start with a digit or with `GITHUB_` |
| `head_reserve_ms` | `120000` | How long the oldest job waits before manade keeps room free for it. From 1 millisecond to 24 hours |
| `image_refresh_ms` | `3600000` | How often each machine looks for newer images. From 10 minutes to 30 days |

A small job can start before a large one that finds no room. Without `head_reserve_ms`, small jobs could keep a large one waiting for good. Make the time shorter if your large jobs wait too long.

### History

| Key | Default | Description |
| --- | --- | --- |
| `runs_days` | `90` | How long finished jobs stay in the list. From 7 to 400 days |
| `evidence_days` | `7` | How long the logs that GitHub's runner wrote on the machine stay. From 1 to 400 days |
| `evidence_of_all` | `false` | `true` keeps these logs of every job. Otherwise manade keeps them only if the runner ended badly or ran too long |
| `journal_days` | `400` | How long manade keeps who did what. From 90 to 3650 days, and 20,000 lines at most |

A shorter time deletes what is older, a day after the save. Until then you can set it back, and nothing is lost. To see how much would go before you save, send the same body to [`settings.history.save.check`](api-reference.md#post-apisettingshistorycheck-settingshistorysavecheck). It answers `save_deletes` for each such time, with the number of lines and how old the oldest is.

An API key needs the right `history` for such a save, and you need to have signed in within the last 10 minutes.

### Log

| Key | Default | Description |
| --- | --- | --- |
| `level` | `info` | How much manade logs: `debug`, `info`, `warn` or `error` |
| `format` | `json` | The form of the log: `json`, or `text` for lines of `name=value` |

Both count from the next line on. The first lines after a start are always JSON, until manade has read its settings. Each machine has its own `LOG_LEVEL` and `LOG_FORMAT`.

### Installation

| Key | Default | Description |
| --- | --- | --- |
| `host_address` | _(empty)_ | Where machines on other computers reach manade, such as `192.0.2.10:29262` or `manade.example:29262` |

You need it only for [a machine on another computer](machines.md#a-machine-on-another-computer).

### Backups

| Key | Default | Description |
| --- | --- | --- |
| `hour` | `2` | The hour of the nightly backup, from 0 to 23, in the time zone from above |
| `nightly` | `7` | How many nightly backups stay |
| `by_hand` | `7` | How many backups stay that you made yourself |
| `by_key` | `3` | How many backups stay that an API key made |

Each number goes from 0 to 1000, and 0 means that manade makes none of that kind. After you save a smaller number, the backups that are too many stay for one more day. An API key with the right `settings` can save this section. Only you, [signed in](setup-by-api.md#sign-in-again) within the last 10 minutes, can let fewer backups stay, or switch a kind off or on again. [Backups](backups.md) shows how to choose the folder.

## The sign-in and the way in

Four more sections say how people get into manade. Only you can save them, [signed in](setup-by-api.md#sign-in-again) within the last 10 minutes. An API key cannot. Their calls begin with `signin`. The example uses `person` and `WHO` from that page:

```sh
save() {
  TAG=$(person "$API/signin/$1" | jq -r .tag)
  person -X PUT "$API/signin/$1" -H "Account-Expect: $WHO" -H "If-Match: \"$TAG\"" -d "$2" | jq .
}
save reach '{"value": {"trusted_proxies": [], "monitoring_names": ["manade"], "certificate_path": "", "key_path": ""}}'
```

A save counts at once, and manade refuses one that would shut you out. These settings belong to the installation, so a backup or a file of settings changes none of them.

### Address

| Key | Default | Description |
| --- | --- | --- |
| `address` | _(empty)_ | The address you open manade by, such as `https://manade.example.org`. Passkeys belong to it. Empty means that you open manade by the number of the computer |
| `aliases` | _(empty)_ | Up to 32 other addresses that manade answers to |

You save an address from the page or the terminal that has opened manade by it. For the first one, use this command on the server:

```sh
docker exec manade /manade admin set-address https://manade.example.org
```

### Reach

| Key | Default | Description |
| --- | --- | --- |
| `trusted_proxies` | _(empty)_ | The reverse proxies in front of manade, by IP address or as a network such as `172.20.0.0/16`. Every device in such a network can claim any address |
| `monitoring_names` | _(empty)_ | Names by which a program may call the port for metrics and health. An IP address and `localhost` always work |
| `certificate_path` | _(empty)_ | The certificate file that another program renews, such as certbot. manade takes a new one by itself |
| `key_path` | _(empty)_ | The key file of that certificate |

Mount the two files into the container of manade first. manade uses its own certificate for an IP address in any case.

#### Put a reverse proxy in front

1. Send your proxy to the port `29260` of manade over HTTPS, and have it pass on the `Host` header. It also has to write `X-Forwarded-For` and `X-Forwarded-Proto` itself, as Caddy and Traefik do without a setting.
2. Set the address, and name the proxy by its own IP address:

   ```sh
   docker exec manade /manade admin set-address https://manade.example.org --proxy 172.20.0.5
   ```

You can also open manade by the number of the computer and save the proxy under `trusted_proxies`.

From then on, manade sees each visitor behind the proxy by their own address. If somebody there types wrong passwords, only they have to wait. If you do not name the proxy, everybody behind it counts as one visitor.

If nobody can open manade any more because of this section, empty it on the server. manade then answers by the number of the computer, at the port `29260`:

```sh
docker exec manade /manade admin reset-reach
```

### Factors

| Key | Default | Description |
| --- | --- | --- |
| `second_factor` | `true` | Whether the sign-in asks for a second factor beside the password |
| `owner_passwords_only` | `false` | It changes nothing, since manade has one person |

### Mail

With a mail server you can get back in by yourself when you have forgotten your password. manade sends no other mails than those about your sign-in.

| Key | Default | Description |
| --- | --- | --- |
| `enabled` | `false` | Whether manade sends mails |
| `host` | _(empty)_ | The mail server, by its name or IP address |
| `port` | `587` | Its port. `465` is usual for `tls` |
| `encryption` | `starttls` | `tls`, `starttls` or `none`. `none` is for a relay at home and takes no name and no password |
| `from` | _(empty)_ | The address that the mails come from |
| `username` | _(empty)_ | Your name at the mail server, if it asks for one |
| `certificate` | _(empty)_ | The certificate of your own authority, as text, for a mail server at home |

The password of the mail server goes into `secrets.password` of the same call. manade seals it and never shows it again.

1. Give manade an [address](#address), since the link in a mail begins with it.
2. Save the mail server with [`signin.mail.save`](api-reference.md#put-apisigninmail-signinmailsave), and send yourself a mail with [`signin.mail.test`](api-reference.md#post-apisigninmailtest-signinmailtest).
3. Confirm your own address. [`auth.address.begin`](api-reference.md#post-apiauthaddressbegin-authaddressbegin) sends six digits to it, and [`auth.address.finish`](api-reference.md#post-apiauthaddressfinish-authaddressfinish) takes them. Without this step no link goes out.

If the mail server takes no mail, the status says [`mail_failing`](monitoring.md#sign-in-and-certificates).

### Stay

| Key | Default | Description |
| --- | --- | --- |
| `trusted_days` | `7` | How long you stay signed in on a device that you have called trusted, since the last use. In days |
| `other_minutes` | `30` | The same on any other device, in minutes |

## Take the settings away as a file

[`settings.export`](api-reference.md#get-apisettingsexport-settingsexport) answers one JSON file with your settings:

```sh
manade "$API/settings/export" > manade-settings.json
```

The file has the sections from above, the machines with their networks, the kinds of job, and the repositories and accounts that manade serves. It also has the names of your keys for GitHub. A section that nobody has ever saved is not in it.

The file has no secret: not the text of a key for GitHub, no password and no API key. It has no people, no finished jobs and no certificate of a machine. For those, look at [Backups](backups.md).

## Bring a file of settings in

First ask what the file would change. [`settings.import.check`](api-reference.md#post-apisettingsimportcheck-settingsimportcheck) saves nothing:

```sh
manade "$API/settings/import/check" --data-binary @manade-settings.json | jq .
```

`changed` names the settings that would be new, and `after` has their values. `tables` says how many keys for GitHub would come and go. If a shorter time would delete something, the warning `save_deletes` says how much.

If the answer is what you want, bring the file in with [`settings.import`](api-reference.md#post-apisettingsimport-settingsimport). Put the `tag` from the answer in the place of `TAG`:

```sh
manade "$API/settings/import?tag=TAG" --data-binary @manade-settings.json | jq .
```

If somebody has saved anything since, manade answers `stale_version` and changes nothing. Then ask again. You can leave `?tag=TAG` out, and manade takes the file without this comparison.

manade takes all of the file or nothing. Each section in the file replaces the one that is there. A kind of job that is not in the file is then gone. If a value breaks a rule, the answer names it and nothing changes.

An API key needs the rights `settings`, `connections`, `runners` and `commands` for this. If the file shortens a time of the history, the key also needs `history`. If it pauses a machine or lets it take jobs again, the key also needs `jobs`.

The file can come from another installation. These things then need your attention:

- The sections `installation`, `log` and `backups` stay as they are. manade shows the values of the file as `offered` when you read such a section, and you save them if you want them.
- A key for GitHub arrives without its text. Connect it again under the same name.
- A key that is here and not in the file stays.
- If the file changes which repositories manade serves, no new job starts at first. If it changes how long the history stays, nothing is deleted at first. [Look at the settings, and say that they are right](backups.md#look-at-the-settings-afterwards).
- A machine arrives with its settings only. Start its container, and [make a join code](machines.md#a-machine-on-another-computer) if it is on another computer.

Do not let two installations serve the same repositories at the same time. Only one of them gets the jobs of a kind.
