package llamactl

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

func (a *app) hfCacheDir() string {
	for _, name := range []string{
		"LLAMA_CACHE", "HF_HUB_CACHE", "HUGGINGFACE_HUB_CACHE",
	} {
		if value := os.Getenv(name); value != "" {
			return expandUser(value)
		}
	}
	if hfHome := os.Getenv("HF_HOME"); hfHome != "" {
		return filepath.Join(expandUser(hfHome), "hub")
	}
	if xdg := os.Getenv("XDG_CACHE_HOME"); xdg != "" {
		return filepath.Join(expandUser(xdg), "huggingface", "hub")
	}
	return filepath.Join(homeDir(), ".cache", "huggingface", "hub")
}

func (a *app) hfSiblings(repo string) []string {
	url := "https://huggingface.co/api/models/" + repo
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		fmt.Fprintf(a.out, "note: could not query HF for %s (%v); "+
			"skipping sidecar download flags\n", repo, err)
		return nil
	}
	req.Header.Set("Accept", "application/json")
	if token := a.hfToken(); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintf(a.out, "note: could not query HF for %s (%v); "+
			"skipping sidecar download flags\n", repo, err)
		return nil
	}
	defer resp.Body.Close()
	data, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		fmt.Fprintf(a.out, "note: could not query HF for %s (%v); "+
			"skipping sidecar download flags\n", repo, readErr)
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		reason := strings.TrimPrefix(resp.Status,
			fmt.Sprintf("%d ", resp.StatusCode))
		err := &httpStatusError{
			code: resp.StatusCode, reason: reason,
		}
		fmt.Fprintf(a.out, "note: could not query HF for %s (%v); "+
			"skipping sidecar download flags\n", repo, err)
		return nil
	}
	var parsed struct {
		Siblings []struct {
			Rfilename string `json:"rfilename"`
		} `json:"siblings"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		fmt.Fprintf(a.out, "note: could not query HF for %s (%v); "+
			"skipping sidecar download flags\n", repo, err)
		return nil
	}
	names := make([]string, 0, len(parsed.Siblings))
	for _, sibling := range parsed.Siblings {
		names = append(names, sibling.Rfilename)
	}
	return names
}

func (a *app) downloadModel(repo, quant string,
	siblings []string) error {
	repoID := repo
	if quant != "" {
		repoID = repo + ":" + quant
	}
	args := []string{"download", "-hf", repoID}
	names := make([]string, len(siblings))
	for i, name := range siblings {
		names[i] = strings.ToLower(name)
	}
	if anyPrefix(names, "mtp-") {
		args = append(args, "--mtp")
	}
	if anyPrefix(names, "dflash-") {
		args = append(args, "--dflash")
	}
	fmt.Fprintf(a.out, "running: llama %s\n", strings.Join(args, " "))
	rc, err := runInteractive("llama", args, os.Stdin, a.out, a.err)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("`llama` not found on PATH")
		}
		return err
	}
	if rc != 0 {
		return fmt.Errorf("llama download failed with exit code %d", rc)
	}
	return nil
}

func anyPrefix(names []string, prefix string) bool {
	for _, name := range names {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

const quantPattern = `(?:IQ|TQ|Q|BF|FP|F|MXFP)\d+(?:_[A-Za-z0-9]+)*`

var (
	quantTagRE = regexp.MustCompile(
		`(?i)(?:^|[-_.])(` + quantPattern + `)$`)
	parentQuantRE = regexp.MustCompile(
		`(?i)^(?:` + quantPattern + `)$`)
	ggufExtRE = regexp.MustCompile(`(?i)\.gguf$`)
	shardRE   = regexp.MustCompile(`(?i)-\d{5}-of-\d{5}$`)
)

func tagFromName(name string) string {
	stem := ggufExtRE.ReplaceAllString(name, "")
	stem = shardRE.ReplaceAllString(stem, "")
	match := quantTagRE.FindStringSubmatch(stem)
	if match == nil {
		return ""
	}
	return strings.ToUpper(match[1])
}

func quantOf(rel string) string {
	parts := strings.Split(rel, "/")
	name := parts[len(parts)-1]
	if tag := tagFromName(name); tag != "" {
		return tag
	}
	for i := len(parts) - 2; i >= 0; i-- {
		if parentQuantRE.MatchString(parts[i]) {
			return strings.ToUpper(parts[i])
		}
	}
	return ""
}

func normTag(tag string) string {
	replacer := strings.NewReplacer("-", "", "_", "", ".", "")
	return strings.ToUpper(replacer.Replace(tag))
}

type foundFiles struct {
	Snapshot string
	Main     string
	Tag      string
	Mmproj   string
	Dflash   string
	Mtp      string
}

func findSnapshotFiles(a *app, repo, quant string) (*foundFiles, error) {
	repoDir := filepath.Join(a.hfCacheDir(),
		"models--"+strings.ReplaceAll(repo, "/", "--"))
	snapshots := filepath.Join(repoDir, "snapshots")
	if !dirExists(snapshots) {
		return nil, fmt.Errorf("no HF cache entry for %s (looked in %s)",
			repo, repoDir)
	}
	entries, err := os.ReadDir(snapshots)
	if err != nil {
		return nil, err
	}
	type snapInfo struct {
		path  string
		mtime time.Time
	}
	var snaps []snapInfo
	for _, entry := range entries {
		full := filepath.Join(snapshots, entry.Name())
		info, err := os.Stat(full)
		if err != nil || !info.IsDir() {
			continue
		}
		snaps = append(snaps, snapInfo{path: full,
			mtime: info.ModTime()})
	}
	sort.SliceStable(snaps, func(i, j int) bool {
		return snaps[i].mtime.After(snaps[j].mtime)
	})
	for _, snap := range snaps {
		ggufs, err := snapshotGGUFs(snap.path)
		if err != nil {
			return nil, err
		}
		mains := make([]string, 0, len(ggufs))
		for _, rel := range ggufs {
			base := strings.ToLower(path.Base(rel))
			if startsWithAny(base, sidecarPrefixes) {
				continue
			}
			mains = append(mains, rel)
		}
		if len(mains) == 0 {
			continue
		}
		if quant != "" {
			want := normTag(quant)
			filtered := make([]string, 0, len(mains))
			for _, rel := range mains {
				tag := quantOf(rel)
				if tag != "" && normTag(tag) == want {
					filtered = append(filtered, rel)
				}
			}
			if len(filtered) == 0 {
				continue
			}
			mains = filtered
		} else {
			tags := map[string]bool{}
			for _, rel := range mains {
				tags[quantOf(rel)] = true
			}
			if len(tags) > 1 {
				return nil, fmt.Errorf("multiple quantizations "+
					"cached for %s; specify one as %s:<QUANT>",
					repo, repo)
			}
		}
		sort.SliceStable(mains, func(i, j int) bool {
			return strings.ToLower(mains[i]) <
				strings.ToLower(mains[j])
		})
		mainRel := mains[0]
		sidecar := func(prefix string) string {
			for _, rel := range ggufs {
				base := strings.ToLower(path.Base(rel))
				if strings.HasPrefix(base, prefix) {
					return filepath.Join(snap.path,
						filepath.FromSlash(rel))
				}
			}
			return ""
		}
		return &foundFiles{
			Snapshot: snap.path,
			Main: filepath.Join(snap.path,
				filepath.FromSlash(mainRel)),
			Tag:    quantOf(mainRel),
			Mmproj: sidecar("mmproj"),
			Dflash: sidecar("dflash-"),
			Mtp:    sidecar("mtp-"),
		}, nil
	}
	suffix := ""
	if quant != "" {
		suffix = ":" + quant
	}
	return nil, fmt.Errorf("no cached GGUF for %s%s — download it "+
		"first (drop --skip-download)", repo, suffix)
}

func startsWithAny(s string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func snapshotGGUFs(snap string) ([]string, error) {
	var rels []string
	err := filepath.WalkDir(snap, func(p string, d fs.DirEntry,
		walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == snap {
			return nil
		}
		info, err := os.Stat(p)
		if err != nil {
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(
			filepath.Base(p)), ".gguf") {
			return nil
		}
		rel, err := filepath.Rel(snap, p)
		if err != nil {
			return nil
		}
		rels = append(rels, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(rels, func(i, j int) bool {
		return strings.ToLower(rels[i]) < strings.ToLower(rels[j])
	})
	return rels, nil
}
