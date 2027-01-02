# Set up manade without a web page

manade has no web page yet. This page sets it up from a terminal, from the first start to the first job. It is for whoever installs manade.

Every step is a call of the [API](api-reference.md), so a program can do the same. You need `docker`, `curl` and `jq` on the server, and an authenticator app on your phone.

## Before you start

Start manade with the example start file and `docker compose up -d`. Then make a folder for the files of this page that nobody else on the server can read, and copy the certificate that manade made for itself into it. `curl` needs it to trust manade:

```sh
umask 077
mkdir -p ~/manade-setup && cd ~/manade-setup
docker cp manade:/data/tls-public/bundle.pem manade.pem
```

Run all commands in the same terminal, with `bash`, since each uses what the one before has set. If one prints `null`, manade has refused the call. Run it again without the last `jq` to see the reason.

## Create your account

Do this right away. Until then, somebody else in your home network could create it.

manade has one person, its owner. The first setup from the server itself asks for a code, because jobs of others can run on the same computer.

1. Print the code. It works for one day. The command speaks of a page of the app, and here the code goes into the next step instead:

   ```sh
   docker exec manade /manade admin setup-token
   ```

2. Set your mail address as the name, a password of at least 15 characters, and the code:

   ```sh
   API=https://localhost:29260/api
   read -r NAME
   read -rs PASSWORD
   read -rs CODE
   person() { curl -sS --cacert manade.pem -b session -c session -H 'Content-Type: application/json' -H 'Sec-Fetch-Site: same-origin' "$@"; }
   export NAME PASSWORD CODE
   ANSWER=$(jq -n '{username: env.NAME, password: env.PASSWORD, token: env.CODE}' | person "$API/auth/setup/password" -d @-)
   export TICKET=$(jq -r '.pending.ticket // empty' <<< "$ANSWER")
   jq -r '.message // "Go on with the next step."' <<< "$ANSWER"
   ```

   If it prints what is wrong, such as a password that many people use, do this step again, as often as you need.

3. Ask for the secret of the second factor, and type it into your authenticator app:

   ```sh
   jq -n '{ticket: env.TICKET}' | person "$API/auth/pending/totp/begin" -d @- | jq -r .text
   ```

4. Send the six digits that the app shows:

   ```sh
   read -r DIGITS
   export DIGITS
   jq -n '{ticket: env.TICKET, code: env.DIGITS}' | person "$API/auth/pending/totp/finish" -d @- | jq -r '(.signed_in // .credential_set).recovery_code'
   unset PASSWORD CODE TICKET
   ```

The answer is your recovery code. Keep it with your password. It [replaces the authenticator app](#the-authenticator-app-is-lost) once, if you lose the phone.

You are signed in now, and the file `session` holds the sign-in. [Sign in again](#sign-in-again) shows how to come back later.

## Create an API key

An API key lets a program or a terminal work with manade, without a password. Name the rights that it needs:

```sh
docker exec manade /manade admin create-key "$NAME" --label terminal \
  --right view --right settings --right connections --right runners --right add_runners --right jobs --right logs
read -rs KEY
printf 'header = "Authorization: Bearer %s"\n' "$KEY" > manade.curl
manade() { curl -sS --cacert manade.pem --config manade.curl -H 'Content-Type: application/json' "$@"; }
```

manade shows the key only once. Paste it when `read` waits. The file `manade.curl` then holds the key, so that it stands in no list of processes. Delete the file when you are done.

[API keys and their rights](hardening.md#api-keys-and-their-rights) says what each right allows. This key cannot delete anything of the history, and it cannot give a job the rights of its machine. If a call answers `right_missing`, make another key that also has the right in the message, or make the call as yourself, as in [Sign in again](#sign-in-again).

Ask what is still missing:

```sh
manade "$API/status" | jq .conditions
```

Now it says `no_connection`. [What each code means](monitoring.md#what-each-code-means) explains the others.

## Connect GitHub

You need a key first. [Make a GitHub App](github.md#make-a-github-app), or [use a token](github.md#use-a-token). `home` is a name that you choose for it.

1. Write the key into a draft. For an App, save its private key in this folder as `github-app.pem`, then enter the client ID when `read` waits:

   ```sh
   read -r CLIENT_ID
   jq -n --arg id "$CLIENT_ID" --rawfile pem github-app.pem \
     '{key: "home", connection: {name: "Home", keep: false}, app: {issuer: $id, private_key: $pem}}' > draft.json
   ```

   For a token, paste it when `read` waits:

   ```sh
   read -rs TOKEN
   export TOKEN
   jq -n '{key: "home", connection: {name: "Home", keep: false}, token: env.TOKEN}' > draft.json
   unset TOKEN
   ```

2. Test it:

   ```sh
   manade "$API/forges/test" -d @draft.json > test.json
   jq . test.json
   ```

   The answer names whose key it is and what it reaches. If it has a `code` instead, `message` or `remediation` says what is wrong.

3. Connect it:

   ```sh
   jq --slurpfile test test.json '. + {test_ticket: $test[0].test_ticket}' draft.json | manade "$API/forges/connect" -d @- | jq .
   manade "$API/connections/home" | jq .
   ```

4. When the last answer shows your account, delete the copies of the key:

   ```sh
   rm -f draft.json test.json github-app.pem
   ```

## Serve a repository

Find the repository by a part of its name:

```sh
manade "$API/repositories?q=my-app" | jq -r '.items[] | [.id, .name, .private] | @tsv'
```

Then serve one by its number. The `tag` says which state you change, so nobody overwrites the change of somebody else:

```sh
ID=123456789
TAG=$(manade "$API/repositories/$ID" | jq -r .tag)
manade -X PUT "$API/repositories/$ID" -H "If-Match: \"$TAG\"" \
  -d '{"value": {"served": true, "default_profile": "default", "write_variable": false}}' | jq .state
```

Write `runs-on: default` in a workflow of this repository and start it. `manade "$API/jobs" | jq .items` shows the job while it waits or runs, and `manade "$API/runs" | jq .items` once it has ended.

## Sign in again

Some calls take no API key, such as bringing a backup back. They need you, signed in within the last 10 minutes. If your sign-in is older, they answer `auth_recent_auth_required`, and you sign in once more. In a new terminal, go to the folder from above, and set `API`, `NAME` and the function `person` again. Then:

```sh
read -rs PASSWORD
export NAME PASSWORD
export TICKET=$(jq -n '{username: env.NAME, password: env.PASSWORD}' | person "$API/auth/login/password" -d @- | jq -r .pending.ticket)
unset PASSWORD
read -r DIGITS
export DIGITS
jq -n '{ticket: env.TICKET, code: env.DIGITS}' | person "$API/auth/login/code" -d @- | jq .signed_in.user.username
WHO=$(person -o /dev/null -D - "$API/auth/me" | tr -d '\r' | sed -n 's/^account-hint: //Ip')
```

`DIGITS` are the six digits from the authenticator app. manade takes each code once, so wait for the next one if you have just used it.

A call then says who makes it. This one makes a backup:

```sh
person -X POST "$API/backups/make" -H "Account-Expect: $WHO" | jq .
```

When you are done, sign out with `person -X POST "$API/auth/logout"` and delete the folder.

## If you cannot sign in any more

In a new terminal, go to the folder from above, and set `API`, `NAME` and the function `person` again.

### The authenticator app is lost

Your recovery code takes its place once. Enter it when the second `read` waits:

```sh
read -rs PASSWORD
read -rs RECOVERY
export NAME PASSWORD RECOVERY
export TICKET=$(jq -n '{username: env.NAME, password: env.PASSWORD}' | person "$API/auth/login/password" -d @- | jq -r .pending.ticket)
export TICKET=$(jq -n '{ticket: env.TICKET, code: env.RECOVERY}' | person "$API/auth/login/recovery-code" -d @- | jq -r .pending.ticket)
unset PASSWORD RECOVERY
```

Then set up the app on your new phone with the steps 3 and 4 of [Create your account](#create-your-account). You are signed in after that, and you get a new recovery code.

### The password is forgotten

If you have set up a [mail server](configuration.md#mail), you need no access to the server:

1. Ask for a mail:

   ```sh
   jq -n '{username: env.NAME}' | person "$API/auth/password/forgot" -d @-
   ```

   manade answers the same for every address. At most one mail goes out in 5 minutes.

2. Copy what stands behind `#link=` in the mail, and enter it when `read` waits. The link works for 24 hours:

   ```sh
   read -rs LINK
   export LINK
   export TICKET=$(jq -n '{token: env.LINK}' | person "$API/auth/login/link" -d @- | jq -r .pending.ticket)
   unset LINK
   ```

3. Go on with the steps 3 to 5 of the next part.

### Everything is lost, or you have no mail server

1. Print a password that works once:

   ```sh
   docker exec manade /manade admin temporary-password "$NAME" --keep-keys
   ```

   If you have neither the authenticator app nor the recovery code, add `--reset-second-factor`. Without `--keep-keys`, the command also deletes your API keys.

2. Sign in with it:

   ```sh
   read -rs PASSWORD
   export NAME PASSWORD
   export TICKET=$(jq -n '{username: env.NAME, password: env.PASSWORD}' | person "$API/auth/login/password" -d @- | jq -r .pending.ticket)
   ```

3. If you still have the authenticator app, send its six digits:

   ```sh
   read -r DIGITS
   export DIGITS
   export TICKET=$(jq -n '{ticket: env.TICKET, code: env.DIGITS}' | person "$API/auth/login/code" -d @- | jq -r .pending.ticket)
   ```

4. Choose a new password of at least 15 characters:

   ```sh
   read -rs PASSWORD
   export PASSWORD
   ANSWER=$(jq -n '{ticket: env.TICKET, password: env.PASSWORD}' | person "$API/auth/login/set-password" -d @-)
   export TICKET=$(jq -r '.pending.ticket // empty' <<< "$ANSWER")
   jq -r 'if .pending then "Set up your authenticator app again." else .message // "Sign in with the new password." end' <<< "$ANSWER"
   unset PASSWORD
   ```

5. If it asks for the authenticator app, do the steps 3 and 4 of [Create your account](#create-your-account). Then [sign in](#sign-in-again) with the new password.

## Go on from here

- [Connecting to GitHub](github.md) explains the rights, tokens and the runner variable.
- [Machines](machines.md) adds another computer, and sets how much room its jobs get and what they can reach.
- [Monitoring and alerts](monitoring.md) tells you when something is wrong.
