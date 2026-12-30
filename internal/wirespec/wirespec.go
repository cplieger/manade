// Package wirespec is the wiregen registry of manade's tables: the generator
// writes each table's OpenAPI document from it, and CI fails when a committed
// document differs from its output. Build time only: no server imports it.
package wirespec

import (
	"context"
	"errors"
	"log/slog"

	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/go/chartdata/v2"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/measure/v3"
	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/go/wiregen/v3"
	"github.com/cplieger/manade/internal/admin"
	"github.com/cplieger/manade/internal/api"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/status"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// The tables' documents and reference pages, relative to the module root.
// The .gen. names put them under CI's regenerate-and-diff.
const (
	HostDocument      = "internal/hostapi/openapi.gen.json"
	HostReferenceHTML = "internal/hostapi/api-reference.gen.html"
	HostReferenceMD   = "internal/hostapi/api-reference.gen.md"

	AdminDocument      = "internal/admin/openapi.gen.json"
	AdminReferenceHTML = "internal/admin/api-reference.gen.html"
	AdminReferenceMD   = "internal/admin/api-reference.gen.md"

	// The product's document stands in docs too, where people look for it.
	ProductDocument       = "internal/api/openapi.gen.json"
	ProductPublicDocument = "docs/openapi.json"
	ProductReferenceHTML  = "internal/api/api-reference.gen.html"
	ProductReferenceMD    = "docs/api-reference.gen.md"
)

// HostEnums are the lists of values the host API's types declare.
var HostEnums = []wiregen.EnumRef{
	wiregen.StringEnum[hostapi.SectionApplies](), wiregen.StringEnum[hostapi.SectionState](), wiregen.StringEnum[hostapi.Reason](),
	wiregen.StringEnum[hostapi.RunnerState](), wiregen.StringEnum[hostapi.EventType](),
}

// Host answers the registry of the host API's derived table.
func Host() (*wiregen.Registry, error) {
	return goOnly(hostapi.Table(), wiregen.OpenAPIInfo{
		Title:       "manade host API",
		Description: "The API a runner host serves to the control plane over the link it opened.",
	}, HostEnums...)
}

// Admin answers the registry of the admin socket's derived table.
func Admin() (*wiregen.Registry, error) {
	return goOnly(admin.Table(), wiregen.OpenAPIInfo{
		Title:       "manade admin socket",
		Description: "The host-only verbs the control plane serves on its admin socket to `manade admin`.",
	})
}

// productEnums are the lists of values the product API's types declare.
var productEnums = []wiregen.EnumRef{
	wiregen.StringEnum[config.LogLevel](), wiregen.StringEnum[settingsapi.SecretState](), wiregen.StringEnum[wire.ConnectionKind](), wiregen.StringEnum[wire.TakenKind](), wiregen.StringEnum[wire.HostCondition](), wiregen.StringEnum[wire.VariableState](), wiregen.StringEnum[wire.RunnerGroups](), wiregen.StringEnum[wire.RunResult](), wiregen.StringEnum[wire.DoerKind](), wiregen.StringEnum[wire.JobState](), wiregen.StringEnum[wire.WaitReason](), wiregen.StringEnum[wire.HostWaitReason](), wiregen.StringEnum[status.ConditionCode](), wiregen.StringEnum[health.Level](), wiregen.StringEnum[health.FactKind](), wiregen.StringEnum[config.Protocol](), wiregen.StringEnum[config.Architecture](),
	wiregen.StringEnum[forgewire.Support](), wiregen.StringEnum[forgewire.TokenKind](), wiregen.StringEnum[forgewire.EvidenceSource](), wiregen.StringEnum[forgewire.OwnerKind](),
	wiregen.StringEnum[backupapi.Why](), wiregen.StringEnum[backupapi.Refused](), wiregen.StringEnum[backupapi.Trouble](), wiregen.StringEnum[backupapi.Outcome](), wiregen.StringEnum[backupapi.Condition](), wiregen.StringEnum[backupapi.Readers](), wiregen.StringEnum[backupapi.Replacer](),
	wiregen.StringEnum[wire.SplitBy](), wiregen.StringEnum[chartdata.FrameType](), wiregen.StringEnum[chartdata.FrameAxis](), wiregen.StringEnum[measure.ReadState](),
}

// Product answers the registry of the product API's derived table. The table is made
// from the running pieces, so it is asked for over a new store in dir.
func Product(ctx context.Context, dir string) (r *wiregen.Registry, err error) {
	st, err := store.Open(ctx, dir, store.Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, st.Close()) }()
	db, err := st.People()
	if err != nil {
		return nil, err
	}
	people, err := signin.Open(ctx, &signin.Options{DB: db, Secrets: settings.NewSecrets(sealed.NewEphemeral()), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, people.Close(ctx)) }()
	conf, err := store.BackupConfig(dir, &store.Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		return nil, err
	}
	conf.Open = st.Set
	saved, err := backup.New(conf)
	if err != nil {
		return nil, err
	}
	backups, err := api.NewBackups(saved, &conf, "/backups", func() {})
	if err != nil {
		return nil, err
	}
	t, _, _, guard, err := api.Table(&api.Options{People: people, Store: st, GitHub: noGitHub{}, Backups: backups})
	if err != nil {
		return nil, err
	}
	d, err := httpwire.Derive(t, guard.Codes)
	if err != nil {
		return nil, err
	}
	return &wiregen.Registry{Table: d, Enums: productEnums, TSNames: map[wiregen.Type]string{
		wiregen.TypeRef[backupapi.Change](): "BackupChange", wiregen.TypeRef[backupapi.Condition](): "BackupCondition",
	}, OpenAPI: wiregen.OpenAPIInfo{
		Title:       "manade",
		Description: "The API of manade: everything a person can do has a call, and a program does the same with an API key.",
	}}, nil
}

// noGitHub is a way to GitHub for a table that nobody calls.
type noGitHub struct{ api.GitHub }

func (noGitHub) Connector() *forgewire.Connector {
	c, err := forgewire.New(forgewire.Config{Custody: creds.NewCustody(nil), Apps: true})
	if err != nil {
		panic(err)
	}
	return c
}

// goOnly answers t's registry. Only manade's Go clients call these tables,
// so the generator writes the OpenAPI document and no TypeScript.
func goOnly(t *httpwire.Table, info wiregen.OpenAPIInfo, enums ...wiregen.EnumRef) (*wiregen.Registry, error) {
	d, err := httpwire.Derive(t, nil)
	if err != nil {
		return nil, err
	}
	return &wiregen.Registry{Table: d, OpenAPI: info, Enums: enums}, nil
}
