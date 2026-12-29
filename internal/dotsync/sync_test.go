package dotsync

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRunSyncStatus(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	configPath := filepath.Join(repo, "dotsync", "dotsync.ini")
	writeTestFile(t, configPath,
		"[all]\n"+
			"same = ~/same\n"+
			"pushme = ~/pushme\n"+
			"pullme = ~/pullme\n"+
			"conflict = ~/conflict\n"+
			"masked = ~/masked\n", 0644)
	writeTestFile(t, filepath.Join(repo, "same"), "same\n", 0644)
	writeTestFile(t, filepath.Join(home, "same"), "same\n", 0644)
	writeTestFile(t, filepath.Join(repo, "pushme"), "push\n", 0644)
	writeTestFile(t, filepath.Join(repo, "pullme"), "repo\n", 0644)
	writeTestFile(t, filepath.Join(home, "pullme"), "sys\n", 0644)
	writeTestFile(t, filepath.Join(repo, "conflict"), "r\n", 0644)
	writeTestFile(t, filepath.Join(home, "conflict"), "s\n", 0644)
	writeTestFile(t, filepath.Join(repo, "masked"), "m\n", 0644)
	writeTestFile(t, filepath.Join(home, "masked"), "m2\n", 0644)
	ctx := makeTestCtx(t, home, repo, configPath)
	writeTestFile(t, ctx.masksPath, "[\"masked\", \"unused\"]\n", 0644)
	rDigest, _ := digestValue(filepath.Join(repo, "pullme"))
	if err := saveState(ctx, map[string]any{
		filepath.Join(home, "pullme"):   rDigest,
		filepath.Join(home, "conflict"): "old",
	}); err != nil {
		t.Fatal(err)
	}

	a, out, errBuf := newTestApp()
	err := runSync(a, ctx, &command{name: "status"})
	if err != nil {
		t.Fatal(err)
	}
	want := "conflicted      conflict <-> " +
		filepath.Join(home, "conflict") + "\n" +
		"masked          masked <-> " +
		filepath.Join(home, "masked") + "\n" +
		"system-changed  pullme <-> " +
		filepath.Join(home, "pullme") + "\n" +
		"missing         pushme <-> " +
		filepath.Join(home, "pushme") + "\n" +
		"masked (unused) unused\n"
	if out.String() != want || errBuf.String() != "" {
		t.Errorf("out = %q\nwant %q\nerr = %q",
			out.String(), want, errBuf.String())
	}
	state, err := loadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	gotDigest, ok := digestValue(filepath.Join(repo, "same"))
	if !ok {
		t.Fatal("missing digest")
	}
	if state[filepath.Join(home, "same")] != gotDigest {
		t.Errorf("state same = %#v", state)
	}
}

func TestRunSyncPushAndPull(t *testing.T) {
	for _, tc := range []struct {
		name         string
		buildCmd     func() *command
		wantOutParts []string
	}{
		{
			name: "push dry run force",
			buildCmd: func() *command {
				return &command{name: "push", dryRun: true,
					force: true}
			},
			wantOutParts: []string{
				"would copy",
				"0 copied, 0 skipped\n",
			},
		},
		{
			name: "push without force",
			buildCmd: func() *command {
				return &command{name: "push"}
			},
			wantOutParts: []string{
				"skip conflicted      conflict",
				"skip system-changed  pullme",
				"1 copied, 2 skipped\n",
			},
		},
		{
			name: "pull without force",
			buildCmd: func() *command {
				return &command{name: "pull"}
			},
			wantOutParts: []string{
				"skip conflicted      conflict",
				"skip missing         pushme",
				"1 copied, 2 skipped\n",
			},
		},
		{
			name: "pull filter",
			buildCmd: func() *command {
				return &command{name: "pull",
					filter: []string{"pullme"}}
			},
			wantOutParts: []string{
				"1 copied, 0 skipped\n",
			},
		},
		{
			name: "push exclude",
			buildCmd: func() *command {
				return &command{name: "push",
					exclude: []string{"pushme", "pullme"}}
			},
			wantOutParts: []string{
				"0 copied, 1 skipped\n",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			home := filepath.Join(dir, "home")
			repo := filepath.Join(dir, "repo")
			configPath := filepath.Join(repo, "dotsync",
				"dotsync.ini")
			writeTestFile(t, configPath,
				"[all]\n"+
					"same = ~/same\n"+
					"pushme = ~/pushme\n"+
					"pullme = ~/pullme\n"+
					"conflict = ~/conflict\n", 0644)
			writeTestFile(t, filepath.Join(repo, "same"),
				"same\n", 0644)
			writeTestFile(t, filepath.Join(home, "same"),
				"same\n", 0644)
			writeTestFile(t, filepath.Join(repo, "pushme"),
				"push\n", 0644)
			writeTestFile(t, filepath.Join(repo, "pullme"),
				"repo\n", 0644)
			writeTestFile(t, filepath.Join(home, "pullme"),
				"sys\n", 0644)
			writeTestFile(t, filepath.Join(repo, "conflict"),
				"r\n", 0644)
			writeTestFile(t, filepath.Join(home, "conflict"),
				"s\n", 0644)
			ctx := makeTestCtx(t, home, repo, configPath)
			rDigest, _ := digestValue(
				filepath.Join(repo, "pullme"))
			if err := saveState(ctx, map[string]any{
				filepath.Join(home, "pullme"):   rDigest,
				filepath.Join(home, "conflict"): "old",
			}); err != nil {
				t.Fatal(err)
			}
			a, out, errBuf := newTestApp()
			cmd := tc.buildCmd()
			if err := runSync(a, ctx, cmd); err != nil {
				t.Fatal(err)
			}
			if errBuf.String() != "" {
				t.Errorf("stderr = %q", errBuf.String())
			}
			got := out.String()
			for _, part := range tc.wantOutParts {
				if !strings.Contains(got, part) {
					t.Errorf("out %q missing %q", got, part)
				}
			}
			state, err := loadState(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "push without force" {
				if got := mustRead(t,
					filepath.Join(home, "pushme")); got !=
					"push\n" {
					t.Errorf("pushme = %q", got)
				}
				if state[filepath.Join(home, "pushme")] ==
					nil {
					t.Errorf("pushme state missing: %#v",
						state)
				}
			}
			if tc.name == "pull filter" {
				if got := mustRead(t,
					filepath.Join(repo, "pullme")); got !=
					"sys\n" {
					t.Errorf("pullme repo = %q", got)
				}
				if got := mustRead(t,
					filepath.Join(repo, "conflict")); got != "r\n" {
					t.Errorf("conflict changed: %q", got)
				}
			}
			if tc.name == "push dry run force" {
				if lexists(filepath.Join(home, "pushme")) {
					t.Error("dry run wrote pushme")
				}
				if state[filepath.Join(home, "pushme")] !=
					nil {
					t.Errorf("dry run wrote state: %#v", state)
				}
			}
		})
	}
}
