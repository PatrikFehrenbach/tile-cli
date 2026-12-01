package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const stateDir = ".tile"

var textSuffixes = []string{".md", ".yaml", ".yml"}

type section struct {
	ID        string                 `json:"id"`
	Title     string                 `json:"title"`
	Directory string                 `json:"directory"`
	Pages     map[string]interface{} `json:"pages"`
}

type siteState struct {
	Server       string                 `json:"server"`
	Organization string                 `json:"organization"`
	Site         map[string]interface{} `json:"site"`
	Sections     []section              `json:"sections"`
	PulledAt     string                 `json:"pulled_at"`
}

func findSite(c *Client, value string) (map[string]interface{}, error) {
	sites, err := c.Pages("/api/v1/sites/")
	if err != nil {
		return nil, err
	}
	wanted := strings.ToLower(strings.TrimSpace(value))
	for _, s := range sites {
		if wanted == strings.ToLower(str(s, "id")) || wanted == strings.ToLower(str(s, "slug")) {
			return s, nil
		}
	}
	var named []map[string]interface{}
	for _, s := range sites {
		if strings.ToLower(strings.TrimSpace(str(s, "name"))) == wanted {
			named = append(named, s)
		}
	}
	if len(named) == 1 {
		return named[0], nil
	}
	return nil, fail("No site called “%s” in this workspace. Run `tile sites` to list them.", value)
}

// safeRel returns a server- or disk-supplied relative path, or "" if it would escape the folder.
func safeRel(rel string) string {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") {
		return ""
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == ".." || part == "." {
			return ""
		}
	}
	return path.Clean(rel)
}

func joinRel(parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p = strings.Trim(p, "/"); p != "" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, "/")
}

func readState(folder string) (siteState, error) {
	var s siteState
	file := filepath.Join(folder, stateDir, "site.json")
	data, err := os.ReadFile(file)
	if err != nil {
		return s, fail("%s isn't a pulled site. Run `tile pull <site> %s` first.", folder, folder)
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fail("%s is damaged. Pull the site again into an empty folder.", file)
	}
	return s, nil
}

func writeState(folder string, s siteState) error {
	dir := filepath.Join(folder, stateDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "site.json"), append(data, '\n'), 0o644)
}

func hasSuffix(name string, suffixes []string) bool {
	lower := strings.ToLower(name)
	for _, s := range suffixes {
		if strings.HasSuffix(lower, s) {
			return true
		}
	}
	return false
}

// sectionFiles maps paths relative to a section's directory to their bytes, for its text files on disk.
func sectionFiles(root string, sec section, all []section) (map[string][]byte, error) {
	base := root
	if sec.Directory != "" {
		base = filepath.Join(root, filepath.FromSlash(sec.Directory))
	}
	files := map[string][]byte{}
	if _, err := os.Stat(base); err != nil {
		return files, nil
	}
	err := filepath.Walk(base, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !hasSuffix(info.Name(), textSuffixes) {
			return err
		}
		relRoot, _ := filepath.Rel(root, p)
		relRoot = filepath.ToSlash(relRoot)
		parts := strings.Split(relRoot, "/")
		if parts[0] == stateDir {
			return nil
		}
		for _, part := range parts {
			if strings.HasPrefix(part, ".") && part != ".gitbook.yaml" {
				return nil
			}
		}
		for _, other := range all {
			if other.ID != sec.ID && other.Directory != "" && other.Directory != sec.Directory &&
				(relRoot == other.Directory || strings.HasPrefix(relRoot, other.Directory+"/")) {
				return nil
			}
		}
		inner, _ := filepath.Rel(base, p)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(inner)] = data
		return nil
	})
	return files, err
}

func baseFiles(root string, sec section) (map[string][]byte, error) {
	base := filepath.Join(root, stateDir, "base", sec.ID)
	files := map[string][]byte{}
	if _, err := os.Stat(base); err != nil {
		return files, nil
	}
	err := filepath.Walk(base, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(base, p)
		data, err := os.ReadFile(p)
		files[filepath.ToSlash(rel)] = data
		return err
	})
	return files, err
}

func storeBase(root string, sec section, files map[string][]byte) error {
	base := filepath.Join(root, stateDir, "base", sec.ID)
	if err := os.RemoveAll(base); err != nil {
		return err
	}
	for rel, content := range files {
		target := filepath.Join(base, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func changes(local, base map[string][]byte) (added, modified, deleted []string) {
	for p, content := range local {
		if old, ok := base[p]; !ok {
			added = append(added, p)
		} else if !bytes.Equal(old, content) {
			modified = append(modified, p)
		}
	}
	for p := range base {
		if _, ok := local[p]; !ok {
			deleted = append(deleted, p)
		}
	}
	sort.Strings(added)
	sort.Strings(modified)
	sort.Strings(deleted)
	return
}

func cmdSites(a Args) error {
	c, err := clientFor(a, true)
	if err != nil {
		return err
	}
	sites, err := c.Pages("/api/v1/sites/")
	if err != nil {
		return err
	}
	if a.Bool("json") {
		return printJSON(sites)
	}
	if len(sites) == 0 {
		fmt.Println("No documentation sites in this workspace.")
		return nil
	}
	width := 0
	for _, s := range sites {
		if n := len(str(s, "slug")); n > width {
			width = n
		}
	}
	for _, s := range sites {
		state := "not published"
		if r, ok := s["active_release"].(map[string]interface{}); ok && str(r, "number") != "" {
			state = "release " + str(r, "number")
		}
		fmt.Printf("%-*s  %s  (%s, %s)  %s\n", width, str(s, "slug"), str(s, "name"), state, str(s, "audience"), str(s, "id"))
	}
	return nil
}

func cmdPull(a Args) error {
	if a.Arg(0) == "" {
		return fail("Usage: tile pull SITE [DIR]")
	}
	c, err := clientFor(a, true)
	if err != nil {
		return err
	}
	site, err := findSite(c, a.Arg(0))
	if err != nil {
		return err
	}
	folder := a.Arg(1)
	if folder == "" {
		folder = str(site, "slug")
	}
	previous := map[string]section{}
	if _, err := os.Stat(filepath.Join(folder, stateDir)); err == nil {
		state, err := readState(folder)
		if err != nil {
			return err
		}
		if str(state.Site, "id") != str(site, "id") {
			return fail("%s holds another site (%s).", folder, str(state.Site, "name"))
		}
		if !a.Bool("force") {
			dirty := 0
			for _, sec := range state.Sections {
				local, _ := sectionFiles(folder, sec, state.Sections)
				base, _ := baseFiles(folder, sec)
				ad, mo, de := changes(local, base)
				dirty += len(ad) + len(mo) + len(de)
			}
			if dirty > 0 {
				return fail("%d local change(s) would be overwritten. Push them first, or pull with --force.", dirty)
			}
		}
		for _, sec := range state.Sections {
			previous[sec.ID] = sec
		}
	} else if entries, err := os.ReadDir(folder); err == nil && len(entries) > 0 && !a.Bool("force") {
		return fail("%s isn't empty. Choose an empty folder or use --force.", folder)
	}
	params := map[string][]string{}
	if s := a.Get("section"); s != "" {
		params["section"] = []string{s}
	}
	var data struct {
		Site     map[string]interface{} `json:"site"`
		Sections []struct {
			ID        string                   `json:"id"`
			Title     string                   `json:"title"`
			Directory string                   `json:"directory"`
			Pages     map[string]interface{}   `json:"pages"`
			Files     map[string]string        `json:"files"`
			Skipped   []map[string]interface{} `json:"skipped"`
		} `json:"sections"`
	}
	if err := c.JSON("GET", "/api/v1/sites/"+str(site, "id")+"/git/export/", params, nil, &data); err != nil {
		return err
	}
	var sections []section
	written := 0
	for _, s := range data.Sections {
		directory := ""
		if s.Directory != "" {
			if directory = safeRel(s.Directory); directory == "" {
				return fail("The server sent an unsafe directory for %s.", s.Title)
			}
		}
		files := map[string][]byte{}
		for rel, text := range s.Files {
			p := safeRel(rel)
			if p == "" {
				return fail("The server sent an unsafe path: %s", rel)
			}
			files[p] = []byte(text)
		}
		if old, ok := previous[s.ID]; ok { // remove files the server no longer has
			base, _ := baseFiles(folder, old)
			for rel := range base {
				if _, keep := files[rel]; !keep {
					_ = os.Remove(filepath.Join(folder, filepath.FromSlash(joinRel(directory, rel))))
				}
			}
		}
		for _, rel := range sortedKeys(files) {
			target := filepath.Join(folder, filepath.FromSlash(joinRel(directory, rel)))
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(target, files[rel], 0o644); err != nil {
				return err
			}
			written++
		}
		entry := section{ID: s.ID, Title: s.Title, Directory: directory, Pages: s.Pages}
		if err := storeBase(folder, entry, files); err != nil {
			return err
		}
		sections = append(sections, entry)
		for i, skipped := range s.Skipped {
			if i >= 20 {
				break
			}
			fmt.Printf("Not included: %s (%s).\n", str(skipped, "title"), str(skipped, "reason"))
		}
	}
	org := c.Organization
	if org == "" {
		org = str(data.Site, "organization")
	}
	if err := writeState(folder, siteState{Server: c.Server, Organization: org, Site: data.Site, Sections: sections,
		PulledAt: time.Now().UTC().Format("2006-01-02T15:04:05+00:00")}); err != nil {
		return err
	}
	fmt.Printf("Pulled %d file(s) from %d section(s) of %s into %s/.\n", written, len(sections), str(site, "name"), folder)
	return nil
}

func cmdPush(a Args) error {
	folder := a.Arg(0)
	if folder == "" {
		folder = "."
	}
	if a.Bool("merge") && a.Bool("draft") {
		return fail("Use --merge or --draft, not both.")
	}
	state, err := readState(folder)
	if err != nil {
		return err
	}
	c, err := clientFor(a, true)
	if err != nil {
		return err
	}
	if c.Server != strings.TrimRight(state.Server, "/") {
		return fail("%s was pulled from %s, but you're signed in to %s.", folder, state.Server, c.Server)
	}
	if state.Organization != "" {
		c.Organization = state.Organization
	}
	pushed := 0
	outcomes := map[string]string{"merged": "merged into the site draft", "review": "waiting for review",
		"conflict": "has conflicts to resolve on tile.md", "draft": "saved as a draft"}
	for _, sec := range state.Sections {
		if only := a.Get("section"); only != "" && only != sec.ID && only != sec.Title {
			continue
		}
		local, err := sectionFiles(folder, sec, state.Sections)
		if err != nil {
			return err
		}
		base, err := baseFiles(folder, sec)
		if err != nil {
			return err
		}
		ad, mo, de := changes(local, base)
		if len(ad)+len(mo)+len(de) == 0 {
			continue
		}
		subject := a.Get("message")
		if subject == "" {
			subject = fmt.Sprintf("%d change(s) from the command line", len(ad)+len(mo)+len(de))
		}
		if len(subject) > 180 {
			subject = subject[:180]
		}
		pages, _ := json.Marshal(sec.Pages)
		if sec.Pages == nil {
			pages = []byte("{}")
		}
		zipped, err := bundle(local, base)
		if err != nil {
			return err
		}
		var result map[string]interface{}
		err = c.Multipart("/api/v1/sites/"+str(state.Site, "id")+"/git/import/", map[string]string{
			"section": sec.ID, "subject": subject, "description": a.Get("description"), "pages": string(pages),
			"merge": boolText(a.Bool("merge")), "submit": boolText(!a.Bool("draft")),
		}, map[string]FilePart{"bundle": {Name: "bundle.zip", Content: zipped, Type: "application/zip"}}, &result)
		if err != nil {
			return err
		}
		pushed++
		if warnings, ok := result["warnings"].([]interface{}); ok {
			for _, w := range warnings {
				fmt.Printf("Note: %v\n", w)
			}
		}
		if result["noop"] == true {
			fmt.Printf("%s: nothing new compared with tile.md.\n", sec.Title)
		} else {
			change, _ := result["change_request"].(map[string]interface{})
			outcome := outcomes[str(result, "outcome")]
			if outcome == "" {
				outcome = str(result, "outcome")
			}
			fmt.Printf("%s: change request #%s %s.\n", sec.Title, str(change, "number"), outcome)
			fmt.Printf("  %s\n", str(change, "url"))
		}
		if err := storeBase(folder, sec, local); err != nil {
			return err
		}
	}
	if pushed == 0 {
		fmt.Println("No local changes to push.")
	}
	return writeState(folder, state)
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func cmdPublish(a Args) error {
	if a.Arg(0) == "" {
		return fail("Usage: tile publish SITE [--label TEXT]")
	}
	c, err := clientFor(a, true)
	if err != nil {
		return err
	}
	site, err := findSite(c, a.Arg(0))
	if err != nil {
		return err
	}
	var release map[string]interface{}
	if err := c.JSON("POST", "/api/v1/sites/"+str(site, "id")+"/publish/", nil,
		map[string]string{"label": a.Get("label")}, &release); err != nil {
		return err
	}
	fmt.Printf("Published release %s of %s.\n", str(release, "number"), str(site, "name"))
	if u := str(site, "public_url"); u != "" {
		fmt.Println("  " + u)
	}
	return nil
}

func cmdStatus(a Args) error {
	cfg := loadConfig()
	folder := a.Arg(0)
	explicit := folder != ""
	if folder == "" {
		folder = "."
	}
	fmt.Println("Server: " + cfg.Server)
	signedIn := cfg.Token != ""
	var c *Client
	if !signedIn {
		fmt.Println("Not signed in. Run `tile login`.")
	} else {
		var err error
		if c, err = clientFor(a, true); err != nil {
			return err
		}
		var me map[string]interface{}
		if err := c.JSON("GET", "/api/v1/me/", nil, nil, &me); err != nil {
			fmt.Printf("Token problem: %v\n", err)
			signedIn = false
		} else {
			org := c.Organization
			if org == "" {
				org = "—"
			}
			fmt.Printf("Signed in as %s · workspace %s\n", str(me, "email"), org)
		}
	}
	if _, err := os.Stat(filepath.Join(folder, stateDir)); err != nil {
		if explicit {
			fmt.Printf("%s isn't a pulled site.\n", folder)
		}
		return nil
	}
	state, err := readState(folder)
	if err != nil {
		return err
	}
	pulled := state.PulledAt
	if pulled == "" {
		pulled = "earlier"
	}
	fmt.Printf("Site: %s (pulled %s)\n", str(state.Site, "name"), pulled)
	for _, sec := range state.Sections {
		local, _ := sectionFiles(folder, sec, state.Sections)
		base, _ := baseFiles(folder, sec)
		ad, mo, de := changes(local, base)
		where := sec.Directory
		if where == "" {
			where = "."
		}
		if len(ad)+len(mo)+len(de) == 0 {
			fmt.Printf("  %s (%s): no local changes\n", sec.Title, where)
			continue
		}
		fmt.Printf("  %s (%s):\n", sec.Title, where)
		for _, group := range []struct {
			label string
			paths []string
		}{{"added", ad}, {"modified", mo}, {"deleted", de}} {
			for _, p := range group.paths {
				fmt.Printf("    %-9s%s\n", group.label, p)
			}
		}
	}
	if signedIn {
		var git map[string]interface{}
		params := map[string][]string{"org": {state.Organization}}
		if c.JSON("GET", "/api/v1/sites/"+str(state.Site, "id")+"/git/", params, nil, &git) == nil && git["connected"] == true {
			when := str(git, "last_sync_at")
			if when == "" {
				when = "never"
			}
			fmt.Printf("Git Sync: %s %s on %s · last sync %s\n", str(git, "provider"), str(git, "repository"), str(git, "branch"), when)
			if e := str(git, "last_error"); e != "" {
				fmt.Println("  Last error: " + e)
			}
			if secs, ok := git["sections"].([]interface{}); ok {
				for _, s := range secs {
					if m, ok := s.(map[string]interface{}); ok && str(m, "pending_change_request") != "" {
						fmt.Printf("  %s: change request #%s waits for review\n", str(m, "title"), str(m, "pending_change_request"))
					}
				}
			}
		}
	}
	return nil
}
