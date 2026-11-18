package store

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestEnrolRecordsSurviveAReopen(t *testing.T) {
	path := testPath(t)
	s := mustOpen(t, path, "v1")
	at := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	hash := bytes.Repeat([]byte{7}, 32)
	j := Join{CreatedAt: at, ExpiresAt: at.Add(24 * time.Hour), Name: "nas", CopyFrom: "default"}
	err := s.UpdateEnrol(t.Context(), func(tx *EnrolTx) error {
		if err := tx.PutCA(&CA{CreatedAt: at, SealedKey: "sealed", Cert: []byte{1, 2}}); err != nil {
			return err
		}
		if err := tx.PutJoin(hash, &j); err != nil {
			return err
		}
		if err := tx.JournalJoinTokenCreated(Actor{Kind: "key", ID: "k1"}, &j); err != nil {
			return err
		}
		j.UsedAt = at.Add(time.Hour)
		if err := tx.PutPin(&Pin{EnrolledAt: j.UsedAt, Name: "nas", Key: hash}); err != nil {
			return err
		}
		return tx.JournalEnrolled(&j, false)
	})
	if err != nil {
		t.Fatalf("UpdateEnrol: %v", err)
	}
	mustClose(t, s)
	s = mustOpen(t, path, "v1")
	defer mustClose(t, s)
	err = s.ViewEnrol(t.Context(), func(tx *EnrolView) error {
		c, found, err := tx.CA()
		if err != nil || !found || c.SealedKey != "sealed" || !bytes.Equal(c.Cert, []byte{1, 2}) {
			t.Errorf("CA = %+v, %v, %v", c, found, err)
		}
		p, found, err := tx.Pin("nas")
		if err != nil || !found || !bytes.Equal(p.Key, hash) || !p.LastPresented.IsZero() {
			t.Errorf("Pin = %+v, %v, %v", p, found, err)
		}
		n := 0
		return tx.Joins(func(h []byte, got *Join) (bool, error) {
			n++
			if !bytes.Equal(h, hash) || got.Name != "nas" || got.CopyFrom != "default" || !got.UsedAt.IsZero() {
				t.Errorf("Joins visited %x %+v", h, got)
			}
			return true, nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	rows := journalRows(t, s)
	if len(rows) != 2 {
		t.Fatalf("journal rows = %+v, want 2", rows)
	}
	if r := rows[0]; r.Action != actionJoinTokenCreated || r.Subject != "nas" || r.Actor != (Actor{Kind: "key", ID: "k1"}) ||
		r.Facts["copy_from"] != "default" || r.Facts["expires_at"] != "2026-11-19T10:00:00Z" {
		t.Errorf("token row = %+v", r)
	}
	if r := rows[1]; r.Action != actionHostEnrolled || r.Actor != (Actor{Kind: actorHost, ID: "nas"}) ||
		r.Facts["rejoin"] != "false" || !r.At.Equal(at.Add(time.Hour)) {
		t.Errorf("enrolled row = %+v", r)
	}
}

func TestPinAndJoinChangesAreJournalled(t *testing.T) {
	s := mustOpen(t, testPath(t), "v1")
	defer mustClose(t, s)
	at := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	by := Actor{Kind: "session", ID: "s1"}
	hash := bytes.Repeat([]byte{9}, 32)
	j := Join{CreatedAt: at, ExpiresAt: at.Add(24 * time.Hour), Name: "nas"}
	err := s.UpdateEnrol(t.Context(), func(tx *EnrolTx) error {
		return errors.Join(tx.PutJoin(hash, &j), tx.PutPin(&Pin{Name: "nas", Key: hash}), tx.PutPin(&Pin{Name: "old", Key: hash}))
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.UpdateEnrol(t.Context(), func(tx *EnrolTx) error {
		return errors.Join(tx.CancelJoin(by, hash, &j, at, ByCAReset), tx.DeletePin("old"),
			tx.JournalJoinAgain(by, "nas", at), tx.JournalCAReset(by, 2, at), tx.JournalHostRemoved(by, "old", at))
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.ViewEnrol(t.Context(), func(v *EnrolView) error {
		if _, found, err := v.Join(hash); err != nil || found {
			t.Errorf("the cancelled join is still stored: %v, %v", found, err)
		}
		var names []string
		err := v.Pins(func(p *Pin) (bool, error) {
			names = append(names, p.Name)
			return true, nil
		})
		if !slices.Equal(names, []string{"nas"}) {
			t.Errorf("pins = %v, want nas alone", names)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	rows := journalRows(t, s)
	want := []struct{ action, subject, fact, value string }{
		{actionJoinCancelled, "nas", "cause", "ca_reset"},
		{actionHostJoinAgain, "nas", "", ""},
		{actionCAReset, "pool", "hosts", "2"},
		{actionHostRemoved, "old", "", ""},
	}
	if len(rows) != len(want) {
		t.Fatalf("journal rows = %+v, want %d", rows, len(want))
	}
	for i, w := range want {
		r := rows[i]
		if r.Action != w.action || r.Subject != w.subject || r.Actor != by || !r.At.Equal(at) || (w.fact != "" && r.Facts[w.fact] != w.value) {
			t.Errorf("row %d = %+v, want %s on %s", i, r, w.action, w.subject)
		}
	}
}
