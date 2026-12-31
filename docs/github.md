# Connecting to GitHub

This page shows how to give manade a key for GitHub, and what to do when a key or a repository stops working. It is for whoever sets up manade.

A key is a GitHub App or a personal access token. manade uses it to register its runners, to read which jobs wait and to see which repositories are private. GitHub never calls manade, so you need no webhook and no public address.

manade serves private repositories only. It never runs the jobs of a public repository, and an archived one starts no jobs.

A kind of job is what a workflow names in `runs-on`. The calls and codes say `profile` for it.

## The rights that manade needs

Prefer a GitHub App. manade tells you which rights an App lacks, and cannot do so for a token.

| manade serves | Repository permissions | Organization permissions |
| --- | --- | --- |
| Your own account | Administration: read and write. Actions: read-only. Variables: read and write | none |
| An organization on the free plan | The same | Plan: read-only |
| An organization on a paid plan, by runner groups | Actions: read-only. Variables: read and write | Self-hosted runners: read and write. Plan: read-only |

GitHub adds Metadata as read-only by itself.

Administration also covers the settings of a repository and its deletion. So give the key the repositories that manade serves and no others.

A runner group is GitHub's list of the repositories that may use a set of runners. For an organization on a paid plan, manade makes one group for each kind of job, such as `manade-default`. The key then needs no right to administer the repositories. If the key may not read the plan or manage the runners, manade serves each repository by itself and needs Administration. `runner_groups` in [`accounts.list`](api-reference.md#get-apiaccounts-accountslist) says which way it is.

## Make a GitHub App

Make the App on the account that owns the repositories. Make one App for each account.

1. On GitHub, open **Settings**, then **Developer settings**, then **GitHub Apps**, and select **New GitHub App**. For an organization, open the settings of the organization first.
2. Enter a name and any homepage URL.
3. Under **Webhook**, clear **Active**.
4. Set the permissions from the table above.
5. Under **Where can this GitHub App be installed?**, select **Only on this account**, then select **Create GitHub App**.
6. Copy the **Client ID**.
7. Under **Private keys**, select **Generate a private key**. Your browser saves a `.pem` file.
8. Select **Install App**, then **Install**, and pick the repositories.
9. Give manade the client ID and the text of the file, with [`forge.test`](api-reference.md#post-apiforgestest-forgetest) and then [`forge.connect`](api-reference.md#post-apiforgesconnect-forgeconnect). Then delete the file.

A program can shorten this with [`connections.start_app`](api-reference.md#post-apiconnectionsstart-app-connectionsstart_app). It answers GitHub's own form with the right permissions filled in. manade then fetches the key itself, and nobody has to copy it.

manade seals the key before it stores it. A backup does not hold the key, so connect it again after you bring a backup back on a new installation.

## Use a token

Use a token where you cannot make an App. Make a fine-grained token under **Settings**, **Developer settings**, **Personal access tokens**. Select the owner of the repositories as the resource owner, pick the repositories and set the permissions from the table above. Then connect it with `forge.test` and `forge.connect`.

A token can have an end date. Note it, since manade does not warn before that day.

## Choose the repositories

manade reads every 10 minutes what each key reaches. To read a key at once, use [`connections.refresh`](api-reference.md#post-apiconnectionskeyrefresh-connectionsrefresh).

- For single repositories, use [`repositories.save`](api-reference.md#put-apirepositoriesid-repositoriessave).
- For every private repository of an account, new ones too, use [`accounts.save`](api-reference.md#put-apiaccountsid-accountssave).

A job runs on manade when its `runs-on` names a kind of job that may serve the repository. The kind that is there at first is `default`:

```yaml
jobs:
  build:
    runs-on: default
```

### The runner variable

manade can also set a repository variable to the usual kind of job, `MANADE_RUNNER` unless you change its name. A workflow then moves between GitHub's runners and yours without an edit:

```yaml
    runs-on: ${{ vars.MANADE_RUNNER || 'ubuntu-latest' }}
```

Turn on `write_variable` for the repository or the account. When you stop serving a repository, manade deletes the variable that it set. It leaves a value alone that you set by hand.

If your machines are down and a job cannot wait, delete the variable at GitHub, or set it to `ubuntu-latest`. Then start the workflow again, and its jobs run on GitHub's runners. manade does not change the variable back. When your machines are up again, set it to your usual kind of job yourself.

The code `runner_variable_not_set` has one of these states:

| State | What it means | What to do |
| --- | --- | --- |
| `names_no_profile` | Somebody set the variable to a kind of job that the repository may not use | Correct the value at GitHub, or delete the variable |
| `forbidden` | The key may not write the variable | Give the key the right Variables, or turn off `write_variable` and set the variable yourself |
| `failed` | GitHub did not take the last change | Wait. manade tries again every minute |

## Use several accounts

Connect one key for each account. Each key has a name of its own.

An account has one key at a time. If two keys reach it, manade stays with the first, and [`connections.list`](api-reference.md#get-apiconnections-connectionslist) shows the account under `also_reaches` for the other. When you remove the first key, the other takes over by itself. To change the key at once, use [`connections.take_account`](api-reference.md#post-apiconnectionskeytake-account-connectionstake_account).

## Use a proxy

manade reaches GitHub through the proxy that `HTTPS_PROXY` names in its start file. It can be an `http`, `https` or `socks5` address, with a name and a password if the proxy needs them. `HTTP_PROXY` is for plain HTTP, and `NO_PROXY` lists names that need no proxy. Names in small letters, such as `https_proxy`, work too and come first.

Restart manade after a change. If a value is not valid, manade does not start, and its log names the variable and never its value.

These variables are for the container of manade. They do not change how your machines and jobs reach GitHub.

## When a key stops working

The codes `connection_unusable`, `connection_unread`, `connection_unused` and `account_unreadable` give a reason. `connections.list` shows it as `problem`.

| Reason | What it means | What to do |
| --- | --- | --- |
| `reconnect` | manade does not have the text of the key, as after a restored backup or a lost key file | Connect the key again under the same name |
| `refused` | GitHub does not take the key. An ended token and a deleted App key look like this | Make a new key at GitHub and connect it under the same name |
| `scope_insufficient` | The key lacks a right | Give it [the rights that manade needs](#the-rights-that-manade-needs) |
| `reaches_nobody` | The key works and reaches no repository | Install the App, or give the token repositories |
| `accounts_have_a_key` | Other keys serve all accounts of this key | Remove the key, or have it take an account |
| `installation_suspended` | Somebody suspended the App for the account | End the suspension at GitHub |
| `not_installed` | The App is no longer installed for the account | Install it again |
| `not_reached` | The token reaches no repository of the account any more | Give the token its repositories again |
| `proxy_refused` | The proxy does not take the connection, as with a wrong password | Correct `HTTPS_PROXY`, then restart manade |
| `tls_refused` | The certificate on the way to GitHub is not one to trust, as behind a proxy that opens connections | Let the proxy pass `github.com` and `api.github.com` unopened |
| `rate_limited` | GitHub had too many requests from this key | Wait. If it comes back often, look for another program that uses the same key |
| `unread` | GitHub answered with an error of its own | Wait, and see whether GitHub has an outage |

Any other reason is a fault on the way to GitHub, such as `instance_unreachable`. Check the network. Until GitHub answers again, manade works with what it read before.

While a key has no text or its App is not installed, manade starts no new job for the accounts of the key.

## When a repository gets no runner

The code `place_not_served` gives a reason. A scale set is GitHub's name for a set of runners that take the same kind of job.

| Reason | What it means | What to do |
| --- | --- | --- |
| `public` | The repository is public, or its runner group admits public ones | Make it private, or stop serving it |
| `visibility_unproved` | GitHub did not confirm that the repository is private | Wait. manade asks again every minute. If the reason stays, read `pool.visibility.read_failed` in the log |
| `ensure_failed` | manade could not make its scale set at GitHub | Read `pool.scale_sets.ensure_failed` in the log. Check the rights of the key. manade tries again every minute |
| `scale_set_lost` | Somebody deleted the scale set at GitHub | Wait. manade makes it again |
| `held_by_other_pool` | Another program takes the jobs of this scale set. The fact `held_by` is its name | Stop the other manade that works with the same repository |
| `foreign_job` | A job of a repository that manade does not serve waits there | Wait until GitHub takes the job back, after about 5 minutes. Or serve that repository too |

## When a repository or an account moves

**Moving a repository to another owner:** stop its CI, transfer it, then serve it under the new account. manade does not carry runners or queued jobs across the move.

GitHub cancels the jobs that still wait when you transfer the repository. The key of the new account has to reach it, so select it in the App there too. Its number at GitHub stays, and so its settings and its history in manade stay.

**Converting a personal account into an organization:** stop the account's CI and remove the account from manade, convert it, install the App on the organization and add the organization as an account.

You remove an account with its key, by [`forge.delete`](api-reference.md#delete-apiforgeskey-forgedelete). GitHub removes every App from an account that it converts, and it cannot undo the change.

## Take over scale sets from before

manade works only with the scale sets and runner groups that it made itself. If GitHub has another one with the name of a kind of job, jobs of that kind wait, and `status.get` says `name_taken`. This happens after a new installation of manade, or when another program uses the name.

If the scale set is yours and nothing else uses it, let manade work with it:

- [`connections.take_over`](api-reference.md#post-apiconnectionstake-over-connectionstake_over) takes one. `status.get` has the place, the kind of job and the number that it asks for.
- [`connections.take_over_all`](api-reference.md#post-apiconnectionstake-over-all-connectionstake_over_all) takes everything that is in the way now. Use it only if all of it is yours. Ask again while `status.get` still says `name_taken`.

manade then changes them as if they were its own. A runner group admits only the repositories that manade serves. manade makes a scale set with other labels anew, and deletes what no kind of job needs.

manade never touches scale sets with other names. For each repository, the log line `github.scale_set.foreign` lists them and `manade_scale_sets_foreign` counts them. Delete them at GitHub if no workflow uses them.

In an organization with runner groups, two scale sets in different groups can take the same jobs. GitHub then gives a job to either of them. Once an hour manade looks for such a scale set in the other groups, and names it in the same line as `group/scale set`. If it is from an older installation, delete it, or some of your jobs wait there for ever.
