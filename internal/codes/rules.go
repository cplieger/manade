package codes

import (
	"net/http"
	"reflect"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
)

// rules answers the codes of the settings' rules, which stand at a field of a save
// that they refuse. internal/config, internal/settings and internal/store find them.
func rules() map[errcode.Code]httpwire.Spec {
	out := map[errcode.Code]httpwire.Spec{}
	for code, help := range map[errcode.Code]string{
		"access_all_elevated":  "Name the repositories or the accounts: a kind of job with more than the usual rights serves nobody else.",
		"address_not_private":  "Give an address of a private network.",
		"beside_open":          "Take the rule away, or close the network again: an open network has no rules.",
		"holds_control_plane":  "Open a smaller range that leaves out manade's own address.",
		"host_forbids":         "Allow it in the machine's own start file first.",
		"host_blocks":          "Take the address out: the machine's own start file blocks it.",
		"host_unknown":         "Add the machine first, or take it out of the list.",
		"host_in_use":          "Take the machine out of the kinds of job that name it first, or let them run on every machine.",
		"image_needs":          "Turn it on: this image cannot do without it.",
		"image_forbids":        "Turn it off: this image cannot have it.",
		"needs_ipv6":           "Turn on IPv6 for the jobs of this machine first.",
		"needs_open_host":      "Take the right away, or open the network of each machine the kind of job names: it would let a job take down the rules.",
		"needs_setuid":         "Add the capabilities SETUID and SETGID, or turn off privilege escalation.",
		"over_room":            "Make the job smaller, or give the machine more room.",
		"profile_refuses":      "Choose a kind of job that serves this repository.",
		"row_stale":            "Read this row again: somebody has saved it since.",
		"profile_unknown":      "Add the kind of job first, or choose another.",
		"profile_in_use":       "Give the repositories that use this kind of job another one first, and wait until the last jobs have ended.",
		"protected_path":       "Choose another folder: this one is, holds or lies in one of the machine's own.",
		"registry_unreachable": "Allow the internet on this machine, or take an image it can reach.",
		"star_alone":           "Keep the star alone, or name the repositories or machines without it.",
		"subnet_taken":         "Choose another network for the jobs: this one holds an address they need.",
		"writable_above":       "Let the jobs only read the upper folder, or take the other one out.",
		"repository_leaving":   "Wait until the last jobs of the repository that leaves have ended, or stop them.",
		"part_too_large":       "Take some of the kinds of job or addresses away from this machine: it has more than it can take in one piece.",
		"repository_public":    "Make the repository private at GitHub first: anybody can start a job in a public one.",
	} {
		out[code] = httpwire.Spec{Status: http.StatusUnprocessableEntity, Remediation: help, NoEffect: true}
	}
	for _, code := range []errcode.Code{HostInUse, ProfileInUse} { // which a call that takes one away answers too
		s := out[code]
		s.Status, s.Detail = http.StatusConflict, reflect.TypeFor[InUse]()
		out[code] = s
	}
	return out
}
