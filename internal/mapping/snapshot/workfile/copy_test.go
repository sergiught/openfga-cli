package workfile

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/mapping/snapshot"
)

func copyTuple(user, object string) language.Tuple {
	return language.Tuple{User: user, Relation: "member", Object: object}
}

func newCopyFile(t *testing.T) *File {
	t.Helper()
	f, err := Create(filepath.Join(t.TempDir(), "w.db"), testMeta())
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func storeIDs(t *testing.T, f *File) map[string]language.Tuple {
	t.Helper()
	rows, err := f.db.Query(`SELECT id, tuple FROM store`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	out := map[string]language.Tuple{}
	for rows.Next() {
		var id string
		var blob []byte
		require.NoError(t, rows.Scan(&id, &blob))
		var tu language.Tuple
		require.NoError(t, json.Unmarshal(blob, &tu))
		out[id] = tu
	}
	return out
}

func TestApplyChangesKeepsTheLastState(t *testing.T) {
	f := newCopyFile(t)
	a, b, c := copyTuple("user:a", "organization:o"), copyTuple("user:b", "organization:o"), copyTuple("user:c", "organization:o")
	b2 := b
	b2.Condition = "cond"
	page := []Change{{Tuple: a}, {Tuple: a, Delete: true}, {Tuple: b}, {Tuple: c, Delete: true}, {Tuple: b2}}
	require.NoError(t, f.ApplyChanges(context.Background(), "organization", page, "tok1"))

	got := storeIDs(t, f)
	require.Equal(t, 1, len(got))
	require.Equal(t, "cond", got[snapshot.Identity(b)].Condition)
	require.Equal(t, "tok1", f.Position("organization"))
}

func TestApplyChangesEmptyTokenKeepsPosition(t *testing.T) {
	f := newCopyFile(t)
	require.NoError(t, f.ApplyChanges(context.Background(), "organization", []Change{{Tuple: copyTuple("user:a", "organization:o")}}, "tok1"))
	require.NoError(t, f.ApplyChanges(context.Background(), "organization", nil, ""))
	require.Equal(t, "tok1", f.Position("organization"))
	require.Equal(t, "", f.Position("group"))
}

func TestApplyChangesIsOneTransaction(t *testing.T) {
	f := newCopyFile(t)
	bad := copyTuple("user:b", "organization:o")
	bad.Condition, bad.Context = "c", map[string]any{"x": make(chan int)} // cannot be marshalled
	page := []Change{{Tuple: copyTuple("user:a", "organization:o")}, {Tuple: bad}}
	require.Error(t, f.ApplyChanges(context.Background(), "organization", page, "tok1"))
	require.Equal(t, 0, len(storeIDs(t, f)))
	require.Equal(t, "", f.Position("organization"))
}

func TestAdoptKeepsOnlyTheCopy(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "w.db")
	f, err := Create(path, testMeta())
	require.NoError(t, err)
	for _, stmt := range []string{
		`INSERT INTO units(unit, ord) VALUES('u', 1)`,
		`INSERT INTO events(unit, rank, ord, item, payload) VALUES('u', 1, 1, 1, x'00')`,
		`INSERT INTO desired(id, shape, user, relation, object, tuple) VALUES('d', 's', 'u', 'r', 'o', x'00')`,
		`INSERT INTO diff(kind, shape, user, relation, object, id, tuple) VALUES(1, 's', 'u', 'r', 'o', 'd', x'00')`,
		`INSERT INTO sent(kind, id, key) VALUES(1, 'd', 'k')`,
	} {
		_, err := f.db.Exec(stmt)
		require.NoError(t, err)
	}
	require.NoError(t, f.Remember("auth0-users-export-job", "job"))
	require.NoError(t, f.Remember("store.writes", "7"))
	require.NoError(t, f.Remember("store.before-provider", "yes"))
	require.NoError(t, f.AddStore(ctx, []language.Tuple{copyTuple("user:a", "o:1"), copyTuple("user:b", "o:1"), copyTuple("user:c", "o:1")}))
	require.NoError(t, f.ApplyChanges(ctx, "organization", nil, "tok1"))
	require.NoError(t, f.MarkStoreRead(time.Now(), 3, 1))
	began := time.Date(2026, 3, 4, 5, 6, 7, 8, time.UTC)
	require.NoError(t, f.MarkStoreComplete(began))
	require.NoError(t, f.Close())

	other := testMeta()
	other.Command, other.Tenant, other.SinceText = "drift", "other.auth0.com", ""
	g, err := Adopt(path, other)
	require.NoError(t, err)
	defer func() { _ = g.Close() }()

	require.Equal(t, 3, len(storeIDs(t, g)))
	require.Equal(t, "tok1", g.Position("organization"))
	got, ok := g.StoreComplete()
	require.True(t, ok)
	require.True(t, got.Equal(began))
	_, _, _, readOK := g.StoreRead()
	require.True(t, !readOK)
	require.Equal(t, "7", g.Recall("store.writes"))
	require.Equal(t, "yes", g.Recall("store.before-provider"))
	require.Equal(t, "", g.Recall("auth0-users-export-job"))
	require.Equal(t, other, g.Meta())

	names, err := g.db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	require.NoError(t, err)
	var tables []string
	for names.Next() {
		var n string
		require.NoError(t, names.Scan(&n))
		tables = append(tables, n)
	}
	require.NoError(t, names.Err())
	require.NoError(t, names.Close())
	for _, n := range tables {
		if n == "store" || n == "kv" || n == "meta" {
			continue
		}
		var c int
		require.NoError(t, g.db.QueryRow(`SELECT COUNT(*) FROM "`+n+`"`).Scan(&c))
		require.Equal(t, 0, c)
	}
}

func ptr(s string) *string { return &s }

func TestAdoptRefusesAnotherAPIURL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.db")
	f, err := Create(path, testMeta())
	require.NoError(t, err)
	require.NoError(t, f.ApplyChanges(context.Background(), "organization", []Change{{Tuple: copyTuple("user:a", "organization:o")}}, "tok1"))
	require.NoError(t, f.MarkStoreComplete(time.Now()))
	require.NoError(t, f.Close())

	other := testMeta()
	other.APIURL = "http://localhost:9090"
	_, err = Adopt(path, other)
	require.ErrorIs(t, err, ErrNoCopy)
	require.True(t, !errors.Is(err, ErrOtherStore))

	g, err := Open(path)
	require.NoError(t, err)
	defer func() { _ = g.Close() }()
	require.Equal(t, 1, len(storeIDs(t, g)))
	require.Equal(t, testMeta().APIURL, g.Meta().APIURL)
}

func TestAdoptRefusals(t *testing.T) {
	dir := t.TempDir()

	_, err := Adopt(filepath.Join(dir, "missing.db"), testMeta())
	require.ErrorIs(t, err, ErrNoCopy)

	notComplete := filepath.Join(dir, "incomplete.db")
	f, err := Create(notComplete, testMeta())
	require.NoError(t, err)
	require.NoError(t, f.Close())
	_, err = Adopt(notComplete, testMeta())
	require.ErrorIs(t, err, ErrNoCopy)

	text := filepath.Join(dir, "text.db")
	require.NoError(t, os.WriteFile(text, []byte("hello, not a database\n"), 0o600))
	_, err = Adopt(text, testMeta())
	require.ErrorIs(t, err, ErrNoCopy)

	old := filepath.Join(dir, "old.db")
	f, err = Create(old, testMeta())
	require.NoError(t, err)
	require.NoError(t, f.MarkStoreComplete(time.Now()))
	_, err = f.db.Exec(`UPDATE meta SET value = '0' WHERE key = 'schema_version'`)
	require.NoError(t, err)
	require.NoError(t, f.Close())
	_, err = Adopt(old, testMeta())
	require.ErrorIs(t, err, ErrNoCopy)

	for name, began := range map[string]*string{"nobegan.db": nil, "badbegan.db": ptr("not a time")} {
		p := filepath.Join(dir, name)
		f, err = Create(p, testMeta())
		require.NoError(t, err)
		require.NoError(t, f.MarkStoreComplete(time.Now()))
		if began == nil {
			_, err = f.db.Exec(`DELETE FROM kv WHERE key = ?`, kvStoreBegan)
		} else {
			_, err = f.db.Exec(`UPDATE kv SET value = ? WHERE key = ?`, *began, kvStoreBegan)
		}
		require.NoError(t, err)
		require.NoError(t, f.Close())
		_, err = Adopt(p, testMeta())
		require.ErrorIs(t, err, ErrNoCopy)
		require.ErrorIs(t, err, ErrIncomplete)
	}

	other := filepath.Join(dir, "other.db")
	f, err = Create(other, testMeta())
	require.NoError(t, err)
	require.NoError(t, f.MarkStoreComplete(time.Now()))
	require.NoError(t, f.Close())
	elsewhere := testMeta()
	elsewhere.StoreID = "another-store"
	_, err = Adopt(other, elsewhere)
	require.ErrorIs(t, err, ErrNoCopy)
	require.ErrorIs(t, err, ErrOtherStore)
	require.Contains(t, err.Error(), other)
	require.Contains(t, err.Error(), "another store")
	f, err = Open(other)
	require.NoError(t, err)
	_, ok := f.StoreComplete()
	require.True(t, ok)
	require.Equal(t, testMeta().StoreID, f.Meta().StoreID)
	require.NoError(t, f.Close())

	held := filepath.Join(dir, "held.db")
	f, err = Create(held, testMeta())
	require.NoError(t, err)
	require.NoError(t, f.MarkStoreComplete(time.Now()))
	_, err = Adopt(held, testMeta())
	require.ErrorIs(t, err, ErrLocked)
	require.True(t, !errors.Is(err, ErrNoCopy))
	require.NoError(t, f.Close())
}

func TestResetStoreClearsTheCopyMarks(t *testing.T) {
	ctx := context.Background()
	f := newCopyFile(t)
	require.NoError(t, f.ApplyChanges(ctx, "organization", []Change{{Tuple: copyTuple("user:a", "o:1")}}, "tok1"))
	require.NoError(t, f.ApplyChanges(ctx, "", nil, "tok0"))
	require.NoError(t, f.Remember("store.writes", "7"))
	require.NoError(t, f.MarkStoreRead(time.Now(), 1, 1))
	require.NoError(t, f.MarkStoreComplete(time.Now()))
	require.NoError(t, f.ResetStore(ctx))

	require.Equal(t, 0, len(storeIDs(t, f)))
	require.Equal(t, "", f.Position("organization"))
	require.Equal(t, "", f.Position(""))
	_, ok := f.StoreComplete()
	require.True(t, !ok)
	_, _, _, readOK := f.StoreRead()
	require.True(t, !readOK)
	require.Equal(t, "7", f.Recall("store.writes"))
}

func TestCorrectStore(t *testing.T) {
	ctx := context.Background()
	f := newCopyFile(t)
	a, b := copyTuple("user:a", "o:1"), copyTuple("user:b", "o:1")
	require.NoError(t, f.AddStore(ctx, []language.Tuple{a, b}))

	a2 := a
	a2.Condition = "cond"
	require.NoError(t, f.CorrectStore(ctx, []language.Tuple{a2}, []string{snapshot.Identity(b)}))

	require.NoError(t, f.AddDesired(ctx, a))
	c, err := f.Compare(ctx, nil, nil)
	require.NoError(t, err)
	require.Equal(t, Counts{Desired: 1, Changed: 1}, c)
	require.Equal(t, 1, len(storeIDs(t, f)))
}

func TestStoreCountCountsTheCopy(t *testing.T) {
	f := newCopyFile(t)
	a, b := copyTuple("user:a", "organization:o"), copyTuple("user:b", "organization:o")
	require.NoError(t, f.ApplyChanges(context.Background(), "organization", []Change{{Tuple: a}, {Tuple: b}, {Tuple: a, Delete: true}}, "t"))
	n, err := f.StoreCount()
	require.NoError(t, err)
	require.Equal(t, 1, n)
}
