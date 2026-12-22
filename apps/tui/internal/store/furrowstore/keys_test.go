package furrowstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// tagPaths is every key path typ decodes: "progress.finished" for a key of a
// nested object, arrays looked through.
func tagPaths(typ reflect.Type, prefix string, into map[string]bool) {
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct || typ == reflect.TypeFor[time.Time]() {
		return
	}
	for i := range typ.NumField() {
		f := typ.Field(i)
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		into[prefix+tag] = true
		tagPaths(f.Type, prefix+tag+".", into)
	}
}

// keyPaths is every key path v holds, spelled as tagPaths spells them.
func keyPaths(v any, prefix string, into map[string]bool) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			keyPaths(e, prefix, into)
		}
	case map[string]any:
		for k, e := range x {
			into[prefix+k] = true
			keyPaths(e, prefix+k+".", into)
		}
	}
}

// Every key the adapter decodes is a key furrow prints. encoding/json gives a
// key that is not there its zero value and no error, so a renamed key reads as
// an empty board, a box that is never stuck, a sweep with nothing to do. The
// tests beside this one hold the values; this one holds the names, all of them,
// so a key added to a decode struct is covered with no assertion of its own.
//
// except names the keys a reply leaves out by design, each with the reason.
//
// bite-exempt: execs a real furrow binary and always skips where furrow is not
// on PATH — which is CI's bite job, so the gate can never judge it there
func TestContractFurrowPrintsEveryKeyTheAdapterReads(t *testing.T) {
	_, dir := newLabProvider(t)
	furrow := func(args ...string) []byte { t.Helper(); return lab(t, dir, "furrow", args...) }

	// One board that makes every optional key appear in some row.
	first := labEpic(t, dir, "先の箱", "lab/lab")
	box := labEpic(t, dir, "後の箱", "lab/lab")
	furrow("epic", "set", box, "--add-dep", first, "--goal", "目標", "--add-label", "l", "--meta", "k=v", "--pinned=true")
	waiting := labEpic(t, dir, "待つ箱", "lab/lab")
	labAdd(t, dir, "寝かせる一枚", "-e", waiting, "--due", "2199-01-02", "--lane", "waiting")
	dep := labAdd(t, dir, "先の一枚")
	full := labAdd(t, dir, "全部入り", "-e", box, "--value", "4", "--effort", "2", "-l", "l", "--dep", dep,
		"--ref", "a.go:1", "--check", "項目", "--due", "2026-10-01", "--repeat", "weekly")
	labAdd(t, dir, "言及する一枚", "--body", "see [["+full+"]]")
	labAdd(t, dir, "全部入りを待つ一枚", "--dep", full)
	png := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(png, []byte("\x89PNG\r\n\x1a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	furrow("attach", full, png)
	assets, err := filepath.Glob(filepath.Join(dir, ".furrow", "bodies", "assets", full+"-*"))
	if err != nil || len(assets) != 1 {
		t.Fatalf("attach left %v (%v), want one asset", assets, err)
	}
	labAdd(t, dir, "同じ画像を見せる一枚", "--body", "![shot](assets/"+filepath.Base(assets[0])+")")

	board := furrow("board", "--json")
	ls := furrow("ls", "--all-repos", "--all", "--json")
	epics := furrow("epic", "ls", "--all-repos", "--all", "--json")
	revisit := furrow("revisit", "--all-repos", "--json")
	rm := furrow("rm", "--json", "--force", "--", full)
	epicRm := furrow("epic", "rm", "--json", "--force", "--", first)
	epicRmMembers := furrow("epic", "rm", "--json", "--force", "--", box)

	// The writes, last: a respace, both closes of a series, the slot's two exits.
	a, b, c := labAdd(t, dir, "a", "--lane", "ready"), labAdd(t, dir, "b", "--lane", "ready"), labAdd(t, dir, "c", "--lane", "ready")
	furrow("set", a, "-p", "100")
	furrow("set", b, "-p", "101")
	respace := furrow("set", c, "--lane", "ready", "--after", a, "--json")
	done := furrow("done", full, "--json")
	var envs []setEnvelope
	if err := json.Unmarshal(done, &envs); err != nil || seriesOf(envs) == nil {
		t.Fatalf("done on a repeating task answered no series: %v %s", err, done)
	}
	move := furrow("set", seriesOf(envs).Created, "--lane", "done", "--json")
	furrow("epic", "activate", first)
	furrow("epic", "deactivate", first)
	furrow("epic", "activate", box)
	deactivate := furrow("epic", "deactivate", box, "--json")
	labAdd(t, dir, "残る一枚", "-e", box)
	epicDone := furrow("epic", "done", box, "--json")

	aged := labAdd(t, dir, "古い一枚", "-e", first, "--value", "1", "--effort", "1", "--due", "2026-10-01", "--check", "項目")
	labClose(t, dir, aged, 60)
	odd := filepath.Join(dir, ".furrow", "tasks", a+".json")
	raw, err := os.ReadFile(odd) //nolint:gosec // the test's own tempdir
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(odd, []byte(strings.Replace(string(raw), "{", "{\n  \"zz_unknown\": 1,", 1)), 0o600); err != nil { //nolint:gosec // the test's own tempdir
		t.Fatal(err)
	}
	archive := furrow("archive", "--all-repos", "--json")
	tidy := furrow("tidy", "--json")
	furrow("archive", "--yes", "--json", "--", aged)
	archived := furrow("ls", "--all-repos", "--archived", "--json")

	const closedRow = "repeat repeat_anchor" // a close hands the rule on
	const epicRow = "epics.progress epics.progress.finished epics.progress.total epics.stuck epics.open_deps " +
		"epics.waiting epics.waiting.until epics.waiting.task" // derived for `epic ls` alone
	for _, tc := range []struct {
		what    string
		into    any
		except  string
		replies [][]byte
	}{
		{"board", boardJSON{}, "", [][]byte{board}},
		{"ls", []taskJSON{}, "", [][]byte{ls}},
		{"ls --archived", []taskJSON{}, closedRow, [][]byte{archived}},
		{"epic ls", []epicJSON{}, "", [][]byte{epics}},
		{"set", []setEnvelope{}, "", [][]byte{respace, move}},
		{"done", []setEnvelope{}, "renumbered renumbered.id", [][]byte{done}}, // a close moves nobody else
		{"revisit", []revisitRow{}, "", [][]byte{revisit}},
		{"archive", archiveJSON{}, "tasks.repeat tasks.repeat_anchor", [][]byte{archive}},
		{"tidy", tidyJSON{}, "", [][]byte{tidy}},
		// A box has no assets and a task no members, so each verb leaves the
		// other's half empty.
		{"rm", rmJSON{}, "epics references.members.task references.members.epic references.epic_deps.from references.epic_deps.to", [][]byte{rm}},
		{"epic rm", rmJSON{}, epicRow + " tasks assets.kept.name assets.kept.held_by references.deps.from references.deps.to references.links.from references.links.to", [][]byte{epicRm, epicRmMembers}},
		{"epic deactivate", epicEnvelope{}, "open_members", [][]byte{deactivate}},
		{"epic done", epicEnvelope{}, "", [][]byte{epicDone}},
	} {
		typ := reflect.TypeOf(tc.into)
		want, got := map[string]bool{}, map[string]bool{}
		tagPaths(typ, "", want)
		for _, raw := range tc.replies {
			var v any
			if err := json.Unmarshal(raw, &v); err != nil {
				t.Fatalf("%s: %v\n%s", tc.what, err, raw)
			}
			keyPaths(v, "", got)
			if err := json.Unmarshal(raw, reflect.New(typ).Interface()); err != nil {
				t.Errorf("%s: a value changed its type: %v", tc.what, err)
			}
		}
		except := strings.Fields(tc.except)
		var missing []string
		for path := range want {
			// An excepted parent excepts what it holds.
			if got[path] || slices.ContainsFunc(except, func(e string) bool { return path == e || strings.HasPrefix(path, e+".") }) {
				continue
			}
			missing = append(missing, path)
		}
		slices.Sort(missing)
		if len(missing) > 0 {
			t.Errorf("furrow %s prints no %s — the adapter reads each as a zero value, with no error", tc.what, strings.Join(missing, ", "))
		}
		for _, e := range except {
			if got[e] {
				t.Errorf("furrow %s prints %s: drop the exception", tc.what, e)
			}
		}
	}
}
