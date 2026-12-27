#!/usr/bin/env bash
# docs/manifest-form.html as a browser gets it from disk: its one GitHub form
# and field, nothing loaded from elsewhere, and its script run under node
# against a stub document, so the posted addresses are read from what ships.
# SC2015: lib.sh's ok and no return 0, so `cond && ok || no` cannot mis-fire.
# shellcheck disable=SC2015
set -u

# shellcheck source-path=SCRIPTDIR
. "$(dirname -- "$0")/lib.sh"
PAGE="${MANIFEST_FORM:-$REPO_ROOT/docs/manifest-form.html}"
new_workdir >/dev/null

if [ ! -f "$PAGE" ]; then
  no "the page exists" "$PAGE is missing"
  report
  exit 1
fi

n=$(grep -c '<form' "$PAGE")
[ "$n" -eq 2 ] && ok "the page holds the paste form and the GitHub form" \
  || no "the page holds the paste form and the GitHub form" "found $n forms"

grep -qE '^<form id="github" method="post">$' "$PAGE" \
  && ok "the GitHub form posts, with its address set only by the script" \
  || no "the GitHub form posts, with its address set only by the script" "no <form id=\"github\" method=\"post\"> line"

fields=$(grep -oE '<(input|textarea|select|button)[^>]* name="[^"]*"' "$PAGE" | grep -oE 'name="[^"]*"')
[ "$fields" = 'name="manifest"' ] && ok "manifest is the only field the page sends" \
  || no "manifest is the only field the page sends" "named fields: ${fields:-none}"

grep -qE '<input type="hidden" name="manifest" id="manifest">' "$PAGE" \
  && ok "the manifest field is hidden and filled by the script" \
  || no "the manifest field is hidden and filled by the script" "no hidden manifest input"

if grep -qiE '<(link|iframe|img|object|embed)|(src|href|action)="?(https?:)?//' "$PAGE"; then
  no "the page loads nothing from elsewhere" "$(grep -niE '<(link|iframe|img|object|embed)|(src|href|action)="?(https?:)?//' "$PAGE" | head -3)"
else
  ok "the page loads nothing from elsewhere"
fi

grep -qE '^<html lang="en">$' "$PAGE" && ok "the page declares its language" \
  || no "the page declares its language" "no <html lang=\"en\"> line"

grep -qE '<title>[^<]+</title>' "$PAGE" && ok "the page has a title" \
  || no "the page has a title" "no non-empty <title>"

unlabelled=""
while IFS= read -r id; do
  grep -qE "<label for=\"$id\">[^<]+</label>" "$PAGE" || unlabelled="$unlabelled $id"
done < <(grep -oE '<(textarea|select|input)[^>]*>' "$PAGE" | grep -v 'type="hidden"' | grep -oE 'id="[^"]*"' | sed 's/^id="//;s/"$//')
[ -z "$unlabelled" ] && ok "every visible field has a label" \
  || no "every visible field has a label" "unlabelled:$unlabelled"

grep -qE '<button type="submit">Create the GitHub App on GitHub</button>' "$PAGE" \
  && ok "the button says what it does" \
  || no "the button says what it does" "$(grep -oE '<button[^>]*>[^<]*</button>' "$PAGE")"

grep -qE '<strong>Create the GitHub App on GitHub</strong>' "$PAGE" && ok "the steps name the button by its text" \
  || no "the steps name the button by its text" "no step names the button's text"

grep -qF "This page fills GitHub's new-App form with the permissions and return address manade needs" "$PAGE" \
  && ok "the page says what it fills in on GitHub's form" \
  || no "the page says what it fills in on GitHub's form" "no sentence naming the new-App form it fills"

grep -qF "so on GitHub's form you only confirm the App's name, and change it if GitHub says it is taken" "$PAGE" \
  && ok "the page says the App's name is the one field left on GitHub's form" \
  || no "the page says the App's name is the one field left on GitHub's form" "no clause naming the name field"

grep -qF 'make the App by hand on GitHub instead, store it with <code>POST /api/credentials/apps</code>' "$PAGE" \
  && ok "the page names the by-hand path" \
  || no "the page names the by-hand path" "no sentence naming POST /api/credentials/apps"

if grep -qE 'gh[pousr]_[A-Za-z0-9]{20,}|-----BEGIN|"(client_secret|webhook_secret|pem)"' "$PAGE"; then
  no "the page holds no secret" "$(grep -noE 'gh[pousr]_|-----BEGIN|"(client_secret|webhook_secret|pem)"' "$PAGE" | head -3)"
else
  ok "the page holds no secret"
fi

n=$(grep -c '<script>' "$PAGE")
[ "$n" -eq 1 ] && ok "the page has one inline script" || no "the page has one inline script" "found $n"
sed -n '/^<script>$/,/^<\/script>$/p' "$PAGE" | sed '1d;$d' >"$WORK/page.js"

if ! command -v node >/dev/null 2>&1; then
  no "the script's address and answer checks" "node is not installed"
  report
  exit 1
fi

STATE=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA
cat >"$WORK/cases.js" <<'EOF'
const vm = require("node:vm");
const fs = require("node:fs");
const src = fs.readFileSync(process.argv[2], "utf8");
const state = process.argv[3];
const listeners = {};
const elements = {};
const element = (id) =>
  (elements[id] ??= {
    id,
    value: "",
    textContent: "",
    action: "",
    submitted: 0,
    addEventListener(kind, fn) {
      listeners[id + ":" + kind] = fn;
    },
    submit() {
      this.submitted++;
    },
  });
const ctx = { document: { getElementById: element }, URL, JSON, Date, Error };
vm.createContext(ctx);
vm.runInContext(src, ctx);

const out = (ok, name, detail) => console.log((ok ? "ok" : "no") + "\t" + name + "\t" + (detail ?? ""));
const accepts = (name, url) => {
  try {
    const got = ctx.formAction(url);
    out(got === url, name, "answered " + got);
  } catch (e) {
    out(false, name, e.message);
  }
};
const refuses = (name, url) => {
  try {
    out(false, name, "accepted " + ctx.formAction(url));
  } catch (e) {
    out(true, name);
  }
};

accepts("posts to the personal form address", "https://github.com/settings/apps/new?state=" + state);
accepts("posts to an organisation's form address", "https://github.com/organizations/example-org/settings/apps/new?state=" + state);
accepts("posts to an organisation login with a hyphen", "https://github.com/organizations/a-b9/settings/apps/new?state=" + state);
refuses("refuses plain http", "http://github.com/settings/apps/new?state=" + state);
refuses("refuses another host", "https://github.example/settings/apps/new?state=" + state);
refuses("refuses a subdomain", "https://api.github.com/settings/apps/new?state=" + state);
refuses("refuses a port", "https://github.com:8443/settings/apps/new?state=" + state);
refuses("refuses user info", "https://x@github.com/settings/apps/new?state=" + state);
refuses("refuses a password", "https://:x@github.com/settings/apps/new?state=" + state);
refuses("refuses another path", "https://github.com/settings/apps/new/x?state=" + state);
refuses("refuses a path outside organizations", "https://github.com/users/a/settings/apps/new?state=" + state);
refuses("refuses an organisation path with extra parts", "https://github.com/organizations/a/b/settings/apps/new?state=" + state);
refuses("refuses an invalid organisation login", "https://github.com/organizations/-a/settings/apps/new?state=" + state);
refuses("refuses a missing state", "https://github.com/settings/apps/new");
refuses("refuses a short state", "https://github.com/settings/apps/new?state=abc");
refuses("refuses a second query parameter", "https://github.com/settings/apps/new?state=" + state + "&x=1");
refuses("refuses a fragment", "https://github.com/settings/apps/new?state=" + state + "#x");
refuses("refuses text that is not an address", "github.com/settings/apps/new");

const now = Date.parse("2026-11-19T12:00:00Z");
const answer = (over) =>
  JSON.stringify({
    id: "f1",
    form_url: "https://github.com/organizations/example-org/settings/apps/new?state=" + state,
    manifest: { name: "pool-example-org", public: false, default_permissions: { actions: "read" } },
    expires_at: "2026-11-19T13:00:00Z",
    ...over,
  });
try {
  const s = ctx.readStart(answer({}), now);
  out(s.action === "https://github.com/organizations/example-org/settings/apps/new?state=" + state, "a start answer gives its form address", s.action);
  out(s.manifest === JSON.stringify(JSON.parse(answer({})).manifest), "a start answer's manifest is sent as its JSON", s.manifest);
} catch (e) {
  out(false, "a start answer gives its form address", e.message);
  out(false, "a start answer's manifest is sent as its JSON", e.message);
}
const refusesStart = (name, text) => {
  try {
    ctx.readStart(text, now);
    out(false, name, "accepted");
  } catch (e) {
    out(true, name);
  }
};
refusesStart("refuses text that is not JSON", "not json");
refusesStart("refuses an answer without a manifest", answer({ manifest: undefined }));
refusesStart("refuses a manifest that is not an object", answer({ manifest: "{}" }));
refusesStart("refuses a manifest that is a list", answer({ manifest: [] }));
refusesStart("refuses an expired answer", answer({ expires_at: "2026-11-19T11:59:59Z" }));
refusesStart("refuses an answer without an expiry", answer({ expires_at: "soon" }));
refusesStart("refuses an answer posting elsewhere", answer({ form_url: "https://example.com/settings/apps/new?state=" + state }));

const submit = listeners["start:submit"];
out(typeof submit === "function", "the paste form's submit is handled");
let prevented = 0;
const event = { preventDefault: () => prevented++ };
const later = new Date(Date.now() + 600000).toISOString();
element("answer").value = answer({ expires_at: later });
submit(event);
out(prevented === 1 && element("github").submitted === 1, "a valid answer posts the GitHub form once", "posted " + element("github").submitted);
out(element("github").action === "https://github.com/organizations/example-org/settings/apps/new?state=" + state, "the posted form carries the answer's address", element("github").action);
out(element("manifest").value === JSON.stringify(JSON.parse(answer({})).manifest), "the posted form carries the manifest", element("manifest").value);
element("answer").value = answer({ expires_at: later, form_url: "https://example.com/x" });
submit(event);
out(prevented === 2 && element("github").submitted === 1 && element("status").textContent !== "", "a refused answer posts nothing and says why", element("status").textContent);
out(element("status").textContent === "form_url is not a github.com address.", "the refusal names the address it refused", element("status").textContent);
EOF

_EXPECTED_CASES=33
seen=0
while IFS=$'\t' read -r verdict name detail; do
  seen=$((seen + 1))
  [ "$verdict" = ok ] && ok "$name" || no "$name" "$detail"
done < <(node "$WORK/cases.js" "$WORK/page.js" "$STATE" 2>&1 || printf 'no\tthe script runs under node\texit %s\n' "$?")
[ "$seen" -eq "$_EXPECTED_CASES" ] && ok "every script case ran" \
  || no "every script case ran" "ran $seen of $_EXPECTED_CASES"

report
