# manade 1.0

Version\: `1.0`

- [Overview](#overview)
- [Shared concepts](#shared-concepts)
  - [The error envelope](#the-error-envelope)
  - [The wire version](#the-wire-version)
  - [Request ids](#request-ids)
  - [Accounts](#accounts)
  - [Request bodies](#request-bodies)
  - [Pages](#pages)
  - [Searching, sorting and counting a list](#searching-sorting-and-counting-a-list)
  - [Tags and If-Match](#tags-and-if-match)
  - [Sending a write again](#sending-a-write-again)
  - [Streams and live lists](#streams-and-live-lists)
  - [Caching, waits and HTTP versions](#caching-waits-and-http-versions)
  - [How the TypeScript client reads an answer](#how-the-typescript-client-reads-an-answer)
- [Area `accounts`](#area-accounts)
  - [`GET /api/accounts/{id}` accounts.get](#get-apiaccountsid-accountsget) - Read an account at GitHub
  - [`GET /api/accounts` accounts.list](#get-apiaccounts-accountslist) - List the accounts at GitHub
  - [`PUT /api/accounts/{id}` accounts.save](#put-apiaccountsid-accountssave) - Save an account at GitHub
- [Area `auth`](#area-auth)
  - [`GET /api/auth/activity` auth.activity](#get-apiauthactivity-authactivity) - Answers a page of what happened on the account, and the tries to sign in that failed
  - [`GET /api/auth/apikeys` auth.apikeys](#get-apiauthapikeys-authapikeys) - Lists the account's API keys, which a person needs no permission for and an API key needs api\_keys for
  - [`POST /api/auth/apikeys` auth.apikeys.create](#post-apiauthapikeys-authapikeyscreate) - Creates an API key and answers its secret once
  - [`DELETE /api/auth/apikeys/{id}` auth.apikeys.delete](#delete-apiauthapikeysid-authapikeysdelete) - Revokes one of the account's API keys, which a person needs no permission for and an API key needs api\_keys for
  - [`POST /api/auth/apikeys/{id}/pause` auth.apikeys.pause](#post-apiauthapikeysidpause-authapikeyspause) - Switches one of the account's API keys off, with every key below it, until it is resumed
  - [`POST /api/auth/apikeys/{id}/rename` auth.apikeys.rename](#post-apiauthapikeysidrename-authapikeysrename) - Renames one of the account's API keys, which a person needs no permission for and an API key needs api\_keys for
  - [`POST /api/auth/apikeys/{id}/resume` auth.apikeys.resume](#post-apiauthapikeysidresume-authapikeysresume) - Switches a paused API key on again, with the keys below it that were off for its sake
  - [`POST /api/auth/apikeys/{id}/rights` auth.apikeys.rights](#post-apiauthapikeysidrights-authapikeysrights) - Changes what one of the account's API keys may do, without a new secret
  - [`POST /api/auth/apikeys/{id}/rotate` auth.apikeys.rotate](#post-apiauthapikeysidrotate-authapikeysrotate) - Replaces an API key's secret and answers the new one once
  - [`GET /api/auth/apikeys/self` auth.apikeys.self](#get-apiauthapikeysself-authapikeysself) - Answers the API key the request came with\: what it may do and when it ends
  - [`GET /api/auth/browsers` auth.browsers](#get-apiauthbrowsers-authbrowsers) - Lists the browsers the account knows, since the person has signed in on them
  - [`DELETE /api/auth/browsers/{id}` auth.browsers.delete](#delete-apiauthbrowsersid-authbrowsersdelete) - Forgets one of the account's browsers and ends its sessions
  - [`POST /api/auth/browsers/forget-others` auth.browsers.forget\_others](#post-apiauthbrowsersforget-others-authbrowsersforget_others) - Ends every session of the account but the current one, and forgets every browser but its own
  - [`POST /api/auth/login/code` auth.login.code](#post-apiauthlogincode-authlogincode) - Completes a pending sign-in with an authenticator app code or, after a temporary password, answers the step that sets a new credential
  - [`POST /api/auth/login/passkey/begin` auth.login.passkey.begin](#post-apiauthloginpasskeybegin-authloginpasskeybegin) - Starts a passkey sign-in, unless the request's Origin header names another page
  - [`POST /api/auth/login/passkey/finish` auth.login.passkey.finish](#post-apiauthloginpasskeyfinish-authloginpasskeyfinish) - Finishes a passkey sign-in and answers the session
  - [`POST /api/auth/login/password` auth.login.password](#post-apiauthloginpassword-authloginpassword) - Signs in with a password and answers a session or a pending sign-in
  - [`POST /api/auth/login/recovery-code` auth.login.recovery\_code](#post-apiauthloginrecovery-code-authloginrecovery_code) - Checks a recovery code on a pending sign-in and answers the next step\: enrolling a new second factor or, after a temporary password, setting a new credential
  - [`POST /api/auth/login/second-passkey/begin` auth.login.second\_passkey.begin](#post-apiauthloginsecond-passkeybegin-authloginsecond_passkeybegin) - Starts the passkey assertion that completes a pending sign-in, unless the request's Origin header names another page
  - [`POST /api/auth/login/second-passkey/finish` auth.login.second\_passkey.finish](#post-apiauthloginsecond-passkeyfinish-authloginsecond_passkeyfinish) - Finishes the passkey assertion that completes a pending sign-in or, after a temporary password, answers the step that sets a new credential
  - [`POST /api/auth/login/set-passkey/begin` auth.login.set\_passkey.begin](#post-apiauthloginset-passkeybegin-authloginset_passkeybegin) - Starts the passkey registration that replaces a temporary password, unless the request's Origin header names another page
  - [`POST /api/auth/login/set-passkey/finish` auth.login.set\_passkey.finish](#post-apiauthloginset-passkeyfinish-authloginset_passkeyfinish) - Finishes the passkey registration that replaces a temporary password and answers the credential set, with no session
  - [`POST /api/auth/login/set-password` auth.login.set\_password](#post-apiauthloginset-password-authloginset_password) - Sets the password chosen after a temporary password and answers the credential set, with no session, or a pending sign-in
  - [`POST /api/auth/logout` auth.logout](#post-apiauthlogout-authlogout) - Ends the presented session and clears its cookie
  - [`GET /api/auth/me` auth.me](#get-apiauthme-authme) - Answers the signed-in account, its session and its sign-in methods
  - [`GET /api/auth/passkeys` auth.passkeys](#get-apiauthpasskeys-authpasskeys) - Lists the account's passkeys
  - [`POST /api/auth/passkeys/begin` auth.passkeys.begin](#post-apiauthpasskeysbegin-authpasskeysbegin) - Starts registering a new passkey on the account, unless the request's Origin header names another page
  - [`POST /api/auth/passkeys/finish` auth.passkeys.finish](#post-apiauthpasskeysfinish-authpasskeysfinish) - Finishes registering a passkey and answers it with any new recovery code
  - [`POST /api/auth/passkeys/{id}/remove` auth.passkeys.remove](#post-apiauthpasskeysidremove-authpasskeysremove) - Removes one of the account's passkeys
  - [`POST /api/auth/passkeys/{id}/rename` auth.passkeys.rename](#post-apiauthpasskeysidrename-authpasskeysrename) - Renames one of the account's passkeys
  - [`POST /api/auth/password/remove` auth.password.remove](#post-apiauthpasswordremove-authpasswordremove) - Removes the account's password
  - [`POST /api/auth/password/set` auth.password.set](#post-apiauthpasswordset-authpasswordset) - Sets or changes the account's password and answers any new recovery code
  - [`POST /api/auth/pending/passkey/begin` auth.pending.passkey.begin](#post-apiauthpendingpasskeybegin-authpendingpasskeybegin) - Starts the passkey registration a pending sign-in enrols, unless the request's Origin header names another page
  - [`POST /api/auth/pending/passkey/finish` auth.pending.passkey.finish](#post-apiauthpendingpasskeyfinish-authpendingpasskeyfinish) - Finishes a pending sign-in's passkey registration and signs in, or answers a temporary password's replacement set, with no session
  - [`POST /api/auth/pending/totp/begin` auth.pending.totp.begin](#post-apiauthpendingtotpbegin-authpendingtotpbegin) - Draws an authenticator app secret for a pending sign-in to enrol
  - [`POST /api/auth/pending/totp/finish` auth.pending.totp.finish](#post-apiauthpendingtotpfinish-authpendingtotpfinish) - Enrols a pending sign-in's authenticator app with its first code and signs in, or answers a temporary password's replacement set, with no session
  - [`POST /api/auth/profile/set-display-name` auth.profile.set\_display\_name](#post-apiauthprofileset-display-name-authprofileset_display_name) - Updates the signed-in account's profile
  - [`POST /api/auth/recovery-code` auth.recovery\_code](#post-apiauthrecovery-code-authrecovery_code) - Replaces the account's recovery code after a second-factor proof
  - [`GET /api/auth/rights` auth.rights](#get-apiauthrights-authrights) - Lists what people and API keys may do in this app, as a form shows it
  - [`GET /api/auth/security-log` auth.security\_log](#get-apiauthsecurity-log-authsecurity_log) - Answers a page of the security log
  - [`POST /api/auth/session/present` auth.session.present](#post-apiauthsessionpresent-authsessionpresent) - Reports that a page of the current session is open in front of its person, which counts as a use of it
  - [`POST /api/auth/session/renew` auth.session.renew](#post-apiauthsessionrenew-authsessionrenew) - Gives the current session another cookie once its own is an hour old, when the page of somebody using it asks
  - [`GET /api/auth/sessions` auth.sessions](#get-apiauthsessions-authsessions) - Lists the account's sessions
  - [`DELETE /api/auth/sessions/{id}` auth.sessions.delete](#delete-apiauthsessionsid-authsessionsdelete) - Ends one of the account's sessions
  - [`POST /api/auth/sessions/{id}/rename` auth.sessions.rename](#post-apiauthsessionsidrename-authsessionsrename) - Renames one of the account's sessions
  - [`POST /api/auth/sessions/revoke-others` auth.sessions.revoke\_others](#post-apiauthsessionsrevoke-others-authsessionsrevoke_others) - Ends every session of the account but the current one
  - [`POST /api/auth/setup/password` auth.setup.password](#post-apiauthsetuppassword-authsetuppassword) - Creates the first account with a password and answers a session or a pending sign-in
  - [`GET /api/auth/state` auth.state](#get-apiauthstate-authstate) - Answers what the sign-in screen offers\: setup, the sign-in methods and what needs HTTPS
  - [`POST /api/auth/stepup/code` auth.stepup.code](#post-apiauthstepupcode-authstepupcode) - Steps up the current session with an authenticator app code
  - [`POST /api/auth/stepup/passkey/begin` auth.stepup.passkey.begin](#post-apiauthstepuppasskeybegin-authstepuppasskeybegin) - Starts the passkey assertion that steps up the current session, unless the request's Origin header names another page
  - [`POST /api/auth/stepup/passkey/finish` auth.stepup.passkey.finish](#post-apiauthstepuppasskeyfinish-authstepuppasskeyfinish) - Finishes the passkey assertion that steps up the current session
  - [`POST /api/auth/stepup/password` auth.stepup.password](#post-apiauthstepuppassword-authstepuppassword) - Steps up the current session with the account's password, and a code of the authenticator app beside it for whoever has one
  - [`POST /api/auth/totp/begin` auth.totp.begin](#post-apiauthtotpbegin-authtotpbegin) - Draws a new authenticator app secret for the account to enrol
  - [`POST /api/auth/totp/finish` auth.totp.finish](#post-apiauthtotpfinish-authtotpfinish) - Enrols or replaces the account's authenticator app and answers any new recovery code
  - [`POST /api/auth/totp/remove` auth.totp.remove](#post-apiauthtotpremove-authtotpremove) - Removes the account's authenticator app
  - [`GET /api/auth/webauthn/signals` auth.webauthn.signals](#get-apiauthwebauthnsignals-authwebauthnsignals) - Answers the passkeys and user details the browser's WebAuthn signal calls report
  - [`GET /.well-known/change-password` auth.well\_known.change\_password](#get-well-knownchange-password-authwell_knownchange_password) - Redirects a password manager to the app's change-password page
  - [`GET /.well-known/passkey-endpoints` auth.well\_known.passkey\_endpoints](#get-well-knownpasskey-endpoints-authwell_knownpasskey_endpoints) - Answers a credential manager the app's passkey pages and the algorithms a registration offers while passkeys work
- [Area `backups`](#area-backups)
  - [`GET /api/backups/attempts/{attempt}` backups.attempts.get](#get-apibackupsattemptsattempt-backupsattemptsget) - Read how an attempt went
  - [`POST /api/backups/back` backups.back](#post-apibackupsback-backupsback) - Go back to an earlier state
  - [`GET /api/backups/folders` backups.folders](#get-apibackupsfolders-backupsfolders) - Read the folders to choose from
  - [`POST /api/backups/make` backups.make](#post-apibackupsmake-backupsmake) - Make a backup now
  - [`POST /api/backups/move` backups.move](#post-apibackupsmove-backupsmove) - Choose the folder for the backups
  - [`GET /api/backups/replaced` backups.replaced](#get-apibackupsreplaced-backupsreplaced) - Read the earlier states of the app
  - [`POST /api/backups/restore` backups.restore](#post-apibackupsrestore-backupsrestore) - Bring a backup back
  - [`GET /api/backups/runs` backups.runs](#get-apibackupsruns-backupsruns) - Read which backups there are
  - [`DELETE /api/backups/runs/{run}` backups.runs.delete](#delete-apibackupsrunsrun-backupsrunsdelete) - Delete a backup
  - [`POST /api/backups/settings` backups.settings](#post-apibackupssettings-backupssettings) - Bring back the settings of a backup alone
  - [`GET /api/backups/state` backups.state](#get-apibackupsstate-backupsstate) - Read how the backups stand
  - [`POST /api/backups/withdraw` backups.withdraw](#post-apibackupswithdraw-backupswithdraw) - Take back what waits for the restart
- [Area `connections`](#area-connections)
  - [`POST /api/connections/finish-app` connections.finish\_app](#post-apiconnectionsfinish-app-connectionsfinish_app) - Take over a new GitHub App
  - [`GET /api/connections/{key}` connections.get](#get-apiconnectionskey-connectionsget) - Read a key for GitHub
  - [`GET /api/connections` connections.list](#get-apiconnections-connectionslist) - List the keys for GitHub
  - [`POST /api/connections/{key}/refresh` connections.refresh](#post-apiconnectionskeyrefresh-connectionsrefresh) - Read what a key reaches
  - [`POST /api/connections/start-app` connections.start\_app](#post-apiconnectionsstart-app-connectionsstart_app) - Begin to make a GitHub App
  - [`POST /api/connections/{key}/take-account` connections.take\_account](#post-apiconnectionskeytake-account-connectionstake_account) - Serve an account with this key
  - [`POST /api/connections/take-over` connections.take\_over](#post-apiconnectionstake-over-connectionstake_over) - Work with a scale set that manade did not make
  - [`POST /api/connections/take-over-all` connections.take\_over\_all](#post-apiconnectionstake-over-all-connectionstake_over_all) - Work with everything that is in the way
- [Area `document`](#area-document)
  - [`GET /.well-known/api-catalog` document.api\_catalog](#get-well-knownapi-catalog-documentapi_catalog) - Read the API catalog
  - [`GET /api/openapi.json` document.get](#get-apiopenapijson-documentget) - Read the API document
  - [`GET /api/reference` document.reference](#get-apireference-documentreference) - Read the API reference
  - [`GET /api/version` document.version](#get-apiversion-documentversion) - Read the API version
- [Area `forge`](#area-forge)
  - [`POST /api/forges/connect` forge.connect](#post-apiforgesconnect-forgeconnect) - Save a tested connection
  - [`DELETE /api/forges/{key}` forge.delete](#delete-apiforgeskey-forgedelete) - Remove a connection
  - [`POST /api/forges/test` forge.test](#post-apiforgestest-forgetest) - Test a connection
- [Area `hosts`](#area-hosts)
  - [`POST /api/hosts/{name}/apply-now` hosts.apply\_now](#post-apihostsnameapply-now-hostsapply_now) - Apply a machine's settings now
  - [`GET /api/hosts/{name}/broken` hosts.broken](#get-apihostsnamebroken-hostsbroken) - List a machine's runners that broke without a job
  - [`GET /api/hosts/{name}/broken/{id}/diagnostics` hosts.broken.diagnostics](#get-apihostsnamebrokeniddiagnostics-hostsbrokendiagnostics) - Read what GitHub's runner wrote before it broke
  - [`GET /api/hosts/{name}/broken/{id}/log` hosts.broken.log](#get-apihostsnamebrokenidlog-hostsbrokenlog) - Read the end of a broken runner's log
  - [`POST /api/hosts/{name}/cancel-join` hosts.cancel\_join](#post-apihostsnamecancel-join-hostscancel_join) - End a machine's join code
  - [`POST /api/hosts` hosts.create](#post-apihosts-hostscreate) - Add a machine
  - [`DELETE /api/hosts/{name}` hosts.delete](#delete-apihostsname-hostsdelete) - Take a machine away
  - [`GET /api/hosts/{name}/events` hosts.events](#get-apihostsnameevents-hostsevents) - List what happened to a machine
  - [`GET /api/hosts/{name}` hosts.get](#get-apihostsname-hostsget) - Read a machine
  - [`POST /api/hosts/{name}/join` hosts.join](#post-apihostsnamejoin-hostsjoin) - Make a join code for a machine
  - [`GET /api/hosts` hosts.list](#get-apihosts-hostslist) - List the machines
  - [`POST /api/hosts/{name}/pause` hosts.pause](#post-apihostsnamepause-hostspause) - Pause a machine
  - [`POST /api/hosts/{name}/resume` hosts.resume](#post-apihostsnameresume-hostsresume) - Have a machine take jobs again
  - [`PUT /api/hosts/{name}` hosts.save](#put-apihostsname-hostssave) - Save a machine's settings
  - [`POST /api/hosts/{name}/test` hosts.test](#post-apihostsnametest-hoststest) - Test what a machine's jobs can reach
  - [`GET /api/hosts/{name}/tests` hosts.tests](#get-apihostsnametests-hoststests) - List a machine's tests
  - [`GET /api/hosts/{name}/tests/{id}` hosts.tests.get](#get-apihostsnametestsid-hoststestsget) - Read a test of a machine
- [Area `jobs`](#area-jobs)
  - [`POST /api/jobs/{id}/cancel` jobs.cancel](#post-apijobsidcancel-jobscancel) - End a job
  - [`GET /api/jobs/{id}` jobs.get](#get-apijobsid-jobsget) - Read a job that runs or waits
  - [`GET /api/jobs` jobs.list](#get-apijobs-jobslist) - List the jobs that run or wait
- [Area `journal`](#area-journal)
  - [`GET /api/journal` journal.list](#get-apijournal-journallist) - List who did what
- [Area `lists`](#area-lists)
  - [`GET /api/lists/live` lists.live](#get-apilistslive-listslive) - Hear when a list changes
  - [`GET /api/lists/now` lists.now](#get-apilistsnow-listsnow) - Ask at which version lists are
- [Area `profiles`](#area-profiles)
  - [`POST /api/profiles` profiles.create](#post-apiprofiles-profilescreate) - Add a kind of job
  - [`DELETE /api/profiles/{name}` profiles.delete](#delete-apiprofilesname-profilesdelete) - Take a kind of job away
  - [`GET /api/profiles/{name}` profiles.get](#get-apiprofilesname-profilesget) - Read a kind of job
  - [`GET /api/profiles` profiles.list](#get-apiprofiles-profileslist) - List the kinds of job
  - [`POST /api/profiles/{name}/pull` profiles.pull](#post-apiprofilesnamepull-profilespull) - Look for a newer image
  - [`PUT /api/profiles/{name}` profiles.save](#put-apiprofilesname-profilessave) - Save a kind of job
- [Area `repositories`](#area-repositories)
  - [`GET /api/repositories/{id}` repositories.get](#get-apirepositoriesid-repositoriesget) - Read a repository
  - [`GET /api/repositories` repositories.list](#get-apirepositories-repositorieslist) - List the repositories
  - [`PUT /api/repositories/{id}` repositories.save](#put-apirepositoriesid-repositoriessave) - Save a repository
  - [`POST /api/repositories/save-many` repositories.save\_many](#post-apirepositoriessave-many-repositoriessave_many) - Save several repositories
  - [`POST /api/repositories/{id}/stop-now` repositories.stop\_now](#post-apirepositoriesidstop-now-repositoriesstop_now) - End the last jobs of a repository
- [Area `runs`](#area-runs)
  - [`GET /api/runs/{id}/blocked` runs.blocked](#get-apirunsidblocked-runsblocked) - List the names that a job was kept from
  - [`POST /api/runs/clear` runs.clear](#post-apirunsclear-runsclear) - Delete finished jobs
  - [`GET /api/runs/{id}/diagnostics` runs.diagnostics](#get-apirunsiddiagnostics-runsdiagnostics) - Read what GitHub's runner wrote about a failed job
  - [`GET /api/runs/{id}` runs.get](#get-apirunsid-runsget) - Read a finished job
  - [`GET /api/runs` runs.list](#get-apiruns-runslist) - List the finished jobs
  - [`GET /api/runs/{id}/log` runs.log](#get-apirunsidlog-runslog) - Read the end of a failed job's log
- [Area `settings`](#area-settings)
  - [`GET /api/settings/backups` settings.backups.get](#get-apisettingsbackups-settingsbackupsget) - Read the settings Backups
  - [`PUT /api/settings/backups` settings.backups.save](#put-apisettingsbackups-settingsbackupssave) - Save the settings Backups
  - [`POST /api/settings/backups/check` settings.backups.save.check](#post-apisettingsbackupscheck-settingsbackupssavecheck) - Check settings.backups.save
  - [`GET /api/settings/changes` settings.changes](#get-apisettingschanges-settingschanges) - Page through the history of the settings
  - [`POST /api/settings/confirm` settings.confirm](#post-apisettingsconfirm-settingsconfirm) - Say that the settings are right
  - [`GET /api/settings/export` settings.export](#get-apisettingsexport-settingsexport) - Take the settings away as a file
  - [`GET /api/settings/general` settings.general.get](#get-apisettingsgeneral-settingsgeneralget) - Read the settings General
  - [`PUT /api/settings/general` settings.general.save](#put-apisettingsgeneral-settingsgeneralsave) - Save the settings General
  - [`POST /api/settings/general/check` settings.general.save.check](#post-apisettingsgeneralcheck-settingsgeneralsavecheck) - Check settings.general.save
  - [`GET /api/settings/history` settings.history.get](#get-apisettingshistory-settingshistoryget) - Read the settings History
  - [`PUT /api/settings/history` settings.history.save](#put-apisettingshistory-settingshistorysave) - Save the settings History
  - [`POST /api/settings/history/check` settings.history.save.check](#post-apisettingshistorycheck-settingshistorysavecheck) - Check settings.history.save
  - [`POST /api/settings/import` settings.import](#post-apisettingsimport-settingsimport) - Bring a file of settings in
  - [`POST /api/settings/import/check` settings.import.check](#post-apisettingsimportcheck-settingsimportcheck) - Say what a file of settings would change
  - [`GET /api/settings/installation` settings.installation.get](#get-apisettingsinstallation-settingsinstallationget) - Read the settings This installation
  - [`PUT /api/settings/installation` settings.installation.save](#put-apisettingsinstallation-settingsinstallationsave) - Save the settings This installation
  - [`POST /api/settings/installation/check` settings.installation.save.check](#post-apisettingsinstallationcheck-settingsinstallationsavecheck) - Check settings.installation.save
  - [`GET /api/settings/log` settings.log.get](#get-apisettingslog-settingslogget) - Read the settings Log
  - [`PUT /api/settings/log` settings.log.save](#put-apisettingslog-settingslogsave) - Save the settings Log
  - [`POST /api/settings/log/check` settings.log.save.check](#post-apisettingslogcheck-settingslogsavecheck) - Check settings.log.save
  - [`GET /api/settings/pool` settings.pool.get](#get-apisettingspool-settingspoolget) - Read the settings Pool
  - [`PUT /api/settings/pool` settings.pool.save](#put-apisettingspool-settingspoolsave) - Save the settings Pool
  - [`POST /api/settings/pool/check` settings.pool.save.check](#post-apisettingspoolcheck-settingspoolsavecheck) - Check settings.pool.save
  - [`GET /api/settings/sections` settings.sections](#get-apisettingssections-settingssections) - List the sections of the settings
- [Area `signin`](#area-signin)
  - [`GET /api/signin/address` signin.address.get](#get-apisigninaddress-signinaddressget) - Read the settings Address
  - [`PUT /api/signin/address` signin.address.save](#put-apisigninaddress-signinaddresssave) - Save the settings Address
  - [`POST /api/signin/address/check` signin.address.save.check](#post-apisigninaddresscheck-signinaddresssavecheck) - Check signin.address.save
  - [`GET /api/signin/changes` signin.changes](#get-apisigninchanges-signinchanges) - Page through the history of the settings
  - [`GET /api/signin/export` signin.export](#get-apisigninexport-signinexport) - Take the settings away as a file
  - [`GET /api/signin/factors` signin.factors.get](#get-apisigninfactors-signinfactorsget) - Read the settings How people sign in
  - [`PUT /api/signin/factors` signin.factors.save](#put-apisigninfactors-signinfactorssave) - Save the settings How people sign in
  - [`POST /api/signin/factors/check` signin.factors.save.check](#post-apisigninfactorscheck-signinfactorssavecheck) - Check signin.factors.save
  - [`POST /api/signin/import` signin.import](#post-apisigninimport-signinimport) - Bring a file of settings in
  - [`GET /api/signin/reach` signin.reach.get](#get-apisigninreach-signinreachget) - Read the settings Proxies, certificate and monitoring
  - [`PUT /api/signin/reach` signin.reach.save](#put-apisigninreach-signinreachsave) - Save the settings Proxies, certificate and monitoring
  - [`POST /api/signin/reach/check` signin.reach.save.check](#post-apisigninreachcheck-signinreachsavecheck) - Check signin.reach.save
  - [`GET /api/signin/sections` signin.sections](#get-apisigninsections-signinsections) - List the sections of the settings
  - [`GET /api/signin/stay` signin.stay.get](#get-apisigninstay-signinstayget) - Read the settings How long somebody stays signed in
  - [`PUT /api/signin/stay` signin.stay.save](#put-apisigninstay-signinstaysave) - Save the settings How long somebody stays signed in
  - [`POST /api/signin/stay/check` signin.stay.save.check](#post-apisigninstaycheck-signinstaysavecheck) - Check signin.stay.save
- [Area `stats`](#area-stats)
  - [`GET /api/stats/days` stats.days](#get-apistatsdays-statsdays) - Count the finished jobs day by day
  - [`GET /api/stats/jobs` stats.jobs](#get-apistatsjobs-statsjobs) - Count the finished jobs of each job
- [Area `status`](#area-status)
  - [`GET /api/status/codes/all` status.codes.all](#get-apistatuscodesall-statuscodesall) - List what can be wrong
  - [`GET /api/status` status.get](#get-apistatus-statusget) - Read what is wrong now
- [Errors](#errors)
- [Shapes](#shapes)
  - [Shape `AccountDetail`](#shape-accountdetail)
  - [Shape `AccountView`](#shape-accountview)
  - [Shape `ActivityEntryView`](#shape-activityentryview)
  - [Shape `ActivityView`](#shape-activityview)
  - [Shape `Address`](#shape-address)
  - [Shape `AddressInput`](#shape-addressinput)
  - [Shape `Allow`](#shape-allow)
  - [Shape `AllowInput`](#shape-allowinput)
  - [Shape `AppAt`](#shape-appat)
  - [Shape `AppForm`](#shape-appform)
  - [Shape `AppMade`](#shape-appmade)
  - [Shape `AppRequest`](#shape-apprequest)
  - [Shape `Architecture`](#shape-architecture)
  - [Shape `Asked`](#shape-asked)
  - [Shape `Attempt`](#shape-attempt)
  - [Shape `AuthenticationResponseJSON`](#shape-authenticationresponsejson)
  - [Shape `AuthenticatorAssertionResponseJSON`](#shape-authenticatorassertionresponsejson)
  - [Shape `AuthenticatorAttestationResponseJSON`](#shape-authenticatorattestationresponsejson)
  - [Shape `Back`](#shape-back)
  - [Shape `BackupChange`](#shape-backupchange)
  - [Shape `BackupCondition`](#shape-backupcondition)
  - [Shape `BinsFrame`](#shape-binsframe)
  - [Shape `BlockedNames`](#shape-blockednames)
  - [Shape `BrokenRunner`](#shape-brokenrunner)
  - [Shape `BrowserView`](#shape-browserview)
  - [Shape `CapsDetail`](#shape-capsdetail)
  - [Shape `CeremonyResponse`](#shape-ceremonyresponse)
  - [Shape `Change`](#shape-change)
  - [Shape `ChangedTable`](#shape-changedtable)
  - [Shape `CheckAnswer`](#shape-checkanswer)
  - [Shape `Checked`](#shape-checked)
  - [Shape `CheckedField`](#shape-checkedfield)
  - [Shape `CheckedFile`](#shape-checkedfile)
  - [Shape `CheckedWarning`](#shape-checkedwarning)
  - [Shape `ClearRuns`](#shape-clearruns)
  - [Shape `ClosedValue`](#shape-closedvalue)
  - [Shape `Code`](#shape-code)
  - [Shape `CodeRequest`](#shape-coderequest)
  - [Shape `Condition`](#shape-condition)
  - [Shape `ConditionCode`](#shape-conditioncode)
  - [Shape `Connection`](#shape-connection)
  - [Shape `ConnectionAccount`](#shape-connectionaccount)
  - [Shape `ConnectionKind`](#shape-connectionkind)
  - [Shape `ConnectionView`](#shape-connectionview)
  - [Shape `Container`](#shape-container)
  - [Shape `ContainerInput`](#shape-containerinput)
  - [Shape `CredentialParameter`](#shape-credentialparameter)
  - [Shape `CredentialSetResponse`](#shape-credentialsetresponse)
  - [Shape `CurrentSessionView`](#shape-currentsessionview)
  - [Shape `DayStats`](#shape-daystats)
  - [Shape `Doer`](#shape-doer)
  - [Shape `DoerKind`](#shape-doerkind)
  - [Shape `DraftRequest_Connection`](#shape-draftrequest_connection)
  - [Shape `Effect`](#shape-effect)
  - [Shape `Egress`](#shape-egress)
  - [Shape `EgressInput`](#shape-egressinput)
  - [Shape `EnrolledResponse`](#shape-enrolledresponse)
  - [Shape `EnrolmentOutcome`](#shape-enrolmentoutcome)
  - [Shape `Envelope`](#shape-envelope)
  - [Shape `Envelope.account_mismatch`](#shape-envelopeaccount_mismatch)
  - [Shape `Envelope.account_not_reached`](#shape-envelopeaccount_not_reached)
  - [Shape `Envelope.app_key_lost`](#shape-envelopeapp_key_lost)
  - [Shape `Envelope.app_not_fetched`](#shape-envelopeapp_not_fetched)
  - [Shape `Envelope.connection_account_changed`](#shape-envelopeconnection_account_changed)
  - [Shape `Envelope.connection_changed`](#shape-envelopeconnection_changed)
  - [Shape `Envelope.connection_invalid`](#shape-envelopeconnection_invalid)
  - [Shape `Envelope.connection_refused`](#shape-envelopeconnection_refused)
  - [Shape `Envelope.forge_caps_insufficient`](#shape-envelopeforge_caps_insufficient)
  - [Shape `Envelope.forge_device_denied`](#shape-envelopeforge_device_denied)
  - [Shape `Envelope.forge_device_pending`](#shape-envelopeforge_device_pending)
  - [Shape `Envelope.forge_refused`](#shape-envelopeforge_refused)
  - [Shape `Envelope.grant_consumed`](#shape-envelopegrant_consumed)
  - [Shape `Envelope.host_in_use`](#shape-envelopehost_in_use)
  - [Shape `Envelope.host_name_in_use`](#shape-envelopehost_name_in_use)
  - [Shape `Envelope.outcome_unknown`](#shape-envelopeoutcome_unknown)
  - [Shape `Envelope.profile_in_use`](#shape-envelopeprofile_in_use)
  - [Shape `Envelope.profile_name_in_use`](#shape-envelopeprofile_name_in_use)
  - [Shape `Envelope.reconnect_required`](#shape-envelopereconnect_required)
  - [Shape `Envelope.wire_mismatch`](#shape-envelopewire_mismatch)
  - [Shape `EnvelopeField`](#shape-envelopefield)
  - [Shape `EnvelopeRange`](#shape-enveloperange)
  - [Shape `Evidence`](#shape-evidence)
  - [Shape `EvidenceSource`](#shape-evidencesource)
  - [Shape `FactKind`](#shape-factkind)
  - [Shape `FactSpec`](#shape-factspec)
  - [Shape `FactorRemovalRequest`](#shape-factorremovalrequest)
  - [Shape `Factors`](#shape-factors)
  - [Shape `FactorsInput`](#shape-factorsinput)
  - [Shape `Facts`](#shape-facts)
  - [Shape `FailedTriesView`](#shape-failedtriesview)
  - [Shape `Fault`](#shape-fault)
  - [Shape `File`](#shape-file)
  - [Shape `FinishApp`](#shape-finishapp)
  - [Shape `Folder`](#shape-folder)
  - [Shape `Folders`](#shape-folders)
  - [Shape `FrameAxis`](#shape-frameaxis)
  - [Shape `FrameNote`](#shape-framenote)
  - [Shape `FrameRef`](#shape-frameref)
  - [Shape `FrameSeries`](#shape-frameseries)
  - [Shape `FrameType`](#shape-frametype)
  - [Shape `GeneralSettings`](#shape-generalsettings)
  - [Shape `GeneralSettingsInput`](#shape-generalsettingsinput)
  - [Shape `GitHubAccountSettings`](#shape-githubaccountsettings)
  - [Shape `GitHubAccountSettingsInput`](#shape-githubaccountsettingsinput)
  - [Shape `GitHubAccountView`](#shape-githubaccountview)
  - [Shape `History`](#shape-history)
  - [Shape `HistoryInput`](#shape-historyinput)
  - [Shape `HostCheck`](#shape-hostcheck)
  - [Shape `HostCondition`](#shape-hostcondition)
  - [Shape `HostEvent`](#shape-hostevent)
  - [Shape `HostEventKind`](#shape-hosteventkind)
  - [Shape `HostLimits`](#shape-hostlimits)
  - [Shape `HostOffers`](#shape-hostoffers)
  - [Shape `HostOffers.hosts.apply_now`](#shape-hostoffershostsapply_now)
  - [Shape `HostOffers.hosts.cancel_join`](#shape-hostoffershostscancel_join)
  - [Shape `HostOffers.hosts.delete`](#shape-hostoffershostsdelete)
  - [Shape `HostOffers.hosts.pause`](#shape-hostoffershostspause)
  - [Shape `HostOffers.hosts.resume`](#shape-hostoffershostsresume)
  - [Shape `HostOffers.hosts.test`](#shape-hostoffershoststest)
  - [Shape `HostRefusal`](#shape-hostrefusal)
  - [Shape `HostSettings`](#shape-hostsettings)
  - [Shape `HostSettingsInput`](#shape-hostsettingsinput)
  - [Shape `HostState`](#shape-hoststate)
  - [Shape `HostTest`](#shape-hosttest)
  - [Shape `HostTestCheck`](#shape-hosttestcheck)
  - [Shape `HostTestView`](#shape-hosttestview)
  - [Shape `HostView`](#shape-hostview)
  - [Shape `HostWait`](#shape-hostwait)
  - [Shape `HostWaitReason`](#shape-hostwaitreason)
  - [Shape `Imported`](#shape-imported)
  - [Shape `InUse`](#shape-inuse)
  - [Shape `Installation`](#shape-installation)
  - [Shape `InstallationInput`](#shape-installationinput)
  - [Shape `JobCounts`](#shape-jobcounts)
  - [Shape `JobOffers`](#shape-joboffers)
  - [Shape `JobOffers.jobs.cancel`](#shape-joboffersjobscancel)
  - [Shape `JobState`](#shape-jobstate)
  - [Shape `JobStats`](#shape-jobstats)
  - [Shape `JobUsage`](#shape-jobusage)
  - [Shape `JobView`](#shape-jobview)
  - [Shape `JobWait`](#shape-jobwait)
  - [Shape `JoinCode`](#shape-joincode)
  - [Shape `JournalLine`](#shape-journalline)
  - [Shape `KeyCreatedResponse`](#shape-keycreatedresponse)
  - [Shape `KeyRightsRequest`](#shape-keyrightsrequest)
  - [Shape `KeyView`](#shape-keyview)
  - [Shape `Leaving`](#shape-leaving)
  - [Shape `Level`](#shape-level)
  - [Shape `List_BrokenRunner`](#shape-list_brokenrunner)
  - [Shape `List_Change`](#shape-list_change)
  - [Shape `List_ConnectionView`](#shape-list_connectionview)
  - [Shape `List_GitHubAccountView`](#shape-list_githubaccountview)
  - [Shape `List_HostTest`](#shape-list_hosttest)
  - [Shape `List_HostView`](#shape-list_hostview)
  - [Shape `List_ProfileView`](#shape-list_profileview)
  - [Shape `ListsWord`](#shape-listsword)
  - [Shape `Log`](#shape-log)
  - [Shape `LogActorView`](#shape-logactorview)
  - [Shape `LogClassView`](#shape-logclassview)
  - [Shape `LogEntryView`](#shape-logentryview)
  - [Shape `LogFormat`](#shape-logformat)
  - [Shape `LogInput`](#shape-loginput)
  - [Shape `LogLevel`](#shape-loglevel)
  - [Shape `LogOrder`](#shape-logorder)
  - [Shape `LoginRequest`](#shape-loginrequest)
  - [Shape `MeResponse`](#shape-meresponse)
  - [Shape `MethodsView`](#shape-methodsview)
  - [Shape `Mount`](#shape-mount)
  - [Shape `MountInput`](#shape-mountinput)
  - [Shape `Move`](#shape-move)
  - [Shape `NameRequest`](#shape-namerequest)
  - [Shape `Network`](#shape-network)
  - [Shape `NetworkInput`](#shape-networkinput)
  - [Shape `NewApp`](#shape-newapp)
  - [Shape `NewHost`](#shape-newhost)
  - [Shape `NewKeyRequest`](#shape-newkeyrequest)
  - [Shape `NewProfile`](#shape-newprofile)
  - [Shape `NoSecrets`](#shape-nosecrets)
  - [Shape `NotReached`](#shape-notreached)
  - [Shape `Outcome`](#shape-outcome)
  - [Shape `Owner`](#shape-owner)
  - [Shape `OwnerKind`](#shape-ownerkind)
  - [Shape `PasskeyCapabilities`](#shape-passkeycapabilities)
  - [Shape `PasskeyEndpointsResponse`](#shape-passkeyendpointsresponse)
  - [Shape `PasskeyRegisteredResponse`](#shape-passkeyregisteredresponse)
  - [Shape `PasskeySignalAccepted`](#shape-passkeysignalaccepted)
  - [Shape `PasskeySignalUser`](#shape-passkeysignaluser)
  - [Shape `PasskeySignals`](#shape-passkeysignals)
  - [Shape `PasskeySignedInResponse`](#shape-passkeysignedinresponse)
  - [Shape `PasskeyStepOutcome`](#shape-passkeystepoutcome)
  - [Shape `PasskeyView`](#shape-passkeyview)
  - [Shape `PasswordChangeRequest`](#shape-passwordchangerequest)
  - [Shape `PasswordLengthView`](#shape-passwordlengthview)
  - [Shape `PasswordRemoveRequest`](#shape-passwordremoverequest)
  - [Shape `PasswordRequest`](#shape-passwordrequest)
  - [Shape `Past`](#shape-past)
  - [Shape `Pending`](#shape-pending)
  - [Shape `PendingTOTPBeginResponse`](#shape-pendingtotpbeginresponse)
  - [Shape `Pool`](#shape-pool)
  - [Shape `PoolInput`](#shape-poolinput)
  - [Shape `ProbeRequest`](#shape-proberequest)
  - [Shape `Profile`](#shape-profile)
  - [Shape `ProfileFault`](#shape-profilefault)
  - [Shape `ProfileImage`](#shape-profileimage)
  - [Shape `ProfileInput`](#shape-profileinput)
  - [Shape `ProfileOffers`](#shape-profileoffers)
  - [Shape `ProfileOffers.profiles.delete`](#shape-profileoffersprofilesdelete)
  - [Shape `ProfileOffers.profiles.pull`](#shape-profileoffersprofilespull)
  - [Shape `ProfileRequest`](#shape-profilerequest)
  - [Shape `ProfileState`](#shape-profilestate)
  - [Shape `ProfileView`](#shape-profileview)
  - [Shape `Protocol`](#shape-protocol)
  - [Shape `RangeUnit`](#shape-rangeunit)
  - [Shape `Reach`](#shape-reach)
  - [Shape `ReachInput`](#shape-reachinput)
  - [Shape `ReachedAccount`](#shape-reachedaccount)
  - [Shape `Read`](#shape-read)
  - [Shape `ReadState`](#shape-readstate)
  - [Shape `Reading`](#shape-reading)
  - [Shape `RecoveryCodeIssuedResponse`](#shape-recoverycodeissuedresponse)
  - [Shape `RecoveryCodeResponse`](#shape-recoverycoderesponse)
  - [Shape `Refused`](#shape-refused)
  - [Shape `RegistrationResponseJSON`](#shape-registrationresponsejson)
  - [Shape `RemoveResult`](#shape-removeresult)
  - [Shape `Replaced`](#shape-replaced)
  - [Shape `Replacer`](#shape-replacer)
  - [Shape `RepositoryItem`](#shape-repositoryitem)
  - [Shape `RepositoryName`](#shape-repositoryname)
  - [Shape `RepositoryOffers`](#shape-repositoryoffers)
  - [Shape `RepositoryOffers.repositories.stop_now`](#shape-repositoryoffersrepositoriesstop_now)
  - [Shape `RepositorySettings`](#shape-repositorysettings)
  - [Shape `RepositorySettingsInput`](#shape-repositorysettingsinput)
  - [Shape `RepositoryState`](#shape-repositorystate)
  - [Shape `RepositoryView`](#shape-repositoryview)
  - [Shape `Resources`](#shape-resources)
  - [Shape `Restore`](#shape-restore)
  - [Shape `Right`](#shape-right)
  - [Shape `RightView`](#shape-rightview)
  - [Shape `Room`](#shape-room)
  - [Shape `RoomInput`](#shape-roominput)
  - [Shape `Rows_HostEvent`](#shape-rows_hostevent)
  - [Shape `Rows_JobStats`](#shape-rows_jobstats)
  - [Shape `Rows_JobView`](#shape-rows_jobview)
  - [Shape `Rows_JournalLine`](#shape-rows_journalline)
  - [Shape `Rows_RepositoryView`](#shape-rows_repositoryview)
  - [Shape `Rows_RunView`](#shape-rows_runview)
  - [Shape `Run`](#shape-run)
  - [Shape `RunLeft`](#shape-runleft)
  - [Shape `RunResult`](#shape-runresult)
  - [Shape `RunUsage`](#shape-runusage)
  - [Shape `RunView`](#shape-runview)
  - [Shape `RunnerGroups`](#shape-runnergroups)
  - [Shape `Runs`](#shape-runs)
  - [Shape `RunsCleared`](#shape-runscleared)
  - [Shape `SaveGitHubAccount`](#shape-savegithubaccount)
  - [Shape `SaveHost`](#shape-savehost)
  - [Shape `SaveProfile`](#shape-saveprofile)
  - [Shape `SaveRepositories`](#shape-saverepositories)
  - [Shape `SaveRepository`](#shape-saverepository)
  - [Shape `SaveRequest_Connection`](#shape-saverequest_connection)
  - [Shape `SaveResult`](#shape-saveresult)
  - [Shape `Save_Address_NoSecrets`](#shape-save_address_nosecrets)
  - [Shape `Save_Factors_NoSecrets`](#shape-save_factors_nosecrets)
  - [Shape `Save_GeneralSettings_NoSecrets`](#shape-save_generalsettings_nosecrets)
  - [Shape `Save_History_NoSecrets`](#shape-save_history_nosecrets)
  - [Shape `Save_Installation_NoSecrets`](#shape-save_installation_nosecrets)
  - [Shape `Save_Log_NoSecrets`](#shape-save_log_nosecrets)
  - [Shape `Save_Pool_NoSecrets`](#shape-save_pool_nosecrets)
  - [Shape `Save_Reach_NoSecrets`](#shape-save_reach_nosecrets)
  - [Shape `Save_Settings_NoSecrets`](#shape-save_settings_nosecrets)
  - [Shape `Save_Stay_NoSecrets`](#shape-save_stay_nosecrets)
  - [Shape `Saved`](#shape-saved)
  - [Shape `SavedRepositories`](#shape-savedrepositories)
  - [Shape `SecondFactorProof`](#shape-secondfactorproof)
  - [Shape `SecretState`](#shape-secretstate)
  - [Shape `SectionEffect`](#shape-sectioneffect)
  - [Shape `SectionLoss`](#shape-sectionloss)
  - [Shape `SectionState`](#shape-sectionstate)
  - [Shape `Sections`](#shape-sections)
  - [Shape `SecurityLogView`](#shape-securitylogview)
  - [Shape `SeriesFrame`](#shape-seriesframe)
  - [Shape `SessionRenewedResponse`](#shape-sessionrenewedresponse)
  - [Shape `SessionView`](#shape-sessionview)
  - [Shape `SetPasswordRequest`](#shape-setpasswordrequest)
  - [Shape `Settings`](#shape-settings)
  - [Shape `SettingsInput`](#shape-settingsinput)
  - [Shape `SettingsOf`](#shape-settingsof)
  - [Shape `SetupPasswordRequest`](#shape-setuppasswordrequest)
  - [Shape `SignInOutcome`](#shape-signinoutcome)
  - [Shape `SignedInResponse`](#shape-signedinresponse)
  - [Shape `SplitBy`](#shape-splitby)
  - [Shape `State`](#shape-state)
  - [Shape `StateResponse`](#shape-stateresponse)
  - [Shape `StatusView`](#shape-statusview)
  - [Shape `Stay`](#shape-stay)
  - [Shape `StayInput`](#shape-stayinput)
  - [Shape `StepUpCodeRequest`](#shape-stepupcoderequest)
  - [Shape `Support`](#shape-support)
  - [Shape `SupportEntry`](#shape-supportentry)
  - [Shape `TOTPBeginResponse`](#shape-totpbeginresponse)
  - [Shape `TOTPFinishRequest`](#shape-totpfinishrequest)
  - [Shape `TOTPView`](#shape-totpview)
  - [Shape `TakeAccount`](#shape-takeaccount)
  - [Shape `TakeOver`](#shape-takeover)
  - [Shape `TakenKind`](#shape-takenkind)
  - [Shape `TakenOver`](#shape-takenover)
  - [Shape `TestResult`](#shape-testresult)
  - [Shape `TicketRequest`](#shape-ticketrequest)
  - [Shape `Times`](#shape-times)
  - [Shape `Tmpfs`](#shape-tmpfs)
  - [Shape `TmpfsInput`](#shape-tmpfsinput)
  - [Shape `TokenKind`](#shape-tokenkind)
  - [Shape `TokenResult`](#shape-tokenresult)
  - [Shape `Trouble`](#shape-trouble)
  - [Shape `Upstream`](#shape-upstream)
  - [Shape `Variable`](#shape-variable)
  - [Shape `VariableState`](#shape-variablestate)
  - [Shape `VersionAnswer`](#shape-versionanswer)
  - [Shape `View_Address`](#shape-view_address)
  - [Shape `View_Factors`](#shape-view_factors)
  - [Shape `View_GeneralSettings`](#shape-view_generalsettings)
  - [Shape `View_History`](#shape-view_history)
  - [Shape `View_Installation`](#shape-view_installation)
  - [Shape `View_Log`](#shape-view_log)
  - [Shape `View_Pool`](#shape-view_pool)
  - [Shape `View_Reach`](#shape-view_reach)
  - [Shape `View_Settings`](#shape-view_settings)
  - [Shape `View_Stay`](#shape-view_stay)
  - [Shape `WaitReason`](#shape-waitreason)
  - [Shape `Why`](#shape-why)
  - [Shape `Withdraw`](#shape-withdraw)

## Overview

The API of manade\: everything a person can do has a call, and a program does the same with an API key.

## Shared concepts

### The error envelope

An error is answered by one JSON object. A script needs three of its members\:

- `code` says what is wrong. Go by it, and never by the words of `message`, which can change.
- `remediation` says what to do.
- `retry_after_ms`, where it is there, says how many milliseconds to wait before you try again.

A write can have run although its answer is an error, such as `outcome_unknown` or `internal_error`. Only a code with `no_effect`, which the table of all codes lists under "No effect", says that this request did nothing. After any other code, read what is there now before you write again, or send the write again in the way that "Sending a write again" describes.

The rest of this part is for whoever writes a client.

Every refusal is one JSON object of at most 65,536 bytes (`MaxEnvelopeBytes` in Go, `MAX_ENVELOPE_BYTES` in TypeScript), decoded from its bytes by the same rules in Go (`DecodeEnvelope`) and TypeScript (`decodeEnvelope`)\: UTF-8 text with no byte order mark, nested at most 10,000 deep, naming no member twice in any object ([RFC 7493](https://www.rfc-editor.org/rfc/rfc7493) section 2.3), and each integer member a number whose exact value is a whole number, so `1.5e3` is 1500 and `1.00000000000000001` is no `retry_after_ms`. A reader reads an error body to that budget at most and treats a longer one as a failed read; the binder cuts a refusal's `fields` to fit it. The budget is apart from any download limit.

Its members are\:

- `code`\: required, one or more lowercase ASCII letters, digits and `_`.
- `message`\: required, at most 4 KiB.
- `remediation`\: required, at most 4 KiB.
- `request_id`\: required, this request's id, except that a replayed answer keeps the first request's.
- `reason`\: optional, the same grammar as `code`, at most 64 bytes.
- `fields`\: optional, at most 100 entries of `path`, `code`, `message` and, only on code `range`, `range`\: `of` (`value`, `characters`, `bytes` or `items`) with optional `min` and `max`, integers within ±(2^53 - 1) and `min` at most `max`. The writer writes a `path` in errcode's grammar (dotted members, each an ASCII letter then letters, digits and `_` in the case the row declares, each with optional `[...]` elements of 1 to 128 bytes), a `code` that is one of errcode's eight field codes or a code of the row's union, and the `message` itself\: one fixed sentence per field code, or the row code's remediation.
- `retry_after_ms`\: optional, an integer from 0 to 2^53 - 1.
- `upstream`\: optional, the other service behind a failure\: `service`, required, in the same grammar, and `status`, optional, from 100 to 599.
- `detail`\: optional, the code's typed detail\: a JSON object with at most 100 members per object and 100 items per array, nested at most 8 deep (the detail itself is 1), at most 4 KiB as RFC 8785 encodes it, and every string, member names included, one line of at most 512 bytes.

A known member present as `null` breaks its rule, and an unknown member is ignored, `null` or not. `internal_error` carries the message `internal error` and no optional member. The binder answers `internal_not_run` (500, `no_effect`) for a failure it knows had no effect, such as a reader's or a store lookup's panic before the handler ran, or an admission its row cannot take, so `internal_error` always means the request may have run. On a `Keyed` row, a panic while the request is read into the row's types is settled with the run, and answers `outcome_unknown` unless settlement finds a record of the run's credential and request ([Idempotency](https://github.com/cplieger/go/blob/dev/httpwire/docs/binder.md#idempotency)). [Answers and errors](https://github.com/cplieger/go/blob/dev/httpwire/docs/binder.md#answers-and-errors), in the server's guide, says when the server answers one code in place of another. No member carries another service's text\: a handler words a reason itself, in `message`, a `reason` or a typed `detail`, from facts it checked.

A refusal sent as written before the binder reads a `Keyed` row's idempotency slot carries `pre_lookup` in the document's `x-error-codes`\: it reports nothing about the key, so a resend under the same key may run. Whether the request had an effect is `no_effect`'s alone, which a `pre_lookup` code may lack, such as a guard's throttle that still counts the request. A `Keyed` row's own code is never `pre_lookup`.

`outcome_unknown` (502) answers a write whose effect is not known\: it may have run. A client sends an operation whose `x-resend` is `key` or `tag` again by itself, as "Sending a write again" says; of any other, and when that time is over, the person reads the result before sending it again. A row's union holds it exactly when the row can answer it. On a `Keyed` row the binder answers it to a run whose outcome the store does not establish, and a resend under the key replays the record that run committed or runs once more; it is httpwire's own code, never kept from a handler. Any other write answers it through an `Owners` mapping that sends a store's unknown-commit error to it. A row that records an outside write's state answers a success naming that state, and `outcome_unknown` only when nobody knows whether that record was saved.

`action_unresolved` (409, `no_effect`) is a handler's refusal of a press while an earlier act on the same object has no settled outcome (app API layer guide 4.7); httpwire never answers it on its own. Its detail, `ActionUnresolved` in Go, carries `action_id`, the row that holds that act's state, and `since`, the time of the press it waits on. The code has no fixed delay\: an answer carries `retry_after_ms` and `Retry-After` when the handler sets `Error.RetryAfter` to the time left in the act's bound. An app's catalog set may give it other words but not another detail type. A `Keyed` row keeps it only without `retry_after_ms`, and a resend under the key then replays it. With a wait, the same key runs again.

### The wire version

Every answer carries `Wire-Version`, the API's version as two numbers such as `3.4`, whatever a handler set. The first number grows when a client built for the version before can no longer rely on the API, and the second when something is added. So a client built for 3.4 works with 3.4 and every later 3 version, and neither with 3.3 nor with 4.0. A corrected text raises neither number. The row `document.version`, where the API serves it, answers the same number as JSON without a sign-in.

A write may name in `Wire-Version` the version its client was built for, and a `Keyed` write must. A version this API does not serve answers `wire_mismatch` (409), and so do a `Keyed` write naming none, a value that is no version, and two values that differ. Any other write naming none passes, whatever version the API has. The binder answers `wire_mismatch` before any handler, so it says that this request did nothing, and a client reads it with `no_effect` and `pre_lookup` whatever the document says. Any other answer to a write whose client this API does not serve is unknown to that client.

A `Keyed` write sent again gets its kept answer after an update of the server too, also from a version that no longer serves its client, and that answer carries the `Wire-Version` the request names. The version is part of what makes two requests the same, so a client built for 3.5 or 4.0 never gets an answer kept for one built for 3.4, which it may not be able to read. A `Keyed` write for a version this API does not serve is refused only once its key's lookup found no kept answer, so what the lookup itself refuses comes first. The refusal says nothing about an earlier request with the same key.

### Request ids

`X-Request-Id` goes both ways. An API answers with its context's id when that is valid, else the request's first `X-Request-Id` when that is valid, else a fresh one; a `Keyed` row's request always gets a fresh one, never the inbound one. A refusal written in front of the APIs, as `ListenerResponder` writes one, or by `Catalog.WriteError` outside an API reads no inbound header\: its id is the context's when valid, else the valid id the response already holds when it holds only one, else a fresh one. Every answer's `X-Request-Id` is this request's id, whatever a handler set, and a refusal's `request_id` is the same id, except that a replayed answer's body keeps the first request's.

### Accounts

`Account-Expect` is a request header\: one sf-string naming the account the request was built for, `""` signed out. A `Public` row ignores it. On any other row, a malformed one, two field lines, one naming another account than the principal's, `""` from a principal that is not signed out (an API key included), any value from a principal with no account hint, or none on a session's write, on a session's check of a WebSocket or on any write to a row that signs a principal in or out, answers `account_mismatch` (409); any other request naming none passes. A page can give a WebSocket no header, so a session names the account in its address, as `account_expect` with the account hint alone and no quotes; none, another one or two of them answer `account_mismatch` too. A row with `x-admitted-by` is checked by the adapter that member names. It holds a request that carries a session or an API key to the same rules, on a `Public` row too where it acts on that session, such as a sign-out. It asks for no account where nobody is known yet, such as at a sign-in.

`Account-Hint` is an answer header\: an sf-string naming a protected row's session account, `""` for a key or an anonymous principal, on every answer written once the principal is resolved, a replay, the guard's refusal and `account_mismatch` included, whatever a handler set. A sign-in or sign-out answer names the account it leaves signed in. An answer of a row with `x-admitted-by` carries it once the adapter has found the session or the key. A `Public` row reads no account, so its other answers carry none, and the client keeps the hint it last read; so does an answer written before the principal is resolved (the client floor, routing, the cross-origin check) and an `accounts_unavailable` the guard answers at admission.

### Request bodies

A row takes no request body, a JSON body or a bytes body of the media types its operation's `requestBody` lists. A bytes body is required\: an empty one answers `bad_body` (400) before the handler runs. One sent as another media type, or with two `Content-Type` field lines, answers `unsupported_media_type` (415); one declaring a length over the row's cap answers `body_too_large` (413) before the handler runs, and one that passes the cap while the handler reads it `upload_over_cap` (413, which may have run).

A JSON body is sent with `Content-Type: application/json` (a charset, if given, is `utf-8`); anything else answers `unsupported_media_type` (415). It must be one JSON value of UTF-8 text naming no member twice ([RFC 8259](https://www.rfc-editor.org/rfc/rfc8259) sections 4 and 8\: an unpaired surrogate escape is refused too), else `bad_body`; a Unicode noncharacter, literal or escaped, is admitted as sent. It is then decoded into the row's type, which admits no member the type does not declare, and a refusal there answers `invalid_body` (400). No answer repeats a name the sender made up\: an unknown member answers `unknown` at the object that holds it, and the `message` lists up to 20 of the names one such object takes, the body itself before any object in it, and an entry of a map under a key the server did not understand is named by its place in the body, `labels[#3]` for the third. A path value outside its type answers `invalid_path` (404). A query that breaks its row's types answers `bad_query` (400). An unknown parameter is not repeated either\: the `message` lists the ones the row takes. Its `fields` hold at most 100 entries, one for each refused parameter or item whose path the envelope can carry, and fewer when the envelope's byte bound needs it. On a row that declares a query, a query string that does not parse answers `bad_query` with no `fields`.

### Pages

A List row's query takes `cursor` (at most 1,416 bytes) and `limit` (1 to 200, 50 when absent). Its answer is\:

```json
{"items": [{"id": "j1"}, {"id": "j2"}], "offset": 2, "total": 5, "next_cursor": "...", "prev_cursor": "..."}
```

`offset` is the count of items before the page's first and `total` the count matching the query at this read, at most 999,999,999,999,999. `prev_cursor` is absent exactly when `offset` is 0, and `next_cursor` exactly when the page ends at `total`. A `prev_cursor` answers the `limit` items before the page in list order, or the first page when fewer precede it. The server refuses, as `internal_error`, a page that breaks these rules, a page holding more items than the request's `limit`, and a page with no items that names a `next_cursor`, which a client following cursors would read forever.

A cursor is a [go/sealed](https://github.com/cplieger/go/tree/dev/core/sealed) value that expires in 24 hours\: its payload is a direction byte and a position of at most 1,024 bytes, so a cursor is at most `sealed.ExpiringLen(1 + 1,024)`, 1,416 bytes. Its purpose binds it to the row's name and the route the API registers it at (its method and full path, including any prefix the row is served under), the values of the row's path wildcards as routed, the query parameters other than the page's and `counts` as `url.ParseQuery` gives them, before they convert to the row's fields (a declared set sorted, its repeats dropped) and the request headers the row declares as received, on a row that is not `Public` the owner `WithCursorOwner` names for the principal, so only a principal it names the same owner for opens it, and the SHA-256 of the bind\: a value of the structure the handler walks, such as the generation of the table or index it pages, or nil, so a cursor opens only while the bind has the value it was sealed under. A cursor that does not open, being invalid, longer than 1,416 bytes, expired or sealed for other bindings, answers `cursor_invalid`, and the client drops the cursor and reads the list again from its first page\: the same cursor sent again is refused again while its cause holds. Cursors also stop opening after a key rotation, and at a restart when the server keeps no key ([`WithSealer`](https://pkg.go.dev/github.com/cplieger/go/httpwire#WithSealer)). A sealer that holds no key, such as the `Sealer` of a key file not yet created or already closed, answers a list read whose path, query and headers pass their checks `sealing_key_unavailable` (503) before its handler runs and before the cursor's length is checked. When the key is lost after that check, [`OpenCursor`](https://pkg.go.dev/github.com/cplieger/go/httpwire#Call.OpenCursor) answers it to a read that sent a cursor. The client retries with the same cursor after the wait; the code is `no_effect` and `pre_lookup`, and every `List` row's union holds it. No other row holds it. A key lost once the cursor is open, or on a read that sent none, makes `SealNext` and `SealPrev` return an error. A handler that returns it answers `internal_error` unless the server maps that error. A handler that answers a success without opening the cursor its request sent, or a `cursor_invalid` or `sealing_key_unavailable` that `OpenCursor` did not issue, answers `internal_error`.

[`Seal`](https://pkg.go.dev/github.com/cplieger/go/httpwire#Seal) and [`Open`](https://pkg.go.dev/github.com/cplieger/go/httpwire#Open) use the same sealer for a handle bound to one purpose and one credential, which opens until the ttl `Seal` was given.

### Searching, sorting and counting a list

Every list that can be searched, sorted or counted takes the same query parameters. Each operation names those that it has.

- **`q`** is what a person types, 1 to 256 bytes. Each word of it has to stand somewhere in the fields that `x-searches` names, as a part of a word too, in any order. Case, accents and apostrophes make no difference\: `pokemon` finds "Pokémon", and `oceans` finds "Ocean's". What stands in double quotes is one piece\: `"no restarts" january`. An operation without `x-searches` says in its description how it finds.
- **`sort`** is the name of an order. It goes up, and with `-` in front of it down\: `title` is A to Z, `-updated` is the newest first. Without it a list has the first order that the parameter lists. `match` has the best hits of `q` first. A list that has it takes it on its own while there is a `q`, and without one it is the first other order.
- **A filter** that takes several values has its name repeated\: `state=open&state=merged` finds both. Yes and no are `true` and `false`, and a filter that is left out filters nothing.
- **From and to** end in `_from` and `_to`, and both include the value they name\: `updated_from=2026-12-28T00:00:00Z`.
- **`counts=true`** asks for the numbers behind the filters. `counts.state.open` is how many rows there would be with `state=open` in place of the filter `state` that was sent, while everything else stays. Of a filter with more than 100 values the most frequent are counted, and `counts_more` names it. The numbers of one filter need not add up to `total`, since a row can have several values. A client that wants the numbers alone sends `limit=1`.

A cursor belongs to its `q`, `sort` and filters. With others it answers `cursor_invalid`, so a client that changes one of them reads from the first page. `counts` can differ between two pages.

### Tags and If-Match

An `IfMatch` row takes one `If-Match` header holding one quoted tag\: missing is `if_match_required` (428), malformed `if_match_invalid`, another tag `stale_version` (412).

Every write that lands gives a new tag, also a write that changes nothing, and no two states ever have one tag\: not after a value was changed back, not when a new thing takes the name of a removed one, and not after an older file is restored. Tags drawn at random do that by themselves. A counter in the file gives its numbers out a second time after a restore, so its tags carry a random part that each start of the app draws anew for the tags it gives. A restart leaves the tags that are there as they are.

A tag is the store's own text, opaque to httpwire\: any run of visible ASCII other than `"` (an RFC 9110 section 8.8.3 strong entity-tag's characters, obs-text left out), sent inside `If-Match`'s quotes and answered in a read's `tag` field. httpwire hands an `IfMatch` row's handler the text inside the quotes, and the handler answers `stale_version` unless it equals the store's current tag byte for byte. A write that a client sends again after a lost answer names the tag of its first sending. The handler knows it by `httpwire.Attempt`, runs nothing, and answers a success with the tag that the thing has now.

### Sending a write again

A connection can break after the server ran a write and before its answer arrives, so the client does not know whether the write happened. `x-resend` on each operation that writes says in `by` how a client sends the write again on its own\:

- `key`\: the operation takes an `Idempotency-Key`. The client sends the request again with the same key until half of the window in `x-idempotency` has passed.
- `tag`\: the operation is a `PUT` or a `DELETE` under `If-Match` that takes JSON or no body and asks for a sign-in or a key. The client sends the request again with the same tag for up to 2 minutes.
- `never`\: the client does not send the write again on its own.

The time counts from the first sending. Every sending is the same request\: the same path, query, `Wire-Version` and headers of the operation, the same bytes of the body, and the same key or tag. It comes from the same sign-in or API key, whose cookie or secret may have been renewed in between. The client waits 1 second before the second sending and doubles the wait each time. Where an answer gives a longer `retry_after_ms`, it waits that long. It looks at the time right before each sending, and a wait that would last longer than the time that is left ends the write. A computer that slept can have two clocks that disagree, so the client goes by the one that says more time has passed.

The server runs such a write at most once. A repeat gets a success as the first sending did\: under a key the kept answer, under a tag one with the tag that the thing has now. A `DELETE` that is sent again under its tag gets the code in `gone`. The server knows a repeat under a tag only while no later write changed the thing\: after one, it answers `stale_version`.

What came back says what the client does next with a write of `key` or `tag`\:

- No answer within the client's own limit, such as 30 seconds, an answer that breaks off, a 502, 503 or 504 that is no error envelope, or `outcome_unknown`\: it sends the write again.
- `idempotency_in_flight`, `store_unavailable`, or a 429 or 503 whose code has both `no_effect` and `pre_lookup`\: it sends the write again. These are about the server at this moment. A refusal of the app's own, such as a full queue, is an answer and ends the write.
- A success that the operation declares\: the write is done.
- The code that `x-resend` names in `gone`, on a `DELETE` that was sent before\: the thing is not there, so the write is done. On the first sending it is a refusal as any other.
- Any other refusal ends the write, and the client shows what it names. `action_unresolved` is one\: it names an act that is still going on.
- Anything else ends the write too, such as a redirect or a web page that a proxy sent. The client follows no redirect.

A write that ended without a success, or whose time is over, did nothing only if every sending got a refusal with `no_effect` other than `idempotency_in_flight`. The client then shows the last one. In every other case the write may have run\: the client says so, and reads what is there now. The same holds for a write of `never` after its one sending.

### Streams and live lists

A `Stream` row answers `text/event-stream`, the [server-sent events](https://html.spec.whatwg.org/multipage/server-sent-events.html) format. Its operation's 200 lists each event it sends under `x-events`, with the event's name and the schema of its `data`, one JSON value. httpwire does not write or check an event\: the server's publisher keeps each event's `data` within its schema's bounds and writes its sets sorted by wire text, repeats dropped.

A page learns that a list changed by the list's version. Every 2xx, 404 and 410 of a read that names lists (`x-changes`) carries `List-Version`, an [RFC 9651](https://www.rfc-editor.org/rfc/rfc9651) dictionary with the version of each, such as `tasks="7KQ2M9XW4RTB.41"`, taken before the rows were read. `lists.live` says at which version each list the client asks for is\: when the stream opens, after each change, and at least every 15 seconds. `lists.now` answers the same once. A client compares the two versions, and reads the list again when they differ. The part of a version before the first dot names the run of the server. When a read has another one than the last word of the stream, that stream leads to a server that is gone, and the client opens a new one. A version says nothing else, and the higher of two is not the newer one. A list missing from what they say may not be read by the caller.

### Caching, waits and HTTP versions

Every answer carries `Cache-Control: no-store`, refusals, replays and bodiless answers included, whatever a handler set; a stream its producer writes carries `Cache-Control: no-store, no-transform`, so no compliant proxy transforms its events; one may still buffer them.

A refusal that carries a wait carries `Retry-After` in whole seconds, rounded up; the envelope's `retry_after_ms` gives the wait in milliseconds, rounded up. Every 429 has one. A `Retry-After` set in front of the server's writer, such as by a listener-wide rate limiter, can come with no `retry_after_ms`. The server's guide, [Answers and errors](https://github.com/cplieger/go/blob/dev/httpwire/docs/binder.md#answers-and-errors), says when a refusal carries a wait.

A row may also take request headers of its own, each an `in: header` parameter of its operation. A header name matches in any case. Each takes one value, and a required one missing, one sent twice, or a value outside its schema answers `bad_header` (400) with no `fields`, since a header name is never a field path. A header the server's sign-in check reads is an `in: header` parameter too, and that check refuses it with a code of its own in the operation's `x-error-codes`. Where only some callers send it, `x-principal-kinds` names them\: a sign-in session, an API key, or both. No row takes `Wire-Version`, `Wire-Passive`, `Account-Expect`, `X-Request-Id`, `Idempotency-Key`, `If-Match`, `If-None-Match`, a credential, body framing or connection header, or `Client-Version` as its own.

A client sends `Wire-Passive: ?1` on a read it starts on its own, such as reading a list again because it changed, so the server counts the read as a poll, not as the person's activity. The first read when a view opens and a read the person asks for carry none. Only `?1` marks a read passive; the app's guard decides what counts as activity. Every row accepts it, and it changes nothing in the answer.

A `Raw` row answers over HTTP/1.1 or HTTP/2 only\: an HTTP/1.0 request to one answers `http11_required` (426, `no_effect` and `pre_lookup`) with `Upgrade: HTTP/1.1` and `Connection: Upgrade, close`, since HTTP/1.0 reads a closed connection as the answer's end and a cut download would read as whole. Every other row serves HTTP/1.0.

### How the TypeScript client reads an answer

`clientRequest` answers by the first of these rules that applies, and a failure is returned, never thrown.

#### Rule 1

`invalid`, with nothing sent\: an `undefined` spec; a spec whose method and path, as URL parsing resolves it with its dot segments, do not match its `route` (a HEAD matches its GET row's route, each `{name}` one non-empty segment, the path on the page's origin without userinfo); an `answers` status outside 2xx, `ifNoneMatch` on a method other than GET, a header `Headers` refuses, one named twice in any case, or one the transport sets; `replay` on a GET or HEAD, beside `setsAccount` or `ifNoneMatch`, or with a bytes body or answer; a `wire` that is not 16 lowercase hex digits; and an `opts.expect` that is no sf-string.

#### Rule 2

`network`, `timeout`, `cancelled`\: `network` and `timeout` mean no answer arrived; `cancelled` is the caller's signal firing, or an answer discarded because the signed-in account changed during the call (any answer to a read, or a write's 2xx or 3xx). `sent` is false only when the signal or the timeout had already fired before `fetch` was called; on a write, `sent: true` leaves the outcome unknown.

#### Rule 3

A redirect, either the browser's opaque one (the status-0 answer with no headers that is all `redirect: "manual"` lets a script see) or the 301, 302, 303, 307 or 308 itself in a runtime that does not filter it, such as Node\: `unexpected`, status 0.

#### Rule 4

Authority, before any success, 304 or envelope. Rules 5 to 7 read only an answer carrying a well-formed `Wire-Version`, which on a write must equal the spec's `wire` it sent. An answer with none, a malformed one, two combined (`a, b`), or on a write one other than the spec's `wire`, is `unexpected` with its status, a 304 or an envelope included. The one exception is a write's JSON 409 under another well-formed version whose envelope's code is `wire_mismatch`\: the binder answers it before any handler under every version, so it is `http` and the write ran nothing. A well-formed other version on a GET or HEAD is accepted and tells the page a new API version is out. The listener's own refusals in front of the API, such as `non_canonical_path` or `host_not_allowed`, carry the API's version when the app builds its writers with httpwire's `api.Responder()`, so they read as `http` like a row's own.

#### Rule 5

304 to a spec carrying `ifNoneMatch` (sent as `If-None-Match`)\: `{ok: true, status: 304, notModified: true, headers}`, before any success check or body read. A 304 to any other spec is `decode`.

#### Rule 6

A 2xx in `spec.answers`\: its body is decoded with `decode(body, response.status)`, read as `answers` declares for that status\: a `Blob` for `bytes`, the parsed JSON for `json`, `undefined` for `none`, which must be empty. A `types` entry carries no parameters, and the transport compares a media type by type and subtype alone. JSON is read as UTF-8 with a fatal decoder and refused when it names a member twice or holds a number token that rounds onto an integer it does not spell (`9007199254740993`). A wrong media type or a `decode` that throws is `decode`.

#### Rule 7

A 4xx or 5xx envelope\: `http` when `spec.codes` lists its code and `refused` otherwise, keeping its status, code and envelope. An `http` result also carries the envelope's `upstream` and `detail` when the envelope has them, and never invents one it lacks.

#### Rule 8

Any other 4xx or 5xx\: `unexpected`, with its status.

#### Rule 9

Anything else, such as an undeclared 2xx or a 300\: `decode`.

#### Body reads that fail

A body read that fails after the headers, under rule 6 or 7, is `truncated`, or `cancelled` or `timeout` when the caller's signal or the timeout aborted it.

## Area `accounts`

The people and organizations at GitHub whose repositories manade serves, all of them or the chosen ones.

### `GET /api/accounts/{id}` accounts.get

Read an account at GitHub

Answers one account, by GitHub's number of it, as accounts.list does.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of accounts.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |

Answers of accounts.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`GitHubAccountView`](#shape-githubaccountview) |

Errors of accounts.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`account_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/accounts` accounts.list

List the accounts at GitHub

Answers each person and organization by name whose repositories a key for GitHub reaches, and whether manade serves all of them or the chosen ones.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Search\: [`q`](#searching-sorting-and-counting-a-list) finds words in `name`

Parameters of accounts.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `q` | query | no | string | `1` to `256` bytes | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of accounts.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`List_GitHubAccountView`](#shape-list_githubaccountview) |

Errors of accounts.list

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/accounts/{id}` accounts.save

Save an account at GitHub

Saves whether manade runs the jobs of every private repository of an account, with one usual kind of job. A new repository is served once the key has read it, within minutes. What somebody saved for a repository itself comes first, and stays when all\_repositories is false again. The others leave then as with repositories.save.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Request body\: JSON [`SaveGitHubAccount`](#shape-savegithubaccount)

Parameters of accounts.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of accounts.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`GitHubAccountView`](#shape-githubaccountview) |

Errors of accounts.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`profile_unknown`](#errors), [`account_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_in_use`](#errors), [`profile_in_use`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`access_all_elevated`](#errors), [`address_not_private`](#errors), [`beside_open`](#errors), [`holds_control_plane`](#errors), [`host_forbids`](#errors), [`host_blocks`](#errors), [`image_needs`](#errors), [`image_forbids`](#errors), [`needs_ipv6`](#errors), [`needs_open_host`](#errors), [`needs_setuid`](#errors), [`over_room`](#errors), [`profile_refuses`](#errors), [`protected_path`](#errors), [`registry_unreachable`](#errors), [`star_alone`](#errors), [`subnet_taken`](#errors), [`writable_above`](#errors), [`repository_leaving`](#errors), [`part_too_large`](#errors), [`repository_public`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

## Area `auth`

Signing in and out, one's own account, and the people and API keys of the app.

### `GET /api/auth/activity` auth.activity

Answers a page of what happened on the account, and the tries to sign in that failed

Answers a page of what happened on the account, and the tries to sign in that failed.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

Parameters of auth.activity

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `kind` | query | no | array of string | `0` to `128` items; one name=value per element | |
| `sort` | query | no | [`LogOrder`](#shape-logorder) | | |
| `seq_from` | query | no | integer | `1` to `9007199254740991` | |
| `seq_to` | query | no | integer | `1` to `9007199254740991` | |
| `limit` | query | no | integer | `1` to `500` | |

Answers of auth.activity

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`ActivityView`](#shape-activityview) |

Reasons of auth.activity

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie` |
| `bad_query` | `log_kind`, `log_limit`, `log_range` |

Errors of auth.activity

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_query`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `GET /api/auth/apikeys` auth.apikeys

Lists the account's API keys, which a person needs no permission for and an API key needs api\_keys for

Lists the account's API keys, which a person needs no permission for and an API key needs api\_keys for.

Access\: an API key with scope `api_keys`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `api_keys` or `key` (HTTP bearer) with scope `api_keys`

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

Answers of auth.apikeys

| Status | Answer |
| --- | --- |
| 200 OK | JSON array of [`KeyView`](#shape-keyview) or null |

Reasons of auth.apikeys

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | `key_not_current`, and reasons not listed here |
| `auth_session_expired` | `old_cookie` |

Errors of auth.apikeys

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/apikeys` auth.apikeys.create

Creates an API key and answers its secret once

Creates an API key and answers its secret once.

Access\: an API key with scope `api_keys`, after a recent full sign-in

Credentials\: `session` (cookie `__Host-manade_session`) with scope `api_keys` or `key` (HTTP bearer) with scope `api_keys`

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`NewKeyRequest`](#shape-newkeyrequest)

Parameters of auth.apikeys.create

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.apikeys.create

| Status | Answer |
| --- | --- |
| 201 Created | JSON [`KeyCreatedResponse`](#shape-keycreatedresponse) |

Reasons of auth.apikeys.create

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | `expiry_after_parent`, `key_not_current`, `key_retiring`, `lineage_too_deep`, `other_user`, `right_not_held`, `target_not_eligible`, and reasons not listed here |
| `auth_recent_auth_required` | `full_sign_in` |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `expiry_invalid`, `label_disallowed_character`, `label_empty`, `label_too_long`, `no_rights`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.apikeys.create

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_unknown_right`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`auth_key_label_taken`](#errors), [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `DELETE /api/auth/apikeys/{id}` auth.apikeys.delete

Revokes one of the account's API keys, which a person needs no permission for and an API key needs api\_keys for

Revokes one of the account's API keys, which a person needs no permission for and an API key needs api\_keys for.

Access\: an API key with scope `api_keys`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `api_keys` or `key` (HTTP bearer) with scope `api_keys`

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.apikeys.delete

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.apikeys.delete

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.apikeys.delete

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | `key_not_current`, and reasons not listed here |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.apikeys.delete

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/apikeys/{id}/pause` auth.apikeys.pause

Switches one of the account's API keys off, with every key below it, until it is resumed

Switches one of the account's API keys off, with every key below it, until it is resumed.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.apikeys.pause

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.apikeys.pause

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.apikeys.pause

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.apikeys.pause

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/apikeys/{id}/rename` auth.apikeys.rename

Renames one of the account's API keys, which a person needs no permission for and an API key needs api\_keys for

Renames one of the account's API keys, which a person needs no permission for and an API key needs api\_keys for.

Access\: an API key with scope `api_keys`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `api_keys` or `key` (HTTP bearer) with scope `api_keys`

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`NameRequest`](#shape-namerequest)

Parameters of auth.apikeys.rename

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.apikeys.rename

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.apikeys.rename

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | `key_not_current`, and reasons not listed here |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `label_disallowed_character`, `label_empty`, `label_too_long`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.apikeys.rename

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`auth_key_label_taken`](#errors), [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/apikeys/{id}/resume` auth.apikeys.resume

Switches a paused API key on again, with the keys below it that were off for its sake

Switches a paused API key on again, with the keys below it that were off for its sake.

Access\: a signed-in session, after a recent full sign-in, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.apikeys.resume

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.apikeys.resume

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.apikeys.resume

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | reasons not listed here |
| `auth_recent_auth_required` | `full_sign_in` |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.apikeys.resume

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/apikeys/{id}/rights` auth.apikeys.rights

Changes what one of the account's API keys may do, without a new secret

Changes what one of the account's API keys may do, without a new secret.

Access\: a signed-in session, after a recent full sign-in, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`KeyRightsRequest`](#shape-keyrightsrequest)

Parameters of auth.apikeys.rights

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.apikeys.rights

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.apikeys.rights

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | `right_not_held`, and reasons not listed here |
| `auth_recent_auth_required` | `full_sign_in` |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `no_rights`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.apikeys.rights

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_unknown_right`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/apikeys/{id}/rotate` auth.apikeys.rotate

Replaces an API key's secret and answers the new one once

Replaces an API key's secret and answers the new one once.

Access\: a signed-in session, after a recent full sign-in, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.apikeys.rotate

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.apikeys.rotate

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`KeyCreatedResponse`](#shape-keycreatedresponse) |

Reasons of auth.apikeys.rotate

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | `key_expired`, and reasons not listed here |
| `auth_recent_auth_required` | `full_sign_in` |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.apikeys.rotate

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `GET /api/auth/apikeys/self` auth.apikeys.self

Answers the API key the request came with\: what it may do and when it ends

Answers the API key the request came with\: what it may do and when it ends.

Access\: an API key

Credentials\: `key` (HTTP bearer)

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

Answers of auth.apikeys.self

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`KeyView`](#shape-keyview) |

Reasons of auth.apikeys.self

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie` |

Errors of auth.apikeys.self

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_key_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `GET /api/auth/browsers` auth.browsers

Lists the browsers the account knows, since the person has signed in on them

Lists the browsers the account knows, since the person has signed in on them.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

Answers of auth.browsers

| Status | Answer |
| --- | --- |
| 200 OK | JSON array of [`BrowserView`](#shape-browserview) or null |

Reasons of auth.browsers

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie` |

Errors of auth.browsers

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `DELETE /api/auth/browsers/{id}` auth.browsers.delete

Forgets one of the account's browsers and ends its sessions

Forgets one of the account's browsers and ends its sessions.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.browsers.delete

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | exactly `32` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.browsers.delete

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.browsers.delete

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.browsers.delete

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/browsers/forget-others` auth.browsers.forget\_others

Ends every session of the account but the current one, and forgets every browser but its own

Ends every session of the account but the current one, and forgets every browser but its own.

Access\: a signed-in session, after a recent step-up, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.browsers.forget\_others

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.browsers.forget\_others

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.browsers.forget\_others

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.browsers.forget\_others

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/login/code` auth.login.code

Completes a pending sign-in with an authenticator app code or, after a temporary password, answers the step that sets a new credential

Completes a pending sign-in with an authenticator app code or, after a temporary password, answers the step that sets a new credential.

Access\: public\: no credential

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`CodeRequest`](#shape-coderequest)

Parameters of auth.login.code

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `X-Auth-Trusted-Device` | header | no | boolean | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.login.code

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`SignInOutcome`](#shape-signinoutcome) |

Reasons of auth.login.code

| Code | Reasons |
| --- | --- |
| `auth_code_invalid` | `code_invalid`, `code_reused`, `method_locked` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.login.code

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_code_invalid`](#errors), [`auth_token_invalid`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_totp_disabled`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors), [`auth_second_factor_unavailable`](#errors) |

### `POST /api/auth/login/passkey/begin` auth.login.passkey.begin

Starts a passkey sign-in, unless the request's Origin header names another page

Starts a passkey sign-in, unless the request's Origin header names another page.

Access\: public\: no credential

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.login.passkey.begin

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.login.passkey.begin

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`CeremonyResponse`](#shape-ceremonyresponse) |

Reasons of auth.login.passkey.begin

| Code | Reasons |
| --- | --- |
| `auth_origin_refused` | `host_not_covered`, `insecure_scheme`, `ip_host`, `no_origin`, `not_allowlisted` |

Errors of auth.login.passkey.begin

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`auth_passkeys_unavailable`](#errors), [`auth_origin_refused`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/login/passkey/finish` auth.login.passkey.finish

Finishes a passkey sign-in and answers the session

Finishes a passkey sign-in and answers the session.

Access\: public\: no credential

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`AuthenticationResponseJSON`](#shape-authenticationresponsejson)

Parameters of auth.login.passkey.finish

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `X-Auth-Ceremony` | header | yes | string | `1` to `4096` bytes; pattern `"^[\\x20-\\x7E]*$"` | |
| `X-Auth-Trusted-Device` | header | no | boolean | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.login.passkey.finish

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`PasskeySignedInResponse`](#shape-passkeysignedinresponse) |

Reasons of auth.login.passkey.finish

| Code | Reasons |
| --- | --- |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body` |
| `unsupported_media_type` | `content_type` |

Errors of auth.login.passkey.finish

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_passkeys_unavailable`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_invalid_credentials`](#errors), [`auth_ceremony_invalid`](#errors), [`auth_unknown_credential`](#errors), [`auth_assertion_failed`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/login/password` auth.login.password

Signs in with a password and answers a session or a pending sign-in

Signs in with a password and answers a session or a pending sign-in.

Access\: public\: no credential

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`LoginRequest`](#shape-loginrequest)

Parameters of auth.login.password

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `X-Auth-Trusted-Device` | header | no | boolean | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.login.password

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`SignInOutcome`](#shape-signinoutcome) |

Reasons of auth.login.password

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | `no_usable_method` |
| `auth_second_factor_required` | `enrol_needs_known_device` |
| `auth_username_invalid` | `disallowed_character`, `empty`, `too_long` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.login.password

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_username_invalid`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_invalid_credentials`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_second_factor_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`auth_busy`](#errors), [`accounts_unavailable`](#errors) |

### `POST /api/auth/login/recovery-code` auth.login.recovery\_code

Checks a recovery code on a pending sign-in and answers the next step\: enrolling a new second factor or, after a temporary password, setting a new credential

Checks a recovery code on a pending sign-in and answers the next step\: enrolling a new second factor or, after a temporary password, setting a new credential.

Access\: public\: no credential

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`CodeRequest`](#shape-coderequest)

Parameters of auth.login.recovery\_code

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.login.recovery\_code

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`SignInOutcome`](#shape-signinoutcome) |

Reasons of auth.login.recovery\_code

| Code | Reasons |
| --- | --- |
| `auth_code_invalid` | `code_invalid`, `method_locked` |
| `auth_forbidden` | `no_usable_method` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.login.recovery\_code

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_code_invalid`](#errors), [`auth_token_invalid`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`auth_busy`](#errors), [`accounts_unavailable`](#errors) |

### `POST /api/auth/login/second-passkey/begin` auth.login.second\_passkey.begin

Starts the passkey assertion that completes a pending sign-in, unless the request's Origin header names another page

Starts the passkey assertion that completes a pending sign-in, unless the request's Origin header names another page.

Access\: public\: no credential

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`TicketRequest`](#shape-ticketrequest)

Parameters of auth.login.second\_passkey.begin

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.login.second\_passkey.begin

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`CeremonyResponse`](#shape-ceremonyresponse) |

Reasons of auth.login.second\_passkey.begin

| Code | Reasons |
| --- | --- |
| `auth_origin_refused` | `host_not_covered`, `insecure_scheme`, `ip_host`, `no_origin`, `not_allowlisted` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.login.second\_passkey.begin

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_passkeys_unavailable`](#errors), [`auth_origin_refused`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_token_invalid`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/login/second-passkey/finish` auth.login.second\_passkey.finish

Finishes the passkey assertion that completes a pending sign-in or, after a temporary password, answers the step that sets a new credential

Finishes the passkey assertion that completes a pending sign-in or, after a temporary password, answers the step that sets a new credential.

Access\: public\: no credential

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`AuthenticationResponseJSON`](#shape-authenticationresponsejson)

Parameters of auth.login.second\_passkey.finish

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `X-Auth-Ceremony` | header | yes | string | `1` to `4096` bytes; pattern `"^[\\x20-\\x7E]*$"` | |
| `X-Auth-Trusted-Device` | header | no | boolean | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.login.second\_passkey.finish

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`PasskeyStepOutcome`](#shape-passkeystepoutcome) |

Reasons of auth.login.second\_passkey.finish

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | `no_usable_method` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body` |
| `unsupported_media_type` | `content_type` |

Errors of auth.login.second\_passkey.finish

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_passkeys_unavailable`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_token_invalid`](#errors), [`auth_ceremony_invalid`](#errors), [`auth_unknown_credential`](#errors), [`auth_assertion_failed`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/login/set-passkey/begin` auth.login.set\_passkey.begin

Starts the passkey registration that replaces a temporary password, unless the request's Origin header names another page

Starts the passkey registration that replaces a temporary password, unless the request's Origin header names another page.

Access\: public\: no credential

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`TicketRequest`](#shape-ticketrequest)

Parameters of auth.login.set\_passkey.begin

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.login.set\_passkey.begin

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`CeremonyResponse`](#shape-ceremonyresponse) |

Reasons of auth.login.set\_passkey.begin

| Code | Reasons |
| --- | --- |
| `auth_origin_refused` | `host_not_covered`, `insecure_scheme`, `ip_host`, `no_origin`, `not_allowlisted` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.login.set\_passkey.begin

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_passkeys_unavailable`](#errors), [`auth_origin_refused`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_token_invalid`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/login/set-passkey/finish` auth.login.set\_passkey.finish

Finishes the passkey registration that replaces a temporary password and answers the credential set, with no session

Finishes the passkey registration that replaces a temporary password and answers the credential set, with no session.

Access\: public\: no credential

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`RegistrationResponseJSON`](#shape-registrationresponsejson)

Parameters of auth.login.set\_passkey.finish

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `X-Auth-Ceremony` | header | yes | string | `1` to `4096` bytes; pattern `"^[\\x20-\\x7E]*$"` | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.login.set\_passkey.finish

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`SignInOutcome`](#shape-signinoutcome) |

Reasons of auth.login.set\_passkey.finish

| Code | Reasons |
| --- | --- |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body` |
| `unsupported_media_type` | `content_type` |

Errors of auth.login.set\_passkey.finish

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_passkeys_unavailable`](#errors), [`auth_not_discoverable`](#errors), [`auth_registration_failed`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_token_invalid`](#errors), [`auth_ceremony_invalid`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`auth_duplicate_credential`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/login/set-password` auth.login.set\_password

Sets the password chosen after a temporary password and answers the credential set, with no session, or a pending sign-in

Sets the password chosen after a temporary password and answers the credential set, with no session, or a pending sign-in.

Access\: public\: no credential

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`SetPasswordRequest`](#shape-setpasswordrequest)

Parameters of auth.login.set\_password

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.login.set\_password

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`SignInOutcome`](#shape-signinoutcome) |

Reasons of auth.login.set\_password

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | `no_usable_method` |
| `auth_password_rejected` | `breached`, `common`, `contains_forbidden_word`, `contains_username`, `is_temporary_password`, `too_long`, `too_short` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.login.set\_password

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_password_rejected`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_token_invalid`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_password_owner_only`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`auth_busy`](#errors), [`accounts_unavailable`](#errors), [`auth_breach_check_unavailable`](#errors) |

### `POST /api/auth/logout` auth.logout

Ends the presented session and clears its cookie

Ends the presented session and clears its cookie.

Access\: public\: no credential

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.logout

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.logout

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Errors of auth.logout

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `GET /api/auth/me` auth.me

Answers the signed-in account, its session and its sign-in methods

Answers the signed-in account, its session and its sign-in methods.

Access\: a signed-in session, a person's own session and never an API key, not counted as session activity

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

Answers of auth.me

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`MeResponse`](#shape-meresponse) |

Reasons of auth.me

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.me

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `GET /api/auth/passkeys` auth.passkeys

Lists the account's passkeys

Lists the account's passkeys.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

Answers of auth.passkeys

| Status | Answer |
| --- | --- |
| 200 OK | JSON array of [`PasskeyView`](#shape-passkeyview) or null |

Reasons of auth.passkeys

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.passkeys

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/passkeys/begin` auth.passkeys.begin

Starts registering a new passkey on the account, unless the request's Origin header names another page

Starts registering a new passkey on the account, unless the request's Origin header names another page.

Access\: a signed-in session, after a recent step-up, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`SecondFactorProof`](#shape-secondfactorproof)

Parameters of auth.passkeys.begin

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.passkeys.begin

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`CeremonyResponse`](#shape-ceremonyresponse) |

Reasons of auth.passkeys.begin

| Code | Reasons |
| --- | --- |
| `auth_code_invalid` | `code_invalid`, `code_reused`, `method_locked` |
| `auth_origin_refused` | `host_not_covered`, `insecure_scheme`, `ip_host`, `no_origin`, `not_allowlisted` |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `second_factor_proof_required`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.passkeys.begin

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_passkeys_unavailable`](#errors), [`auth_origin_refused`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors), [`auth_code_invalid`](#errors), [`auth_ceremony_invalid`](#errors), [`auth_unknown_credential`](#errors), [`auth_assertion_failed`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_totp_disabled`](#errors), [`auth_cross_origin`](#errors), [`auth_sso_only`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors), [`auth_second_factor_unavailable`](#errors) |

### `POST /api/auth/passkeys/finish` auth.passkeys.finish

Finishes registering a passkey and answers it with any new recovery code

Finishes registering a passkey and answers it with any new recovery code.

Access\: a signed-in session, after a recent step-up, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`RegistrationResponseJSON`](#shape-registrationresponsejson)

Parameters of auth.passkeys.finish

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `X-Auth-Ceremony` | header | yes | string | `1` to `4096` bytes; pattern `"^[\\x20-\\x7E]*$"` | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.passkeys.finish

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`PasskeyRegisteredResponse`](#shape-passkeyregisteredresponse) |

Reasons of auth.passkeys.finish

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `second_factor_proof_required` |
| `unsupported_media_type` | `content_type` |

Errors of auth.passkeys.finish

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_passkeys_unavailable`](#errors), [`auth_not_discoverable`](#errors), [`auth_registration_failed`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors), [`auth_ceremony_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`auth_sso_only`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`auth_duplicate_credential`](#errors), [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`auth_busy`](#errors), [`accounts_unavailable`](#errors) |

### `POST /api/auth/passkeys/{id}/remove` auth.passkeys.remove

Removes one of the account's passkeys

Removes one of the account's passkeys.

Access\: a signed-in session, after a recent step-up, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`FactorRemovalRequest`](#shape-factorremovalrequest)

Parameters of auth.passkeys.remove

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.passkeys.remove

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.passkeys.remove

| Code | Reasons |
| --- | --- |
| `auth_code_invalid` | `code_invalid`, `code_reused`, `method_locked` |
| `auth_last_method` | `last_second_factor` |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `second_factor_proof_required`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.passkeys.remove

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_passkeys_unavailable`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors), [`auth_code_invalid`](#errors), [`auth_ceremony_invalid`](#errors), [`auth_unknown_credential`](#errors), [`auth_assertion_failed`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_totp_disabled`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`auth_last_method`](#errors), [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors), [`auth_second_factor_unavailable`](#errors) |

### `POST /api/auth/passkeys/{id}/rename` auth.passkeys.rename

Renames one of the account's passkeys

Renames one of the account's passkeys.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`NameRequest`](#shape-namerequest)

Parameters of auth.passkeys.rename

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.passkeys.rename

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.passkeys.rename

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `label_disallowed_character`, `label_too_long`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.passkeys.rename

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/password/remove` auth.password.remove

Removes the account's password

Removes the account's password.

Access\: a signed-in session, after a recent step-up, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`PasswordRemoveRequest`](#shape-passwordremoverequest)

Parameters of auth.password.remove

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.password.remove

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.password.remove

| Code | Reasons |
| --- | --- |
| `auth_last_method` | `owner_needs_break_glass` |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.password.remove

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`auth_last_method`](#errors), [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`auth_busy`](#errors), [`accounts_unavailable`](#errors) |

### `POST /api/auth/password/set` auth.password.set

Sets or changes the account's password and answers any new recovery code

Sets or changes the account's password and answers any new recovery code.

Access\: a signed-in session, after a recent step-up, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`PasswordChangeRequest`](#shape-passwordchangerequest)

Parameters of auth.password.set

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.password.set

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`RecoveryCodeIssuedResponse`](#shape-recoverycodeissuedresponse) |

Reasons of auth.password.set

| Code | Reasons |
| --- | --- |
| `auth_password_rejected` | `breached`, `common`, `contains_forbidden_word`, `contains_username`, `too_long`, `too_short`, `unchanged` |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `current_password_required`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.password.set

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_password_rejected`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_password_owner_only`](#errors), [`auth_cross_origin`](#errors), [`auth_sso_only`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`auth_busy`](#errors), [`accounts_unavailable`](#errors), [`auth_breach_check_unavailable`](#errors) |

### `POST /api/auth/pending/passkey/begin` auth.pending.passkey.begin

Starts the passkey registration a pending sign-in enrols, unless the request's Origin header names another page

Starts the passkey registration a pending sign-in enrols, unless the request's Origin header names another page.

Access\: public\: no credential

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`TicketRequest`](#shape-ticketrequest)

Parameters of auth.pending.passkey.begin

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.pending.passkey.begin

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`CeremonyResponse`](#shape-ceremonyresponse) |

Reasons of auth.pending.passkey.begin

| Code | Reasons |
| --- | --- |
| `auth_origin_refused` | `host_not_covered`, `insecure_scheme`, `ip_host`, `no_origin`, `not_allowlisted` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.pending.passkey.begin

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_passkeys_unavailable`](#errors), [`auth_origin_refused`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_token_invalid`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/pending/passkey/finish` auth.pending.passkey.finish

Finishes a pending sign-in's passkey registration and signs in, or answers a temporary password's replacement set, with no session

Finishes a pending sign-in's passkey registration and signs in, or answers a temporary password's replacement set, with no session.

Access\: public\: no credential

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`RegistrationResponseJSON`](#shape-registrationresponsejson)

Parameters of auth.pending.passkey.finish

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `X-Auth-Ceremony` | header | yes | string | `1` to `4096` bytes; pattern `"^[\\x20-\\x7E]*$"` | |
| `X-Auth-Trusted-Device` | header | no | boolean | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.pending.passkey.finish

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`EnrolmentOutcome`](#shape-enrolmentoutcome) |

Reasons of auth.pending.passkey.finish

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | `single_owner`, and reasons not listed here |
| `auth_registration_closed` | `full` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body` |
| `unsupported_media_type` | `content_type` |

Errors of auth.pending.passkey.finish

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_passkeys_unavailable`](#errors), [`auth_not_discoverable`](#errors), [`auth_registration_failed`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_setup_token_required`](#errors), [`auth_token_invalid`](#errors), [`auth_ceremony_invalid`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_registration_closed`](#errors), [`auth_cross_origin`](#errors), [`auth_sso_only`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`auth_username_taken`](#errors), [`auth_setup_complete`](#errors), [`auth_duplicate_credential`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`auth_busy`](#errors), [`accounts_unavailable`](#errors) |

### `POST /api/auth/pending/totp/begin` auth.pending.totp.begin

Draws an authenticator app secret for a pending sign-in to enrol

Draws an authenticator app secret for a pending sign-in to enrol.

Access\: public\: no credential

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`TicketRequest`](#shape-ticketrequest)

Parameters of auth.pending.totp.begin

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.pending.totp.begin

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`PendingTOTPBeginResponse`](#shape-pendingtotpbeginresponse) |

Reasons of auth.pending.totp.begin

| Code | Reasons |
| --- | --- |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.pending.totp.begin

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_token_invalid`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_totp_disabled`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/pending/totp/finish` auth.pending.totp.finish

Enrols a pending sign-in's authenticator app with its first code and signs in, or answers a temporary password's replacement set, with no session

Enrols a pending sign-in's authenticator app with its first code and signs in, or answers a temporary password's replacement set, with no session.

Access\: public\: no credential

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`CodeRequest`](#shape-coderequest)

Parameters of auth.pending.totp.finish

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `X-Auth-Trusted-Device` | header | no | boolean | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.pending.totp.finish

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`EnrolmentOutcome`](#shape-enrolmentoutcome) |

Reasons of auth.pending.totp.finish

| Code | Reasons |
| --- | --- |
| `auth_code_invalid` | `code_invalid` |
| `auth_forbidden` | `single_owner`, and reasons not listed here |
| `auth_registration_closed` | `full` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.pending.totp.finish

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_code_invalid`](#errors), [`auth_setup_token_required`](#errors), [`auth_token_invalid`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_totp_disabled`](#errors), [`auth_registration_closed`](#errors), [`auth_cross_origin`](#errors), [`auth_sso_only`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`auth_username_taken`](#errors), [`auth_setup_complete`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`auth_busy`](#errors), [`accounts_unavailable`](#errors) |

### `POST /api/auth/profile/set-display-name` auth.profile.set\_display\_name

Updates the signed-in account's profile

Updates the signed-in account's profile.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`ProfileRequest`](#shape-profilerequest)

Parameters of auth.profile.set\_display\_name

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.profile.set\_display\_name

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`MeResponse`](#shape-meresponse) |

Reasons of auth.profile.set\_display\_name

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `display_name_disallowed_character`, `display_name_too_long`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.profile.set\_display\_name

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/recovery-code` auth.recovery\_code

Replaces the account's recovery code after a second-factor proof

Replaces the account's recovery code after a second-factor proof.

Access\: a signed-in session, after a recent step-up, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`SecondFactorProof`](#shape-secondfactorproof)

Parameters of auth.recovery\_code

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.recovery\_code

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`RecoveryCodeResponse`](#shape-recoverycoderesponse) |

Reasons of auth.recovery\_code

| Code | Reasons |
| --- | --- |
| `auth_code_invalid` | `code_invalid`, `code_reused`, `method_locked` |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `second_factor_proof_required`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.recovery\_code

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_passkeys_unavailable`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors), [`auth_code_invalid`](#errors), [`auth_ceremony_invalid`](#errors), [`auth_unknown_credential`](#errors), [`auth_assertion_failed`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_totp_disabled`](#errors), [`auth_cross_origin`](#errors), [`auth_sso_only`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`auth_busy`](#errors), [`accounts_unavailable`](#errors), [`auth_second_factor_unavailable`](#errors) |

### `GET /api/auth/rights` auth.rights

Lists what people and API keys may do in this app, as a form shows it

Lists what people and API keys may do in this app, as a form shows it.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

Answers of auth.rights

| Status | Answer |
| --- | --- |
| 200 OK | JSON array of [`Right`](#shape-right) or null |

Reasons of auth.rights

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie` |

Errors of auth.rights

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `GET /api/auth/security-log` auth.security\_log

Answers a page of the security log

Answers a page of the security log.

Access\: an API key with scope `api_keys`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `api_keys` or `key` (HTTP bearer) with scope `api_keys`

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

Parameters of auth.security\_log

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `kind` | query | no | array of string | `0` to `128` items; one name=value per element | |
| `sort` | query | no | [`LogOrder`](#shape-logorder) | | |
| `user` | query | no | integer | `1` to `9007199254740991` | |
| `actor` | query | no | integer | `1` to `9007199254740991` | |
| `actor_key` | query | no | integer | `1` to `9007199254740991` | |
| `seq_from` | query | no | integer | `1` to `9007199254740991` | |
| `seq_to` | query | no | integer | `1` to `9007199254740991` | |
| `limit` | query | no | integer | `1` to `500` | |

Answers of auth.security\_log

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`SecurityLogView`](#shape-securitylogview) |

Reasons of auth.security\_log

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | reasons not listed here |
| `auth_session_expired` | `old_cookie` |
| `bad_query` | `log_id`, `log_kind`, `log_limit`, `log_range` |

Errors of auth.security\_log

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_query`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/session/present` auth.session.present

Reports that a page of the current session is open in front of its person, which counts as a use of it

Reports that a page of the current session is open in front of its person, which counts as a use of it.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.session.present

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.session.present

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.session.present

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie` |

Errors of auth.session.present

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/session/renew` auth.session.renew

Gives the current session another cookie once its own is an hour old, when the page of somebody using it asks

Gives the current session another cookie once its own is an hour old, when the page of somebody using it asks.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.session.renew

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.session.renew

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`SessionRenewedResponse`](#shape-sessionrenewedresponse) |

Reasons of auth.session.renew

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.session.renew

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `GET /api/auth/sessions` auth.sessions

Lists the account's sessions

Lists the account's sessions.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

Answers of auth.sessions

| Status | Answer |
| --- | --- |
| 200 OK | JSON array of [`SessionView`](#shape-sessionview) or null |

Reasons of auth.sessions

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie` |

Errors of auth.sessions

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `DELETE /api/auth/sessions/{id}` auth.sessions.delete

Ends one of the account's sessions

Ends one of the account's sessions.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.sessions.delete

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | exactly `32` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.sessions.delete

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.sessions.delete

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.sessions.delete

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/sessions/{id}/rename` auth.sessions.rename

Renames one of the account's sessions

Renames one of the account's sessions.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`NameRequest`](#shape-namerequest)

Parameters of auth.sessions.rename

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | string | exactly `32` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.sessions.rename

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.sessions.rename

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `label_disallowed_character`, `label_too_long`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.sessions.rename

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/sessions/revoke-others` auth.sessions.revoke\_others

Ends every session of the account but the current one

Ends every session of the account but the current one.

Access\: a signed-in session, after a recent step-up, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.sessions.revoke\_others

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.sessions.revoke\_others

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.sessions.revoke\_others

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.sessions.revoke\_others

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/setup/password` auth.setup.password

Creates the first account with a password and answers a session or a pending sign-in

Creates the first account with a password and answers a session or a pending sign-in.

Access\: public\: no credential

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`SetupPasswordRequest`](#shape-setuppasswordrequest)

Parameters of auth.setup.password

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `X-Auth-Trusted-Device` | header | no | boolean | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.setup.password

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`SignInOutcome`](#shape-signinoutcome) |

Reasons of auth.setup.password

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | `no_usable_method`, and reasons not listed here |
| `auth_password_rejected` | `breached`, `common`, `contains_forbidden_word`, `contains_username`, `too_long`, `too_short` |
| `auth_username_invalid` | `disallowed_character`, `empty`, `not_an_address`, `too_long` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `bad_query` | `token_in_query` |
| `invalid_body` | `body`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.setup.password

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`bad_query`](#errors), [`auth_username_invalid`](#errors), [`auth_password_rejected`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_setup_token_required`](#errors), [`auth_token_invalid`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`auth_setup_complete`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`auth_busy`](#errors), [`accounts_unavailable`](#errors), [`auth_breach_check_unavailable`](#errors) |

### `GET /api/auth/state` auth.state

Answers what the sign-in screen offers\: setup, the sign-in methods and what needs HTTPS

Answers what the sign-in screen offers\: setup, the sign-in methods and what needs HTTPS.

Access\: public\: no credential

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

Answers of auth.state

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`StateResponse`](#shape-stateresponse) |

Errors of auth.state

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/stepup/code` auth.stepup.code

Steps up the current session with an authenticator app code

Steps up the current session with an authenticator app code.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`StepUpCodeRequest`](#shape-stepupcoderequest)

Parameters of auth.stepup.code

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.stepup.code

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.stepup.code

| Code | Reasons |
| --- | --- |
| `auth_code_invalid` | `code_invalid`, `code_reused`, `method_locked` |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.stepup.code

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors), [`auth_code_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_totp_disabled`](#errors), [`auth_cross_origin`](#errors), [`auth_sso_only`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors), [`auth_second_factor_unavailable`](#errors) |

### `POST /api/auth/stepup/passkey/begin` auth.stepup.passkey.begin

Starts the passkey assertion that steps up the current session, unless the request's Origin header names another page

Starts the passkey assertion that steps up the current session, unless the request's Origin header names another page.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.stepup.passkey.begin

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.stepup.passkey.begin

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`CeremonyResponse`](#shape-ceremonyresponse) |

Reasons of auth.stepup.passkey.begin

| Code | Reasons |
| --- | --- |
| `auth_origin_refused` | `host_not_covered`, `insecure_scheme`, `ip_host`, `no_origin`, `not_allowlisted` |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.stepup.passkey.begin

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`auth_passkeys_unavailable`](#errors), [`auth_origin_refused`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`auth_sso_only`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/stepup/passkey/finish` auth.stepup.passkey.finish

Finishes the passkey assertion that steps up the current session

Finishes the passkey assertion that steps up the current session.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`AuthenticationResponseJSON`](#shape-authenticationresponsejson)

Parameters of auth.stepup.passkey.finish

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `X-Auth-Ceremony` | header | yes | string | `1` to `4096` bytes; pattern `"^[\\x20-\\x7E]*$"` | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.stepup.passkey.finish

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.stepup.passkey.finish

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body` |
| `unsupported_media_type` | `content_type` |

Errors of auth.stepup.passkey.finish

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_passkeys_unavailable`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors), [`auth_ceremony_invalid`](#errors), [`auth_unknown_credential`](#errors), [`auth_assertion_failed`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`auth_sso_only`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/stepup/password` auth.stepup.password

Steps up the current session with the account's password, and a code of the authenticator app beside it for whoever has one

Steps up the current session with the account's password, and a code of the authenticator app beside it for whoever has one.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`PasswordRequest`](#shape-passwordrequest)

Parameters of auth.stepup.password

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.stepup.password

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.stepup.password

| Code | Reasons |
| --- | --- |
| `auth_code_invalid` | `code_invalid`, `code_reused`, `method_locked` |
| `auth_second_factor_required` | `second_factor_held` |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.stepup.password

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors), [`auth_code_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_password_owner_only`](#errors), [`auth_second_factor_required`](#errors), [`auth_totp_disabled`](#errors), [`auth_cross_origin`](#errors), [`auth_sso_only`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`auth_busy`](#errors), [`accounts_unavailable`](#errors), [`auth_second_factor_unavailable`](#errors) |

### `POST /api/auth/totp/begin` auth.totp.begin

Draws a new authenticator app secret for the account to enrol

Draws a new authenticator app secret for the account to enrol.

Access\: a signed-in session, after a recent step-up, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of auth.totp.begin

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.totp.begin

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`TOTPBeginResponse`](#shape-totpbeginresponse) |

Reasons of auth.totp.begin

| Code | Reasons |
| --- | --- |
| `auth_forbidden` | `totp_needs_password` |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.totp.begin

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_totp_disabled`](#errors), [`auth_cross_origin`](#errors), [`auth_sso_only`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `POST /api/auth/totp/finish` auth.totp.finish

Enrols or replaces the account's authenticator app and answers any new recovery code

Enrols or replaces the account's authenticator app and answers any new recovery code.

Access\: a signed-in session, after a recent step-up, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Shown once\: the answer carries a secret shown once, which no later call answers again

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`TOTPFinishRequest`](#shape-totpfinishrequest)

Parameters of auth.totp.finish

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.totp.finish

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`RecoveryCodeIssuedResponse`](#shape-recoverycodeissuedresponse) |

Reasons of auth.totp.finish

| Code | Reasons |
| --- | --- |
| `auth_code_invalid` | `code_invalid`, `code_reused`, `current_code_invalid`, `method_locked` |
| `auth_forbidden` | `totp_needs_password` |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `second_factor_proof_required`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.totp.finish

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors), [`auth_code_invalid`](#errors), [`auth_token_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_totp_disabled`](#errors), [`auth_cross_origin`](#errors), [`auth_sso_only`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`auth_busy`](#errors), [`accounts_unavailable`](#errors), [`auth_second_factor_unavailable`](#errors) |

### `POST /api/auth/totp/remove` auth.totp.remove

Removes the account's authenticator app

Removes the account's authenticator app.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`FactorRemovalRequest`](#shape-factorremovalrequest)

Parameters of auth.totp.remove

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. The adapter access reads it where this row acts on the session or the API key of the request\: a write by a signed-in session must name its account, a key none, and another account is refused account\_mismatch. Where nobody is known yet, such as at a sign-in, it is ignored. |

Answers of auth.totp.remove

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of auth.totp.remove

| Code | Reasons |
| --- | --- |
| `auth_code_invalid` | `code_invalid`, `code_reused`, `method_locked` |
| `auth_last_method` | `last_second_factor`, `owner_needs_break_glass` |
| `auth_session_expired` | `old_cookie`, `session_gone` |
| `bad_body` | `body`, `malformed_json`, `trailing_data` |
| `invalid_body` | `body`, `second_factor_proof_required`, `unknown_field` |
| `unsupported_media_type` | `content_type` |

Errors of auth.totp.remove

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`auth_passkeys_unavailable`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors), [`auth_code_invalid`](#errors), [`auth_ceremony_invalid`](#errors), [`auth_unknown_credential`](#errors), [`auth_assertion_failed`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`auth_cross_origin`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`auth_last_method`](#errors), [`account_mismatch`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors), [`auth_second_factor_unavailable`](#errors) |

### `GET /api/auth/webauthn/signals` auth.webauthn.signals

Answers the passkeys and user details the browser's WebAuthn signal calls report

Answers the passkeys and user details the browser's WebAuthn signal calls report.

Access\: a signed-in session, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`)

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

Answers of auth.webauthn.signals

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`PasskeySignals`](#shape-passkeysignals) |

Reasons of auth.webauthn.signals

| Code | Reasons |
| --- | --- |
| `auth_session_expired` | `old_cookie`, `session_gone` |

Errors of auth.webauthn.signals

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`auth_passkeys_unavailable`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `GET /.well-known/change-password` auth.well\_known.change\_password

Redirects a password manager to the app's change-password page

Redirects a password manager to the app's change-password page.

Access\: public\: no credential

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

Answers of auth.well\_known.change\_password

| Status | Answer |
| --- | --- |
| 302 Found | no body; header `Location` |

Errors of auth.well\_known.change\_password

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |

### `GET /.well-known/passkey-endpoints` auth.well\_known.passkey\_endpoints

Answers a credential manager the app's passkey pages and the algorithms a registration offers while passkeys work

Answers a credential manager the app's passkey pages and the algorithms a registration offers while passkeys work.

Access\: public\: no credential

Adapter\: `access`

Admitted by\: `access`, which decides itself who may call this

Answers of auth.well\_known.passkey\_endpoints

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`PasskeyEndpointsResponse`](#shape-passkeyendpointsresponse) |

Errors of auth.well\_known.passkey\_endpoints

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

## Area `backups`

The backups of the app\: each night's, those by hand and by a key, and the way back to one. No call hands out a file.

### `GET /api/backups/attempts/{attempt}` backups.attempts.get

Read how an attempt went

Answers whether the backup is made, or its settings are back. The app knows the last twenty attempts until it ends. After that the list of the backups says what was made, and the history of the settings what was changed.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `backupapi`

Parameters of backups.attempts.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `attempt` | path | yes | string | `1` to `255` bytes | |

Answers of backups.attempts.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Attempt`](#shape-attempt) |

Errors of backups.attempts.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`backup_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`backup_running`](#errors), [`backup_folder_gone`](#errors), [`backup_newer`](#errors), [`backup_older`](#errors), [`backup_damaged`](#errors), [`backup_other_app`](#errors), [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/backups/back` backups.back

Go back to an earlier state

Replaces all data of the app with that of an earlier state, as bringing a backup back does.

Access\: a signed-in session with scope `settings`, after a recent full sign-in, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `backupapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Back`](#shape-back)

Parameters of backups.back

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of backups.back

| Status | Answer |
| --- | --- |
| 202 Accepted | JSON [`Asked`](#shape-asked) |

Errors of backups.back

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_body`](#errors), [`invalid_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`backup_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`backup_running`](#errors), [`backup_not_agreed`](#errors), [`backup_newer`](#errors), [`backup_older`](#errors), [`backup_damaged`](#errors), [`backup_other_app`](#errors), [`backup_folder_gone`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/backups/folders` backups.folders

Read the folders to choose from

Answers the folders that can hold the backups, by name, whether each lies on the disk of the data, and which one is chosen.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `backupapi`

Answers of backups.folders

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Folders`](#shape-folders) |

Errors of backups.folders

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`backup_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`backup_running`](#errors), [`backup_folder_gone`](#errors), [`backup_newer`](#errors), [`backup_older`](#errors), [`backup_damaged`](#errors), [`backup_other_app`](#errors), [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/backups/make` backups.make

Make a backup now

Begins a backup and answers the name of the attempt. Read that attempt until it has ended. An API key makes one in five minutes.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `backupapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of backups.make

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of backups.make

| Status | Answer |
| --- | --- |
| 202 Accepted | JSON [`Attempt`](#shape-attempt) |

Errors of backups.make

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`backup_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`backup_running`](#errors), [`backup_folder_gone`](#errors), [`backup_newer`](#errors), [`backup_older`](#errors), [`backup_damaged`](#errors), [`backup_other_app`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`backup_recent`](#errors), [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/backups/move` backups.move

Choose the folder for the backups

Sends the backups to another folder from now on. Those that are there already stay where they are.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `backupapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Move`](#shape-move)

Parameters of backups.move

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of backups.move

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Errors of backups.move

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_body`](#errors), [`invalid_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`backup_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`backup_running`](#errors), [`backup_folder_gone`](#errors), [`backup_folder_closed`](#errors), [`backup_newer`](#errors), [`backup_older`](#errors), [`backup_damaged`](#errors), [`backup_other_app`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/backups/replaced` backups.replaced

Read the earlier states of the app

Answers what an update, a restore or a reset has replaced, until when it is kept, and whether this version can go back to it.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Adapter\: `backupapi`

Answers of backups.replaced

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Replaced`](#shape-replaced) |

Errors of backups.replaced

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`backup_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`backup_running`](#errors), [`backup_folder_gone`](#errors), [`backup_newer`](#errors), [`backup_older`](#errors), [`backup_damaged`](#errors), [`backup_other_app`](#errors), [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/backups/restore` backups.restore

Bring a backup back

Replaces all data of the app with that of the backup. The app starts again for it. What was there before stays among the earlier states. The state of the backups says how it went, under the time that this call answers.

Access\: a signed-in session with scope `settings`, after a recent full sign-in, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `backupapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Restore`](#shape-restore)

Parameters of backups.restore

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of backups.restore

| Status | Answer |
| --- | --- |
| 202 Accepted | JSON [`Asked`](#shape-asked) |

Errors of backups.restore

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`backup_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`backup_folder_gone`](#errors), [`backup_running`](#errors), [`backup_not_agreed`](#errors), [`backup_newer`](#errors), [`backup_older`](#errors), [`backup_damaged`](#errors), [`backup_other_app`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/backups/runs` backups.runs

Read which backups there are

Answers each backup with when, why and by whom it was made, how much is in it, what is not, and whether this version can take it back. The newest is first.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Adapter\: `backupapi`

Answers of backups.runs

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Runs`](#shape-runs) |

Errors of backups.runs

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`backup_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`backup_folder_gone`](#errors), [`backup_running`](#errors), [`backup_newer`](#errors), [`backup_older`](#errors), [`backup_damaged`](#errors), [`backup_other_app`](#errors), [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `DELETE /api/backups/runs/{run}` backups.runs.delete

Delete a backup

Deletes a backup with all its files, for good.

Access\: a signed-in session with scope `settings`, after a recent full sign-in, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `backupapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of backups.runs.delete

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `run` | path | yes | string | `1` to `255` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of backups.runs.delete

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Errors of backups.runs.delete

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`backup_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`backup_running`](#errors), [`backup_folder_gone`](#errors), [`backup_newer`](#errors), [`backup_older`](#errors), [`backup_damaged`](#errors), [`backup_other_app`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/backups/settings` backups.settings

Bring back the settings of a backup alone

Begins to bring back the settings of a backup and answers the name of the attempt. Read that attempt until it has ended. The data of today stays, and the app goes on running. What belongs to this installation, such as its address, stays, and the values of the backup are offered. A backup has no secrets, so the attempt names those that a person has to type. It asks for the rights that bringing in a file of settings asks for.

Access\: a signed-in session with scope `settings`, after a recent full sign-in, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `backupapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`SettingsOf`](#shape-settingsof)

Parameters of backups.settings

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of backups.settings

| Status | Answer |
| --- | --- |
| 202 Accepted | JSON [`Attempt`](#shape-attempt) |

Errors of backups.settings

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`right_missing`](#errors), [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`backup_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`backup_running`](#errors), [`backup_folder_gone`](#errors), [`backup_not_agreed`](#errors), [`backup_newer`](#errors), [`backup_damaged`](#errors), [`backup_other_app`](#errors), [`backup_older`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/backups/state` backups.state

Read how the backups stand

Answers when the last good one was made, whether one is being made, what is wrong, how many of each thing there are now, in which time zone the hour of the nightly one is, and how the last way back went.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Adapter\: `backupapi`

Answers of backups.state

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`State`](#shape-state) |

Errors of backups.state

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`backup_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`backup_running`](#errors), [`backup_folder_gone`](#errors), [`backup_newer`](#errors), [`backup_older`](#errors), [`backup_damaged`](#errors), [`backup_other_app`](#errors), [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/backups/withdraw` backups.withdraw

Take back what waits for the restart

Takes back a wish for a backup or an earlier state that waits because the app has not started again. It names the one it means, and is refused when that one does not wait any more.

Access\: a signed-in session with scope `settings`, after a recent full sign-in, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `backupapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Withdraw`](#shape-withdraw)

Parameters of backups.withdraw

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of backups.withdraw

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Errors of backups.withdraw

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_body`](#errors), [`invalid_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`backup_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`backup_running`](#errors), [`backup_folder_gone`](#errors), [`backup_newer`](#errors), [`backup_older`](#errors), [`backup_damaged`](#errors), [`backup_other_app`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

## Area `connections`

The keys for GitHub, a GitHub App or a personal access token each, and the accounts they serve.

### `POST /api/connections/finish-app` connections.finish\_app

Take over a new GitHub App

Turns the code that GitHub has given into the App and its key, and keeps the key as forge.connect does. Its owner then says at install\_url which repositories the App may reach. After a lost answer the key is there under the App's name, or the form has ended\: see connections.list.

Access\: an API key with scope `connections`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `connections` or `key` (HTTP bearer) with scope `connections`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`FinishApp`](#shape-finishapp)

Parameters of connections.finish\_app

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of connections.finish\_app

| Status | Answer |
| --- | --- |
| 201 Created | JSON [`AppMade`](#shape-appmade) |

Errors of connections.finish\_app

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_body`](#errors), [`invalid_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`app_form_ended`](#errors), [`app_code_refused`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`app_not_fetched`](#errors), [`app_key_lost`](#errors), [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/connections/{key}` connections.get

Read a key for GitHub

Answers one key as connections.list does.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of connections.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `key` | path | yes | string | `1` to `256` bytes | |

Answers of connections.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`ConnectionView`](#shape-connectionview) |

Errors of connections.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`connection_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/connections` connections.list

List the keys for GitHub

Answers each key by name, never its text\: what is wrong with it, the accounts it serves, and those it reaches too.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Search\: [`q`](#searching-sorting-and-counting-a-list) finds words in `name`, `accounts`

Parameters of connections.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `q` | query | no | string | `1` to `256` bytes | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of connections.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`List_ConnectionView`](#shape-list_connectionview) |

Errors of connections.list

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/connections/{key}/refresh` connections.refresh

Read what a key reaches

Has the accounts and repositories that the key reaches read again now. The answer comes at once, and reading in connections.get says when it ended. A repeat asks once more.

Access\: an API key with scope `connections`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `connections` or `key` (HTTP bearer) with scope `connections`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of connections.refresh

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `key` | path | yes | string | `1` to `256` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of connections.refresh

| Status | Answer |
| --- | --- |
| 202 Accepted | no body |

Errors of connections.refresh

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`connection_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/connections/start-app` connections.start\_app

Begin to make a GitHub App

Answers the form that makes a private GitHub App with the rights that manade needs, for a browser to send to GitHub. A person presses a button there, and GitHub sends the browser to return\_to with a code and the state behind it, for connections.finish\_app. One App serves one owner, so make one for each. The form counts for an hour, for who asked for it, and until manade starts again. Whoever sees the code can fetch the key of the App until somebody has turned the code in.

Access\: an API key with scope `connections`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `connections` or `key` (HTTP bearer) with scope `connections`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`NewApp`](#shape-newapp)

Parameters of connections.start\_app

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of connections.start\_app

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`AppForm`](#shape-appform) |

Errors of connections.start\_app

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`key_file_missing`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/connections/{key}/take-account` connections.take\_account

Serve an account with this key

Gives the key an account that another key serves, once GitHub has answered that the key reaches it, with the repositories that it reaches there. The other key keeps its other accounts. Where the key serves the account already it stays so. A call that is sent again after somebody gave the account to another key takes it back.

Access\: an API key with scope `connections`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `connections` or `key` (HTTP bearer) with scope `connections`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`TakeAccount`](#shape-takeaccount)

Parameters of connections.take\_account

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `key` | path | yes | string | `1` to `256` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of connections.take\_account

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`ConnectionView`](#shape-connectionview) |

Errors of connections.take\_account

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_body`](#errors), [`invalid_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`connection_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_not_reached`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/connections/take-over` connections.take\_over

Work with a scale set that manade did not make

Has manade work from now on with a scale set or a runner group at GitHub that has the name of one of its kinds of job and that it did not make, such as one of an earlier installation. status.get names each under name\_taken. manade changes it as if it were its own\: a runner group then lets in the repositories that manade serves and no others, a scale set that takes jobs by other words is made anew, and what no kind of job needs any more is deleted. The answer comes at once, and the condition is gone once manade works with it.

Access\: an API key with scope `connections`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `connections` or `key` (HTTP bearer) with scope `connections`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`TakeOver`](#shape-takeover)

Parameters of connections.take\_over

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of connections.take\_over

| Status | Answer |
| --- | --- |
| 202 Accepted | no body |

Errors of connections.take\_over

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`name_not_taken`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/connections/take-over-all` connections.take\_over\_all

Work with everything that is in the way

Does what connections.take\_over does with each scale set and runner group that status.get names under name\_taken now, as after an update from an older manade or with a new store. Take it only where all of them are yours. A runner group that is taken over can hold scale sets that are in the way next, and a call that fails has taken over what came before it, so ask again while status.get names some.

Access\: an API key with scope `connections`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `connections` or `key` (HTTP bearer) with scope `connections`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of connections.take\_over\_all

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of connections.take\_over\_all

| Status | Answer |
| --- | --- |
| 202 Accepted | JSON [`TakenOver`](#shape-takenover) |

Errors of connections.take\_over\_all

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

## Area `document`

The API's own description\: its version, its OpenAPI document, its reference page and its API catalog.

### `GET /.well-known/api-catalog` document.api\_catalog

Read the API catalog

Answers the RFC 9727 API catalog, which links this API's document and reference.

Access\: public\: no credential

Adapter\: `document`

Answers of document.api\_catalog

| Status | Answer |
| --- | --- |
| 200 OK | bytes of `application/linkset+json` |

Errors of document.api\_catalog

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 426 Upgrade Required | [`http11_required`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |

### `GET /api/openapi.json` document.get

Read the API document

Answers this API's committed OpenAPI document.

Access\: public\: no credential

Adapter\: `document`

Answers of document.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON any JSON value |

Errors of document.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 426 Upgrade Required | [`http11_required`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |

### `GET /api/reference` document.reference

Read the API reference

Answers the reference page rendered from this API's OpenAPI document.

Access\: public\: no credential

Adapter\: `document`

Answers of document.reference

| Status | Answer |
| --- | --- |
| 200 OK | bytes of `text/html` |

Errors of document.reference

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 426 Upgrade Required | [`http11_required`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |

### `GET /api/version` document.version

Read the API version

Answers the API's version, which every other answer carries as `Wire-Version`. A program asks here before its first write, and stops when it does not fit\: it fits when the first numbers are the same and the server's second number is not lower.

Access\: public\: no credential

Adapter\: `document`

Answers of document.version

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`VersionAnswer`](#shape-versionanswer) |

Errors of document.version

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |

## Area `forge`

Connects a forge account\: detects the forge, runs a device sign-in, checks what a credential can do, and saves or removes the connection.

### `POST /api/forges/connect` forge.connect

Save a tested connection

Checks the draft again and saves it with the app's own data where the key still holds the credential forge.test saw, answering the saved connection's version. The test\_ticket is the precondition\: a credential changed since the test answers connection\_changed with nothing sent or written, and a save whose answer was lost answers the same version when sent again.

Access\: an API key with scope `connections`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `connections` or `key` (HTTP bearer) with scope `connections`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it. Actions\: `secret_retarget`.

Adapter\: `forgewire`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`SaveRequest_Connection`](#shape-saverequest_connection)

Parameters of forge.connect

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of forge.connect

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`SaveResult`](#shape-saveresult) |

Reasons of forge.connect

| Code | Reasons |
| --- | --- |
| `connection_invalid` | reasons not listed here |
| `connection_refused` | reasons not listed here |
| `forge_app_key_invalid` | reasons not listed here |
| `forge_device_denied` | reasons not listed here |
| `forge_device_expired` | reasons not listed here |
| `forge_rate_limited` | reasons not listed here |
| `forge_refused` | reasons not listed here |
| `forge_token_invalid` | reasons not listed here |
| `forge_unknown_product` | reasons not listed here |
| `forge_unreachable` | reasons not listed here |
| `reconnect_required` | reasons not listed here |

Errors of forge.connect

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`forge_unknown_product`](#errors), [`forge_token_invalid`](#errors), [`forge_app_key_invalid`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`connection_forbidden`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_recent_auth_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`connection_changed`](#errors), [`reconnect_required`](#errors), [`forge_device_pending`](#errors), [`grant_consumed`](#errors), [`forge_device_denied`](#errors), [`connection_account_changed`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 410 Gone | [`forge_device_expired`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`forge_refused`](#errors), [`connection_invalid`](#errors), [`connection_refused`](#errors), [`forge_caps_insufficient`](#errors) |
| 429 Too Many Requests | [`forge_rate_limited`](#errors), [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`forge_unreachable`](#errors), [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_unavailable`](#errors), [`store_failed`](#errors), [`key_file_missing`](#errors), [`accounts_unavailable`](#errors) |

### `DELETE /api/forges/{key}` forge.delete

Remove a connection

Removes the connection where it is still at the version the person confirmed, then asks the forge, once and where it can end a token at all, to end one that a sign-in brought. A token that a person made stays, since other programs may use it, unless end\_token is true. revoked says whether the token is ended\: the forge ended it, or said that it was no longer valid. A version the key no longer holds answers connection\_changed with nothing removed, and a removal already done answers success.

Access\: an API key with scope `connections`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `connections` or `key` (HTTP bearer) with scope `connections`

Adapter\: `forgewire`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of forge.delete

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `key` | path | yes | string | `1` to `256` bytes | |
| `version` | query | yes | string | `1` to `19` bytes | |
| `end_token` | query | no | boolean | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of forge.delete

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`RemoveResult`](#shape-removeresult) |

Reasons of forge.delete

| Code | Reasons |
| --- | --- |
| `connection_invalid` | reasons not listed here |
| `connection_refused` | reasons not listed here |

Errors of forge.delete

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`connection_forbidden`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`connection_changed`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 422 Unprocessable Entity | [`connection_invalid`](#errors), [`connection_refused`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_unavailable`](#errors), [`store_failed`](#errors), [`accounts_unavailable`](#errors) |

### `POST /api/forges/test` forge.test

Test a connection

Reads what the draft's credential can do at its destination\: the account and its owners, every grant key's verdict, the probe's reach and permissions and the consumer's own checks, with the test\_ticket forge.connect takes back. A draft that keeps a saved secret at another destination is the action secret\_retarget, of whom the app lets do that.

Access\: an API key with scope `connections`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `connections` or `key` (HTTP bearer) with scope `connections`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it. Actions\: `secret_retarget`.

Adapter\: `forgewire`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`DraftRequest_Connection`](#shape-draftrequest_connection)

Parameters of forge.test

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of forge.test

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`TestResult`](#shape-testresult) |

Reasons of forge.test

| Code | Reasons |
| --- | --- |
| `connection_invalid` | reasons not listed here |
| `connection_refused` | reasons not listed here |
| `forge_app_key_invalid` | reasons not listed here |
| `forge_device_denied` | reasons not listed here |
| `forge_device_expired` | reasons not listed here |
| `forge_rate_limited` | reasons not listed here |
| `forge_refused` | reasons not listed here |
| `forge_token_invalid` | reasons not listed here |
| `forge_unknown_product` | reasons not listed here |
| `forge_unreachable` | reasons not listed here |
| `reconnect_required` | reasons not listed here |

Errors of forge.test

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`forge_unknown_product`](#errors), [`forge_token_invalid`](#errors), [`forge_app_key_invalid`](#errors), [`bad_body`](#errors), [`invalid_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`connection_forbidden`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_recent_auth_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`connection_changed`](#errors), [`reconnect_required`](#errors), [`forge_device_pending`](#errors), [`grant_consumed`](#errors), [`forge_device_denied`](#errors), [`connection_account_changed`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 410 Gone | [`forge_device_expired`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`forge_refused`](#errors), [`connection_invalid`](#errors), [`connection_refused`](#errors) |
| 429 Too Many Requests | [`forge_rate_limited`](#errors), [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`forge_unreachable`](#errors) |
| 503 Service Unavailable | [`store_unavailable`](#errors), [`store_failed`](#errors), [`key_file_missing`](#errors), [`accounts_unavailable`](#errors) |

## Area `hosts`

The machines that run the jobs, and the codes that they join with.

### `POST /api/hosts/{name}/apply-now` hosts.apply\_now

Apply a machine's settings now

Ends the jobs that a change of a machine's network waits for, so that it takes place at once. GitHub calls them failed. The answer comes at once, and waited\_for in hosts.get says how many are left. Without such jobs it changes nothing.

Access\: an API key with scope `jobs`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `jobs` or `key` (HTTP bearer) with scope `jobs`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of hosts.apply\_now

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of hosts.apply\_now

| Status | Answer |
| --- | --- |
| 202 Accepted | JSON [`HostView`](#shape-hostview) |

Errors of hosts.apply\_now

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`pool_behind`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/hosts/{name}/broken` hosts.broken

List a machine's runners that broke without a job

Answers the runners that ended badly before GitHub gave them a job, newest first, such as with an image whose start fails. No job has them, so they are not in runs.list. One whose job GitHub has not told yet stands here until then. manade keeps each for a day, and the last 20 of each machine for as many days as history.evidence\_days says.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of hosts.broken

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of hosts.broken

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`List_BrokenRunner`](#shape-list_brokenrunner) |

Errors of hosts.broken

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/hosts/{name}/broken/{id}/diagnostics` hosts.broken.diagnostics

Read what GitHub's runner wrote before it broke

Answers the diagnostics folder of a runner that broke without a job as a tar file.

Access\: an API key with scope `logs`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `logs` or `key` (HTTP bearer) with scope `logs`

Parameters of hosts.broken.diagnostics

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `id` | path | yes | integer | `1` to `9007199254740991` | |

Answers of hosts.broken.diagnostics

| Status | Answer |
| --- | --- |
| 200 OK | bytes of `application/x-tar` |

Errors of hosts.broken.diagnostics

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`broken_runner_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 426 Upgrade Required | [`http11_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/hosts/{name}/broken/{id}/log` hosts.broken.log

Read the end of a broken runner's log

Answers the last part of what a runner wrote that broke without a job, as plain text.

Access\: an API key with scope `logs`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `logs` or `key` (HTTP bearer) with scope `logs`

Parameters of hosts.broken.log

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `id` | path | yes | integer | `1` to `9007199254740991` | |

Answers of hosts.broken.log

| Status | Answer |
| --- | --- |
| 200 OK | bytes of `text/plain` |

Errors of hosts.broken.log

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`broken_runner_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 426 Upgrade Required | [`http11_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/hosts/{name}/cancel-join` hosts.cancel\_join

End a machine's join code

Ends the join code of a machine that nobody has used. A machine that has joined stays. A repeat changes nothing.

Access\: an API key with scope `add_runners`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `add_runners` or `key` (HTTP bearer) with scope `add_runners`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of hosts.cancel\_join

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of hosts.cancel\_join

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`HostView`](#shape-hostview) |

Errors of hosts.cancel\_join

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/hosts` hosts.create

Add a machine

Adds a machine by name, with the settings given or the usual ones. One on the computer of the control plane joins by itself. Another computer needs a code from hosts.join. A name that is there is refused.

Access\: an API key with scope `add_runners`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `add_runners` or `key` (HTTP bearer) with scope `add_runners`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`NewHost`](#shape-newhost)

Parameters of hosts.create

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of hosts.create

| Status | Answer |
| --- | --- |
| 201 Created | JSON [`HostView`](#shape-hostview) |

Errors of hosts.create

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`profile_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_in_use`](#errors), [`profile_in_use`](#errors), [`host_name_in_use`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`access_all_elevated`](#errors), [`address_not_private`](#errors), [`beside_open`](#errors), [`holds_control_plane`](#errors), [`host_forbids`](#errors), [`host_blocks`](#errors), [`image_needs`](#errors), [`image_forbids`](#errors), [`needs_ipv6`](#errors), [`needs_open_host`](#errors), [`needs_setuid`](#errors), [`over_room`](#errors), [`profile_refuses`](#errors), [`protected_path`](#errors), [`registry_unreachable`](#errors), [`star_alone`](#errors), [`subnet_taken`](#errors), [`writable_above`](#errors), [`repository_leaving`](#errors), [`part_too_large`](#errors), [`repository_public`](#errors), [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `DELETE /api/hosts/{name}` hosts.delete

Take a machine away

Takes a machine out of the settings, with its key and its join code, so it cannot come back without a new code. It gets no new job. Those that run there end by themselves, and the machine is let go after the last one. It is refused while a kind of job names the machine.

Access\: an API key with scope `runners`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `runners` or `key` (HTTP bearer) with scope `runners`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag, and `host_unknown` then means done

Parameters of hosts.delete

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of hosts.delete

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Errors of hosts.delete

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_in_use`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/hosts/{name}/events` hosts.events

List what happened to a machine

Answers when a machine took jobs and when it did not, and why, its restarts, its new images, and each test with another result than the one before, newest first. manade keeps it for 30 days.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of hosts.events

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `kind` | query | no | array of [`HostEventKind`](#shape-hosteventkind) | `1` to `10` items; one name=value per element | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |
| `counts` | query | no | boolean | | |

Answers of hosts.events

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Rows_HostEvent`](#shape-rows_hostevent) |

Errors of hosts.events

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/hosts/{name}` hosts.get

Read a machine

Answers one machine as hosts.list does.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of hosts.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |

Answers of hosts.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`HostView`](#shape-hostview) |

Errors of hosts.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/hosts/{name}/join` hosts.join

Make a join code for a machine

Answers a code that another computer joins with once, within ten minutes, under this name. It ends an earlier code that nobody has used. A machine that has the name now keeps it until the new one comes, and is then let go. One on the control plane's own computer cannot connect anew while a code is open for its name, so end a code that you do not need with hosts.cancel\_join.

Access\: an API key with scope `add_runners`, after a recent full sign-in

Credentials\: `session` (cookie `__Host-manade_session`) with scope `add_runners` or `key` (HTTP bearer) with scope `add_runners`

Shown once\: the answer carries a secret shown once, which no later call answers again

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of hosts.join

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of hosts.join

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`JoinCode`](#shape-joincode) |

Errors of hosts.join

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_address_unusable`](#errors), [`host_listener_down`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/hosts` hosts.list

List the machines

Answers each machine by name\: its settings, whether it takes jobs and why not, and what its jobs have of it.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Search\: [`q`](#searching-sorting-and-counting-a-list) finds words in `name`

Parameters of hosts.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `q` | query | no | string | `1` to `256` bytes | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |
| `offers` | query | no | boolean | | |

Answers of hosts.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`List_HostView`](#shape-list_hostview) |

Errors of hosts.list

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/hosts/{name}/pause` hosts.pause

Pause a machine

Has a machine take no new job. Those that run there go on. A repeat changes nothing.

Access\: an API key with scope `jobs`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `jobs` or `key` (HTTP bearer) with scope `jobs`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of hosts.pause

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of hosts.pause

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`HostView`](#shape-hostview) |

Errors of hosts.pause

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/hosts/{name}/resume` hosts.resume

Have a machine take jobs again

Ends a pause. A repeat changes nothing.

Access\: an API key with scope `jobs`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `jobs` or `key` (HTTP bearer) with scope `jobs`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of hosts.resume

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of hosts.resume

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`HostView`](#shape-hostview) |

Errors of hosts.resume

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/hosts/{name}` hosts.save

Save a machine's settings

Saves the settings of a machine whole, under the tag they were read with. What the lines in its own start file do not allow is refused, once it has said what they are (limits in hosts.get). A machine keeps running its jobs, and takes a change of its network once those that need the old one have ended.

Access\: an API key with scope `runners`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `runners` or `key` (HTTP bearer) with scope `runners`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Request body\: JSON [`SaveHost`](#shape-savehost)

Parameters of hosts.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of hosts.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`HostView`](#shape-hostview) |

Errors of hosts.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`profile_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_in_use`](#errors), [`profile_in_use`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`access_all_elevated`](#errors), [`address_not_private`](#errors), [`beside_open`](#errors), [`holds_control_plane`](#errors), [`host_forbids`](#errors), [`host_blocks`](#errors), [`image_needs`](#errors), [`image_forbids`](#errors), [`needs_ipv6`](#errors), [`needs_open_host`](#errors), [`needs_setuid`](#errors), [`over_room`](#errors), [`profile_refuses`](#errors), [`protected_path`](#errors), [`registry_unreachable`](#errors), [`star_alone`](#errors), [`subnet_taken`](#errors), [`writable_above`](#errors), [`repository_leaving`](#errors), [`part_too_large`](#errors), [`repository_public`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/hosts/{name}/test` hosts.test

Test what a machine's jobs can reach

Has a machine test now that its jobs reach nothing of your network. It does so by itself every ten minutes, and after each change. The answer comes at once, and test\_ended\_at in hosts.get says when it has ended. A machine that takes jobs goes on taking them meanwhile. A repeat asks once more.

Access\: an API key with scope `jobs`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `jobs` or `key` (HTTP bearer) with scope `jobs`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of hosts.test

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of hosts.test

| Status | Answer |
| --- | --- |
| 202 Accepted | JSON [`HostView`](#shape-hostview) |

Errors of hosts.test

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_not_up`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/hosts/{name}/tests` hosts.tests

List a machine's tests

Answers the tests of what a machine's jobs can reach, newest first, and why one did not pass. hosts.tests.get has the checks of one. manade keeps them for 30 days.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of hosts.tests

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of hosts.tests

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`List_HostTest`](#shape-list_hosttest) |

Errors of hosts.tests

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/hosts/{name}/tests/{id}` hosts.tests.get

Read a test of a machine

Answers one test with its checks\: what a job tried to reach, and what came of it.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of hosts.tests.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `63` bytes | |
| `id` | path | yes | integer | `1` to `9007199254740991` | |

Answers of hosts.tests.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`HostTestView`](#shape-hosttestview) |

Errors of hosts.tests.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`host_test_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

## Area `jobs`

The jobs that run or wait, why they wait, and ending one.

### `POST /api/jobs/{id}/cancel` jobs.cancel

End a job

Ends a job that runs. The answer comes at once, with the job in the state ending, and runs.get has it once it has ended, with the exit stopped. GitHub calls it failed. A repeat changes nothing. manade does not end a job that has no runner yet, so cancel that one at GitHub.

Access\: an API key with scope `jobs`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `jobs` or `key` (HTTP bearer) with scope `jobs`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of jobs.cancel

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of jobs.cancel

| Status | Answer |
| --- | --- |
| 202 Accepted | JSON [`JobView`](#shape-jobview) |

Errors of jobs.cancel

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`job_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`job_not_started`](#errors), [`job_out_of_reach`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/jobs/{id}` jobs.get

Read a job that runs or waits

Answers one job as jobs.list does. One that has ended is in runs.get under the same number. One that GitHub takes back from manade and gives again, since no runner came for it within minutes, has another number then.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of jobs.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |

Answers of jobs.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`JobView`](#shape-jobview) |

Errors of jobs.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`job_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/jobs` jobs.list

List the jobs that run or wait

Answers each job that runs or waits, those that run first and then the oldest, and why each waits. Only the repositories that are served are read, so the jobs of another one are not there\: repositories.list says which are served, and when the waiting jobs of each were read.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Search\: [`q`](#searching-sorting-and-counting-a-list) finds words in `repository`, `job`, `workflow`

Parameters of jobs.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `q` | query | no | string | `1` to `256` bytes | |
| `account` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `repository` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `profile` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `host` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `state` | query | no | array of [`JobState`](#shape-jobstate) | `1` to `3` items; one name=value per element | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |
| `offers` | query | no | boolean | | |
| `counts` | query | no | boolean | | |

Answers of jobs.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Rows_JobView`](#shape-rows_jobview) |

Errors of jobs.list

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

## Area `journal`

Who did what to manade, and what it did by itself.

### `GET /api/journal` journal.list

List who did what

Answers the acts on manade, newest first\: each save of the settings, each act on a machine or a key for GitHub, and what manade did by itself. The fact change of settings\_saved is the id of the line in settings.changes that names the fields.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Search\: [`q`](#searching-sorting-and-counting-a-list) finds words in `subject`, `by`

Parameters of journal.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `q` | query | no | string | `1` to `256` bytes | |
| `action` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `subject` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `by` | query | no | array of [`DoerKind`](#shape-doerkind) | `1` to `10` items; one name=value per element | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |
| `counts` | query | no | boolean | | |

Answers of journal.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Rows_JournalLine`](#shape-rows_journalline) |

Errors of journal.list

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

## Area `lists`

Tells a page when a list it shows has changed, so that it reads the list again.

### `GET /api/lists/live` lists.live

Hear when a list changes

Says at which version each of the lists is\: when the stream opens, after each change, and at least every 15 seconds. A list shown at another version than the one said is read again. A list that is missing may not be read by the caller.

Access\: an API key with scope `view`, not counted as session activity

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of lists.live

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `kind` | query | yes | array of string | `1` to `64` items; one name=value per element | |

Answers of lists.live

| Status | Answer |
| --- | --- |
| 200 OK | an event stream (`text/event-stream`) of the events below |

Events of lists.live

| Event | Data |
| --- | --- |
| `lists` | [`ListsWord`](#shape-listsword) |

Errors of lists.live

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors), [`held_limit`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `GET /api/lists/now` lists.now

Ask at which version lists are

Answers once what lists.live says, for a client that cannot hold a stream open.

Access\: an API key with scope `view`, not counted as session activity

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of lists.now

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `kind` | query | yes | array of string | `1` to `64` items; one name=value per element | |

Answers of lists.now

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`ListsWord`](#shape-listsword) |

Errors of lists.now

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

## Area `profiles`

The kinds of job\: what a job runs in, how much it gets, where it may run and for whom.

### `POST /api/profiles` profiles.create

Add a kind of job

Adds a kind of job by name, with the settings given or the usual ones. A name that is taken is refused, so a call that is sent again adds none. A kind whose jobs are as good as the machine needs the right commands too\: one with all of its rights, its Docker, a folder of it, or a capability that no closed machine gives.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`NewProfile`](#shape-newprofile)

Parameters of profiles.create

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of profiles.create

| Status | Answer |
| --- | --- |
| 201 Created | JSON [`ProfileView`](#shape-profileview) |

Errors of profiles.create

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`right_missing`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`profile_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_in_use`](#errors), [`profile_in_use`](#errors), [`profile_name_in_use`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`access_all_elevated`](#errors), [`address_not_private`](#errors), [`beside_open`](#errors), [`holds_control_plane`](#errors), [`host_forbids`](#errors), [`host_blocks`](#errors), [`image_needs`](#errors), [`image_forbids`](#errors), [`needs_ipv6`](#errors), [`needs_open_host`](#errors), [`needs_setuid`](#errors), [`over_room`](#errors), [`profile_refuses`](#errors), [`protected_path`](#errors), [`registry_unreachable`](#errors), [`star_alone`](#errors), [`subnet_taken`](#errors), [`writable_above`](#errors), [`repository_leaving`](#errors), [`part_too_large`](#errors), [`repository_public`](#errors), [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `DELETE /api/profiles/{name}` profiles.delete

Take a kind of job away

Takes a kind of job out of the settings, and its scale sets away at GitHub. It is refused while a repository uses it or leaves it\: give it no repository first, and wait until the last jobs have ended.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag, and `profile_unknown` then means done

Parameters of profiles.delete

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `32` bytes | |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of profiles.delete

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Errors of profiles.delete

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`profile_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`profile_in_use`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/profiles/{name}` profiles.get

Read a kind of job

Answers one kind of job as profiles.list does.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of profiles.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `32` bytes | |

Answers of profiles.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`ProfileView`](#shape-profileview) |

Errors of profiles.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`profile_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/profiles` profiles.list

List the kinds of job

Answers each kind of job by name\: its settings, the machines that can start one now, and the repositories that use it.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Search\: [`q`](#searching-sorting-and-counting-a-list) finds words in `name`, `image`

Parameters of profiles.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `q` | query | no | string | `1` to `256` bytes | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |
| `offers` | query | no | boolean | | |

Answers of profiles.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`List_ProfileView`](#shape-list_profileview) |

Errors of profiles.list

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/profiles/{name}/pull` profiles.pull

Look for a newer image

Has every machine that the kind of job runs on look for a newer image of it now. Each does so by itself too, as often as the settings of the pool say. The answer comes at once, and images in profiles.get says when each machine has looked. Jobs that run keep the image that they have.

Access\: an API key with scope `jobs`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `jobs` or `key` (HTTP bearer) with scope `jobs`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of profiles.pull

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `32` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of profiles.pull

| Status | Answer |
| --- | --- |
| 202 Accepted | JSON [`ProfileView`](#shape-profileview) |

Errors of profiles.pull

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`profile_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`profile_not_up`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/profiles/{name}` profiles.save

Save a kind of job

Saves the settings of a kind of job whole, under the tag they were read with. Jobs that run keep what they were started with. A kind whose jobs are as good as the machine needs the right commands too\: one with all of its rights, its Docker, a folder of it, or a capability that no closed machine gives.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Request body\: JSON [`SaveProfile`](#shape-saveprofile)

Parameters of profiles.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `32` bytes | |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of profiles.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`ProfileView`](#shape-profileview) |

Errors of profiles.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`right_missing`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`profile_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_in_use`](#errors), [`profile_in_use`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`access_all_elevated`](#errors), [`address_not_private`](#errors), [`beside_open`](#errors), [`holds_control_plane`](#errors), [`host_forbids`](#errors), [`host_blocks`](#errors), [`image_needs`](#errors), [`image_forbids`](#errors), [`needs_ipv6`](#errors), [`needs_open_host`](#errors), [`needs_setuid`](#errors), [`over_room`](#errors), [`profile_refuses`](#errors), [`protected_path`](#errors), [`registry_unreachable`](#errors), [`star_alone`](#errors), [`subnet_taken`](#errors), [`writable_above`](#errors), [`repository_leaving`](#errors), [`part_too_large`](#errors), [`repository_public`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

## Area `repositories`

The repositories at GitHub whose jobs manade runs or could run.

### `GET /api/repositories/{id}` repositories.get

Read a repository

Answers one repository, by GitHub's number of it, as repositories.list does.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of repositories.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |

Answers of repositories.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`RepositoryView`](#shape-repositoryview) |

Errors of repositories.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`repository_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/repositories` repositories.list

List the repositories

Answers each repository by name\: every one that a key for GitHub reaches, and those that are served or still leaving though none reaches them any more. Each says whether manade runs its jobs, with which kinds of job, and what stands in the way.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Search\: [`q`](#searching-sorting-and-counting-a-list) finds words in `name`

Parameters of repositories.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `q` | query | no | string | `1` to `256` bytes | |
| `account` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `served` | query | no | array of boolean | `1` to `2` items; one name=value per element | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |
| `offers` | query | no | boolean | | |
| `counts` | query | no | boolean | | |

Answers of repositories.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Rows_RepositoryView`](#shape-rows_repositoryview) |

Errors of repositories.list

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/repositories/{id}` repositories.save

Save a repository

Saves whether manade runs the jobs of a repository, its usual kind of job, and whether manade keeps the runner variable. A repository that is no longer served gets no new job here. Its last ones end by themselves, and until then it stands under leaving. While its account has all\_repositories (accounts.save), it goes on being served.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Request body\: JSON [`SaveRepository`](#shape-saverepository)

Parameters of repositories.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of repositories.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`RepositoryView`](#shape-repositoryview) |

Errors of repositories.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`profile_unknown`](#errors), [`repository_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_in_use`](#errors), [`profile_in_use`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`access_all_elevated`](#errors), [`address_not_private`](#errors), [`beside_open`](#errors), [`holds_control_plane`](#errors), [`host_forbids`](#errors), [`host_blocks`](#errors), [`image_needs`](#errors), [`image_forbids`](#errors), [`needs_ipv6`](#errors), [`needs_open_host`](#errors), [`needs_setuid`](#errors), [`over_room`](#errors), [`profile_refuses`](#errors), [`protected_path`](#errors), [`registry_unreachable`](#errors), [`star_alone`](#errors), [`subnet_taken`](#errors), [`writable_above`](#errors), [`repository_leaving`](#errors), [`part_too_large`](#errors), [`repository_public`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/repositories/save-many` repositories.save\_many

Save several repositories

Does what repositories.save does with each of them, all together or not at all, and answers them as they are then, in the order they were sent. Where somebody has saved one of them since it was read, nothing is saved, and the refusal names the tag of each of those with the code row\_stale. Its fields begin with the place of the row, from 0, such as items\[3\].value.default\_profile for the fourth.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`SaveRepositories`](#shape-saverepositories)

Parameters of repositories.save\_many

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `offers` | query | no | boolean | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of repositories.save\_many

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`SavedRepositories`](#shape-savedrepositories) |

Errors of repositories.save\_many

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`bad_query`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`profile_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_in_use`](#errors), [`profile_in_use`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`access_all_elevated`](#errors), [`address_not_private`](#errors), [`beside_open`](#errors), [`holds_control_plane`](#errors), [`host_forbids`](#errors), [`host_blocks`](#errors), [`image_needs`](#errors), [`image_forbids`](#errors), [`needs_ipv6`](#errors), [`needs_open_host`](#errors), [`needs_setuid`](#errors), [`over_room`](#errors), [`profile_refuses`](#errors), [`protected_path`](#errors), [`registry_unreachable`](#errors), [`star_alone`](#errors), [`subnet_taken`](#errors), [`writable_above`](#errors), [`repository_leaving`](#errors), [`part_too_large`](#errors), [`repository_public`](#errors), [`row_stale`](#errors), [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/repositories/{id}/stop-now` repositories.stop\_now

End the last jobs of a repository

Ends the jobs of a repository on the kinds of job that it leaves, so that it is gone there at once. GitHub calls them failed. Those on a kind that goes on serving it run on. The answer comes at once, and leaving in repositories.get says how many are left. Without such jobs it changes nothing.

Access\: an API key with scope `jobs`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `jobs` or `key` (HTTP bearer) with scope `jobs`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of repositories.stop\_now

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of repositories.stop\_now

| Status | Answer |
| --- | --- |
| 202 Accepted | JSON [`RepositoryView`](#shape-repositoryview) |

Errors of repositories.stop\_now

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`repository_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`pool_behind`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`secret_without_key`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

## Area `runs`

The jobs that have ended, and what failed ones left.

### `GET /api/runs/{id}/blocked` runs.blocked

List the names that a job was kept from

Answers the names that a job's machine refused while it ran, since that machine has no internet. To let such jobs reach one, open the internet for the machine, or its address in the machine's network. The machine does not know which of its jobs asked for a name, so it can be that of another one that ran beside it. A job chooses the names, so it asks for the right logs.

Access\: an API key with scope `logs`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `logs` or `key` (HTTP bearer) with scope `logs`

Parameters of runs.blocked

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |

Answers of runs.blocked

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`BlockedNames`](#shape-blockednames) |

Errors of runs.blocked

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`run_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/runs/clear` runs.clear

Delete finished jobs

Deletes the jobs that ended before a time, with what they left, and answers how many they were. They do not come back. A repeat deletes those that ended before that time and were not there yet.

Access\: an API key with scope `history`, after a recent full sign-in

Credentials\: `session` (cookie `__Host-manade_session`) with scope `history` or `key` (HTTP bearer) with scope `history`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`ClearRuns`](#shape-clearruns)

Parameters of runs.clear

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of runs.clear

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`RunsCleared`](#shape-runscleared) |

Errors of runs.clear

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_body`](#errors), [`invalid_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/runs/{id}/diagnostics` runs.diagnostics

Read what GitHub's runner wrote about a failed job

Answers the runner's own diagnostics folder as a tar file.

Access\: an API key with scope `logs`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `logs` or `key` (HTTP bearer) with scope `logs`

Parameters of runs.diagnostics

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |

Answers of runs.diagnostics

| Status | Answer |
| --- | --- |
| 200 OK | bytes of `application/x-tar` |

Errors of runs.diagnostics

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`run_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 426 Upgrade Required | [`http11_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/runs/{id}` runs.get

Read a finished job

Answers one job as runs.list does, with the sizes of what a failed one left.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of runs.get

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |

Answers of runs.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`RunView`](#shape-runview) |

Errors of runs.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`run_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/runs` runs.list

List the finished jobs

Answers the jobs that have ended, newest first\: where each ran, how it ended, how long it waited and for what.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Search\: [`q`](#searching-sorting-and-counting-a-list) finds words in `repository`, `job`, `workflow`

Parameters of runs.list

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `ended_from` | query | no | string | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` | |
| `ended_to` | query | no | string | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` | |
| `q` | query | no | string | `1` to `256` bytes | |
| `account` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `repository` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `profile` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `host` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `result` | query | no | array of [`RunResult`](#shape-runresult) | `1` to `5` items; one name=value per element | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |
| `counts` | query | no | boolean | | |

Answers of runs.list

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Rows_RunView`](#shape-rows_runview) |

Errors of runs.list

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/runs/{id}/log` runs.log

Read the end of a failed job's log

Answers the last part of what the runner of a failed job wrote, as plain text. It can hold what the job printed, so it asks for the right logs.

Access\: an API key with scope `logs`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `logs` or `key` (HTTP bearer) with scope `logs`

Parameters of runs.log

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | path | yes | integer | `1` to `9007199254740991` | |

Answers of runs.log

| Status | Answer |
| --- | --- |
| 200 OK | bytes of `text/plain` |

Errors of runs.log

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`run_unknown`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 426 Upgrade Required | [`http11_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

## Area `settings`

The settings of the app\: each section by itself, their history, and all of them as one file.

### `GET /api/settings/backups` settings.backups.get

Read the settings Backups

Answers the section as it is, with the tag for its next save. Of each secret it says how it is, never what it is.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Adapter\: `settingsapi`

Answers of settings.backups.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Settings`](#shape-view_settings) |

Errors of settings.backups.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/settings/backups` settings.backups.save

Save the settings Backups

Saves the section whole and answers it as it is then. A secret that is left out or empty stays, and clear removes one.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it. Actions\: `keep_fewer_backups`.

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Check\: [`settings.backups.save.check`](#post-apisettingsbackupscheck-settingsbackupssavecheck) takes the same request, changes nothing and says what this call would refuse; it warns with `save_deletes`

Request body\: JSON [`Save_Settings_NoSecrets`](#shape-save_settings_nosecrets)

Parameters of settings.backups.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.backups.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Settings`](#shape-view_settings) |

Reasons of settings.backups.save

| Code | Reasons |
| --- | --- |
| `right_missing` | reasons not listed here |

Errors of settings.backups.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`right_missing`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_recent_auth_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/settings/backups/check` settings.backups.save.check

Check settings.backups.save

Takes what settings.backups.save takes and saves nothing. It answers which fields that call would refuse, which values cannot be chosen now, and what it warns of.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Save_Settings_NoSecrets`](#shape-save_settings_nosecrets)

Parameters of settings.backups.save.check

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.backups.save.check

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Checked`](#shape-checked) |

Reasons of settings.backups.save.check

| Code | Reasons |
| --- | --- |
| `right_missing` | reasons not listed here |

Errors of settings.backups.save.check

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`right_missing`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/settings/changes` settings.changes

Page through the history of the settings

Answers who changed which fields and when, newest first. It never has a value. It holds the last 1,000 changes, and only those of sections that the caller may read.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Adapter\: `settingsapi`

Parameters of settings.changes

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of settings.changes

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`List_Change`](#shape-list_change) |

Errors of settings.changes

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/settings/confirm` settings.confirm

Say that the settings are right

The app may go by its settings from now on. Where its data is older than its settings, and after a restore, the way back to an earlier state, a file or a new version has changed what it goes by, it deletes, trusts, shares and starts nothing by them until somebody has looked at them. Whoever says it needs what a save of every section needs, since a start value can delete as well. If-Match has the tag of the list of the sections. Read that list first and the values after it, and show them, also after stale\_version\: then nobody says yes to a value they have not seen. Once more changes nothing.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it. Actions\: `shorten_history`, `keep_fewer_backups`.

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of settings.confirm

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.confirm

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Reasons of settings.confirm

| Code | Reasons |
| --- | --- |
| `right_missing` | reasons not listed here |

Errors of settings.confirm

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`right_missing`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_recent_auth_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/settings/export` settings.export

Take the settings away as a file

Answers one JSON file with every section, and the tables of the app that belong to its settings. No secret is in it, only which ones there were. It asks for the right of each section, and leaves out one that belongs to this installation when the caller may not read it.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Adapter\: `settingsapi`

Answers of settings.export

| Status | Answer |
| --- | --- |
| 200 OK | JSON any JSON value |

Reasons of settings.export

| Code | Reasons |
| --- | --- |
| `right_missing` | reasons not listed here |

Errors of settings.export

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`right_missing`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 426 Upgrade Required | [`http11_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/settings/general` settings.general.get

Read the settings General

Answers the section as it is, with the tag for its next save. Of each secret it says how it is, never what it is.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Adapter\: `settingsapi`

Answers of settings.general.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_GeneralSettings`](#shape-view_generalsettings) |

Errors of settings.general.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/settings/general` settings.general.save

Save the settings General

Saves the section whole and answers it as it is then. A secret that is left out or empty stays, and clear removes one.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Check\: [`settings.general.save.check`](#post-apisettingsgeneralcheck-settingsgeneralsavecheck) takes the same request, changes nothing and says what this call would refuse

Request body\: JSON [`Save_GeneralSettings_NoSecrets`](#shape-save_generalsettings_nosecrets)

Parameters of settings.general.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.general.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_GeneralSettings`](#shape-view_generalsettings) |

Errors of settings.general.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/settings/general/check` settings.general.save.check

Check settings.general.save

Takes what settings.general.save takes and saves nothing. It answers which fields that call would refuse, which values cannot be chosen now, and what it warns of.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Save_GeneralSettings_NoSecrets`](#shape-save_generalsettings_nosecrets)

Parameters of settings.general.save.check

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.general.save.check

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Checked`](#shape-checked) |

Errors of settings.general.save.check

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/settings/history` settings.history.get

Read the settings History

Answers the section as it is, with the tag for its next save. Of each secret it says how it is, never what it is.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Adapter\: `settingsapi`

Answers of settings.history.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_History`](#shape-view_history) |

Errors of settings.history.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/settings/history` settings.history.save

Save the settings History

Saves the section whole and answers it as it is then. A secret that is left out or empty stays, and clear removes one.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it. Actions\: `shorten_history`.

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Check\: [`settings.history.save.check`](#post-apisettingshistorycheck-settingshistorysavecheck) takes the same request, changes nothing and says what this call would refuse; it warns with `save_deletes`

Request body\: JSON [`Save_History_NoSecrets`](#shape-save_history_nosecrets)

Parameters of settings.history.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.history.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_History`](#shape-view_history) |

Reasons of settings.history.save

| Code | Reasons |
| --- | --- |
| `right_missing` | reasons not listed here |

Errors of settings.history.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`right_missing`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_recent_auth_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/settings/history/check` settings.history.save.check

Check settings.history.save

Takes what settings.history.save takes and saves nothing. It answers which fields that call would refuse, which values cannot be chosen now, and what it warns of.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Save_History_NoSecrets`](#shape-save_history_nosecrets)

Parameters of settings.history.save.check

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.history.save.check

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Checked`](#shape-checked) |

Reasons of settings.history.save.check

| Code | Reasons |
| --- | --- |
| `right_missing` | reasons not listed here |

Errors of settings.history.save.check

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`right_missing`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/settings/import` settings.import

Bring a file of settings in

Takes a file that this app has written, all of it or nothing, in place of what is there. What belongs to this installation, such as its address, stays, and the values of the file are offered where the caller may save all of them. A field that is refused is named by its section, such as mail.port. It asks for the right of every other section, and for what a deletion asks for when a value of it deletes something. What the app deletes, trusts, shares or starts by a value that the file has changed waits until somebody confirms the settings. With the tag of settings.import.check it is refused for another file, and when anything has been saved since that check.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it. Actions\: `shorten_history`.

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON any JSON value

Parameters of settings.import

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `tag` | query | no | string | `1` to `64` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.import

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Imported`](#shape-imported) |

Reasons of settings.import

| Code | Reasons |
| --- | --- |
| `right_missing` | reasons not listed here |

Errors of settings.import

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`bad_query`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`right_missing`](#errors), [`person_required`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`auth_recent_auth_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`profile_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_in_use`](#errors), [`profile_in_use`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors), [`upload_over_cap`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`settings_file_newer`](#errors), [`settings_file_too_old`](#errors), [`settings_file_breaks_rule`](#errors), [`secret_in_the_open`](#errors), [`access_all_elevated`](#errors), [`address_not_private`](#errors), [`beside_open`](#errors), [`holds_control_plane`](#errors), [`host_forbids`](#errors), [`host_blocks`](#errors), [`image_needs`](#errors), [`image_forbids`](#errors), [`needs_ipv6`](#errors), [`needs_open_host`](#errors), [`needs_setuid`](#errors), [`over_room`](#errors), [`profile_refuses`](#errors), [`protected_path`](#errors), [`registry_unreachable`](#errors), [`star_alone`](#errors), [`subnet_taken`](#errors), [`writable_above`](#errors), [`repository_leaving`](#errors), [`part_too_large`](#errors), [`repository_public`](#errors), [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/settings/import/check` settings.import.check

Say what a file of settings would change

Takes the file that settings.import takes, and saves nothing. It answers what would change, with the values that each section would have, what would be refused, what the new values delete, and which secrets somebody has to type. Where a value deletes something, the import asks for the right, the person or the recent sign-in that the deletion takes, and this call does not say whether the caller has them. It asks for the right to read each section beside the right to save it.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON any JSON value

Parameters of settings.import.check

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.import.check

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`CheckedFile`](#shape-checkedfile) |

Reasons of settings.import.check

| Code | Reasons |
| --- | --- |
| `right_missing` | reasons not listed here |

Errors of settings.import.check

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`right_missing`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`profile_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_in_use`](#errors), [`profile_in_use`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors), [`upload_over_cap`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`settings_file_newer`](#errors), [`settings_file_too_old`](#errors), [`settings_file_breaks_rule`](#errors), [`secret_in_the_open`](#errors), [`access_all_elevated`](#errors), [`address_not_private`](#errors), [`beside_open`](#errors), [`holds_control_plane`](#errors), [`host_forbids`](#errors), [`host_blocks`](#errors), [`image_needs`](#errors), [`image_forbids`](#errors), [`needs_ipv6`](#errors), [`needs_open_host`](#errors), [`needs_setuid`](#errors), [`over_room`](#errors), [`profile_refuses`](#errors), [`protected_path`](#errors), [`registry_unreachable`](#errors), [`star_alone`](#errors), [`subnet_taken`](#errors), [`writable_above`](#errors), [`repository_leaving`](#errors), [`part_too_large`](#errors), [`repository_public`](#errors), [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/settings/installation` settings.installation.get

Read the settings This installation

Answers the section as it is, with the tag for its next save. Of each secret it says how it is, never what it is.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Adapter\: `settingsapi`

Answers of settings.installation.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Installation`](#shape-view_installation) |

Errors of settings.installation.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/settings/installation` settings.installation.save

Save the settings This installation

Saves the section whole and answers it as it is then. A secret that is left out or empty stays, and clear removes one.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Check\: [`settings.installation.save.check`](#post-apisettingsinstallationcheck-settingsinstallationsavecheck) takes the same request, changes nothing and says what this call would refuse

Request body\: JSON [`Save_Installation_NoSecrets`](#shape-save_installation_nosecrets)

Parameters of settings.installation.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.installation.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Installation`](#shape-view_installation) |

Errors of settings.installation.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`profile_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_in_use`](#errors), [`profile_in_use`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`access_all_elevated`](#errors), [`address_not_private`](#errors), [`beside_open`](#errors), [`holds_control_plane`](#errors), [`host_forbids`](#errors), [`host_blocks`](#errors), [`image_needs`](#errors), [`image_forbids`](#errors), [`needs_ipv6`](#errors), [`needs_open_host`](#errors), [`needs_setuid`](#errors), [`over_room`](#errors), [`profile_refuses`](#errors), [`protected_path`](#errors), [`registry_unreachable`](#errors), [`star_alone`](#errors), [`subnet_taken`](#errors), [`writable_above`](#errors), [`repository_leaving`](#errors), [`part_too_large`](#errors), [`repository_public`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/settings/installation/check` settings.installation.save.check

Check settings.installation.save

Takes what settings.installation.save takes and saves nothing. It answers which fields that call would refuse, which values cannot be chosen now, and what it warns of.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Save_Installation_NoSecrets`](#shape-save_installation_nosecrets)

Parameters of settings.installation.save.check

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.installation.save.check

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Checked`](#shape-checked) |

Errors of settings.installation.save.check

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`host_unknown`](#errors), [`profile_unknown`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`host_in_use`](#errors), [`profile_in_use`](#errors), [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`access_all_elevated`](#errors), [`address_not_private`](#errors), [`beside_open`](#errors), [`holds_control_plane`](#errors), [`host_forbids`](#errors), [`host_blocks`](#errors), [`image_needs`](#errors), [`image_forbids`](#errors), [`needs_ipv6`](#errors), [`needs_open_host`](#errors), [`needs_setuid`](#errors), [`over_room`](#errors), [`profile_refuses`](#errors), [`protected_path`](#errors), [`registry_unreachable`](#errors), [`star_alone`](#errors), [`subnet_taken`](#errors), [`writable_above`](#errors), [`repository_leaving`](#errors), [`part_too_large`](#errors), [`repository_public`](#errors), [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/settings/log` settings.log.get

Read the settings Log

Answers the section as it is, with the tag for its next save. Of each secret it says how it is, never what it is.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Adapter\: `settingsapi`

Answers of settings.log.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Log`](#shape-view_log) |

Errors of settings.log.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/settings/log` settings.log.save

Save the settings Log

Saves the section whole and answers it as it is then. A secret that is left out or empty stays, and clear removes one.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Check\: [`settings.log.save.check`](#post-apisettingslogcheck-settingslogsavecheck) takes the same request, changes nothing and says what this call would refuse

Request body\: JSON [`Save_Log_NoSecrets`](#shape-save_log_nosecrets)

Parameters of settings.log.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.log.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Log`](#shape-view_log) |

Errors of settings.log.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/settings/log/check` settings.log.save.check

Check settings.log.save

Takes what settings.log.save takes and saves nothing. It answers which fields that call would refuse, which values cannot be chosen now, and what it warns of.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Save_Log_NoSecrets`](#shape-save_log_nosecrets)

Parameters of settings.log.save.check

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.log.save.check

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Checked`](#shape-checked) |

Errors of settings.log.save.check

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/settings/pool` settings.pool.get

Read the settings Pool

Answers the section as it is, with the tag for its next save. Of each secret it says how it is, never what it is.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Adapter\: `settingsapi`

Answers of settings.pool.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Pool`](#shape-view_pool) |

Errors of settings.pool.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/settings/pool` settings.pool.save

Save the settings Pool

Saves the section whole and answers it as it is then. A secret that is left out or empty stays, and clear removes one.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Check\: [`settings.pool.save.check`](#post-apisettingspoolcheck-settingspoolsavecheck) takes the same request, changes nothing and says what this call would refuse

Request body\: JSON [`Save_Pool_NoSecrets`](#shape-save_pool_nosecrets)

Parameters of settings.pool.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.pool.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Pool`](#shape-view_pool) |

Errors of settings.pool.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/settings/pool/check` settings.pool.save.check

Check settings.pool.save

Takes what settings.pool.save takes and saves nothing. It answers which fields that call would refuse, which values cannot be chosen now, and what it warns of.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Save_Pool_NoSecrets`](#shape-save_pool_nosecrets)

Parameters of settings.pool.save.check

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of settings.pool.save.check

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Checked`](#shape-checked) |

Errors of settings.pool.save.check

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/settings/sections` settings.sections

List the sections of the settings

Answers each section that the caller may read, without its values\: whether anybody has saved it, whether something of it is no longer valid, and whether a secret has to be typed again. It says as well what the app cannot work without and is not set now, and whether somebody has confirmed the settings\: until then the app deletes, trusts and shares nothing by them.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Adapter\: `settingsapi`

Answers of settings.sections

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Sections`](#shape-sections) |

Errors of settings.sections

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

## Area `signin`

The settings of the app\: each section by itself, their history, and all of them as one file.

### `GET /api/signin/address` signin.address.get

Read the settings Address

Answers the section as it is, with the tag for its next save. Of each secret it says how it is, never what it is.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

Answers of signin.address.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Address`](#shape-view_address) |

Errors of signin.address.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/signin/address` signin.address.save

Save the settings Address

Saves the section whole and answers it as it is then. A secret that is left out or empty stays, and clear removes one.

Access\: a signed-in session with scope `owner`, after a recent full sign-in, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `owner`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Check\: [`signin.address.save.check`](#post-apisigninaddresscheck-signinaddresssavecheck) takes the same request, changes nothing and says what this call would refuse; it warns with `address_passkeys_stop`, `address_people_locked_out`

Request body\: JSON [`Save_Address_NoSecrets`](#shape-save_address_nosecrets)

Parameters of signin.address.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of signin.address.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Address`](#shape-view_address) |

Errors of signin.address.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`auth_right_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`address_opened_elsewhere`](#errors), [`address_hidden_by_proxy`](#errors), [`address_needs_number`](#errors), [`address_old_name_missing`](#errors), [`address_shuts_this_page`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/signin/address/check` signin.address.save.check

Check signin.address.save

Takes what signin.address.save takes and saves nothing. It answers which fields that call would refuse, which values cannot be chosen now, and what it warns of.

Access\: a signed-in session with scope `owner`, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `owner`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Save_Address_NoSecrets`](#shape-save_address_nosecrets)

Parameters of signin.address.save.check

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of signin.address.save.check

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Checked`](#shape-checked) |

Errors of signin.address.save.check

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`auth_right_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`address_opened_elsewhere`](#errors), [`address_hidden_by_proxy`](#errors), [`address_needs_number`](#errors), [`address_old_name_missing`](#errors), [`address_shuts_this_page`](#errors), [`settings_file_foreign`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/signin/changes` signin.changes

Page through the history of the settings

Answers who changed which fields and when, newest first. It never has a value. It holds the last 1,000 changes, and only those of sections that the caller may read.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

Parameters of signin.changes

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |

Answers of signin.changes

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`List_Change`](#shape-list_change) |

Errors of signin.changes

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/signin/export` signin.export

Take the settings away as a file

Answers one JSON file with every section, and the tables of the app that belong to its settings. No secret is in it, only which ones there were. It asks for the right of each section, and leaves out one that belongs to this installation when the caller may not read it.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

Answers of signin.export

| Status | Answer |
| --- | --- |
| 200 OK | JSON any JSON value |

Reasons of signin.export

| Code | Reasons |
| --- | --- |
| `right_missing` | reasons not listed here |

Errors of signin.export

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`right_missing`](#errors), [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 426 Upgrade Required | [`http11_required`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/signin/factors` signin.factors.get

Read the settings How people sign in

Answers the section as it is, with the tag for its next save. Of each secret it says how it is, never what it is.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

Answers of signin.factors.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Factors`](#shape-view_factors) |

Errors of signin.factors.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/signin/factors` signin.factors.save

Save the settings How people sign in

Saves the section whole and answers it as it is then. A secret that is left out or empty stays, and clear removes one.

Access\: a signed-in session with scope `owner`, after a recent full sign-in, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `owner`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Check\: [`signin.factors.save.check`](#post-apisigninfactorscheck-signinfactorssavecheck) takes the same request, changes nothing and says what this call would refuse; it warns with `factors_people_locked_out`, `factors_sign_in_again`

Request body\: JSON [`Save_Factors_NoSecrets`](#shape-save_factors_nosecrets)

Parameters of signin.factors.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of signin.factors.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Factors`](#shape-view_factors) |

Errors of signin.factors.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`auth_right_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`factors_owner_needs_one`](#errors), [`factors_yours_first`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/signin/factors/check` signin.factors.save.check

Check signin.factors.save

Takes what signin.factors.save takes and saves nothing. It answers which fields that call would refuse, which values cannot be chosen now, and what it warns of.

Access\: a signed-in session with scope `owner`, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `owner`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Save_Factors_NoSecrets`](#shape-save_factors_nosecrets)

Parameters of signin.factors.save.check

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of signin.factors.save.check

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Checked`](#shape-checked) |

Errors of signin.factors.save.check

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`auth_right_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`factors_owner_needs_one`](#errors), [`factors_yours_first`](#errors), [`settings_file_foreign`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/signin/import` signin.import

Bring a file of settings in

Takes a file that this app has written, all of it or nothing, in place of what is there. What belongs to this installation, such as its address, stays, and the values of the file are offered where the caller may save all of them. A field that is refused is named by its section, such as mail.port. It asks for the right of every other section, and for what a deletion asks for when a value of it deletes something. What the app deletes, trusts, shares or starts by a value that the file has changed waits until somebody confirms the settings. With the tag of signin.import.check it is refused for another file, and when anything has been saved since that check.

Access\: a signed-in session with scope `owner`, after a recent full sign-in, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `owner`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON any JSON value

Parameters of signin.import

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `tag` | query | no | string | `1` to `64` bytes | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of signin.import

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Imported`](#shape-imported) |

Reasons of signin.import

| Code | Reasons |
| --- | --- |
| `right_missing` | reasons not listed here |

Errors of signin.import

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`bad_query`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`right_missing`](#errors), [`auth_recent_auth_required`](#errors), [`auth_right_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors), [`upload_over_cap`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`settings_file_newer`](#errors), [`settings_file_too_old`](#errors), [`settings_file_breaks_rule`](#errors), [`secret_in_the_open`](#errors), [`address_opened_elsewhere`](#errors), [`address_hidden_by_proxy`](#errors), [`address_needs_number`](#errors), [`address_old_name_missing`](#errors), [`address_shuts_this_page`](#errors), [`factors_owner_needs_one`](#errors), [`factors_yours_first`](#errors), [`certificate_bad_path`](#errors), [`certificate_expired`](#errors), [`certificate_half`](#errors), [`certificate_link_broken`](#errors), [`certificate_malformed`](#errors), [`certificate_mismatch`](#errors), [`certificate_missing`](#errors), [`certificate_no_host_name`](#errors), [`certificate_not_yet_valid`](#errors), [`certificate_unreadable`](#errors), [`reach_shuts_this_page`](#errors), [`reach_certificate_needs_number`](#errors), [`reach_addresses_unread`](#errors), [`settings_file_foreign`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/signin/reach` signin.reach.get

Read the settings Proxies, certificate and monitoring

Answers the section as it is, with the tag for its next save. Of each secret it says how it is, never what it is.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

Answers of signin.reach.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Reach`](#shape-view_reach) |

Errors of signin.reach.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/signin/reach` signin.reach.save

Save the settings Proxies, certificate and monitoring

Saves the section whole and answers it as it is then. A secret that is left out or empty stays, and clear removes one.

Access\: a signed-in session with scope `owner`, after a recent full sign-in, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `owner`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Check\: [`signin.reach.save.check`](#post-apisigninreachcheck-signinreachsavecheck) takes the same request, changes nothing and says what this call would refuse; it warns with `reach_gateway_trusted`, `reach_network_trusted`

Request body\: JSON [`Save_Reach_NoSecrets`](#shape-save_reach_nosecrets)

Parameters of signin.reach.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of signin.reach.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Reach`](#shape-view_reach) |

Errors of signin.reach.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`auth_right_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`certificate_bad_path`](#errors), [`certificate_expired`](#errors), [`certificate_half`](#errors), [`certificate_link_broken`](#errors), [`certificate_malformed`](#errors), [`certificate_mismatch`](#errors), [`certificate_missing`](#errors), [`certificate_no_host_name`](#errors), [`certificate_not_yet_valid`](#errors), [`certificate_unreadable`](#errors), [`reach_shuts_this_page`](#errors), [`reach_certificate_needs_number`](#errors), [`reach_addresses_unread`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/signin/reach/check` signin.reach.save.check

Check signin.reach.save

Takes what signin.reach.save takes and saves nothing. It answers which fields that call would refuse, which values cannot be chosen now, and what it warns of.

Access\: a signed-in session with scope `owner`, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `owner`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Save_Reach_NoSecrets`](#shape-save_reach_nosecrets)

Parameters of signin.reach.save.check

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of signin.reach.save.check

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Checked`](#shape-checked) |

Errors of signin.reach.save.check

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`auth_right_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`certificate_bad_path`](#errors), [`certificate_expired`](#errors), [`certificate_half`](#errors), [`certificate_link_broken`](#errors), [`certificate_malformed`](#errors), [`certificate_mismatch`](#errors), [`certificate_missing`](#errors), [`certificate_no_host_name`](#errors), [`certificate_not_yet_valid`](#errors), [`certificate_unreadable`](#errors), [`reach_shuts_this_page`](#errors), [`reach_certificate_needs_number`](#errors), [`reach_addresses_unread`](#errors), [`settings_file_foreign`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/signin/sections` signin.sections

List the sections of the settings

Answers each section that the caller may read, without its values\: whether anybody has saved it, whether something of it is no longer valid, and whether a secret has to be typed again. It says as well what the app cannot work without and is not set now, and whether somebody has confirmed the settings\: until then the app deletes, trusts and shares nothing by them.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

Answers of signin.sections

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Sections`](#shape-sections) |

Errors of signin.sections

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/signin/stay` signin.stay.get

Read the settings How long somebody stays signed in

Answers the section as it is, with the tag for its next save. Of each secret it says how it is, never what it is.

Access\: an API key with scope `settings`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `settings` or `key` (HTTP bearer) with scope `settings`

Adapter\: `settingsapi`

Answers of signin.stay.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Stay`](#shape-view_stay) |

Errors of signin.stay.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 422 Unprocessable Entity | [`settings_file_foreign`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `PUT /api/signin/stay` signin.stay.save

Save the settings How long somebody stays signed in

Saves the section whole and answers it as it is then. A secret that is left out or empty stays, and clear removes one.

Access\: a signed-in session with scope `owner`, after a recent full sign-in, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `owner`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) a client sends it again by itself, with the same tag

Check\: [`signin.stay.save.check`](#post-apisigninstaycheck-signinstaysavecheck) takes the same request, changes nothing and says what this call would refuse

Request body\: JSON [`Save_Stay_NoSecrets`](#shape-save_stay_nosecrets)

Parameters of signin.stay.save

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `If-Match` | header | yes | string | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of signin.stay.save

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`View_Stay`](#shape-view_stay) |

Errors of signin.stay.save

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`if_match_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`auth_right_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`settings_file_foreign`](#errors) |
| 428 Precondition Required | [`if_match_required`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `POST /api/signin/stay/check` signin.stay.save.check

Check signin.stay.save

Takes what signin.stay.save takes and saves nothing. It answers which fields that call would refuse, which values cannot be chosen now, and what it warns of.

Access\: a signed-in session with scope `owner`, a person's own session and never an API key

Credentials\: `session` (cookie `__Host-manade_session`) with scope `owner`

Person only\: Reachable only by a person's own session, stepped up where the row requires recent authentication, or by the owner's admin principal; by an API key only where the row takes keys and the app lets this one do it.

Adapter\: `settingsapi`

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Save_Stay_NoSecrets`](#shape-save_stay_nosecrets)

Parameters of signin.stay.save.check

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of signin.stay.save.check

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Checked`](#shape-checked) |

Errors of signin.stay.save.check

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_recent_auth_required`](#errors), [`auth_right_required`](#errors), [`person_required`](#errors), [`auth_https_required`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors), [`account_mismatch`](#errors) |
| 412 Precondition Failed | [`stale_version`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`secret_in_the_open`](#errors), [`settings_file_foreign`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`secret_without_key`](#errors), [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

## Area `stats`

The finished jobs counted\: by day for charts, and by job.

### `GET /api/stats/days` stats.days

Count the finished jobs day by day

Answers four charts of the last days\: how many jobs ended and how long they ran, told apart by result, repository, kind of job or machine, and how long a job waited and ran. The last day is today, which is not over yet. The history keeps a job as long as the settings say, so an older day is empty.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Parameters of stats.days

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `days` | query | no | integer | `1` to `3650` | |
| `zone` | query | no | string | `1` to `256` bytes | |
| `account` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `repository` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `profile` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `host` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `by` | query | no | [`SplitBy`](#shape-splitby) | | |

Answers of stats.days

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`DayStats`](#shape-daystats) |

Errors of stats.days

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`zone_unknown`](#errors), [`bad_query`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

### `GET /api/stats/jobs` stats.jobs

Count the finished jobs of each job

Answers each job of a workflow, the one that took the most time first\: how often it ran and failed, how long it waited and ran, and what it used of the memory and the processors that its kind has. Memory is the highest of a look every second, and processors an average of each run, which says nothing on a short rush. A repository that was renamed is two. The order is that of the moment, so a job can change its place between two pages.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Search\: [`q`](#searching-sorting-and-counting-a-list) finds words in `repository`, `job`, `workflow`

Parameters of stats.jobs

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `q` | query | no | string | `1` to `256` bytes | |
| `days` | query | no | integer | `1` to `3650` | |
| `zone` | query | no | string | `1` to `256` bytes | |
| `account` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `repository` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `profile` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `host` | query | no | array of string | `1` to `100` items; one name=value per element | |
| `cursor` | query | no | string | at most `1416` bytes | |
| `limit` | query | no | integer | `1` to `200` | |
| `counts` | query | no | boolean | | |

Answers of stats.jobs

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Rows_JobStats`](#shape-rows_jobstats) |

Errors of stats.jobs

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`zone_unknown`](#errors), [`bad_query`](#errors), [`cursor_invalid`](#errors), [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 502 Bad Gateway | [`outcome_unknown`](#errors) |
| 503 Service Unavailable | [`store_damaged`](#errors), [`store_unavailable`](#errors), [`sealing_key_unavailable`](#errors), [`accounts_unavailable`](#errors) |
| 507 Insufficient Storage | [`store_full`](#errors) |

## Area `status`

What is wrong now, and what manade does.

### `GET /api/status/codes/all` status.codes.all

List what can be wrong

Answers every code that a condition in status.get can have\: what it means, what its id names, and its facts.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Answers of status.codes.all

| Status | Answer |
| --- | --- |
| 200 OK | JSON array of [`Code`](#shape-code) or null |

Errors of status.codes.all

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

### `GET /api/status` status.get

Read what is wrong now

Answers what is wrong now, each as a code with its facts and since when, how many jobs run and wait, the time zone, and the version that runs. An empty list of conditions says that all is well. It answers also where the store does not open, without what stands in it, and names that among the conditions.

Access\: an API key with scope `view`

Credentials\: `session` (cookie `__Host-manade_session`) with scope `view` or `key` (HTTP bearer) with scope `view`

Answers of status.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`StatusView`](#shape-statusview) |

Errors of status.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`auth_mixed_credentials`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 401 Unauthorized | [`auth_required`](#errors), [`auth_session_expired`](#errors), [`auth_invalid_credentials`](#errors), [`auth_key_invalid`](#errors) |
| 403 Forbidden | [`auth_right_required`](#errors), [`auth_https_required`](#errors), [`auth_forbidden`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`account_mismatch`](#errors) |
| 429 Too Many Requests | [`rate_limited`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`accounts_unavailable`](#errors) |

## Errors

Every error code

| Code | Status | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| `access_all_elevated` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Name the repositories or the accounts\: a kind of job with more than the usual rights serves nobody else. |
| `account_mismatch` | 409 | yes | yes | | [the error envelope](#the-error-envelope) | Another account is signed in on this server now; reload, then act again as that account or sign in again. |
| `account_not_reached` | 409 | yes | no | | [`Envelope.account_not_reached`](#shape-envelopeaccount_not_reached) | Where detail has a problem, GitHub refuses the key there, so repair that first. Else choose an account that the key lists in also\_reaches. |
| `account_unknown` | 404 | yes | no | | [the error envelope](#the-error-envelope) | List the accounts, and name one of them. One that is missing there is read once a key for GitHub reaches it. |
| `accounts_unavailable` | 503 | yes | yes | | [the error envelope](#the-error-envelope) | The service is unavailable. Try again shortly. |
| `address_hidden_by_proxy` | 422 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | The proxy in front of the app hides the name it is opened by. Let it pass on the Host header, with its port, and save again. |
| `address_needs_number` | 422 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | Open the app by its number in your network, and take the address away there. |
| `address_not_private` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Give an address of a private network. |
| `address_old_name_missing` | 422 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | Keep the old address among the other names. Remove it once nobody opens the app by it. |
| `address_opened_elsewhere` | 422 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | Open the app under the new address, and save it there. |
| `address_shuts_this_page` | 422 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | Keep the name you opened this page by, or open the app by another one and remove it there. |
| `app_code_refused` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Compare the code with the address in the browser\: the form is open still, so the right one can be sent. A code counts once and for an hour. When it is over, see whether connections.list has the App, else delete it at GitHub and start again. |
| `app_form_ended` | 409 | yes | no | | [the error envelope](#the-error-envelope) | See first whether the App stands at GitHub already. While the code counts, which is an hour, a new form takes it too\: send the new state with the same code. Else delete the App there and start again. |
| `app_key_lost` | 502 | no | no | | [`Envelope.app_key_lost`](#shape-envelopeapp_key_lost) | See first whether connections.list has the App. If not, it stands at GitHub, on the page that detail names, or was never made\: make a private key for it there and connect it with forge.connect, or delete it and start again. |
| `app_not_fetched` | 502 | yes | no | | [`Envelope.app_not_fetched`](#shape-envelopeapp_not_fetched) | Send the same state and code again\: detail says what kept GitHub from answering. |
| `auth_assertion_failed` | 401 | no | no | | [the error envelope](#the-error-envelope) | The passkey could not be verified. |
| `auth_breach_check_unavailable` | 503 | yes | no | | [the error envelope](#the-error-envelope) | The password check is unavailable. Try again shortly. |
| `auth_busy` | 503 | no | no | | [the error envelope](#the-error-envelope) | The server is busy. Try again shortly. |
| `auth_ceremony_invalid` | 401 | no | no | | [the error envelope](#the-error-envelope) | The passkey request expired. Try again. |
| `auth_code_invalid` | 401 | no | no | | [the error envelope](#the-error-envelope) | That code is not right. |
| `auth_cross_origin` | 403 | yes | no | | [the error envelope](#the-error-envelope) | Cross-origin requests are refused. |
| `auth_duplicate_credential` | 409 | yes | no | | [the error envelope](#the-error-envelope) | That passkey is already registered. |
| `auth_forbidden` | 403 | no | yes | | [the error envelope](#the-error-envelope) | This action is not allowed. |
| `auth_https_required` | 403 | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| `auth_invalid_credentials` | 401 | no | yes | | [the error envelope](#the-error-envelope) | The credentials are not valid. |
| `auth_key_invalid` | 401 | yes | yes | | [the error envelope](#the-error-envelope) | The API key is not valid. |
| `auth_key_label_taken` | 409 | yes | no | | [the error envelope](#the-error-envelope) | A key with this label already exists. |
| `auth_key_required` | 403 | yes | yes | | [the error envelope](#the-error-envelope) | This route needs an API key. |
| `auth_last_method` | 409 | no | no | | [the error envelope](#the-error-envelope) | The last sign-in method cannot be removed. |
| `auth_mixed_credentials` | 400 | yes | yes | | [the error envelope](#the-error-envelope) | Send one credential, a session cookie or an API key, not both. |
| `auth_not_discoverable` | 400 | yes | no | | [the error envelope](#the-error-envelope) | The authenticator did not create a passkey. |
| `auth_origin_refused` | 400 | yes | no | | [the error envelope](#the-error-envelope) | The request origin is refused. |
| `auth_passkeys_unavailable` | 400 | yes | no | | [the error envelope](#the-error-envelope) | Passkeys are not available. |
| `auth_password_owner_only` | 403 | yes | no | | [the error envelope](#the-error-envelope) | Only the owner may use a password here. |
| `auth_password_rejected` | 400 | yes | no | | [the error envelope](#the-error-envelope) | The password is not allowed. |
| `auth_recent_auth_required` | 403 | yes | yes | | [the error envelope](#the-error-envelope) | Confirm it is you to continue. |
| `auth_registration_closed` | 403 | yes | no | | [the error envelope](#the-error-envelope) | Sign-ups are closed. |
| `auth_registration_failed` | 400 | yes | no | | [the error envelope](#the-error-envelope) | The passkey could not be registered. |
| `auth_required` | 401 | yes | yes | | [the error envelope](#the-error-envelope) | Sign in to continue. |
| `auth_right_required` | 403 | yes | yes | | [the error envelope](#the-error-envelope) | A permission this needs is missing. |
| `auth_second_factor_required` | 403 | no | no | | [the error envelope](#the-error-envelope) | A second factor is required. |
| `auth_second_factor_unavailable` | 503 | no | no | | [the error envelope](#the-error-envelope) | The second factor cannot be checked right now. Try again later. |
| `auth_session_expired` | 401 | no | yes | | [the error envelope](#the-error-envelope) | Your session has ended. Sign in again. |
| `auth_setup_complete` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Setup is already complete. |
| `auth_setup_token_required` | 401 | yes | no | | [the error envelope](#the-error-envelope) | A setup token is required. |
| `auth_sso_only` | 403 | no | no | | [the error envelope](#the-error-envelope) | Use your organisation's sign-in. |
| `auth_token_invalid` | 401 | no | no | | [the error envelope](#the-error-envelope) | The link is not valid or has expired. |
| `auth_totp_disabled` | 403 | yes | no | | [the error envelope](#the-error-envelope) | Authenticator apps are turned off in this app. |
| `auth_unknown_credential` | 401 | no | no | | [the error envelope](#the-error-envelope) | That passkey is not registered. |
| `auth_unknown_right` | 400 | yes | no | | [the error envelope](#the-error-envelope) | This app has no such permission. |
| `auth_username_invalid` | 400 | yes | no | | [the error envelope](#the-error-envelope) | The username is not valid. |
| `auth_username_taken` | 409 | yes | no | | [the error envelope](#the-error-envelope) | The username is taken. |
| `backup_damaged` | 409 | yes | no | `backupapi` | [the error envelope](#the-error-envelope) | Choose another backup. This one cannot be read. |
| `backup_folder_closed` | 409 | yes | no | `backupapi` | [the error envelope](#the-error-envelope) | Let the app write into this folder, or choose another one. |
| `backup_folder_gone` | 409 | yes | no | `backupapi` | [the error envelope](#the-error-envelope) | Mount the folder for the backups again, or choose another one. |
| `backup_newer` | 409 | yes | no | `backupapi` | [the error envelope](#the-error-envelope) | Update the app to the version that made this backup, or choose another one. |
| `backup_not_agreed` | 409 | yes | no | `backupapi` | [the error envelope](#the-error-envelope) | Ask the person about what the reason names, and send in agreed what the asks of this backup have for it. |
| `backup_older` | 409 | yes | no | `backupapi` | [the error envelope](#the-error-envelope) | Only the version from before the update goes back to this state. Install it, and use the command on the server. |
| `backup_other_app` | 409 | yes | no | `backupapi` | [the error envelope](#the-error-envelope) | Choose a backup that this app has made. |
| `backup_recent` | 429 | yes | no | `backupapi` | [the error envelope](#the-error-envelope) | Use the backup that was made a moment ago, or wait for the time that is given. |
| `backup_running` | 409 | yes | no | `backupapi` | [the error envelope](#the-error-envelope) | Wait until it is done. The state of the backups says when. |
| `backup_unknown` | 404 | yes | no | `backupapi` | [the error envelope](#the-error-envelope) | Read the list and the state of the backups again. |
| `bad_body` | 400 | yes | yes | | [the error envelope](#the-error-envelope) | Fix the request body as the fields describe, then resend it. |
| `bad_query` | 400 | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| `beside_open` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Take the rule away, or close the network again\: an open network has no rules. |
| `body_too_large` | 413 | yes | yes | | [the error envelope](#the-error-envelope) | Send a smaller request body. |
| `broken_runner_unknown` | 404 | yes | no | | [the error envelope](#the-error-envelope) | List the broken runners of the machine. Each one says what it has left, and they go after a time. |
| `certificate_bad_path` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Enter the full path, which begins with a slash and has no .. in it. |
| `certificate_expired` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Let the program that renews the certificate run, and save again. |
| `certificate_half` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Enter both files, the certificate and its key, or none. |
| `certificate_link_broken` | 422 | yes | no | | [the error envelope](#the-error-envelope) | It is a link to a file that the app cannot find. Mount the whole folder, for certbot /etc/letsencrypt. |
| `certificate_malformed` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Choose a file in PEM form that holds the certificate, or a key without a password. |
| `certificate_mismatch` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Choose the key that belongs to this certificate. For certbot these are fullchain.pem and privkey.pem. |
| `certificate_missing` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Look whether the file is there and whether its folder is mounted into the app. |
| `certificate_no_host_name` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Choose a certificate that names the app's address. |
| `certificate_not_yet_valid` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Look whether the clock of the machine is right. |
| `certificate_unreadable` | 422 | yes | no | | [the error envelope](#the-error-envelope) | The app cannot read it. Look whether the app may read the file, whether it is a file of 1 MiB at most, and whether its share answers within ten seconds. |
| `connection_account_changed` | 409 | yes | no | `forgewire` | [`Envelope.connection_account_changed`](#shape-envelopeconnection_account_changed) | Use a credential of the account the connection acts as, or add the other account as a connection of its own. |
| `connection_changed` | 409 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Read the connection again, check it, then save or remove it. |
| `connection_forbidden` | 403 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Ask an account that may change the app's forge connections to make this change. |
| `connection_invalid` | 422 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Fix the details of the connection, then check it again. |
| `connection_refused` | 422 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | This app does not take the connection, for the reason it names. |
| `connection_unknown` | 404 | yes | no | | [the error envelope](#the-error-envelope) | List the keys for GitHub, and name one of them. |
| `cross_origin_refused` | 403 | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| `cursor_invalid` | 400 | yes | yes | | [the error envelope](#the-error-envelope) | Read the list again from its first page, without a cursor. |
| `factors_owner_needs_one` | 422 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | Let each owner set up an authenticator app first. A passkey does not work when the app is opened by a number. |
| `factors_yours_first` | 422 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | Set up your own authenticator app first, then ask everybody for a second factor. |
| `forge_app_key_invalid` | 400 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Fix the App key or its App id, then check it again. |
| `forge_caps_insufficient` | 422 | yes | no | `forgewire` | [`Envelope.forge_caps_insufficient`](#shape-envelopeforge_caps_insufficient) | Use a credential that holds the grants the detail names. |
| `forge_device_denied` | 409 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Start the sign-in again and approve it on the forge. |
| `forge_device_expired` | 410 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Start the sign-in again. |
| `forge_device_pending` | 409 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Approve the sign-in on the forge, then send the request again. |
| `forge_rate_limited` | 429 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Send the request again after the Retry-After delay. |
| `forge_refused` | 422 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Check the address and what the credential may do, then check the connection again. |
| `forge_token_invalid` | 400 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Use a credential the forge accepts\: this one was refused as not signed in. |
| `forge_unknown_product` | 400 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Check the address and the kind of forge, then send the request again. |
| `forge_unreachable` | 502 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Check that the forge is reachable from the app, then send the request again. |
| `forwarded_proto_required` | 400 | yes | yes | | [the error envelope](#the-error-envelope) | Set the proxy to replace X-Forwarded-Proto with the scheme its client used, as exactly one field, and to take credentials only over its client's HTTPS. |
| `grant_consumed` | 409 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Read the connection\: an earlier request saved this sign-in. |
| `held_limit` | 429 | yes | yes | | [the error envelope](#the-error-envelope) | Wait for an open request or stream to end, then retry. |
| `holds_control_plane` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Open a smaller range that leaves out manade's own address. |
| `host_address_unusable` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Set installation.host\_address as the message says, then ask for the join code again. |
| `host_blocks` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Take the address out\: the machine's own start file blocks it. |
| `host_forbids` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Allow it in the machine's own start file first. |
| `host_in_use` | 409 | yes | no | | [`Envelope.host_in_use`](#shape-envelopehost_in_use) | Take the machine out of the kinds of job that name it first, or let them run on every machine. |
| `host_listener_down` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Bring the host listener up as the message says, then ask for the join code again. |
| `host_name_in_use` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Give this host another name, or take away the host that has the name. |
| `host_not_allowed` | 403 | yes | yes | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| `host_not_up` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Try again once the machine is connected and has its settings. |
| `host_test_unknown` | 404 | yes | no | | [the error envelope](#the-error-envelope) | List the tests of the machine, and name one of them. They go after 30 days. |
| `host_unknown` | 404 | yes | no | | [the error envelope](#the-error-envelope) | Name one of the machines that there are, or add this one first. |
| `http11_required` | 426 | yes | yes | | [the error envelope](#the-error-envelope) | Retry over HTTP/1.1 or HTTP/2. |
| `idempotency_key_unsupported` | 400 | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| `if_match_invalid` | 400 | yes | yes | | [the error envelope](#the-error-envelope) | Send If-Match as the quoted tag a read of the row returned. |
| `if_match_required` | 428 | yes | yes | | [the error envelope](#the-error-envelope) | Read the row, then resend with If-Match set to the tag the read returned. |
| `image_forbids` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Turn it off\: this image cannot have it. |
| `image_needs` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Turn it on\: this image cannot do without it. |
| `internal_error` | 500 | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| `internal_not_run` | 500 | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| `invalid_body` | 400 | yes | no | | [the error envelope](#the-error-envelope) | Fix the fields the error names, then send the request again. |
| `invalid_path` | 404 | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| `job_not_started` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Cancel its workflow run at GitHub, or try again once the job runs. |
| `job_out_of_reach` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Bring the machine back, or cancel the workflow run at GitHub. |
| `job_unknown` | 404 | yes | no | | [the error envelope](#the-error-envelope) | List the jobs that run or wait, or read the finished job of this number. |
| `key_file_missing` | 503 | yes | no | | [the error envelope](#the-error-envelope) | Put the right key file back, or mount the disk that it is on, and restart manade. Without it no key for GitHub can be kept. |
| `loopback_only` | 403 | yes | yes | | [the error envelope](#the-error-envelope) | Call this endpoint from the server's own host. |
| `method_not_allowed` | 405 | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| `name_not_taken` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Read status.get again\: it names what is in the way now, if anything is. |
| `needs_ipv6` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Turn on IPv6 for the jobs of this machine first. |
| `needs_open_host` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Take the right away, or open the network of each machine the kind of job names\: it would let a job take down the rules. |
| `needs_setuid` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Add the capabilities SETUID and SETGID, or turn off privilege escalation. |
| `non_canonical_path` | 400 | yes | yes | | [the error envelope](#the-error-envelope) | Resend the path exactly as the API documents it, with no empty, "." or ".." segment, written or percent-encoded, no percent-encoded "/" or "\\" inside a segment, and every byte but a letter, a digit and -.\_\~\!\$\&'()\*+,;=\:\@ percent-encoded. |
| `not_found` | 404 | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| `outcome_unknown` | 502 | no | no | | [the error envelope](#the-error-envelope) | The request may have run. Read its result before you send it again. |
| `over_room` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Make the job smaller, or give the machine more room. |
| `part_too_large` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Take some of the kinds of job or addresses away from this machine\: it has more than it can take in one piece. |
| `person_required` | 403 | yes | yes | | [the error envelope](#the-error-envelope) | This needs a person's signed-in session. |
| `pool_behind` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Try again in a moment. running in the answer for the machine or repository says when it works by them. |
| `profile_in_use` | 409 | yes | no | | [`Envelope.profile_in_use`](#shape-envelopeprofile_in_use) | Give the repositories that use this kind of job another one first, and wait until the last jobs have ended. |
| `profile_name_in_use` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Choose another name, or save the kind of job that has this one. |
| `profile_not_up` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Try again once a machine that the kind of job names is connected. A machine looks for a newer image by itself when it comes back. |
| `profile_refuses` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Choose a kind of job that serves this repository. |
| `profile_unknown` | 404 | yes | no | | [the error envelope](#the-error-envelope) | Name one of the kinds of job that there are, or add this one first. |
| `protected_path` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Choose another folder\: this one is, holds or lies in one of the machine's own. |
| `rate_limited` | 429 | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the Retry-After delay, then retry. |
| `reach_addresses_unread` | 422 | yes | no | | [the error envelope](#the-error-envelope) | The app cannot read the addresses of its machine at the moment. Try again. |
| `reach_certificate_needs_number` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Open the app by its IP address, and change the certificate there. A browser that knows this name does not accept the app's own. |
| `reach_shuts_this_page` | 422 | yes | no | | [the error envelope](#the-error-envelope) | With this list your app would refuse the page you are on now. Keep the proxy that you came through in the list and let it send X-Forwarded-Proto, or open the app by its IP address, from a device that is no proxy, and change it there. |
| `reconnect_required` | 409 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Connect the forge account again\: its saved credential can no longer be used. |
| `registry_unreachable` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Allow the internet on this machine, or take an image it can reach. |
| `repository_leaving` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Wait until the last jobs of the repository that leaves have ended, or stop them. |
| `repository_public` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Make the repository private at GitHub first\: anybody can start a job in a public one. |
| `repository_unknown` | 404 | yes | no | | [the error envelope](#the-error-envelope) | List the repositories, and name one of them. One that is missing there is read once a key for GitHub reaches it. |
| `right_missing` | 403 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | Use a key that has the right which the message names, or make the call as somebody who has it. An owner can give it. |
| `row_stale` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Read this row again\: somebody has saved it since. |
| `run_unknown` | 404 | yes | no | | [the error envelope](#the-error-envelope) | List the finished jobs, and name one of them. What a failed one left goes earlier than its line. |
| `sealing_key_unavailable` | 503 | yes | yes | | [the error envelope](#the-error-envelope) | Wait for the server's sealing key to load, then retry. |
| `secret_in_the_open` | 422 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | Leave this entry out\: its name is that of a secret, and it would stand in every backup as plain text. |
| `secret_without_key` | 503 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | The app runs without a key it can use, so it keeps no password. Put its key file right and start it again, or begin with a new key when the file is lost for good. A change that brings no new password can be saved now. |
| `settings_file_breaks_rule` | 422 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | Change what breaks the rule in the app that has written the file, and take a new file from there. |
| `settings_file_foreign` | 422 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | Choose a file of settings that this app has written. |
| `settings_file_newer` | 422 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | Update this app to the version that has written the file, or to a newer one. Then bring the file in. |
| `settings_file_too_old` | 422 | yes | no | `settingsapi` | [the error envelope](#the-error-envelope) | Bring the file into a version of this app that can still read it, and take it away from there as a new file. |
| `stale_version` | 412 | yes | no | | [the error envelope](#the-error-envelope) | Read the row again, reapply the change, and resend with the new tag. |
| `star_alone` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Keep the star alone, or name the repositories or machines without it. |
| `store_damaged` | 503 | yes | no | | [the error envelope](#the-error-envelope) | The server cannot read its data. Restore a backup, then send the request again. |
| `store_failed` | 503 | yes | no | `forgewire` | [the error envelope](#the-error-envelope) | Nothing was written\: the app is stopping or its store failed; send the request again once it runs. |
| `store_full` | 507 | yes | no | | [the error envelope](#the-error-envelope) | The disk with the server's data is full. Free some space on it, then send the request again. |
| `store_unavailable` | 503 | yes | no | | [the error envelope](#the-error-envelope) | Wait for the server's data store to open, then retry. |
| `subnet_taken` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Choose another network for the jobs\: this one holds an address they need. |
| `unsupported_media_type` | 415 | yes | yes | | [the error envelope](#the-error-envelope) | Send the body as JSON, with Content-Type\: application/json. |
| `upload_over_cap` | 413 | no | no | | [the error envelope](#the-error-envelope) | The body went over its cap while the request ran, so part of it may have taken effect. Read the result, then send a smaller body. |
| `wire_mismatch` | 409 | yes | yes | | [the error envelope](#the-error-envelope) | Reload the page, or update the program\: it was built for a version of the API this server does not have. |
| `writable_above` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Let the jobs only read the upper folder, or take the other one out. |
| `zone_unknown` | 400 | yes | no | | [the error envelope](#the-error-envelope) | Name the zone as the IANA list does, such as Europe/Paris, or leave it out for the one in the settings. |

## Shapes

### Shape `AccountDetail`

An answer may carry members not listed here; a client ignores them.

Members of AccountDetail

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `found` | string | yes | |
| `saved` | string | yes | |

### Shape `AccountView`

An answer may carry members not listed here; a client ignores them.

Members of AccountView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `address_confirmed` | boolean | yes | |
| `created_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `display_name` | string | no | |
| `id` | integer | yes | `1` to `9007199254740991` |
| `oidc_linked` | boolean | yes | |
| `oidc_name` | string | no | |
| `owner` | boolean | yes | |
| `rights` | array of [`RightView`](#shape-rightview) or null | yes | |
| `username` | string | yes | |

### Shape `ActivityEntryView`

An answer may carry members not listed here; a client ignores them.

Members of ActivityEntryView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `added` | array of string | no | |
| `at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `browser_id` | string | no | |
| `by` | string | no | |
| `detail` | string | no | |
| `former_name` | string | no | |
| `ip` | string | no | |
| `key_id` | integer | no | `1` to `9007199254740991` |
| `key_suffix` | string | no | |
| `kind` | string | yes | |
| `label` | string | no | |
| `method` | string | no | |
| `new_browser` | boolean | no | |
| `occurred_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `passkey_id` | integer | no | `1` to `9007199254740991` |
| `removed` | array of string | no | |
| `seq` | integer | yes | `1` to `9007199254740991` |
| `session_ids` | array of string | no | |
| `user_agent` | string | no | |

### Shape `ActivityView`

An answer may carry members not listed here; a client ignores them.

Members of ActivityView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `entries` | array of [`ActivityEntryView`](#shape-activityentryview) or null | yes | |
| `failed_tries` | array of [`FailedTriesView`](#shape-failedtriesview) or null | yes | |

### Shape `Address`

An answer may carry members not listed here; a client ignores them.

Members of Address

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `address` | string | yes | at most `267` bytes |
| `aliases` | array of string or null | yes | `0` to `32` items |

### Shape `AddressInput`

A member not listed here is refused.

Members of AddressInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `address` | string | yes | at most `267` bytes |
| `aliases` | array of string or null | yes | `0` to `32` items |

### Shape `Allow`

An answer may carry members not listed here; a client ignores them.

Members of Allow

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `ports` | array of string or null | yes | |
| `protocol` | [`Protocol`](#shape-protocol) | yes | |
| `to` | string | yes | |

### Shape `AllowInput`

A member not listed here is refused.

Members of AllowInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `ports` | array of string or null | yes | |
| `protocol` | [`Protocol`](#shape-protocol) | yes | |
| `to` | string | yes | |

### Shape `AppAt`

An answer may carry members not listed here; a client ignores them.

Members of AppAt

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `page` | string | yes | |
| `problem` | string | no | |

### Shape `AppForm`

An answer may carry members not listed here; a client ignores them.

Members of AppForm

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `ends_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `manifest` | string | yes | |
| `state` | string | yes | |
| `url` | string | yes | |

### Shape `AppMade`

An answer may carry members not listed here; a client ignores them.

Members of AppMade

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `connection` | [`ConnectionView`](#shape-connectionview) | yes | |
| `install_url` | string | yes | |

### Shape `AppRequest`

A member not listed here is refused.

Members of AppRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `issuer` | string | yes | `1` to `128` bytes |
| `private_key` | string | yes | `1` to `16384` bytes; a secret, sent and never answered; format `"password"` |

### Shape `Architecture`

Type\: one of `"amd64"`, `"arm64"`

### Shape `Asked`

An answer may carry members not listed here; a client ignores them.

Members of Asked

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `asked` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |

### Shape `Attempt`

An answer may carry members not listed here; a client ignores them.

Members of Attempt

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `attempt` | string | yes | `1` to `255` bytes |
| `began` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `ended` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `failed` | [`Trouble`](#shape-trouble) | no | |
| `fields` | array of [`Fault`](#shape-fault) | no | |
| `run` | string | no | `1` to `255` bytes |
| `settings` | [`Imported`](#shape-imported) | no | |

### Shape `AuthenticationResponseJSON`

A member not listed here is refused.

Members of AuthenticationResponseJSON

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `authenticatorAttachment` | string | no | |
| `clientExtensionResults` | any JSON value | yes | |
| `id` | string | yes | |
| `rawId` | string | yes | |
| `response` | [`AuthenticatorAssertionResponseJSON`](#shape-authenticatorassertionresponsejson) | yes | |
| `type` | string | yes | |

### Shape `AuthenticatorAssertionResponseJSON`

A member not listed here is refused.

Members of AuthenticatorAssertionResponseJSON

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `authenticatorData` | string | yes | |
| `clientDataJSON` | string | yes | |
| `signature` | string | yes | |
| `userHandle` | string | no | |

### Shape `AuthenticatorAttestationResponseJSON`

A member not listed here is refused.

Members of AuthenticatorAttestationResponseJSON

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `attestationObject` | string | yes | |
| `authenticatorData` | string | no | |
| `clientDataJSON` | string | yes | |
| `publicKey` | string | no | |
| `publicKeyAlgorithm` | integer | no | `-2147483648` to `2147483647` |
| `transports` | array of string or null | no | |

### Shape `Back`

A member not listed here is refused.

Members of Back

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `agreed` | array of string or null | no | |
| `state` | string | yes | `1` to `255` bytes |
| `wish` | string | no | `16` to `64` bytes |

### Shape `BackupChange`

An answer may carry members not listed here; a client ignores them.

Members of BackupChange

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `asked` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `by` | string | yes | |
| `ended` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `file` | string | no | |
| `refused` | [`Outcome`](#shape-outcome) | no | |
| `run` | string | no | `1` to `255` bytes |
| `state` | string | no | `1` to `255` bytes |
| `wish` | string | no | `16` to `64` bytes |

### Shape `BackupCondition`

Type\: one of `"backup_folder_gone"`, `"backup_failed"`, `"backup_late"`, `"backup_old_stay"`

### Shape `BinsFrame`

An answer may carry members not listed here; a client ignores them.

Members of BinsFrame

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `axis` | [`FrameAxis`](#shape-frameaxis) | yes | |
| `domain` | array of number | no | |
| `name` | string | yes | |
| `notes` | array of [`FrameNote`](#shape-framenote) | no | |
| `open` | boolean | no | |
| `read` | [`Read`](#shape-read) | no | |
| `refs` | array of [`FrameRef`](#shape-frameref) | no | |
| `resets` | array of integer | no | |
| `series` | array of [`FrameSeries`](#shape-frameseries) or null | yes | |
| `type` | `"bins"` | yes | |
| `unit` | string | yes | |
| `x1` | array of number or null | yes | |
| `x2` | array of number or null | yes | |

### Shape `BlockedNames`

An answer may carry members not listed here; a client ignores them.

Members of BlockedNames

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `names` | array of string or null | yes | |

### Shape `BrokenRunner`

An answer may carry members not listed here; a client ignores them.

Members of BrokenRunner

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `diagnostics_bytes` | integer | yes | `0` to `9007199254740991` |
| `ended_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `exit` | string | yes | |
| `exit_code` | integer | no | `-2147483648` to `2147483647` |
| `id` | integer | yes | `1` to `9007199254740991` |
| `image` | string | no | |
| `log_bytes` | integer | yes | `0` to `9007199254740991` |
| `runner` | string | yes | |

### Shape `BrowserView`

An answer may carry members not listed here; a client ignores them.

Members of BrowserView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `current` | boolean | yes | |
| `first_used` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `id` | string | yes | |
| `last_ip` | string | no | |
| `last_used` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `signed_in` | boolean | yes | |
| `user_agent` | string | no | |

### Shape `CapsDetail`

An answer may carry members not listed here; a client ignores them.

Members of CapsDetail

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `missing` | array of string or null | yes | |

### Shape `CeremonyResponse`

An answer may carry members not listed here; a client ignores them.

Members of CeremonyResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `ceremony` | string | yes | |
| `public_key` | any JSON value | yes | |

### Shape `Change`

An answer may carry members not listed here; a client ignores them.

Members of Change

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `by` | string | yes | |
| `fields` | array of string or null | yes | |
| `id` | string | yes | |
| `section` | string | yes | |

### Shape `ChangedTable`

An answer may carry members not listed here; a client ignores them.

Members of ChangedTable

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `added` | integer | yes | `0` to `9007199254740991` |
| `name` | string | yes | |
| `removed` | integer | yes | `0` to `9007199254740991` |

### Shape `CheckAnswer`

An answer may carry members not listed here; a client ignores them.

Members of CheckAnswer

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `check` | string | yes | |
| `value` | any JSON value | yes | |

### Shape `Checked`

An answer may carry members not listed here; a client ignores them.

Members of Checked

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `fields` | map of string to [`CheckedField`](#shape-checkedfield) or null | yes | |
| `warnings` | array of [`CheckedWarning`](#shape-checkedwarning) or null | yes | |

### Shape `CheckedField`

An answer may carry members not listed here; a client ignores them.

Members of CheckedField

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `closed` | array of [`ClosedValue`](#shape-closedvalue) | no | |
| `code` | string | no | |
| `range` | [`EnvelopeRange`](#shape-enveloperange) | no | |

### Shape `CheckedFile`

An answer may carry members not listed here; a client ignores them.

Members of CheckedFile

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `absent` | array of string or null | yes | |
| `after` | map of string to any JSON value or null | yes | |
| `changed` | map of string to array of string or null or null | yes | |
| `fields` | map of string to [`CheckedField`](#shape-checkedfield) or null | yes | |
| `kept` | array of string or null | yes | |
| `secrets_missing` | array of string or null | yes | |
| `sections` | array of string or null | yes | |
| `tables` | array of [`ChangedTable`](#shape-changedtable) or null | yes | |
| `tag` | string | yes | |
| `unknown` | map of string to integer or null | yes | |
| `warnings` | array of [`CheckedWarning`](#shape-checkedwarning) or null | yes | |

### Shape `CheckedWarning`

An answer may carry members not listed here; a client ignores them.

Members of CheckedWarning

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |
| `count` | integer | no | `-2147483648` to `2147483647` |
| `field` | string | no | |
| `oldest_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |

### Shape `ClearRuns`

A member not listed here is refused.

Members of ClearRuns

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `before` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |

### Shape `ClosedValue`

An answer may carry members not listed here; a client ignores them.

Members of ClosedValue

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |
| `value` | any JSON value | yes | |

### Shape `Code`

An answer may carry members not listed here; a client ignores them.

Members of Code

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `facts` | array of [`FactSpec`](#shape-factspec) or null | yes | |
| `level` | [`Level`](#shape-level) | yes | |
| `meaning` | string | yes | |
| `name` | string | yes | |
| `seen` | boolean | yes | |
| `subject` | string | no | |
| `urgent` | boolean | yes | |

### Shape `CodeRequest`

A member not listed here is refused.

Members of CodeRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |
| `ticket` | string | yes | |

### Shape `Condition`

An answer may carry members not listed here; a client ignores them.

Members of Condition

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | [`ConditionCode`](#shape-conditioncode) | yes | |
| `facts` | [`Facts`](#shape-facts) | no | |
| `id` | string | yes | |
| `level` | [`Level`](#shape-level) | yes | |
| `seen` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `since` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |

### Shape `ConditionCode`

Type\: one of `"host_disconnected"`, `"host_test_failed"`, `"host_stopped"`, `"host_settings_not_applied"`, `"host_waits_for_jobs"`, `"host_room_too_large"`, `"host_without_memory_limit"`, `"host_limits_not_enforced"`, `"host_certificate_not_renewed"`, `"host_listener_down"`, `"profile_stopped"`, `"profile_not_ready"`, `"runner_outdated"`, `"no_connection"`, `"connection_unusable"`, `"connection_unused"`, `"connection_unread"`, `"account_unreadable"`, `"account_without_key"`, `"queue_unread"`, `"account_rights_missing"`, `"place_not_served"`, `"name_taken"`, `"runner_variable_not_set"`, `"jobs_without_profile"`, `"jobs_held"`, `"api_closed"`, `"data_reach_wide"`, `"key_file_missing"`, `"key_file_foreign"`, `"key_file_older"`, `"key_file_unusable"`, `"key_file_gone"`, `"tls_root_expiring"`, `"tls_reissue_failed"`, `"tls_leaf_file_unwritten"`, `"tls_candidate_root_invalid"`, `"tls_files_failing"`, `"tls_files_expiring"`, `"trusted_proxies_refused"`, `"trusted_proxies_unverifiable"`, `"host_list_refused"`, `"host_list_empty"`, `"host_setting_refused"`, `"settings_unconfirmed"`, `"settings_invalid"`, `"store_unreadable"`, `"store_lost"`, `"store_end_unknown"`, `"store_gone"`, `"store_damaged"`, `"store_saves_failing"`, `"store_limit_reached"`, `"store_limit_near"`, `"store_disk_low"`, `"store_log_long"`, `"backup_folder_gone"`, `"backup_failed"`, `"backup_late"`, `"backup_old_stay"`, or a value a later version adds

### Shape `Connection`

A member not listed here is refused.

Members of Connection

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `keep` | boolean | yes | |
| `name` | string | yes | `1` to `128` bytes |

### Shape `ConnectionAccount`

An answer may carry members not listed here; a client ignores them.

Members of ConnectionAccount

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `id` | integer | yes | `1` to `9007199254740991` |
| `missing` | array of string | no | |
| `name` | string | yes | |
| `organization` | boolean | yes | |
| `problem` | string | no | |
| `read_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |

### Shape `ConnectionKind`

Type\: one of `"app"`, `"token"`

### Shape `ConnectionView`

An answer may carry members not listed here; a client ignores them.

Members of ConnectionView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `accounts` | array of [`ConnectionAccount`](#shape-connectionaccount) or null | yes | |
| `also_reaches` | array of [`ReachedAccount`](#shape-reachedaccount) or null | yes | |
| `key` | string | yes | `1` to `256` bytes |
| `kind` | [`ConnectionKind`](#shape-connectionkind) | yes | |
| `name` | string | yes | |
| `problem` | string | no | |
| `reading` | [`Reading`](#shape-reading) | no | |
| `version` | string | yes | |

### Shape `Container`

An answer may carry members not listed here; a client ignores them.

Members of Container

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `allow_privilege_escalation` | boolean | yes | |
| `allow_root` | boolean | yes | |
| `architecture` | [`Architecture`](#shape-architecture) | no | |
| `capabilities` | array of string or null | yes | |
| `command` | array of string or null | yes | |
| `disk_bytes` | integer | yes | `0` to `9007199254740991` |
| `docker_socket` | boolean | yes | |
| `idle_timeout_ms` | integer | yes | `0` to `31536000000` |
| `image` | string | yes | |
| `max_lifetime_ms` | integer | yes | `0` to `31536000000` |
| `memory_bytes` | integer | yes | `0` to `9007199254740991` |
| `milli_cpus` | integer | yes | `0` to `9007199254740991` |
| `mounts` | array of [`Mount`](#shape-mount) or null | yes | |
| `pids` | integer | yes | `0` to `9007199254740991` |
| `privileged` | boolean | yes | |
| `shm_bytes` | integer | yes | `0` to `9007199254740991` |
| `swap_bytes` | integer | yes | `0` to `9007199254740991` |
| `tmpfs` | array of [`Tmpfs`](#shape-tmpfs) or null | yes | |
| `user` | string | yes | |

### Shape `ContainerInput`

A member not listed here is refused.

Members of ContainerInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `allow_privilege_escalation` | boolean | yes | |
| `allow_root` | boolean | yes | |
| `architecture` | [`Architecture`](#shape-architecture) | no | |
| `capabilities` | array of string or null | yes | |
| `command` | array of string or null | yes | |
| `disk_bytes` | integer | yes | `0` to `9007199254740991` |
| `docker_socket` | boolean | yes | |
| `idle_timeout_ms` | integer | yes | `0` to `31536000000` |
| `image` | string | yes | |
| `max_lifetime_ms` | integer | yes | `0` to `31536000000` |
| `memory_bytes` | integer | yes | `0` to `9007199254740991` |
| `milli_cpus` | integer | yes | `0` to `9007199254740991` |
| `mounts` | array of [`MountInput`](#shape-mountinput) or null | yes | |
| `pids` | integer | yes | `0` to `9007199254740991` |
| `privileged` | boolean | yes | |
| `shm_bytes` | integer | yes | `0` to `9007199254740991` |
| `swap_bytes` | integer | yes | `0` to `9007199254740991` |
| `tmpfs` | array of [`TmpfsInput`](#shape-tmpfsinput) or null | yes | |
| `user` | string | yes | |

### Shape `CredentialParameter`

An answer may carry members not listed here; a client ignores them.

Members of CredentialParameter

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `alg` | integer | yes | `-2147483648` to `2147483647` |
| `type` | string | yes | |

### Shape `CredentialSetResponse`

An answer may carry members not listed here; a client ignores them.

Members of CredentialSetResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `recovery_code` | string | no | |

### Shape `CurrentSessionView`

An answer may carry members not listed here; a client ignores them.

Members of CurrentSessionView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `absolute_deadline` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `auth_time` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `id` | string | yes | |
| `idle_deadline` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `method` | string | yes | |
| `step_up_time` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `trusted_device` | boolean | yes | |

### Shape `DayStats`

An answer may carry members not listed here; a client ignores them.

Members of DayStats

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `jobs` | [`BinsFrame`](#shape-binsframe) | yes | |
| `ran` | [`SeriesFrame`](#shape-seriesframe) | yes | |
| `runner_time` | [`BinsFrame`](#shape-binsframe) | yes | |
| `waited` | [`SeriesFrame`](#shape-seriesframe) | yes | |

### Shape `Doer`

An answer may carry members not listed here; a client ignores them.

Members of Doer

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `kind` | [`DoerKind`](#shape-doerkind) | yes | |
| `name` | string | no | |

### Shape `DoerKind`

Type\: one of `"person"`, `"api_key"`, `"host"`, `"pool"`

### Shape `DraftRequest_Connection`

A member not listed here is refused.

Members of DraftRequest\_Connection

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `app` | [`AppRequest`](#shape-apprequest) | no | |
| `connection` | [`Connection`](#shape-connection) | yes | |
| `device` | string | no | `1` to `64` bytes |
| `key` | string | yes | `1` to `256` bytes |
| `probe` | [`ProbeRequest`](#shape-proberequest) | no | |
| `token` | string | no | `1` to `8192` bytes; a secret, sent and never answered; format `"password"` |

### Shape `Effect`

Type\: one of `"deletes"`, `"trusts"`, `"shares"`, `"starts"`

### Shape `Egress`

An answer may carry members not listed here; a client ignores them.

Members of Egress

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `allow` | array of [`Allow`](#shape-allow) or null | yes | |
| `block6` | array of string or null | yes | |
| `internet` | boolean | yes | |
| `ipv6` | boolean | yes | |
| `open` | boolean | yes | |

### Shape `EgressInput`

A member not listed here is refused.

Members of EgressInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `allow` | array of [`AllowInput`](#shape-allowinput) or null | yes | |
| `block6` | array of string or null | yes | |
| `internet` | boolean | yes | |
| `ipv6` | boolean | yes | |
| `open` | boolean | yes | |

### Shape `EnrolledResponse`

An answer may carry members not listed here; a client ignores them.

Members of EnrolledResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `recovery_code` | string | no | |
| `session_id` | string | yes | |
| `user` | [`AccountView`](#shape-accountview) | yes | |

### Shape `EnrolmentOutcome`

An answer may carry members not listed here; a client ignores them.

Members of EnrolmentOutcome

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `credential_set` | [`CredentialSetResponse`](#shape-credentialsetresponse) | no | |
| `recovery_code` | string | no | |
| `signed_in` | [`EnrolledResponse`](#shape-enrolledresponse) | no | |
| `waiting_approval` | boolean | no | |

### Shape `Envelope`

An answer may carry members not listed here; a client ignores them.

Members of Envelope

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |
| `detail` | any JSON value | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.account_mismatch`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.account\_mismatch

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"account_mismatch"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.account_not_reached`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.account\_not\_reached

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"account_not_reached"` | yes | |
| `detail` | [`NotReached`](#shape-notreached) | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.app_key_lost`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.app\_key\_lost

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"app_key_lost"` | yes | |
| `detail` | [`AppAt`](#shape-appat) | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.app_not_fetched`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.app\_not\_fetched

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"app_not_fetched"` | yes | |
| `detail` | [`NotReached`](#shape-notreached) | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.connection_account_changed`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.connection\_account\_changed

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"connection_account_changed"` | yes | |
| `detail` | [`AccountDetail`](#shape-accountdetail) | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.connection_changed`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.connection\_changed

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"connection_changed"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.connection_invalid`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.connection\_invalid

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"connection_invalid"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.connection_refused`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.connection\_refused

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"connection_refused"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.forge_caps_insufficient`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.forge\_caps\_insufficient

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"forge_caps_insufficient"` | yes | |
| `detail` | [`CapsDetail`](#shape-capsdetail) | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.forge_device_denied`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.forge\_device\_denied

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"forge_device_denied"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.forge_device_pending`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.forge\_device\_pending

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"forge_device_pending"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.forge_refused`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.forge\_refused

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"forge_refused"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.grant_consumed`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.grant\_consumed

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"grant_consumed"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.host_in_use`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.host\_in\_use

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"host_in_use"` | yes | |
| `detail` | [`InUse`](#shape-inuse) | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.host_name_in_use`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.host\_name\_in\_use

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"host_name_in_use"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.outcome_unknown`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.outcome\_unknown

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"outcome_unknown"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.profile_in_use`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.profile\_in\_use

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"profile_in_use"` | yes | |
| `detail` | [`InUse`](#shape-inuse) | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.profile_name_in_use`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.profile\_name\_in\_use

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"profile_name_in_use"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.reconnect_required`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.reconnect\_required

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"reconnect_required"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `Envelope.wire_mismatch`

An answer may carry members not listed here; a client ignores them.

Members of Envelope.wire\_mismatch

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | `"wire_mismatch"` | yes | |
| `detail` | never sent | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

### Shape `EnvelopeField`

An answer may carry members not listed here; a client ignores them.

Members of EnvelopeField

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |
| `message` | string | yes | |
| `path` | string | yes | |
| `range` | [`EnvelopeRange`](#shape-enveloperange) | no | |

### Shape `EnvelopeRange`

An answer may carry members not listed here; a client ignores them.

Members of EnvelopeRange

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `max` | integer | no | `-9007199254740991` to `9007199254740991` |
| `min` | integer | no | `-9007199254740991` to `9007199254740991` |
| `of` | [`RangeUnit`](#shape-rangeunit) | yes | |

### Shape `Evidence`

An answer may carry members not listed here; a client ignores them.

Members of Evidence

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `detail` | string | yes | |
| `floor` | string | yes | |
| `needs` | array of string or null | yes | |
| `source` | [`EvidenceSource`](#shape-evidencesource) | yes | |

### Shape `EvidenceSource`

Type\: one of `"unknown"`, `"default"`, `"metadata"`, `"probe"`, `"response-body"`, `"response-header"`, `"swagger"`, `"version"`, or a value a later version adds

### Shape `FactKind`

Type\: one of `"number"`, `"text"`, `"instant"`

### Shape `FactSpec`

An answer may carry members not listed here; a client ignores them.

Members of FactSpec

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `kind` | [`FactKind`](#shape-factkind) | yes | |
| `meaning` | string | yes | |
| `name` | string | yes | |
| `optional` | boolean | no | |
| `reading` | boolean | no | |
| `values` | array of string | no | |

### Shape `FactorRemovalRequest`

A member not listed here is refused.

Members of FactorRemovalRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `assertion` | any JSON value | no | |
| `ceremony` | string | no | |
| `code` | string | no | |
| `end_other_sessions` | boolean | no | |

### Shape `Factors`

An answer may carry members not listed here; a client ignores them.

Members of Factors

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `owner_passwords_only` | boolean | yes | |
| `second_factor` | boolean | yes | |

### Shape `FactorsInput`

A member not listed here is refused.

Members of FactorsInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `owner_passwords_only` | boolean | yes | |
| `second_factor` | boolean | yes | |

### Shape `Facts`

Type\: map of string to any JSON value

### Shape `FailedTriesView`

An answer may carry members not listed here; a client ignores them.

Members of FailedTriesView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `count` | integer | yes | `0` to `9007199254740991` |
| `locked` | boolean | yes | |
| `method` | string | yes | |

### Shape `Fault`

An answer may carry members not listed here; a client ignores them.

Members of Fault

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |
| `path` | string | yes | |
| `range` | [`EnvelopeRange`](#shape-enveloperange) | no | |

### Shape `File`

An answer may carry members not listed here; a client ignores them.

Members of File

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `bytes` | integer | yes | `0` to `9007199254740991` |
| `file` | string | yes | |
| `name` | string | yes | |

### Shape `FinishApp`

A member not listed here is refused.

Members of FinishApp

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | `1` to `256` bytes |
| `state` | string | yes | `1` to `128` bytes |

### Shape `Folder`

An answer may carry members not listed here; a client ignores them.

Members of Folder

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `folder` | string | yes | at most `255` bytes |
| `same_disk` | boolean | yes | |

### Shape `Folders`

An answer may carry members not listed here; a client ignores them.

Members of Folders

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `chosen` | string | no | at most `255` bytes |
| `folders` | array of [`Folder`](#shape-folder) or null | yes | |
| `gone` | boolean | yes | |

### Shape `FrameAxis`

Type\: one of `"time"`, `"value"`

### Shape `FrameNote`

An answer may carry members not listed here; a client ignores them.

Members of FrameNote

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `at` | number | yes | |
| `key` | string | yes | |

### Shape `FrameRef`

An answer may carry members not listed here; a client ignores them.

Members of FrameRef

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `key` | string | yes | |
| `value` | number | yes | |

### Shape `FrameSeries`

An answer may carry members not listed here; a client ignores them.

Members of FrameSeries

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `key` | string | yes | |
| `values` | array of number or null or null | yes | |

### Shape `FrameType`

Type\: one of `"series"`, `"bins"`, `"categories"`, `"boxes"`, `"points"`, `"grid"`, `"calendar"`, `"tree"`, `"flow"`, `"events"`, `"states"`, `"value"`

### Shape `GeneralSettings`

An answer may carry members not listed here; a client ignores them.

Members of GeneralSettings

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `time_zone` | string | yes | at most `64` bytes |

### Shape `GeneralSettingsInput`

A member not listed here is refused.

Members of GeneralSettingsInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `time_zone` | string | yes | at most `64` bytes |

### Shape `GitHubAccountSettings`

An answer may carry members not listed here; a client ignores them.

Members of GitHubAccountSettings

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `all_repositories` | boolean | yes | |
| `default_profile` | string | yes | |
| `write_variable` | boolean | yes | |

### Shape `GitHubAccountSettingsInput`

A member not listed here is refused.

Members of GitHubAccountSettingsInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `all_repositories` | boolean | yes | |
| `default_profile` | string | yes | |
| `write_variable` | boolean | yes | |

### Shape `GitHubAccountView`

An answer may carry members not listed here; a client ignores them.

Members of GitHubAccountView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `connection` | string | no | `1` to `256` bytes |
| `id` | integer | yes | `1` to `9007199254740991` |
| `invalid` | array of string | no | |
| `name` | string | no | |
| `organization` | boolean | yes | |
| `private` | integer | yes | `-2147483648` to `2147483647` |
| `runner_groups` | [`RunnerGroups`](#shape-runnergroups) | no | |
| `running` | boolean | yes | |
| `served` | integer | yes | `-2147483648` to `2147483647` |
| `tag` | string | yes | |
| `value` | [`GitHubAccountSettings`](#shape-githubaccountsettings) | yes | |

### Shape `History`

An answer may carry members not listed here; a client ignores them.

Members of History

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `evidence_days` | integer | yes | `0` to `3650` |
| `evidence_of_all` | boolean | yes | |
| `journal_days` | integer | yes | `0` to `3650` |
| `runs_days` | integer | yes | `0` to `3650` |

### Shape `HistoryInput`

A member not listed here is refused.

Members of HistoryInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `evidence_days` | integer | yes | `0` to `3650` |
| `evidence_of_all` | boolean | yes | |
| `journal_days` | integer | yes | `0` to `3650` |
| `runs_days` | integer | yes | `0` to `3650` |

### Shape `HostCheck`

An answer may carry members not listed here; a client ignores them.

Members of HostCheck

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `leg` | string | yes | |
| `name` | string | yes | |
| `reason` | string | yes | |
| `target` | string | yes | |

### Shape `HostCondition`

Type\: one of `"ready"`, `"disconnected"`, `"draining"`, `"settings_not_applied"`, `"proving"`, `"unproved"`, `"not_ready"`

### Shape `HostEvent`

An answer may carry members not listed here; a client ignores them.

Members of HostEvent

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `detail` | string | no | |
| `digest` | string | no | |
| `id` | integer | yes | `1` to `9007199254740991` |
| `image` | string | no | |
| `is` | [`HostCondition`](#shape-hostcondition) | no | |
| `kind` | [`HostEventKind`](#shape-hosteventkind) | yes | |
| `passed` | boolean | no | |
| `profile` | string | no | |
| `times` | integer | no | `0` to `9007199254740991` |

### Shape `HostEventKind`

Type\: one of `"state"`, `"restarted"`, `"network_restored"`, `"network_changed"`, `"image_changed"`, `"tested"`

### Shape `HostLimits`

An answer may carry members not listed here; a client ignores them.

Members of HostLimits

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked` | array of string or null | yes | |
| `internet` | boolean | yes | |
| `ipv6` | boolean | yes | |
| `open` | boolean | yes | |
| `private` | array of string or null | yes | |

### Shape `HostOffers`

Type\: array of one of [`HostOffers.hosts.pause`](#shape-hostoffershostspause), [`HostOffers.hosts.resume`](#shape-hostoffershostsresume), [`HostOffers.hosts.test`](#shape-hostoffershoststest), [`HostOffers.hosts.apply_now`](#shape-hostoffershostsapply_now), [`HostOffers.hosts.cancel_join`](#shape-hostoffershostscancel_join), [`HostOffers.hosts.delete`](#shape-hostoffershostsdelete) by `call`

### Shape `HostOffers.hosts.apply_now`

An answer may carry members not listed here; a client ignores them.

Members of HostOffers.hosts.apply\_now

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked` | one of `"host_unknown"`, `"pool_behind"`, `"stale_version"`, `"settings_file_foreign"`, `"not_found"`, or a value a later version adds | no | |
| `call` | `"hosts.apply_now"` | yes | |
| `detail` | any JSON value | no | |
| `reason` | string | no | |

### Shape `HostOffers.hosts.cancel_join`

An answer may carry members not listed here; a client ignores them.

Members of HostOffers.hosts.cancel\_join

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked` | one of `"host_unknown"`, `"stale_version"`, `"settings_file_foreign"`, `"not_found"`, or a value a later version adds | no | |
| `call` | `"hosts.cancel_join"` | yes | |
| `detail` | any JSON value | no | |
| `reason` | string | no | |

### Shape `HostOffers.hosts.delete`

An answer may carry members not listed here; a client ignores them.

Members of HostOffers.hosts.delete

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked` | one of `"host_unknown"`, `"host_in_use"`, `"stale_version"`, `"settings_file_foreign"`, `"not_found"`, or a value a later version adds | no | |
| `call` | `"hosts.delete"` | yes | |
| `detail` | any JSON value | no | |
| `reason` | string | no | |

### Shape `HostOffers.hosts.pause`

An answer may carry members not listed here; a client ignores them.

Members of HostOffers.hosts.pause

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked` | one of `"host_unknown"`, `"stale_version"`, `"settings_file_foreign"`, `"not_found"`, or a value a later version adds | no | |
| `call` | `"hosts.pause"` | yes | |
| `detail` | any JSON value | no | |
| `reason` | string | no | |

### Shape `HostOffers.hosts.resume`

An answer may carry members not listed here; a client ignores them.

Members of HostOffers.hosts.resume

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked` | one of `"host_unknown"`, `"stale_version"`, `"settings_file_foreign"`, `"not_found"`, or a value a later version adds | no | |
| `call` | `"hosts.resume"` | yes | |
| `detail` | any JSON value | no | |
| `reason` | string | no | |

### Shape `HostOffers.hosts.test`

An answer may carry members not listed here; a client ignores them.

Members of HostOffers.hosts.test

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked` | one of `"host_unknown"`, `"host_not_up"`, `"stale_version"`, `"settings_file_foreign"`, `"not_found"`, or a value a later version adds | no | |
| `call` | `"hosts.test"` | yes | |
| `detail` | any JSON value | no | |
| `reason` | string | no | |

### Shape `HostRefusal`

An answer may carry members not listed here; a client ignores them.

Members of HostRefusal

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `path` | string | yes | |
| `reason` | string | yes | |

### Shape `HostSettings`

An answer may carry members not listed here; a client ignores them.

Members of HostSettings

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `network` | [`Network`](#shape-network) | yes | |
| `room` | [`Room`](#shape-room) | no | |

### Shape `HostSettingsInput`

A member not listed here is refused.

Members of HostSettingsInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `network` | [`NetworkInput`](#shape-networkinput) | yes | |
| `room` | [`RoomInput`](#shape-roominput) | no | |

### Shape `HostState`

An answer may carry members not listed here; a client ignores them.

Members of HostState

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `architecture` | string | no | |
| `capacity` | [`Resources`](#shape-resources) | no | |
| `connected` | boolean | yes | |
| `detail` | string | no | |
| `is` | [`HostCondition`](#shape-hostcondition) | yes | |
| `jobs` | integer | yes | `-2147483648` to `2147483647` |
| `join_ends_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `joined_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `not_passed` | array of [`HostCheck`](#shape-hostcheck) | no | |
| `profiles` | array of string or null | yes | |
| `proved_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `refused` | array of [`HostRefusal`](#shape-hostrefusal) | no | |
| `reserved` | [`Resources`](#shape-resources) | yes | |
| `since` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `test_asked_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `test_ended_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `testing_until` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `version` | string | no | |
| `waited_for` | integer | yes | `-2147483648` to `2147483647` |
| `waiting` | integer | yes | `-2147483648` to `2147483647` |

### Shape `HostTest`

An answer may carry members not listed here; a client ignores them.

Members of HostTest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `checks` | integer | yes | `-2147483648` to `2147483647` |
| `ended_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `id` | integer | yes | `1` to `9007199254740991` |
| `passed` | boolean | yes | |
| `reason` | string | no | |
| `said` | string | no | |

### Shape `HostTestCheck`

An answer may carry members not listed here; a client ignores them.

Members of HostTestCheck

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `duration_ms` | integer | yes | `0` to `9007199254740991` |
| `leg` | string | yes | |
| `name` | string | yes | |
| `outcome` | string | yes | |
| `passed` | boolean | yes | |
| `reason` | string | yes | |
| `required` | boolean | yes | |
| `target` | string | yes | |

### Shape `HostTestView`

An answer may carry members not listed here; a client ignores them.

Members of HostTestView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `checks` | integer | yes | `-2147483648` to `2147483647` |
| `ended_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `id` | integer | yes | `1` to `9007199254740991` |
| `made` | array of [`HostTestCheck`](#shape-hosttestcheck) or null | yes | |
| `passed` | boolean | yes | |
| `reason` | string | no | |
| `said` | string | no | |

### Shape `HostView`

An answer may carry members not listed here; a client ignores them.

Members of HostView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `accepting` | boolean | yes | |
| `invalid` | array of string | no | |
| `limits` | [`HostLimits`](#shape-hostlimits) | no | |
| `name` | string | yes | `1` to `63` bytes |
| `offers` | [`HostOffers`](#shape-hostoffers) | no | |
| `running` | boolean | yes | |
| `state` | [`HostState`](#shape-hoststate) | yes | |
| `tag` | string | yes | |
| `value` | [`HostSettings`](#shape-hostsettings) | yes | |

### Shape `HostWait`

An answer may carry members not listed here; a client ignores them.

Members of HostWait

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `detail` | string | no | |
| `host` | string | yes | |
| `limit` | integer | no | `-2147483648` to `2147483647` |
| `reason` | [`HostWaitReason`](#shape-hostwaitreason) | yes | |
| `runners` | integer | no | `-2147483648` to `2147483647` |

### Shape `HostWaitReason`

Type\: one of `"other_architecture"`, `"too_small"`, `"disconnected"`, `"draining"`, `"settings_not_applied"`, `"proving"`, `"unproved"`, `"not_ready"`, `"image_pulling"`, `"held"`, `"full"`

### Shape `Imported`

An answer may carry members not listed here; a client ignores them.

Members of Imported

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `absent` | array of string or null | yes | |
| `changed` | map of string to array of string or null or null | yes | |
| `kept` | array of string or null | yes | |
| `secrets_missing` | array of string or null | yes | |
| `sections` | array of string or null | yes | |
| `unknown` | map of string to integer or null | yes | |

### Shape `InUse`

An answer may carry members not listed here; a client ignores them.

Members of InUse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `by` | array of string or null | yes | |

### Shape `Installation`

An answer may carry members not listed here; a client ignores them.

Members of Installation

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `host_address` | string | yes | |

### Shape `InstallationInput`

A member not listed here is refused.

Members of InstallationInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `host_address` | string | yes | |

### Shape `JobCounts`

An answer may carry members not listed here; a client ignores them.

Members of JobCounts

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `queued` | integer | yes | `-2147483648` to `2147483647` |
| `running` | integer | yes | `-2147483648` to `2147483647` |

### Shape `JobOffers`

Type\: array of one of [`JobOffers.jobs.cancel`](#shape-joboffersjobscancel) by `call`

### Shape `JobOffers.jobs.cancel`

An answer may carry members not listed here; a client ignores them.

Members of JobOffers.jobs.cancel

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked` | one of `"job_unknown"`, `"job_not_started"`, `"job_out_of_reach"`, `"not_found"`, or a value a later version adds | no | |
| `call` | `"jobs.cancel"` | yes | |
| `detail` | any JSON value | no | |
| `reason` | string | no | |

### Shape `JobState`

Type\: one of `"queued"`, `"running"`, `"ending"`

### Shape `JobStats`

An answer may carry members not listed here; a client ignores them.

Members of JobStats

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `failed` | integer | yes | `-2147483648` to `2147483647` |
| `job` | string | yes | |
| `out_of_memory` | integer | yes | `-2147483648` to `2147483647` |
| `profile` | string | yes | |
| `ran` | [`Times`](#shape-times) | no | |
| `repository` | string | yes | |
| `runner_time_ms` | integer | yes | `0` to `31536000000` |
| `runs` | integer | yes | `-2147483648` to `2147483647` |
| `used` | [`JobUsage`](#shape-jobusage) | no | |
| `waited` | [`Times`](#shape-times) | no | |
| `workflow` | string | no | |

### Shape `JobUsage`

An answer may carry members not listed here; a client ignores them.

Members of JobUsage

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `measured` | integer | yes | `-2147483648` to `2147483647` |
| `most_memory_bytes` | integer | no | `0` to `9007199254740991` |
| `of_memory_bytes` | integer | no | `0` to `9007199254740991` |
| `of_milli_cpus` | integer | no | `0` to `9007199254740991` |
| `p95_memory_bytes` | integer | no | `0` to `9007199254740991` |
| `p95_milli_cpus` | integer | no | `0` to `9007199254740991` |

### Shape `JobView`

An answer may carry members not listed here; a client ignores them.

Members of JobView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `event` | string | no | |
| `host` | string | no | |
| `id` | integer | no | `1` to `9007199254740991` |
| `job` | string | no | |
| `offers` | [`JobOffers`](#shape-joboffers) | no | |
| `profile` | string | no | |
| `queued_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `repository` | string | no | |
| `runner` | string | no | |
| `started_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `state` | [`JobState`](#shape-jobstate) | yes | |
| `waits` | [`JobWait`](#shape-jobwait) | no | |
| `workflow` | string | no | |
| `workflow_run` | integer | no | `1` to `9007199254740991` |

### Shape `JobWait`

An answer may carry members not listed here; a client ignores them.

Members of JobWait

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `detail` | string | no | |
| `held_by` | string | no | |
| `hosts` | array of [`HostWait`](#shape-hostwait) | no | |
| `labels` | array of string | no | |
| `limit` | integer | no | `-2147483648` to `2147483647` |
| `reason` | [`WaitReason`](#shape-waitreason) | yes | |
| `runners` | integer | no | `-2147483648` to `2147483647` |

### Shape `JoinCode`

An answer may carry members not listed here; a client ignores them.

Members of JoinCode

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |
| `ends_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |

### Shape `JournalLine`

An answer may carry members not listed here; a client ignores them.

Members of JournalLine

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `action` | string | yes | |
| `at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `by` | [`Doer`](#shape-doer) | yes | |
| `facts` | map of string to string or null | yes | |
| `id` | integer | yes | `1` to `9007199254740991` |
| `outcome` | string | yes | |
| `subject` | string | yes | |

### Shape `KeyCreatedResponse`

An answer may carry members not listed here; a client ignores them.

Members of KeyCreatedResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `details` | [`KeyView`](#shape-keyview) | yes | |
| `key` | string | yes | |

### Shape `KeyRightsRequest`

A member not listed here is refused.

Members of KeyRightsRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `rights` | array of string or null | yes | |

### Shape `KeyView`

An answer may carry members not listed here; a client ignores them.

Members of KeyView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `created_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `expires_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `id` | integer | yes | `1` to `9007199254740991` |
| `label` | string | yes | |
| `last_used_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `lineage_ids` | array of integer or null | yes | |
| `parent_key_id` | integer | no | `1` to `9007199254740991` |
| `paused` | boolean | yes | |
| `paused_above` | boolean | yes | |
| `prefix` | string | yes | |
| `previous_until` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `rights` | array of [`RightView`](#shape-rightview) or null | yes | |
| `suffix` | string | yes | |
| `user_id` | integer | yes | `1` to `9007199254740991` |
| `username` | string | no | |

### Shape `Leaving`

An answer may carry members not listed here; a client ignores them.

Members of Leaving

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `ended` | boolean | yes | |
| `jobs` | integer | yes | `-2147483648` to `2147483647` |
| `profile` | string | yes | |
| `running` | integer | yes | `-2147483648` to `2147483647` |
| `since` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |

### Shape `Level`

Type\: one of `"problem"`, `"warning"`

### Shape `List_BrokenRunner`

An answer may carry members not listed here; a client ignores them.

Members of List\_BrokenRunner

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `items` | array of [`BrokenRunner`](#shape-brokenrunner) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `List_Change`

An answer may carry members not listed here; a client ignores them.

Members of List\_Change

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `items` | array of [`Change`](#shape-change) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `List_ConnectionView`

An answer may carry members not listed here; a client ignores them.

Members of List\_ConnectionView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `items` | array of [`ConnectionView`](#shape-connectionview) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `List_GitHubAccountView`

An answer may carry members not listed here; a client ignores them.

Members of List\_GitHubAccountView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `items` | array of [`GitHubAccountView`](#shape-githubaccountview) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `List_HostTest`

An answer may carry members not listed here; a client ignores them.

Members of List\_HostTest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `items` | array of [`HostTest`](#shape-hosttest) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `List_HostView`

An answer may carry members not listed here; a client ignores them.

Members of List\_HostView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `items` | array of [`HostView`](#shape-hostview) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `List_ProfileView`

An answer may carry members not listed here; a client ignores them.

Members of List\_ProfileView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `items` | array of [`ProfileView`](#shape-profileview) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `ListsWord`

An answer may carry members not listed here; a client ignores them.

Members of ListsWord

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `at` | map of string to string or null | yes | |

### Shape `Log`

An answer may carry members not listed here; a client ignores them.

Members of Log

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `format` | [`LogFormat`](#shape-logformat) | yes | |
| `level` | [`LogLevel`](#shape-loglevel) | yes | |

### Shape `LogActorView`

An answer may carry members not listed here; a client ignores them.

Members of LogActorView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `key_id` | integer | no | `1` to `9007199254740991` |
| `key_suffix` | string | no | |
| `label` | string | no | |
| `out_of_band` | string | no | |
| `session_id` | string | no | |
| `user_agent` | string | no | |
| `user_id` | integer | no | `1` to `9007199254740991` |
| `username` | string | no | |

### Shape `LogClassView`

An answer may carry members not listed here; a client ignores them.

Members of LogClassView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `class` | string | yes | |
| `count` | integer | yes | `0` to `9007199254740991` |
| `evicted` | integer | yes | `0` to `9007199254740991` |

### Shape `LogEntryView`

An answer may carry members not listed here; a client ignores them.

Members of LogEntryView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `actor` | [`LogActorView`](#shape-logactorview) | yes | |
| `added` | array of string | no | |
| `at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `browser_id` | string | no | |
| `class` | string | yes | |
| `detail` | string | no | |
| `former_name` | string | no | |
| `ip` | string | no | |
| `key_id` | integer | no | `1` to `9007199254740991` |
| `kind` | string | yes | |
| `method` | string | no | |
| `new_browser` | boolean | no | |
| `occurred_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `passkey_id` | integer | no | `1` to `9007199254740991` |
| `previous_sso_mode` | string | no | at most `32` bytes |
| `removed` | array of string | no | |
| `seq` | integer | yes | `1` to `9007199254740991` |
| `session_ids` | array of string | no | |
| `sso_mode` | string | no | at most `32` bytes |
| `user_id` | integer | no | `1` to `9007199254740991` |
| `username` | string | no | |

### Shape `LogFormat`

Type\: one of `"json"`, `"text"`

### Shape `LogInput`

A member not listed here is refused.

Members of LogInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `format` | [`LogFormat`](#shape-logformat) | yes | |
| `level` | [`LogLevel`](#shape-loglevel) | yes | |

### Shape `LogLevel`

Type\: one of `"debug"`, `"info"`, `"warn"`, `"error"`

### Shape `LogOrder`

Type\: one of `"-seq"`, `"seq"`

### Shape `LoginRequest`

A member not listed here is refused.

Members of LoginRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `password` | string | yes | |
| `username` | string | yes | |

### Shape `MeResponse`

An answer may carry members not listed here; a client ignores them.

Members of MeResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `can_link_oidc` | boolean | yes | |
| `methods` | [`MethodsView`](#shape-methodsview) | yes | |
| `owner` | boolean | yes | |
| `session` | [`CurrentSessionView`](#shape-currentsessionview) | yes | |
| `single_user` | boolean | yes | |
| `sso_only` | boolean | yes | |
| `user` | [`AccountView`](#shape-accountview) | yes | |

### Shape `MethodsView`

An answer may carry members not listed here; a client ignores them.

Members of MethodsView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `locks` | array of string or null | yes | |
| `oidc_available` | boolean | yes | |
| `oidc_linked` | boolean | yes | |
| `passkey_count` | integer | yes | `0` to `9007199254740991` |
| `passkeys_available` | boolean | yes | |
| `password` | boolean | yes | |
| `recovery_code` | boolean | yes | |
| `second_factor_held` | boolean | yes | |
| `step_up` | array of string or null | yes | |
| `step_up_with_code` | boolean | yes | |
| `totp` | [`TOTPView`](#shape-totpview) | yes | |

### Shape `Mount`

An answer may carry members not listed here; a client ignores them.

Members of Mount

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `read_only` | boolean | yes | |
| `source` | string | yes | |
| `target` | string | yes | |

### Shape `MountInput`

A member not listed here is refused.

Members of MountInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `read_only` | boolean | yes | |
| `source` | string | yes | |
| `target` | string | yes | |

### Shape `Move`

A member not listed here is refused.

Members of Move

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `folder` | string | yes | at most `255` bytes |

### Shape `NameRequest`

A member not listed here is refused.

Members of NameRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `name` | string | yes | |

### Shape `Network`

An answer may carry members not listed here; a client ignores them.

Members of Network

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `dns` | array of string or null | yes | |
| `egress` | [`Egress`](#shape-egress) | yes | |
| `subnet` | string | yes | |

### Shape `NetworkInput`

A member not listed here is refused.

Members of NetworkInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `dns` | array of string or null | yes | |
| `egress` | [`EgressInput`](#shape-egressinput) | yes | |
| `subnet` | string | yes | |

### Shape `NewApp`

A member not listed here is refused.

Members of NewApp

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `name` | string | no | `1` to `34` bytes |
| `organization` | string | no | `1` to `39` bytes |
| `return_to` | string | yes | |
| `runner_groups` | boolean | no | |

### Shape `NewHost`

A member not listed here is refused.

Members of NewHost

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `name` | string | yes | `1` to `63` bytes |
| `value` | [`HostSettingsInput`](#shape-hostsettingsinput) | no | |

### Shape `NewKeyRequest`

A member not listed here is refused.

Members of NewKeyRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `expires_in_days` | integer | no | `0` to `9007199254740991` |
| `label` | string | yes | |
| `rights` | array of string or null | yes | |

### Shape `NewProfile`

A member not listed here is refused.

Members of NewProfile

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `name` | string | yes | `1` to `32` bytes |
| `value` | [`ProfileInput`](#shape-profileinput) | no | |

### Shape `NoSecrets`

A member not listed here is refused.

### Shape `NotReached`

An answer may carry members not listed here; a client ignores them.

Members of NotReached

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `problem` | string | no | |

### Shape `Outcome`

Type\: one of `"too_late"`, `"cut_short"`, `"unknown"`, `"newer"`, `"older"`, `"damaged"`, `"foreign"`, `"today_unreadable"`, `"no_room"`, `"folder_gone"`, `"withdrawn"`, `"failed"`

### Shape `Owner`

An answer may carry members not listed here; a client ignores them.

Members of Owner

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `forge_id` | integer | yes | `0` to `9007199254740991` |
| `kind` | [`OwnerKind`](#shape-ownerkind) | yes | |
| `login` | string | yes | |
| `web_url` | string | yes | |

### Shape `OwnerKind`

Type\: one of `"unknown"`, `"user"`, `"org"`

### Shape `PasskeyCapabilities`

An answer may carry members not listed here; a client ignores them.

Members of PasskeyCapabilities

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `pubKeyCredParams` | array of [`CredentialParameter`](#shape-credentialparameter) or null | yes | |

### Shape `PasskeyEndpointsResponse`

An answer may carry members not listed here; a client ignores them.

Members of PasskeyEndpointsResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `capabilities` | [`PasskeyCapabilities`](#shape-passkeycapabilities) | no | |
| `enroll` | string | no | |
| `manage` | string | no | |

### Shape `PasskeyRegisteredResponse`

An answer may carry members not listed here; a client ignores them.

Members of PasskeyRegisteredResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `passkey` | [`PasskeyView`](#shape-passkeyview) | yes | |
| `recovery_code` | string | no | |

### Shape `PasskeySignalAccepted`

An answer may carry members not listed here; a client ignores them.

Members of PasskeySignalAccepted

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `allAcceptedCredentialIds` | array of string or null | yes | |
| `rpId` | string | yes | |
| `userId` | string | yes | |

### Shape `PasskeySignalUser`

An answer may carry members not listed here; a client ignores them.

Members of PasskeySignalUser

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `displayName` | string | yes | |
| `name` | string | yes | |
| `rpId` | string | yes | |
| `userId` | string | yes | |

### Shape `PasskeySignals`

An answer may carry members not listed here; a client ignores them.

Members of PasskeySignals

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `allAcceptedCredentials` | [`PasskeySignalAccepted`](#shape-passkeysignalaccepted) | yes | |
| `currentUserDetails` | [`PasskeySignalUser`](#shape-passkeysignaluser) | yes | |

### Shape `PasskeySignedInResponse`

An answer may carry members not listed here; a client ignores them.

Members of PasskeySignedInResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `clone_warning` | boolean | no | |
| `session_id` | string | yes | |
| `user` | [`AccountView`](#shape-accountview) | yes | |

### Shape `PasskeyStepOutcome`

An answer may carry members not listed here; a client ignores them.

Members of PasskeyStepOutcome

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `pending` | [`Pending`](#shape-pending) | no | |
| `signed_in` | [`PasskeySignedInResponse`](#shape-passkeysignedinresponse) | no | |

### Shape `PasskeyView`

An answer may carry members not listed here; a client ignores them.

Members of PasskeyView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `attachment` | string | no | |
| `backed_up` | boolean | yes | |
| `backup_eligible` | boolean | yes | |
| `clone_warning` | boolean | no | |
| `created_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `id` | integer | yes | `1` to `9007199254740991` |
| `last_used_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `name` | string | yes | |
| `removable` | boolean | yes | |
| `rp_id` | string | yes | |
| `transports` | array of string | no | |

### Shape `PasswordChangeRequest`

A member not listed here is refused.

Members of PasswordChangeRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `current_password` | string | no | |
| `keep_keys` | boolean | no | |
| `password` | string | yes | |

### Shape `PasswordLengthView`

An answer may carry members not listed here; a client ignores them.

Members of PasswordLengthView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `max` | integer | yes | `0` to `9007199254740991` |
| `min` | integer | yes | `0` to `9007199254740991` |

### Shape `PasswordRemoveRequest`

A member not listed here is refused.

Members of PasswordRemoveRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `current_password` | string | yes | |

### Shape `PasswordRequest`

A member not listed here is refused.

Members of PasswordRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | no | |
| `password` | string | yes | |

### Shape `Past`

An answer may carry members not listed here; a client ignores them.

Members of Past

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `by` | [`Replacer`](#shape-replacer) | yes | |
| `files` | array of string or null | yes | |
| `refused` | [`Refused`](#shape-refused) | no | |
| `state` | string | yes | `1` to `255` bytes |
| `until` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |

### Shape `Pending`

An answer may carry members not listed here; a client ignores them.

Members of Pending

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `methods` | array of string or null | yes | |
| `next` | string | yes | |
| `recovered` | boolean | no | |
| `ticket` | string | yes | |

### Shape `PendingTOTPBeginResponse`

An answer may carry members not listed here; a client ignores them.

Members of PendingTOTPBeginResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `text` | string | yes | |
| `uri` | string | yes | |

### Shape `Pool`

An answer may carry members not listed here; a client ignores them.

Members of Pool

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `head_reserve_ms` | integer | yes | `0` to `31536000000` |
| `image_refresh_ms` | integer | yes | `0` to `31536000000` |
| `name` | string | yes | |
| `runner_variable` | string | yes | |

### Shape `PoolInput`

A member not listed here is refused.

Members of PoolInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `head_reserve_ms` | integer | yes | `0` to `31536000000` |
| `image_refresh_ms` | integer | yes | `0` to `31536000000` |
| `name` | string | yes | |
| `runner_variable` | string | yes | |

### Shape `ProbeRequest`

A member not listed here is refused.

Members of ProbeRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `needs` | array of string or null | no | `0` to `32` items |
| `owner` | string | yes | `1` to `255` bytes |

### Shape `Profile`

An answer may carry members not listed here; a client ignores them.

Members of Profile

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `access` | array of string or null | yes | |
| `container` | [`Container`](#shape-container) | yes | |
| `hosts` | array of string or null | yes | |
| `max_runners` | integer | yes | `0` to `2147483647` |

### Shape `ProfileFault`

An answer may carry members not listed here; a client ignores them.

Members of ProfileFault

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |
| `path` | string | yes | |

### Shape `ProfileImage`

An answer may carry members not listed here; a client ignores them.

Members of ProfileImage

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `checked_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `detail` | string | no | |
| `digest` | string | no | |
| `failed_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `failure` | string | no | |
| `host` | string | yes | |
| `image` | string | yes | |
| `ready` | boolean | yes | |
| `reason` | string | no | |
| `runner` | string | no | |

### Shape `ProfileInput`

A member not listed here is refused.

Members of ProfileInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `access` | array of string or null | yes | |
| `container` | [`ContainerInput`](#shape-containerinput) | yes | |
| `hosts` | array of string or null | yes | |
| `max_runners` | integer | yes | `0` to `2147483647` |

### Shape `ProfileOffers`

Type\: array of one of [`ProfileOffers.profiles.pull`](#shape-profileoffersprofilespull), [`ProfileOffers.profiles.delete`](#shape-profileoffersprofilesdelete) by `call`

### Shape `ProfileOffers.profiles.delete`

An answer may carry members not listed here; a client ignores them.

Members of ProfileOffers.profiles.delete

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked` | one of `"profile_unknown"`, `"profile_in_use"`, `"stale_version"`, `"settings_file_foreign"`, `"not_found"`, or a value a later version adds | no | |
| `call` | `"profiles.delete"` | yes | |
| `detail` | any JSON value | no | |
| `reason` | string | no | |

### Shape `ProfileOffers.profiles.pull`

An answer may carry members not listed here; a client ignores them.

Members of ProfileOffers.profiles.pull

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked` | one of `"profile_unknown"`, `"profile_not_up"`, `"stale_version"`, `"settings_file_foreign"`, `"not_found"`, or a value a later version adds | no | |
| `call` | `"profiles.pull"` | yes | |
| `detail` | any JSON value | no | |
| `reason` | string | no | |

### Shape `ProfileRequest`

A member not listed here is refused.

Members of ProfileRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `display_name` | string | yes | |

### Shape `ProfileState`

An answer may carry members not listed here; a client ignores them.

Members of ProfileState

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `images` | array of [`ProfileImage`](#shape-profileimage) or null | yes | |
| `leaving` | array of [`RepositoryName`](#shape-repositoryname) or null | yes | |
| `pull_asked_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `ready_on` | array of string or null | yes | |
| `serves` | array of [`RepositoryName`](#shape-repositoryname) or null | yes | |
| `stopped` | array of [`ProfileFault`](#shape-profilefault) | no | |

### Shape `ProfileView`

An answer may carry members not listed here; a client ignores them.

Members of ProfileView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `invalid` | array of string | no | |
| `name` | string | yes | `1` to `32` bytes |
| `offers` | [`ProfileOffers`](#shape-profileoffers) | no | |
| `running` | boolean | yes | |
| `state` | [`ProfileState`](#shape-profilestate) | yes | |
| `tag` | string | yes | |
| `value` | [`Profile`](#shape-profile) | yes | |

### Shape `Protocol`

Type\: one of `"tcp"`, `"udp"`, `"both"`

### Shape `RangeUnit`

Type\: one of `"value"`, `"characters"`, `"bytes"`, `"items"`

### Shape `Reach`

An answer may carry members not listed here; a client ignores them.

Members of Reach

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `certificate_path` | string | yes | at most `4095` bytes |
| `key_path` | string | yes | at most `4095` bytes |
| `monitoring_names` | array of string or null | yes | `0` to `64` items |
| `trusted_proxies` | array of string or null | yes | `0` to `64` items |

### Shape `ReachInput`

A member not listed here is refused.

Members of ReachInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `certificate_path` | string | yes | at most `4095` bytes |
| `key_path` | string | yes | at most `4095` bytes |
| `monitoring_names` | array of string or null | yes | `0` to `64` items |
| `trusted_proxies` | array of string or null | yes | `0` to `64` items |

### Shape `ReachedAccount`

An answer may carry members not listed here; a client ignores them.

Members of ReachedAccount

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `connection` | string | no | `1` to `256` bytes |
| `id` | integer | yes | `1` to `9007199254740991` |
| `missing` | array of string | no | |
| `name` | string | yes | |
| `organization` | boolean | yes | |
| `problem` | string | no | |

### Shape `Read`

An answer may carry members not listed here; a client ignores them.

Members of Read

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `as_of` | string or null | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `reason` | string | no | |
| `state` | [`ReadState`](#shape-readstate) | yes | |

### Shape `ReadState`

Type\: one of `"complete"`, `"partial"`, `"blind"`, `"unread"`, `"unsupported"`, `"excluded"`

### Shape `Reading`

An answer may carry members not listed here; a client ignores them.

Members of Reading

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `asked_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `ended_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |

### Shape `RecoveryCodeIssuedResponse`

An answer may carry members not listed here; a client ignores them.

Members of RecoveryCodeIssuedResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `recovery_code` | string | no | |

### Shape `RecoveryCodeResponse`

An answer may carry members not listed here; a client ignores them.

Members of RecoveryCodeResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `recovery_code` | string | yes | |

### Shape `Refused`

Type\: one of `"backup_newer"`, `"backup_older"`, `"backup_damaged"`, `"backup_other_app"`

### Shape `RegistrationResponseJSON`

A member not listed here is refused.

Members of RegistrationResponseJSON

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `authenticatorAttachment` | string | no | |
| `clientExtensionResults` | any JSON value | yes | |
| `id` | string | yes | |
| `rawId` | string | yes | |
| `response` | [`AuthenticatorAttestationResponseJSON`](#shape-authenticatorattestationresponsejson) | yes | |
| `type` | string | yes | |

### Shape `RemoveResult`

An answer may carry members not listed here; a client ignores them.

Members of RemoveResult

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `revoked` | boolean | yes | |

### Shape `Replaced`

An answer may carry members not listed here; a client ignores them.

Members of Replaced

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `states` | array of [`Past`](#shape-past) or null | yes | |
| `unread` | boolean | yes | |

### Shape `Replacer`

Type\: one of `"update"`, `"restore"`, `"back"`, `"reset"`

### Shape `RepositoryItem`

A member not listed here is refused.

Members of RepositoryItem

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `id` | integer | yes | `1` to `9007199254740991` |
| `tag` | string | yes | |
| `value` | [`RepositorySettingsInput`](#shape-repositorysettingsinput) | yes | |

### Shape `RepositoryName`

An answer may carry members not listed here; a client ignores them.

Members of RepositoryName

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `id` | integer | yes | `1` to `9007199254740991` |
| `name` | string | no | |

### Shape `RepositoryOffers`

Type\: array of one of [`RepositoryOffers.repositories.stop_now`](#shape-repositoryoffersrepositoriesstop_now) by `call`

### Shape `RepositoryOffers.repositories.stop_now`

An answer may carry members not listed here; a client ignores them.

Members of RepositoryOffers.repositories.stop\_now

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked` | one of `"repository_unknown"`, `"pool_behind"`, `"stale_version"`, `"settings_file_foreign"`, `"not_found"`, or a value a later version adds | no | |
| `call` | `"repositories.stop_now"` | yes | |
| `detail` | any JSON value | no | |
| `reason` | string | no | |

### Shape `RepositorySettings`

An answer may carry members not listed here; a client ignores them.

Members of RepositorySettings

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `default_profile` | string | yes | |
| `served` | boolean | yes | |
| `write_variable` | boolean | yes | |

### Shape `RepositorySettingsInput`

A member not listed here is refused.

Members of RepositorySettingsInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `default_profile` | string | yes | |
| `served` | boolean | yes | |
| `write_variable` | boolean | yes | |

### Shape `RepositoryState`

An answer may carry members not listed here; a client ignores them.

Members of RepositoryState

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `leaving` | array of [`Leaving`](#shape-leaving) or null | yes | |
| `profiles` | array of string or null | yes | |
| `read_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `variable` | [`Variable`](#shape-variable) | no | |

### Shape `RepositoryView`

An answer may carry members not listed here; a client ignores them.

Members of RepositoryView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `account` | string | no | |
| `account_id` | integer | no | `1` to `9007199254740991` |
| `archived` | boolean | yes | |
| `by_account` | boolean | yes | |
| `id` | integer | yes | `1` to `9007199254740991` |
| `invalid` | array of string | no | |
| `name` | string | no | |
| `offers` | [`RepositoryOffers`](#shape-repositoryoffers) | no | |
| `private` | boolean | yes | |
| `reached` | boolean | yes | |
| `running` | boolean | yes | |
| `state` | [`RepositoryState`](#shape-repositorystate) | yes | |
| `tag` | string | yes | |
| `value` | [`RepositorySettings`](#shape-repositorysettings) | yes | |

### Shape `Resources`

An answer may carry members not listed here; a client ignores them.

Members of Resources

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `disk_bytes` | integer | yes | `0` to `9007199254740991` |
| `memory_bytes` | integer | yes | `0` to `9007199254740991` |
| `milli_cpus` | integer | yes | `0` to `9007199254740991` |

### Shape `Restore`

A member not listed here is refused.

Members of Restore

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `agreed` | array of string or null | no | |
| `files` | array of string | no | `1` to `100` items |
| `run` | string | yes | `1` to `255` bytes |
| `wish` | string | no | `16` to `64` bytes |

### Shape `Right`

An answer may carry members not listed here; a client ignores them.

Members of Right

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `allows` | string | yes | |
| `label` | string | yes | |
| `name` | string | yes | |
| `warning` | boolean | no | |

### Shape `RightView`

An answer may carry members not listed here; a client ignores them.

Members of RightView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `counts` | boolean | yes | |
| `name` | string | yes | |

### Shape `Room`

An answer may carry members not listed here; a client ignores them.

Members of Room

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `disk_bytes` | integer | yes | `0` to `9007199254740991` |
| `max_runners` | integer | yes | `0` to `2147483647` |
| `memory_bytes` | integer | yes | `0` to `9007199254740991` |
| `milli_cpus` | integer | yes | `0` to `9007199254740991` |

### Shape `RoomInput`

A member not listed here is refused.

Members of RoomInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `disk_bytes` | integer | yes | `0` to `9007199254740991` |
| `max_runners` | integer | yes | `0` to `2147483647` |
| `memory_bytes` | integer | yes | `0` to `9007199254740991` |
| `milli_cpus` | integer | yes | `0` to `9007199254740991` |

### Shape `Rows_HostEvent`

An answer may carry members not listed here; a client ignores them.

Members of Rows\_HostEvent

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `counts` | map of string to map of string to integer or null | no | |
| `counts_more` | array of string | no | |
| `items` | array of [`HostEvent`](#shape-hostevent) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `Rows_JobStats`

An answer may carry members not listed here; a client ignores them.

Members of Rows\_JobStats

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `counts` | map of string to map of string to integer or null | no | |
| `counts_more` | array of string | no | |
| `items` | array of [`JobStats`](#shape-jobstats) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `Rows_JobView`

An answer may carry members not listed here; a client ignores them.

Members of Rows\_JobView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `counts` | map of string to map of string to integer or null | no | |
| `counts_more` | array of string | no | |
| `items` | array of [`JobView`](#shape-jobview) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `Rows_JournalLine`

An answer may carry members not listed here; a client ignores them.

Members of Rows\_JournalLine

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `counts` | map of string to map of string to integer or null | no | |
| `counts_more` | array of string | no | |
| `items` | array of [`JournalLine`](#shape-journalline) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `Rows_RepositoryView`

An answer may carry members not listed here; a client ignores them.

Members of Rows\_RepositoryView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `counts` | map of string to map of string to integer or null | no | |
| `counts_more` | array of string | no | |
| `items` | array of [`RepositoryView`](#shape-repositoryview) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `Rows_RunView`

An answer may carry members not listed here; a client ignores them.

Members of Rows\_RunView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `counts` | map of string to map of string to integer or null | no | |
| `counts_more` | array of string | no | |
| `items` | array of [`RunView`](#shape-runview) or null | yes | |
| `next_cursor` | string | no | |
| `offset` | integer | yes | `0` to `999999999999999` |
| `prev_cursor` | string | no | |
| `total` | integer | yes | `0` to `999999999999999` |

### Shape `Run`

An answer may carry members not listed here; a client ignores them.

Members of Run

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `asks` | array of string or null | yes | |
| `by` | string | yes | |
| `counts` | map of string to integer or null | yes | |
| `files` | array of [`File`](#shape-file) or null | yes | |
| `made` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `missing` | array of string or null | yes | |
| `refused` | [`Refused`](#shape-refused) | no | |
| `run` | string | yes | `1` to `255` bytes |
| `unchanged_since` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `version` | string | yes | |
| `why` | [`Why`](#shape-why) | yes | |
| `without` | array of string or null | yes | |

### Shape `RunLeft`

An answer may carry members not listed here; a client ignores them.

Members of RunLeft

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked` | integer | yes | `-2147483648` to `2147483647` |
| `diagnostics_bytes` | integer | yes | `0` to `9007199254740991` |
| `log_bytes` | integer | yes | `0` to `9007199254740991` |

### Shape `RunResult`

Type\: one of `"succeeded"`, `"failed"`, `"cancelled"`, `"other"`, `"unknown"`

### Shape `RunUsage`

An answer may carry members not listed here; a client ignores them.

Members of RunUsage

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `memory_bytes` | integer | yes | `0` to `9007199254740991` |
| `processor_ms` | integer | yes | `0` to `9007199254740991` |

### Shape `RunView`

An answer may carry members not listed here; a client ignores them.

Members of RunView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `ended_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `event` | string | no | |
| `exit` | string | no | |
| `exit_code` | integer | no | `-2147483648` to `2147483647` |
| `host` | string | no | |
| `id` | integer | yes | `1` to `9007199254740991` |
| `image` | string | no | |
| `job` | string | yes | |
| `left` | [`RunLeft`](#shape-runleft) | no | |
| `profile` | string | yes | |
| `queued_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `ran_ms` | integer | yes | `0` to `31536000000` |
| `repository` | string | yes | |
| `result` | [`RunResult`](#shape-runresult) | yes | |
| `result_text` | string | no | |
| `runner` | string | no | |
| `started_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `used` | [`RunUsage`](#shape-runusage) | no | |
| `wait_reason` | string | no | |
| `waited_ms` | integer | yes | `0` to `31536000000` |
| `workflow` | string | no | |
| `workflow_run` | integer | no | `1` to `9007199254740991` |

### Shape `RunnerGroups`

Type\: one of `"used"`, `"key_lacks_right"`, `"not_in_plan"`, `"plan_unknown"`

### Shape `Runs`

An answer may carry members not listed here; a client ignores them.

Members of Runs

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `others_can_change` | boolean | yes | |
| `others_can_read` | boolean | yes | |
| `runs` | array of [`Run`](#shape-run) or null | yes | |
| `same_disk` | boolean | yes | |

### Shape `RunsCleared`

An answer may carry members not listed here; a client ignores them.

Members of RunsCleared

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `runs` | integer | yes | `0` to `9007199254740991` |

### Shape `SaveGitHubAccount`

A member not listed here is refused.

Members of SaveGitHubAccount

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `value` | [`GitHubAccountSettingsInput`](#shape-githubaccountsettingsinput) | yes | |

### Shape `SaveHost`

A member not listed here is refused.

Members of SaveHost

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `value` | [`HostSettingsInput`](#shape-hostsettingsinput) | yes | |

### Shape `SaveProfile`

A member not listed here is refused.

Members of SaveProfile

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `value` | [`ProfileInput`](#shape-profileinput) | yes | |

### Shape `SaveRepositories`

A member not listed here is refused.

Members of SaveRepositories

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `items` | array of [`RepositoryItem`](#shape-repositoryitem) | yes | `1` to `500` items |

### Shape `SaveRepository`

A member not listed here is refused.

Members of SaveRepository

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `value` | [`RepositorySettingsInput`](#shape-repositorysettingsinput) | yes | |

### Shape `SaveRequest_Connection`

A member not listed here is refused.

Members of SaveRequest\_Connection

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `app` | [`AppRequest`](#shape-apprequest) | no | |
| `connection` | [`Connection`](#shape-connection) | yes | |
| `device` | string | no | `1` to `64` bytes |
| `key` | string | yes | `1` to `256` bytes |
| `probe` | [`ProbeRequest`](#shape-proberequest) | no | |
| `test_ticket` | string | yes | `1` to `2048` bytes |
| `token` | string | no | `1` to `8192` bytes; a secret, sent and never answered; format `"password"` |

### Shape `SaveResult`

An answer may carry members not listed here; a client ignores them.

Members of SaveResult

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `version` | string | yes | `1` to `19` bytes |

### Shape `Save_Address_NoSecrets`

A member not listed here is refused.

Members of Save\_Address\_NoSecrets

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `clear` | array of string or null | no | |
| `secrets` | [`NoSecrets`](#shape-nosecrets) | no | |
| `value` | [`AddressInput`](#shape-addressinput) | yes | |

### Shape `Save_Factors_NoSecrets`

A member not listed here is refused.

Members of Save\_Factors\_NoSecrets

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `clear` | array of string or null | no | |
| `secrets` | [`NoSecrets`](#shape-nosecrets) | no | |
| `value` | [`FactorsInput`](#shape-factorsinput) | yes | |

### Shape `Save_GeneralSettings_NoSecrets`

A member not listed here is refused.

Members of Save\_GeneralSettings\_NoSecrets

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `clear` | array of string or null | no | |
| `secrets` | [`NoSecrets`](#shape-nosecrets) | no | |
| `value` | [`GeneralSettingsInput`](#shape-generalsettingsinput) | yes | |

### Shape `Save_History_NoSecrets`

A member not listed here is refused.

Members of Save\_History\_NoSecrets

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `clear` | array of string or null | no | |
| `secrets` | [`NoSecrets`](#shape-nosecrets) | no | |
| `value` | [`HistoryInput`](#shape-historyinput) | yes | |

### Shape `Save_Installation_NoSecrets`

A member not listed here is refused.

Members of Save\_Installation\_NoSecrets

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `clear` | array of string or null | no | |
| `secrets` | [`NoSecrets`](#shape-nosecrets) | no | |
| `value` | [`InstallationInput`](#shape-installationinput) | yes | |

### Shape `Save_Log_NoSecrets`

A member not listed here is refused.

Members of Save\_Log\_NoSecrets

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `clear` | array of string or null | no | |
| `secrets` | [`NoSecrets`](#shape-nosecrets) | no | |
| `value` | [`LogInput`](#shape-loginput) | yes | |

### Shape `Save_Pool_NoSecrets`

A member not listed here is refused.

Members of Save\_Pool\_NoSecrets

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `clear` | array of string or null | no | |
| `secrets` | [`NoSecrets`](#shape-nosecrets) | no | |
| `value` | [`PoolInput`](#shape-poolinput) | yes | |

### Shape `Save_Reach_NoSecrets`

A member not listed here is refused.

Members of Save\_Reach\_NoSecrets

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `clear` | array of string or null | no | |
| `secrets` | [`NoSecrets`](#shape-nosecrets) | no | |
| `value` | [`ReachInput`](#shape-reachinput) | yes | |

### Shape `Save_Settings_NoSecrets`

A member not listed here is refused.

Members of Save\_Settings\_NoSecrets

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `clear` | array of string or null | no | |
| `secrets` | [`NoSecrets`](#shape-nosecrets) | no | |
| `value` | [`SettingsInput`](#shape-settingsinput) | yes | |

### Shape `Save_Stay_NoSecrets`

A member not listed here is refused.

Members of Save\_Stay\_NoSecrets

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `clear` | array of string or null | no | |
| `secrets` | [`NoSecrets`](#shape-nosecrets) | no | |
| `value` | [`StayInput`](#shape-stayinput) | yes | |

### Shape `Saved`

An answer may carry members not listed here; a client ignores them.

Members of Saved

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `by` | string | yes | |

### Shape `SavedRepositories`

An answer may carry members not listed here; a client ignores them.

Members of SavedRepositories

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `items` | array of [`RepositoryView`](#shape-repositoryview) or null | yes | |

### Shape `SecondFactorProof`

A member not listed here is refused.

Members of SecondFactorProof

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `assertion` | any JSON value | no | |
| `ceremony` | string | no | |
| `code` | string | no | |

### Shape `SecretState`

Type\: one of `"not_set"`, `"usable"`, `"again"`

### Shape `SectionEffect`

An answer may carry members not listed here; a client ignores them.

Members of SectionEffect

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `effect` | [`Effect`](#shape-effect) | yes | |
| `fields` | array of string or null | yes | |

### Shape `SectionLoss`

An answer may carry members not listed here; a client ignores them.

Members of SectionLoss

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `count` | integer | yes | `-2147483648` to `2147483647` |
| `field` | string | yes | |
| `oldest_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |

### Shape `SectionState`

An answer may carry members not listed here; a client ignores them.

Members of SectionState

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `deletes` | array of [`SectionLoss`](#shape-sectionloss) | no | |
| `effects` | array of [`SectionEffect`](#shape-sectioneffect) or null | yes | |
| `invalid` | boolean | yes | |
| `name` | string | yes | |
| `offered` | boolean | yes | |
| `saved` | [`Saved`](#shape-saved) | no | |
| `secret_missing` | boolean | yes | |
| `title` | string | yes | |

### Shape `Sections`

An answer may carry members not listed here; a client ignores them.

Members of Sections

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `confirmed` | boolean | no | |
| `missing` | array of array of string or null or null | yes | |
| `sections` | array of [`SectionState`](#shape-sectionstate) or null | yes | |
| `tag` | string | no | |
| `waits` | array of [`Effect`](#shape-effect) | no | |

### Shape `SecurityLogView`

An answer may carry members not listed here; a client ignores them.

Members of SecurityLogView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `classes` | array of [`LogClassView`](#shape-logclassview) or null | yes | |
| `entries` | array of [`LogEntryView`](#shape-logentryview) or null | yes | |

### Shape `SeriesFrame`

An answer may carry members not listed here; a client ignores them.

Members of SeriesFrame

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `domain` | array of number | no | |
| `name` | string | yes | |
| `notes` | array of [`FrameNote`](#shape-framenote) | no | |
| `open` | boolean | no | |
| `read` | [`Read`](#shape-read) | no | |
| `refs` | array of [`FrameRef`](#shape-frameref) | no | |
| `resets` | array of integer | no | |
| `series` | array of [`FrameSeries`](#shape-frameseries) or null | yes | |
| `type` | `"series"` | yes | |
| `unit` | string | yes | |
| `x` | array of number or null | yes | |

### Shape `SessionRenewedResponse`

An answer may carry members not listed here; a client ignores them.

Members of SessionRenewedResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `next_ms` | integer | yes | `0` to `9007199254740991` |
| `renewed` | boolean | yes | |

### Shape `SessionView`

An answer may carry members not listed here; a client ignores them.

Members of SessionView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `absolute_deadline` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `auth_time` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `browser_id` | string | no | |
| `created_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `current` | boolean | yes | |
| `id` | string | yes | |
| `idle_deadline` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `label` | string | no | |
| `last_activity` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `last_ip` | string | no | |
| `method` | string | yes | |
| `step_up_time` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `trusted_device` | boolean | yes | |
| `user_agent` | string | no | |

### Shape `SetPasswordRequest`

A member not listed here is refused.

Members of SetPasswordRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `password` | string | yes | |
| `ticket` | string | yes | |

### Shape `Settings`

An answer may carry members not listed here; a client ignores them.

Members of Settings

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `by_hand` | integer | yes | `0` to `1000` |
| `by_key` | integer | yes | `0` to `1000` |
| `hour` | integer | yes | `0` to `23` |
| `nightly` | integer | yes | `0` to `1000` |

### Shape `SettingsInput`

A member not listed here is refused.

Members of SettingsInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `by_hand` | integer | yes | `0` to `1000` |
| `by_key` | integer | yes | `0` to `1000` |
| `hour` | integer | yes | `0` to `23` |
| `nightly` | integer | yes | `0` to `1000` |

### Shape `SettingsOf`

A member not listed here is refused.

Members of SettingsOf

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `agreed` | array of string or null | no | |
| `run` | string | yes | `1` to `255` bytes |

### Shape `SetupPasswordRequest`

A member not listed here is refused.

Members of SetupPasswordRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `password` | string | yes | |
| `setup_choice` | any JSON value | no | |
| `token` | string | no | |
| `username` | string | yes | |

### Shape `SignInOutcome`

An answer may carry members not listed here; a client ignores them.

Members of SignInOutcome

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `credential_set` | [`CredentialSetResponse`](#shape-credentialsetresponse) | no | |
| `pending` | [`Pending`](#shape-pending) | no | |
| `signed_in` | [`SignedInResponse`](#shape-signedinresponse) | no | |

### Shape `SignedInResponse`

An answer may carry members not listed here; a client ignores them.

Members of SignedInResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `session_id` | string | yes | |
| `user` | [`AccountView`](#shape-accountview) | yes | |

### Shape `SplitBy`

Type\: one of `"result"`, `"repository"`, `"profile"`, `"host"`

### Shape `State`

An answer may carry members not listed here; a client ignores them.

Members of State

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `change` | [`BackupChange`](#shape-backupchange) | no | |
| `conditions` | array of [`BackupCondition`](#shape-backupcondition) or null | yes | |
| `counts` | map of string to integer or null | yes | |
| `last_failed` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `last_good` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `restart_note` | string | no | |
| `running` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `time_zone` | string | no | |

### Shape `StateResponse`

An answer may carry members not listed here; a client ignores them.

Members of StateResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `https_origin` | string | no | |
| `https_required` | array of string or null | yes | |
| `oidc_provider` | string | no | |
| `owner_passwords_only` | boolean | yes | |
| `passkey_login` | boolean | yes | |
| `passkeys` | boolean | yes | |
| `password_length` | [`PasswordLengthView`](#shape-passwordlengthview) | yes | |
| `registration` | string | yes | |
| `restored` | boolean | yes | |
| `secure` | boolean | yes | |
| `setup_required` | boolean | yes | |
| `setup_token_required` | boolean | yes | |
| `sso` | string | yes | at most `32` bytes |
| `totp` | boolean | yes | |

### Shape `StatusView`

An answer may carry members not listed here; a client ignores them.

Members of StatusView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `conditions` | array of [`Condition`](#shape-condition) or null | yes | |
| `jobs` | [`JobCounts`](#shape-jobcounts) | no | |
| `running` | boolean | yes | |
| `started_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `time_zone` | string | no | |
| `version` | string | yes | |

### Shape `Stay`

An answer may carry members not listed here; a client ignores them.

Members of Stay

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `other_minutes` | integer | yes | `1` to `52560000` |
| `trusted_days` | integer | yes | `1` to `36500` |

### Shape `StayInput`

A member not listed here is refused.

Members of StayInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `other_minutes` | integer | yes | `1` to `52560000` |
| `trusted_days` | integer | yes | `1` to `36500` |

### Shape `StepUpCodeRequest`

A member not listed here is refused.

Members of StepUpCodeRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |

### Shape `Support`

Type\: one of `"unknown"`, `"yes"`, `"no"`

### Shape `SupportEntry`

An answer may carry members not listed here; a client ignores them.

Members of SupportEntry

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `evidence` | [`Evidence`](#shape-evidence) | yes | |
| `key` | string | yes | |
| `support` | [`Support`](#shape-support) | yes | |

### Shape `TOTPBeginResponse`

An answer may carry members not listed here; a client ignores them.

Members of TOTPBeginResponse

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `text` | string | yes | |
| `ticket` | string | yes | |
| `uri` | string | yes | |

### Shape `TOTPFinishRequest`

A member not listed here is refused.

Members of TOTPFinishRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |
| `current_code` | string | no | |
| `ticket` | string | yes | |

### Shape `TOTPView`

An answer may carry members not listed here; a client ignores them.

Members of TOTPView

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `enrolled` | boolean | yes | |
| `removable` | boolean | yes | |
| `since` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `usable` | boolean | yes | |

### Shape `TakeAccount`

A member not listed here is refused.

Members of TakeAccount

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `account` | integer | yes | `1` to `9007199254740991` |

### Shape `TakeOver`

A member not listed here is refused.

Members of TakeOver

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `kind` | [`TakenKind`](#shape-takenkind) | yes | |
| `number` | integer | yes | `1` to `9007199254740991` |
| `place` | string | yes | `12` to `64` bytes |
| `profile` | string | yes | `1` to `32` bytes |

### Shape `TakenKind`

Type\: one of `"scale_set"`, `"runner_group"`

### Shape `TakenOver`

An answer may carry members not listed here; a client ignores them.

Members of TakenOver

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `count` | integer | yes | `0` to `9007199254740991` |

### Shape `TestResult`

An answer may carry members not listed here; a client ignores them.

Members of TestResult

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `account` | string | yes | |
| `checks` | array of [`CheckAnswer`](#shape-checkanswer) or null | yes | |
| `credential` | [`TokenKind`](#shape-tokenkind) | yes | |
| `grant` | array of [`SupportEntry`](#shape-supportentry) or null | yes | |
| `owners` | array of [`Owner`](#shape-owner) or null | yes | |
| `owners_partial` | boolean | yes | |
| `permissions` | array of [`SupportEntry`](#shape-supportentry) or null | yes | |
| `reach` | [`SupportEntry`](#shape-supportentry) | no | |
| `test_ticket` | string | yes | |
| `token` | [`TokenResult`](#shape-tokenresult) | no | |

### Shape `TicketRequest`

A member not listed here is refused.

Members of TicketRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `ticket` | string | yes | |

### Shape `Times`

An answer may carry members not listed here; a client ignores them.

Members of Times

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `p50_ms` | integer | yes | `0` to `31536000000` |
| `p95_ms` | integer | yes | `0` to `31536000000` |

### Shape `Tmpfs`

An answer may carry members not listed here; a client ignores them.

Members of Tmpfs

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `path` | string | yes | |
| `size_bytes` | integer | yes | `0` to `9007199254740991` |

### Shape `TmpfsInput`

A member not listed here is refused.

Members of TmpfsInput

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `path` | string | yes | |
| `size_bytes` | integer | yes | `0` to `9007199254740991` |

### Shape `TokenKind`

Type\: one of `"unknown"`, `"classic"`, `"fine_grained"`, `"oauth"`, `"app_user"`, `"app_installation"`, `"app"`, or a value a later version adds

### Shape `TokenResult`

An answer may carry members not listed here; a client ignores them.

Members of TokenResult

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `created_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `expires_at` | string or null | yes | |
| `last_used_at` | string or null | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `last_used_ips` | array of string or null | yes | |

### Shape `Trouble`

Type\: one of `"running"`, `"not_kept"`, `"folder_gone"`, `"no_room"`, `"damaged"`, `"refused"`, `"unknown"`, `"store_lost"`, `"failed"`

### Shape `Upstream`

An answer may carry members not listed here; a client ignores them.

Members of Upstream

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `service` | string | yes | |
| `status` | integer | no | `100` to `599` |

### Shape `Variable`

An answer may carry members not listed here; a client ignores them.

Members of Variable

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `name` | string | yes | |
| `state` | [`VariableState`](#shape-variablestate) | yes | |
| `value` | string | no | |

### Shape `VariableState`

Type\: one of `"pending"`, `"set"`, `"hand_set"`, `"names_no_profile"`, `"forbidden"`, `"failed"`

### Shape `VersionAnswer`

An answer may carry members not listed here; a client ignores them.

Members of VersionAnswer

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `api` | string | yes | |
| `app` | string | no | |

### Shape `View_Address`

An answer may carry members not listed here; a client ignores them.

Members of View\_Address

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `invalid` | array of [`Fault`](#shape-fault) | no | |
| `offered` | [`Address`](#shape-address) | no | |
| `saved` | [`Saved`](#shape-saved) | no | |
| `secrets` | map of string to [`SecretState`](#shape-secretstate) or null | yes | |
| `tag` | string | yes | |
| `value` | [`Address`](#shape-address) | yes | |

### Shape `View_Factors`

An answer may carry members not listed here; a client ignores them.

Members of View\_Factors

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `invalid` | array of [`Fault`](#shape-fault) | no | |
| `offered` | [`Factors`](#shape-factors) | no | |
| `saved` | [`Saved`](#shape-saved) | no | |
| `secrets` | map of string to [`SecretState`](#shape-secretstate) or null | yes | |
| `tag` | string | yes | |
| `value` | [`Factors`](#shape-factors) | yes | |

### Shape `View_GeneralSettings`

An answer may carry members not listed here; a client ignores them.

Members of View\_GeneralSettings

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `invalid` | array of [`Fault`](#shape-fault) | no | |
| `offered` | [`GeneralSettings`](#shape-generalsettings) | no | |
| `saved` | [`Saved`](#shape-saved) | no | |
| `secrets` | map of string to [`SecretState`](#shape-secretstate) or null | yes | |
| `tag` | string | yes | |
| `value` | [`GeneralSettings`](#shape-generalsettings) | yes | |

### Shape `View_History`

An answer may carry members not listed here; a client ignores them.

Members of View\_History

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `invalid` | array of [`Fault`](#shape-fault) | no | |
| `offered` | [`History`](#shape-history) | no | |
| `saved` | [`Saved`](#shape-saved) | no | |
| `secrets` | map of string to [`SecretState`](#shape-secretstate) or null | yes | |
| `tag` | string | yes | |
| `value` | [`History`](#shape-history) | yes | |

### Shape `View_Installation`

An answer may carry members not listed here; a client ignores them.

Members of View\_Installation

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `invalid` | array of [`Fault`](#shape-fault) | no | |
| `offered` | [`Installation`](#shape-installation) | no | |
| `saved` | [`Saved`](#shape-saved) | no | |
| `secrets` | map of string to [`SecretState`](#shape-secretstate) or null | yes | |
| `tag` | string | yes | |
| `value` | [`Installation`](#shape-installation) | yes | |

### Shape `View_Log`

An answer may carry members not listed here; a client ignores them.

Members of View\_Log

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `invalid` | array of [`Fault`](#shape-fault) | no | |
| `offered` | [`Log`](#shape-log) | no | |
| `saved` | [`Saved`](#shape-saved) | no | |
| `secrets` | map of string to [`SecretState`](#shape-secretstate) or null | yes | |
| `tag` | string | yes | |
| `value` | [`Log`](#shape-log) | yes | |

### Shape `View_Pool`

An answer may carry members not listed here; a client ignores them.

Members of View\_Pool

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `invalid` | array of [`Fault`](#shape-fault) | no | |
| `offered` | [`Pool`](#shape-pool) | no | |
| `saved` | [`Saved`](#shape-saved) | no | |
| `secrets` | map of string to [`SecretState`](#shape-secretstate) or null | yes | |
| `tag` | string | yes | |
| `value` | [`Pool`](#shape-pool) | yes | |

### Shape `View_Reach`

An answer may carry members not listed here; a client ignores them.

Members of View\_Reach

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `invalid` | array of [`Fault`](#shape-fault) | no | |
| `offered` | [`Reach`](#shape-reach) | no | |
| `saved` | [`Saved`](#shape-saved) | no | |
| `secrets` | map of string to [`SecretState`](#shape-secretstate) or null | yes | |
| `tag` | string | yes | |
| `value` | [`Reach`](#shape-reach) | yes | |

### Shape `View_Settings`

An answer may carry members not listed here; a client ignores them.

Members of View\_Settings

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `invalid` | array of [`Fault`](#shape-fault) | no | |
| `offered` | [`Settings`](#shape-settings) | no | |
| `saved` | [`Saved`](#shape-saved) | no | |
| `secrets` | map of string to [`SecretState`](#shape-secretstate) or null | yes | |
| `tag` | string | yes | |
| `value` | [`Settings`](#shape-settings) | yes | |

### Shape `View_Stay`

An answer may carry members not listed here; a client ignores them.

Members of View\_Stay

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `invalid` | array of [`Fault`](#shape-fault) | no | |
| `offered` | [`Stay`](#shape-stay) | no | |
| `saved` | [`Saved`](#shape-saved) | no | |
| `secrets` | map of string to [`SecretState`](#shape-secretstate) or null | yes | |
| `tag` | string | yes | |
| `value` | [`Stay`](#shape-stay) | yes | |

### Shape `WaitReason`

Type\: one of `"starting"`, `"awaiting_assignment"`, `"unassignable"`, `"scope_not_served"`, `"profile_limit"`, `"held_for_older"`, `"waiting_for_slot"`, `"image_pulling"`, `"proving"`, `"host_not_ready"`, `"no_host_serving"`, `"too_large"`, `"other_architecture"`, `"profile_refuses"`, `"no_profile"`

### Shape `Why`

Type\: one of `"nightly"`, `"by_hand"`, `"by_key"`, `"unknown"`

### Shape `Withdraw`

A member not listed here is refused.

Members of Withdraw

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `asked` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |

Generated by wiregen from the OpenAPI document of version `1.0`.
