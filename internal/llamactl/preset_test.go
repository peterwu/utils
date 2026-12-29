package llamactl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestPreset(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "models.ini")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPresetSectionNamesAndReadMissing(t *testing.T) {
	lines := []string{
		"# comment",
		"[*]",
		"parallel = 2",
		"",
		"  [ model-a ]  ",
		"ctx-size = 4096",
		"[model-b]",
		"; trailing",
	}
	got := sectionNames(lines)
	if len(got) != 2 || got[0] != "model-a" ||
		got[1] != "model-b" {
		t.Errorf("sectionNames = %#v, want [model-a model-b]", got)
	}
	missing := filepath.Join(t.TempDir(), "nope.ini")
	gotLines, err := readPresetLines(missing)
	if err != nil || len(gotLines) != 0 {
		t.Errorf("read missing = %#v, %v; want empty", gotLines, err)
	}
}

func TestPresetAppendWritesAndRejectsDuplicate(t *testing.T) {
	path := writeTestPreset(t, "[*]\nparallel = 2\n\n\n")
	a, out, _ := testApp()
	err := a.appendSection(path, "org/model:Q4_0",
		"[org/model:Q4_0]\nctx-size = 4096")
	if err != nil {
		t.Fatal(err)
	}
	wantContent := "[*]\nparallel = 2\n\n" +
		"[org/model:Q4_0]\nctx-size = 4096\n"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != wantContent {
		t.Errorf("content:\ngot  %q\nwant %q", data, wantContent)
	}
	wantOut := "appended [org/model:Q4_0] to " + path + "\n"
	if out.String() != wantOut {
		t.Errorf("stdout = %q, want %q", out.String(), wantOut)
	}

	a, out, _ = testApp()
	err = a.appendSection(path, "org/model:Q4_0", "[x]")
	wantErr := "[org/model:Q4_0] already exists in " + path +
		"; edit the section manually"
	if err == nil || err.Error() != wantErr {
		t.Fatalf("err = %v, want %q", err, wantErr)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty", out.String())
	}
}

func TestPresetRemoveSection(t *testing.T) {
	content := "# global\n[*]\nparallel = 2\n\n" +
		"[org/model-a:Q4_0]\nctx-size = 4096\n\n" +
		"# comment for next\n" +
		"[org/model-b:Q8_0]\nctx-size = 8192\n"
	path := writeTestPreset(t, content)
	a, out, _ := testApp()
	if err := a.removeSection(path, "org/model-a:Q4_0"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "# global\n[*]\nparallel = 2\n\n\n" +
		"# comment for next\n" +
		"[org/model-b:Q8_0]\nctx-size = 8192\n"
	if string(data) != want {
		t.Errorf("content:\ngot  %q\nwant %q", data, want)
	}
	wantOut := "removed [org/model-a:Q4_0] from " + path + "\n"
	if out.String() != wantOut {
		t.Errorf("stdout = %q, want %q", out.String(), wantOut)
	}
}

func TestPresetRemoveFirstAndErrors(t *testing.T) {
	path := writeTestPreset(t,
		"[org/model:Q4_0]\nctx-size = 4096\n\n\n")
	a, out, _ := testApp()
	if err := a.removeSection(path, "org/model:Q4_0"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "\n" {
		t.Errorf("content = %q, want newline", data)
	}
	wantOut := "removed [org/model:Q4_0] from " + path + "\n"
	if out.String() != wantOut {
		t.Errorf("stdout = %q, want %q", out.String(), wantOut)
	}

	err = a.removeSection(path, "*")
	if err == nil ||
		err.Error() != "the global [*] section cannot be removed" {
		t.Fatalf("global err = %v", err)
	}
	err = a.removeSection(path, "missing")
	want := "[missing] not found in " + path
	if err == nil || err.Error() != want {
		t.Fatalf("missing err = %v, want %q", err, want)
	}
}

func TestPresetBuildSection(t *testing.T) {
	found := &foundFiles{
		Main:   "/cache/model.gguf",
		Mmproj: "/cache/mmproj.gguf",
		Dflash: "/cache/dflash.gguf",
		Mtp:    "/cache/mtp.gguf",
	}
	cases := []struct {
		name     string
		draft    string
		explicit bool
		want     string
	}{
		{
			name:  "minimal",
			want:  "[org/m:Q4_0]\nctx-size = 4096",
			draft: "",
		},
		{
			name:  "dflash minimal",
			draft: "dflash",
			want: "[org/m:Q4_0]\nctx-size = 4096\n" +
				"spec-type = draft-dflash\n" +
				"spec-draft-n-max = 7",
		},
		{
			name:     "dflash explicit",
			draft:    "dflash",
			explicit: true,
			want: "[org/m:Q4_0]\n" +
				"model = /cache/model.gguf\n" +
				"mmproj = /cache/mmproj.gguf\n" +
				"ctx-size = 4096\n" +
				"spec-type = draft-dflash\n" +
				"spec-draft-model = /cache/dflash.gguf\n" +
				"spec-draft-n-max = 7",
		},
		{
			name:     "mtp explicit",
			draft:    "mtp",
			explicit: true,
			want: "[org/m:Q4_0]\n" +
				"model = /cache/model.gguf\n" +
				"mmproj = /cache/mmproj.gguf\n" +
				"ctx-size = 8192\n" +
				"spec-type = draft-mtp\n" +
				"spec-draft-model = /cache/mtp.gguf\n" +
				"spec-draft-n-max = 3",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := 4096
			if tc.name == "mtp explicit" {
				ctx = 8192
			}
			got := buildSection("org/m:Q4_0", ctx, tc.draft,
				found, tc.explicit)
			if got != tc.want {
				t.Errorf("section:\ngot  %q\nwant %q", got,
					tc.want)
			}
		})
	}
}

func TestExistingSectionForAndEnsureAbsent(t *testing.T) {
	path := writeTestPreset(t,
		"* = ignored\n[org/Repo:q4_k_m]\nctx-size = 1\n"+
			"[no-colon]\n")
	dup, err := existingSectionFor(path, "org/Repo", "Q4_K_M")
	if err != nil {
		t.Fatal(err)
	}
	if dup != "org/Repo:q4_k_m" {
		t.Errorf("duplicate = %q, want org/Repo:q4_k_m", dup)
	}
	dup, err = existingSectionFor(path, "org/repo", "Q4_K_M")
	if err != nil || dup != "" {
		t.Errorf("case-sensitive repo dup = %q, %v", dup, err)
	}
	err = ensureSectionAbsent(path, "org/Repo:q4_k_m")
	want := "[org/Repo:q4_k_m] already exists in " + path +
		"; edit the section manually"
	if err == nil || err.Error() != want {
		t.Fatalf("ensure err = %v, want %q", err, want)
	}
	if err := ensureSectionAbsent(path, "new/model"); err != nil {
		t.Errorf("unexpected ensure error: %v", err)
	}
}

func TestSidecarWeightsMib(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.gguf")
	mmproj := filepath.Join(dir, "mmproj.gguf")
	if err := os.WriteFile(main, []byte("1234"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mmproj,
		[]byte(strings.Repeat("x", 1024*1024)), 0o600); err != nil {
		t.Fatal(err)
	}
	got := sidecarWeightsMib(&foundFiles{
		Main: main, Mmproj: mmproj,
	})
	if got != 1 {
		t.Errorf("sidecar weights = %v, want 1", got)
	}
}
