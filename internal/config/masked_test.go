package config

import (
	"net/netip"
	"reflect"
	"strings"
	"testing"

	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/masked/maskedtest"
)

// The environment's and a section's types hold every credential masked.
// Every text field listed below holds no credential; a new field that holds
// one is masked, and a new plain text field is added here.
func TestNoSecretInClear(t *testing.T) {
	field := func(in reflect.Type, names ...string) []maskedtest.Field {
		fs := make([]maskedtest.Field, 0, len(names))
		for _, n := range names {
			fs = append(fs, maskedtest.Field{In: in, Name: n})
		}
		return fs
	}
	var fields []maskedtest.Field
	for _, f := range [][]maskedtest.Field{
		field(reflect.TypeFor[ControlPlane](), "DataDir", "OpsAddr", "HostsAddr", "KeyPath", "AllowedHosts"),
		field(reflect.TypeFor[Self](), "Name", "AddressEcho", "JoinTokenFile", "JoinTokenProblem"),
		field(reflect.TypeFor[ControlPlaneAddr](), "Addr", "Socket"),
		field(reflect.TypeFor[RegistryAuth](), "File"),
		field(reflect.TypeFor[Ceiling](), "Warnings"),
		field(reflect.TypeFor[Pool](), "Name", "RunnerVariable"),
		field(reflect.TypeFor[Installation](), "HostAddress"),
		field(reflect.TypeFor[Place](), "Key", "Name", "Owner"),
		field(reflect.TypeFor[Repo](), "DefaultProfile", "Leaving", "Profiles"),
		field(reflect.TypeFor[Scope](), "Profiles", "Repos", "RunnerGroup"),
		field(reflect.TypeFor[Host](), "Name"),
		field(reflect.TypeFor[Allow](), "Protocol"),
		field(reflect.TypeFor[Profile](), "Access", "Hosts", "Name"),
		field(reflect.TypeFor[Container](), "Capabilities", "Command", "Image", "User"),
		field(reflect.TypeFor[Mount](), "Source", "Target"),
		field(reflect.TypeFor[Tmpfs](), "Path"),
		field(reflect.TypeFor[Finding](), "RestsOn", "Stops"),
		field(reflect.TypeFor[errcode.Field](), "Code", "Path"),
		field(reflect.TypeFor[errcode.Range](), "Of"),
	} {
		fields = append(fields, f...)
	}
	allow := maskedtest.Allow{
		Masked: []reflect.Type{reflect.TypeFor[creds.AppKey]()},
		Types:  []reflect.Type{reflect.TypeFor[netip.Addr]()},
		Fields: fields,
	}
	if found := maskedtest.Unmasked(allow, reflect.TypeFor[ControlPlane](), reflect.TypeFor[Self](), reflect.TypeFor[Config]()); len(found) > 0 {
		t.Errorf("fields that can carry a secret in clear:\n%s", strings.Join(found, "\n"))
	}
}
