package main

import (
	"bufio"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access/accesshttp"
	"github.com/cplieger/manade/internal/signin/signintest"
)

// mailServer takes every mail, without encryption and a name as a relay at home does, and
// answers its port and the texts.
func mailServer(t *testing.T) (port int, mails <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	came := make(chan string, 8)
	take := func(c net.Conn) {
		defer c.Close()
		in := bufio.NewReader(c)
		_, _ = fmt.Fprint(c, "220 relay\r\n")
		for {
			line, err := in.ReadString('\n')
			if err != nil {
				return
			}
			switch word, _, _ := strings.Cut(strings.ToUpper(strings.TrimSpace(line)), " "); word {
			case "DATA":
				_, _ = fmt.Fprint(c, "354 go on\r\n")
				var text strings.Builder
				for line != ".\r\n" {
					if line, err = in.ReadString('\n'); err != nil {
						return
					}
					text.WriteString(line)
				}
				plain, _ := io.ReadAll(quotedprintable.NewReader(strings.NewReader(text.String())))
				came <- string(plain)
			case "QUIT":
				_, _ = fmt.Fprint(c, "221 bye\r\n")
				return
			}
			_, _ = fmt.Fprint(c, "250 ok\r\n")
		}
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go take(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, came
}

// A line about a request shows the name of a machine, and not what somebody has typed in its
// place, which can be a key.
func TestTheLogShowsNoKeyInAnAddress(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	useSocket(t)
	out, stop := startControlPlane(t)
	defer stop()
	code, _ := onTheServer(t, out, "setup-token")
	program := setUp(t, out, dir, code)
	program.call(t, http.MethodGet, "/api/hosts/default", nil)
	program.call(t, http.MethodGet, "/api/hosts/made-up", nil)
	waitFor(t, "the machine's name", out, "path=/api/hosts/default ")
	waitFor(t, "the route in place of a name that is none", out, "path=/api/hosts/{name} ")
	if strings.Contains(out.String(), "/api/hosts/made-up") {
		t.Error("the log shows a name that no machine has")
	}
}

// The owner has forgotten the password. A link by mail and their authenticator app let them
// choose another one, without the server and without losing the key of a program.
func TestAForgottenPassword(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	useSocket(t)
	out, stop := startControlPlane(t)
	defer stop()
	code, _ := onTheServer(t, out, "setup-token")
	program := setUp(t, out, dir, code)
	person := program.owner
	port, mails := mailServer(t)
	mail := func(what, with string) string {
		t.Helper()
		select {
		case text := <-mails:
			found := regexp.MustCompile(with).FindStringSubmatch(text)
			if found == nil {
				t.Fatalf("%s is not in the mail:\n%s", what, text)
			}
			return found[1]
		case <-time.After(20 * time.Second):
			t.Fatalf("no mail with %s; log:\n%s", what, out)
			return ""
		}
	}
	save := func(section string, value map[string]any) {
		t.Helper()
		was := read[map[string]any](t, person.call(t, http.MethodGet, "/api/signin/"+section, nil), http.StatusOK)
		read[any](t, person.call(t, http.MethodPut, "/api/signin/"+section, map[string]any{"value": value}, "Account-Expect", program.hint, "If-Match", fmt.Sprintf("%q", was["tag"])), http.StatusOK)
	}
	onTheServer(t, out, "set-address", "https://manade.home.example")
	save("mail", map[string]any{"enabled": true, "host": "127.0.0.1", "port": port, "encryption": "none", "from": "manade@home.example", "username": "", "certificate": ""})
	read[any](t, person.call(t, http.MethodPost, "/api/auth/address/begin", map[string]string{"username": "alice@home.example"}, "Account-Expect", program.hint), http.StatusOK)
	read[any](t, person.call(t, http.MethodPost, "/api/auth/address/finish", map[string]string{"code": mail("the six digits", `(?m)\b(\d{6})\b`)}, "Account-Expect", program.hint), http.StatusOK)

	anew, _ := ports(t, out, dir) // another browser
	post := func(path string, body map[string]any) reply {
		t.Helper()
		return anew.call(t, http.MethodPost, "/api/auth/"+path, body, "Account-Expect", "")
	}
	if a := post("password/forgot", map[string]any{"username": "alice@home.example"}); a.status != http.StatusAccepted {
		t.Fatalf("who forgot the password hears %d %s", a.status, a.body)
	}
	in := read[accesshttp.SignInOutcome](t, post("login/link", map[string]any{"token": mail("the link", `https://manade\.home\.example/signin#link=(\S+)`)}), http.StatusOK)
	if in.Pending == nil {
		t.Fatal("the link alone signs in")
	}
	in = read[accesshttp.SignInOutcome](t, post("login/code", map[string]any{"ticket": in.Pending.Ticket, "code": signintest.Code(t, program.app, time.Now().Add(30*time.Second))}), http.StatusOK)
	if in.Pending == nil {
		t.Fatal("the link and a code sign in, and nobody is asked for a password")
	}
	read[any](t, post("login/set-password", map[string]any{"ticket": in.Pending.Ticket, "password": "another long passphrase", "keep_keys": true}), http.StatusOK)

	refusal(t, post("login/password", map[string]any{"username": "alice@home.example", "password": "a long enough passphrase"}), http.StatusUnauthorized, "auth_invalid_credentials")
	read[any](t, post("login/password", map[string]any{"username": "alice@home.example", "password": "another long passphrase"}), http.StatusOK)
	if a := program.call(t, http.MethodGet, "/api/status", nil); a.status != http.StatusOK {
		t.Errorf("the program's key answers %d %s after it, want it to go on", a.status, a.body)
	}
}
