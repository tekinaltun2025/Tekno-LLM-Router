package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// 3.0 geçişi: "deleted" sütunu İLK eklendiğinde disabled=1 olan eski kayıtlar
// silinmiş sayılır; sütun zaten varsa (sonraki açılışlar) hiçbir şey değişmez.
func TestDeletedColumnMigrationMarksLegacyRevokedPeople(t *testing.T) {
	path := filepath.Join(t.TempDir(), "router.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()

	// 2.x şemasını taklit et: deleted sütununu kaldır, bir iptal edilmiş ve bir etkin kişi yaz.
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`ALTER TABLE people DROP COLUMN deleted`); err != nil {
		t.Fatalf("drop column: %v", err)
	}
	for _, q := range []string{
		`INSERT INTO people (id,name,key_hash,disabled,created_at) VALUES ('old-revoked','R','h1',1,1)`,
		`INSERT INTO people (id,name,key_hash,disabled,created_at) VALUES ('old-active','A','h2',0,2)`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()

	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	r, ok, _ := st.PersonByID("old-revoked")
	if !ok || !r.Deleted || !r.Disabled {
		t.Fatalf("legacy revoked person not migrated to deleted: %+v ok=%v", r, ok)
	}
	a, _, _ := st.PersonByID("old-active")
	if a.Deleted || a.Disabled {
		t.Fatalf("active person changed by migration: %+v", a)
	}
	list, _ := st.ListPeople()
	if len(list) != 1 || list[0].ID != "old-active" {
		t.Fatalf("ListPeople must exclude deleted rows: %+v", list)
	}
	if n, _ := st.CountPeople(true); n != 1 {
		t.Fatalf("CountPeople must not count deleted rows: %d", n)
	}

	// Duraklatılmış (reversible) kişi bundan sonra silinmiş OLMAMALI; ikinci açılış göç çalıştırmaz.
	if err := st.DisablePerson("old-active", true); err != nil {
		t.Fatal(err)
	}
	st.Close()
	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a, _, _ = st.PersonByID("old-active")
	if !a.Disabled || a.Deleted {
		t.Fatalf("paused person must stay paused (not deleted) after reopen: %+v", a)
	}
}

func TestMarkPersonDeletedAndPurge(t *testing.T) {
	st := openTestStore(t)
	if err := st.CreatePerson(Person{ID: "p1", Name: "A"}, "hash1"); err != nil {
		t.Fatal(err)
	}
	if err := st.MarkPersonDeleted("p1"); err != nil {
		t.Fatal(err)
	}
	p, ok, _ := st.PersonByKeyHash("hash1")
	if !ok || !p.Deleted || !p.Disabled {
		t.Fatalf("deleted row must stay reachable by key hash and be disabled: %+v", p)
	}
	if err := st.PurgeDeletedPerson("p1", "hash1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := st.PersonByID("p1"); ok {
		t.Fatal("deleted row not purged")
	}
}
