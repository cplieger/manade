package platform

import (
	"slices"
	"strings"
	"testing"
)

func TestParseMountinfo(t *testing.T) {
	ms, err := parseMountinfo("" +
		"36 35 98:0 /mnt1 /mnt\\040two rw,noatime master:1 - ext3 /dev/root rw,errors=continue\n" +
		"37 35 0:5 / /sys/fs/cgroup rw,memory_localevents shared:2 master:3 - cgroup2 cgroup rw,nsdelegate\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 {
		t.Fatalf("got %d mounts, want 2", len(ms))
	}
	m := ms[0]
	if m.Dev != "98:0" || m.Root != "/mnt1" || m.Point != "/mnt two" || m.FSType != "ext3" || m.Super != "rw,errors=continue" {
		t.Errorf("mount 0 = %+v", m)
	}
	if ms[1].hasSuper("memory_localevents") || !ms[1].hasSuper("nsdelegate") {
		t.Errorf("mount 1 super options %q: the mount option counted as a super option", ms[1].Super)
	}
}

func TestParseMountinfoNamesAnNFSMountByItsServer(t *testing.T) {
	ms, err := parseMountinfo("" +
		"40 35 0:51 / /cache rw - nfs4 nas:/pool/build\\040cache rw,vers=4.2,clientaddr=192.168.1.7,addr=192.168.1.5\n" +
		"41 35 0:51 / /run/secrets/registry rw - nfs [fd00::7]:/pool/keys/auth.json rw,vers=3\n" +
		"42 35 98:1 / /disk rw - ext4 /dev/disk/by-path/x:/y rw\n")
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []Mount{
		{Dev: "192.168.1.5", Root: "/pool/build cache"},
		{Dev: "[fd00::7]", Root: "/pool/keys/auth.json"},
		{Dev: "98:1", Root: "/"},
	} {
		if ms[i].Dev != want.Dev || ms[i].Root != want.Root {
			t.Errorf("mount %d = %s of %s, want %s of %s", i, ms[i].Root, ms[i].Dev, want.Root, want.Dev)
		}
	}
}

func TestParseMountinfoRefusesAShortLine(t *testing.T) {
	for _, s := range []string{"36 35 98:0 / /canary rw ext3\n", "36 35 98:0 / /canary - ext3\n", "36 35 98:0 / /canary rw - ext3 /dev\n"} {
		if _, err := parseMountinfo(s); err == nil || strings.Contains(err.Error(), "canary") {
			t.Errorf("parseMountinfo(%q) = %v, want a refusal naming no mount", s, err)
		}
	}
}

func TestUnescape(t *testing.T) {
	for in, want := range map[string]string{`/a\040b`: "/a b", `/a\134b`: `/a\b`, `/a\011`: "/a\t", `/a\9`: `/a\9`, `/a\`: `/a\`} {
		if got := unescape(in); got != want {
			t.Errorf("unescape(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStartMounts(t *testing.T) {
	ms, err := Mountinfo(tree(t, v2Layout()))
	if err != nil {
		t.Fatal(err)
	}
	ms = append(ms, Mount{Point: "/etc/hosts"}, Mount{Point: "/etc/hostname"}, Mount{Point: "/srv/cache", Root: "/under"}, Mount{Point: "/srv/cache", Root: "/over"})
	got := StartMounts(ms)
	points := make([]string, len(got))
	for i := range got {
		points[i] = got[i].Point
	}
	if want := []string{"/sys/fs/cgroup", "/var/lib/docker", "/srv/cache"}; !slices.Equal(points, want) {
		t.Fatalf("StartMounts at %q, want %q", points, want)
	}
	if got[2].Root != "/over" {
		t.Errorf("of two mounts at one point StartMounts kept %+v, want the later", got[2])
	}
}
