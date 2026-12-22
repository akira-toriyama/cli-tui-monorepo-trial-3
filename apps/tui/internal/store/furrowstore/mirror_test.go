package furrowstore

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/akira-toriyama/cli-tui-monorepo-trial-3/apps/tui/internal/board"
)

// The rules internal/board copies from furrow, held to furrow: one input goes
// to the copy and to the binary, and the two answers must be one. A copy that
// drifts changes no key, so nothing else in the suite sees it. A table holds
// the spellings it lists; a spelling furrow starts to accept is not in it.

// bite-exempt: execs a real furrow binary and always skips where furrow is not
// on PATH — which is CI's bite job, so the gate can never judge it there
func TestContractParseDueAnswersAsFurrowDoes(t *testing.T) {
	for _, zone := range []string{
		"America/Santiago", // has no midnight on 2026-09-06
		"Nowhere/Nothing",  // no such zone: furrow warns and reads the process zone
	} {
		t.Run(zone, func(t *testing.T) {
			p, dir := newLabProvider(t)
			t.Cleanup(board.SetClock(nil, func() *time.Location { return nil }))
			t.Cleanup(func() { board.SetZone(nil) })
			cfg := filepath.Join(dir, ".furrow", "config.toml")
			raw, err := os.ReadFile(cfg) //nolint:gosec // the test's own tempdir
			if err != nil {
				t.Fatal(err)
			}
			// By hand: `config set` refuses a zone it cannot load.
			set := strings.Replace(string(raw), "\n[due]\n", "\n[due]\ntimezone = \""+zone+"\"\n", 1)
			if set == string(raw) {
				t.Fatalf("no [due] table in the shipped config to write %s under", zone)
			}
			if err := os.WriteFile(cfg, []byte(set), 0o600); err != nil { //nolint:gosec // the test's own tempdir
				t.Fatal(err)
			}
			id := labAdd(t, dir, "締切の対象")
			for _, s := range []string{
				"2026-10-02", "2026-09-06",
				"2026-10-02T10:30", "2026-10-02T10:30:15", "2026-10-02 10:30", "2026-10-02 10:30:15",
				"2026-10-02T10:30:00+09:00",
				"+1d", "+2h", "-30m", "+1w",
				"tomorrow", "2026-13-01", "10-02", "2026/10/02", "+1", "+1y", "++7d", "+999999999d",
			} {
				ferr := p.PersistFields(id, board.FieldPatch{Due: &s})
				if err := p.Reload(); err != nil {
					t.Fatal(err)
				}
				got, rerr := board.ParseDue(s)
				if (ferr == nil) != (rerr == nil) {
					t.Errorf("--due %q: furrow says %v, ParseDue says %v", s, ferr, rerr)
					continue
				}
				var slack time.Duration
				if s[0] == '+' || s[0] == '-' {
					slack = time.Minute // an offset is taken from each caller's own now
				}
				if want := p.Board().Task(id).Due; ferr == nil && got.Sub(want).Abs() > slack {
					t.Errorf("--due %q: furrow binds %s, ParseDue %s", s, want, got)
				}
			}
		})
	}
}

// What the board refuses before a write is queued is what furrow would refuse.
// A copy that is stricter than furrow makes a form unreachable from the UI.
//
// bite-exempt: execs a real furrow binary and always skips where furrow is not
// on PATH — which is CI's bite job, so the gate can never judge it there
func TestContractTheRefusalsRidgeCopiesAreFurrows(t *testing.T) {
	p, dir := newLabProvider(t)
	id := labAdd(t, dir, "断られる対象")
	other := labAdd(t, dir, "もう一枚")
	box := labEpic(t, dir, "箱", "lab/lab")
	for _, tc := range []struct {
		copied string
		argv   []string
	}{
		{"SetFields: an empty title", []string{"set", id, "--title="}},
		{"SetFields: a blank title", []string{"set", id, "--title= "}},
		{"validateRef: an empty ref", []string{"set", id, "--add-ref", ""}},
		{"CheckAdd: an empty item", []string{"check", id, "--add", " "}},
		{"DepAdd: a task waiting on itself", []string{"set", id, "--add-dep=" + id}},
		{"AppendNote: an empty note", []string{"note", id, "--", " "}},
		{"AppendNote: a note of -", []string{"note", id, "--", "-"}},
		{"EpicPatch.Empty: no change", []string{"epic", "set", box}},
		{"AddOptions.Validate: a draft with a repo", []string{"add", "--json", "--draft", "-r", "lab/lab", "--", "x"}},
		{"AddOptions.Validate: a quote in --dep", []string{"add", "--json", "--dep", `"` + id, "--", "x"}},
	} {
		if _, err := p.c.run("refusal", tc.argv...); err == nil {
			t.Errorf("%s: furrow took `furrow %s`", tc.copied, strings.Join(tc.argv, " "))
		}
	}
	if _, err := p.c.runStdin("refusal", []byte(" \n"), "edit", id, "--body", "-"); err == nil {
		t.Error("SetBody: furrow took a blank body")
	}
	// The comma: --dep is a CSV flag, so the copy refuses an id holding one.
	two, err := p.Add("二つ待つ", board.AddOptions{Repo: "lab/lab", Deps: []string{id, other}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.c.run("add", "add", "--json", "-r", "lab/lab", "--dep", id+","+other, "--", "コンマで二つ待つ")
	if err != nil {
		t.Fatalf("--dep a,b must split: %v", err)
	}
	csv, err := decodeAddReply("furrow add", out)
	if err != nil {
		t.Fatal(err)
	}
	// 1..5 is the scale; the copy refuses what furrow clamps.
	six := 6
	if err := p.PersistFields(id, board.FieldPatch{Value: &six}); err != nil {
		t.Fatal(err)
	}
	if err := p.Reload(); err != nil {
		t.Fatal(err)
	}
	b := p.Board()
	if x, y := b.Task(two).Deps, b.Task(csv).Deps; !slices.Equal(x, y) {
		t.Errorf("--dep a,b gave %v, --dep a --dep b gave %v", y, x)
	}
	if v := b.Task(id).Value; v != 5 {
		t.Errorf("--value 6 stored %d, want the clamp to 5 the estimate check is written against", v)
	}
}

// The order in a lane, the two dep verdicts, and what a close and a reopen
// stamp: the copy's answer over the board furrow serves is furrow's answer.
//
// bite-exempt: execs a real furrow binary and always skips where furrow is not
// on PATH — which is CI's bite job, so the gate can never judge it there
func TestContractTheBoardsVerdictsAreFurrows(t *testing.T) {
	p, dir := newLabProvider(t)
	blocker := labAdd(t, dir, "先の一枚", "--lane", "ready")
	labAdd(t, dir, "待つ一枚", "--lane", "ready", "--dep", blocker)
	fin := labAdd(t, dir, "済んだ一枚", "--lane", "ready")
	labAdd(t, dir, "待ち終えた一枚", "--lane", "ready", "--dep", fin)
	labAdd(t, dir, "next でない lane の一枚", "--lane", "backlog")
	lost := labAdd(t, dir, "無い相手を待つ一枚", "--lane", "ready", "--dep", blocker)
	shard := filepath.Join(dir, ".furrow", "tasks", lost+".json")
	raw, err := os.ReadFile(shard) //nolint:gosec // the test's own tempdir
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shard, []byte(strings.ReplaceAll(string(raw), blocker, "t-gone0")), 0o600); err != nil { //nolint:gosec // the test's own tempdir
		t.Fatal(err)
	}
	// Four on one priority: the tie falls to the id.
	for range 4 {
		lab(t, dir, "furrow", "set", labAdd(t, dir, "同じ順位"), "--lane", "ready", "-p", "500")
	}

	mirror := func() *board.Board {
		t.Helper()
		if err := p.Reload(); err != nil {
			t.Fatal(err)
		}
		return p.Board()
	}
	same := func(when string) {
		t.Helper()
		b := mirror()
		for _, l := range b.Lanes() {
			var got []string
			for _, x := range b.LaneTasks(l.Name) {
				got = append(got, x.ID)
			}
			if want := labLaneOrder(t, dir, l.Name); !slices.Equal(got, want) {
				t.Errorf("%s: lane %s reads %v, furrow orders %v", when, l.Name, got, want)
			}
		}
		g := board.NewGraph(b)
		for q, verdict := range map[string]func(string) bool{
			"is:actionable": g.Actionable,
			"is:blocked":    func(id string) bool { return len(g.BlockedBy(id)) > 0 },
		} {
			want, err := p.Query(q)
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range b.Tasks() {
				if verdict(x.ID) != slices.Contains(want, x.ID) {
					t.Errorf("%s: %s: the graph says %v for %q, furrow lists %v", when, q, verdict(x.ID), x.Title, want)
				}
			}
		}
	}
	same("seeded")

	// One gesture applied to the copy, then to furrow: the lane reads the same.
	closeIt := func(id string) {
		t.Helper()
		b := mirror()
		if err := b.Close(id); err != nil {
			t.Fatal(err)
		}
		want := *b.Task(id)
		if _, err := p.PersistDone(id); err != nil {
			t.Fatal(err)
		}
		got := mirror().Task(id)
		if got.Status != want.Status || got.Priority != want.Priority || got.Closed.IsZero() != want.Closed.IsZero() {
			t.Errorf("close: the board shows lane %s priority %d, furrow wrote lane %s priority %d", want.Status, want.Priority, got.Status, got.Priority)
		}
	}
	closeIt(fin)
	same("after a close")
	if _, err := p.PersistMove(fin, "backlog", "", ""); err != nil {
		t.Fatal(err)
	}
	if x := mirror().Task(fin); !x.Closed.IsZero() {
		t.Errorf("a reopened task keeps closed = %v; the board clears it", x.Closed)
	}
	same("after a reopen")
}

// The one error kind the adapter branches on. A conflict's paths go ahead of
// the prose only when the kind and details.paths are spelled as furrow spells
// them; either renamed, the status line silently loses the paths.
//
// bite-exempt: execs a real furrow binary and always skips where furrow is not
// on PATH — which is CI's bite job, so the gate can never judge it there
func TestContractASyncConflictNamesItsPaths(t *testing.T) {
	p, dir := newLabProvider(t)
	remote, other := t.TempDir(), filepath.Join(t.TempDir(), "other")
	lab(t, dir, "git", "init", "-q", "--bare", remote)
	identity := func(at string) {
		t.Helper()
		lab(t, at, "git", "config", "user.email", "lab@example.com")
		lab(t, at, "git", "config", "user.name", "lab")
	}
	identity(dir)
	id := labAdd(t, dir, "両側で書き直す一枚")
	lab(t, dir, "git", "remote", "add", "origin", remote)
	lab(t, dir, "git", "add", "-A")
	lab(t, dir, "git", "commit", "-q", "-m", "init")
	lab(t, dir, "git", "push", "-q", "-u", "origin", "HEAD")

	lab(t, dir, "git", "clone", "-q", remote, other)
	identity(other)
	// A title, not a body: bodies merge by union and never conflict.
	lab(t, other, "furrow", "set", id, "--title", "向こうの題")
	lab(t, other, "git", "commit", "-q", "-am", "theirs")
	lab(t, other, "git", "push", "-q")

	ours := "こちらの題"
	if err := p.PersistFields(id, board.FieldPatch{Title: &ours}); err != nil {
		t.Fatal(err)
	}
	_, err := p.Sync()
	wantKind(t, err, "sync-conflict")
	if !strings.HasPrefix(err.Error(), "conflicted paths: .furrow/tasks/"+id+".json") {
		t.Errorf("the conflicted path must lead the message, got %q", err)
	}
}

// QTerm and QFields against furrow's lexer. A value spelled wrong is not
// always refused: `label:a,b` is a valid, broader query.
//
// bite-exempt: execs a real furrow binary and always skips where furrow is not
// on PATH — which is CI's bite job, so the gate can never judge it there
func TestContractTheQuerySpellingIsFurrows(t *testing.T) {
	p, dir := newLabProvider(t)
	// "needs" is what the value beside it would match, cut in two.
	labels := []string{"a", "needs", "needs review"}
	ids := map[string]string{}
	for _, l := range labels {
		id := labAdd(t, dir, "札つき")
		if err := p.PersistFields(id, board.FieldPatch{AddLabels: []string{l}}); err != nil {
			t.Fatalf("label %q: %v", l, err)
		}
		ids[l] = id
	}
	for _, l := range labels {
		got, err := p.Query(board.QTerm("label", l))
		if err != nil || !slices.Equal(got, []string{ids[l]}) {
			t.Errorf("%s lists %v (%v), want only the task labelled %q", board.QTerm("label", l), got, err, l)
		}
	}
	for _, sep := range []string{" ", "\t", "\r", "\n"} {
		q := "label:a" + sep + "lane:done"
		if n := len(board.QFields(q)); n != 2 {
			t.Errorf("QFields(%q) gives %d terms, want 2", q, n)
		}
		if got, err := p.Query(q); err != nil || len(got) != 0 {
			t.Errorf("%q lists %v (%v), want the AND of two terms: nothing", q, got, err)
		}
	}
}

// Every field of the two patches, set and then taken back: the flag for each
// exists, and the board's own SetFields leaves the task furrow leaves. A field
// a patch leaves out fails the test, so a new one cannot be forgotten.
//
// bite-exempt: execs a real furrow binary and always skips where furrow is not
// on PATH — which is CI's bite job, so the gate can never judge it there
func TestContractEveryPatchFieldReachesFurrow(t *testing.T) {
	p, dir := newLabProvider(t)
	id := labAdd(t, dir, "全部を書き換える一枚")
	box := labEpic(t, dir, "箱", "lab/lab")
	str := func(s string) *string { return &s }
	num := func(n int) *int { return &n }
	yes, no := true, false
	covered := func(what string, patches ...any) {
		t.Helper()
		for i := range reflect.TypeOf(patches[0]).NumField() {
			if !slices.ContainsFunc(patches, func(p any) bool { return !reflect.ValueOf(p).Field(i).IsZero() }) {
				t.Errorf("%s: no patch writes %s", what, reflect.TypeOf(patches[0]).Field(i).Name)
			}
		}
	}

	fields := []board.FieldPatch{
		{
			Title: str("-新しい題"), Value: num(4), Effort: num(2), Epic: str(box), Due: str("2199-01-02"), Repeat: str("FREQ=WEEKLY"),
			AddLabels: []string{"l"}, AddRepos: []string{"lab/other"}, AddRefs: []string{"a.go:1,2"},
		},
		{
			Value: num(0), Effort: num(0), Epic: str(""), Due: str(""), Repeat: str(""),
			RmLabels: []string{"l"}, RmRepos: []string{"lab/other"}, RmRefs: []string{"a.go:1,2"},
		},
	}
	covered("FieldPatch", fields[0], fields[1])
	for i, patch := range fields {
		if err := p.Reload(); err != nil {
			t.Fatal(err)
		}
		b := p.Board()
		if err := b.SetFields(id, patch); err != nil {
			t.Fatal(err)
		}
		want := *b.Task(id)
		if err := p.PersistFields(id, patch); err != nil {
			t.Fatalf("patch %d: %v", i, err)
		}
		if err := p.Reload(); err != nil {
			t.Fatal(err)
		}
		got := *p.Board().Task(id)
		// furrow retitles the body's heading too; the board shows it on reload.
		got.Body, got.Updated = want.Body, want.Updated
		for j := range reflect.TypeOf(got).NumField() {
			f := reflect.TypeOf(got).Field(j)
			x, y := reflect.ValueOf(got).Field(j), reflect.ValueOf(want).Field(j)
			empty := f.Type.Kind() == reflect.Slice && x.Len() == 0 && y.Len() == 0
			if !empty && !reflect.DeepEqual(x.Interface(), y.Interface()) {
				t.Errorf("patch %d: %s: furrow wrote %v, the board shows %v", i, f.Name, x, y)
			}
		}
	}

	epics := []board.EpicPatch{
		{
			Title: str("新しい箱"), Goal: str("目標"), Standing: &yes, Pinned: &yes,
			AddLabels: []string{"l"}, AddRepos: []string{"lab/other"}, SetMeta: map[string]string{"k": "v=1"},
		},
		{
			Goal: str(""), Standing: &no, Pinned: &no,
			RmLabels: []string{"l"}, RmRepos: []string{"lab/other"}, RmMeta: []string{"k"},
		},
	}
	covered("EpicPatch", epics[0], epics[1])
	for i, want := range []board.EpicInfo{
		{Title: "新しい箱", Goal: "目標", Standing: true, Pinned: true, Labels: []string{"l"}, Repos: []string{"lab/lab", "lab/other"}, Meta: map[string]string{"k": "v=1"}},
		{Title: "新しい箱", Repos: []string{"lab/lab"}},
	} {
		if err := p.EpicSet(box, epics[i]); err != nil {
			t.Fatalf("epic patch %d: %v", i, err)
		}
		if err := p.Reload(); err != nil {
			t.Fatal(err)
		}
		e := p.Board().Epic(box)
		if e.Title != want.Title || e.Goal != want.Goal || e.Standing != want.Standing || e.Pinned != want.Pinned ||
			!slices.Equal(e.Labels, want.Labels) || !slices.Equal(e.Repos, want.Repos) || !maps.Equal(e.Meta, want.Meta) {
			t.Errorf("epic patch %d: furrow serves %+v, want %+v", i, *e, want)
		}
	}
}
