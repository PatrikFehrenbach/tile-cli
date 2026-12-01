package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	frontMatter = regexp.MustCompile(`(?s)\A\x{FEFF}?---[ \t]*\r?\n(.*?)\r?\n---[ \t]*(?:\r?\n|\z)`)
	slugLine    = regexp.MustCompile(`(?m)^slug:[ \t]*["']?([^"'\r\n]+?)["']?[ \t]*$`)
	notSlug     = regexp.MustCompile(`[^\p{L}\p{N}_-]+`)
)

type blogInfo struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	IsPublic    bool   `json:"is_public"`
	URL         string `json:"url"`
	FeedURL     string `json:"feed_url"`
}

func workspaceBlog(c *Client) (blogInfo, map[string]interface{}, error) {
	var raw map[string]interface{}
	if err := c.JSON("GET", "/api/v1/blog/", nil, nil, &raw); err != nil {
		if statusOf(err) == 404 {
			return blogInfo{}, nil, fail("This workspace has no blog yet. Create it under Blog in the web app.")
		}
		return blogInfo{}, nil, err
	}
	var b blogInfo
	data, _ := json.Marshal(raw)
	_ = json.Unmarshal(data, &b)
	return b, raw, nil
}

// postSlug is the post's address: front matter `slug:`, else the file name.
func postSlug(path, text string) (string, error) {
	slug := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if m := frontMatter.FindStringSubmatch(text); m != nil {
		if s := slugLine.FindStringSubmatch(m[1]); s != nil {
			slug = s[1]
		}
	}
	slug = strings.Trim(notSlug.ReplaceAllString(strings.ToLower(strings.TrimSpace(slug)), "-"), "-")
	if slug == "" {
		return "", fail("%s: can't make an address from the file name; add `slug:` to its front matter.", path)
	}
	return slug, nil
}

// markdownFiles lists .md/.markdown files below root, skipping hidden ones, README.md and SUMMARY.md.
func markdownFiles(root string) ([]string, error) {
	var files []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		name := info.Name()
		if info.IsDir() {
			if path != root && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		lower := strings.ToLower(name)
		if strings.HasPrefix(name, ".") || lower == "readme.md" || lower == "summary.md" {
			return nil
		}
		if strings.HasSuffix(lower, ".md") || strings.HasSuffix(lower, ".markdown") {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func cmdBlogInfo(a Args) error {
	c, err := clientFor(a, true)
	if err != nil {
		return err
	}
	b, raw, err := workspaceBlog(c)
	if err != nil {
		return err
	}
	if a.Bool("json") {
		return printJSON(raw)
	}
	state := "members only"
	if b.IsPublic {
		state = "public"
	}
	fmt.Printf("%s  (%s)\n", b.Title, state)
	if b.URL == "" {
		fmt.Println("No address yet: set the workspace address in the web app.")
	} else {
		fmt.Println(b.URL)
	}
	if b.FeedURL != "" {
		fmt.Println("Feed: " + b.FeedURL)
	}
	return nil
}

func cmdBlogPush(a Args) error {
	c, err := clientFor(a, true)
	if err != nil {
		return err
	}
	b, _, err := workspaceBlog(c)
	if err != nil {
		return err
	}
	root := a.Arg(0)
	if root == "" {
		root = "."
	}
	root, _ = filepath.Abs(root)
	files, err := markdownFiles(root)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fail("No .md files in %s.", root)
	}
	seen := map[string]string{}
	type job struct {
		path, slug string
		text       []byte
	}
	var jobs []job
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := strings.TrimPrefix(string(data), "\uFEFF")
		slug, err := postSlug(path, text)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if other, ok := seen[slug]; ok {
			return fail("%s and %s both use the address “%s”.", rel, other, slug)
		}
		seen[slug] = rel
		jobs = append(jobs, job{rel, slug, []byte(text)})
	}
	if a.Bool("dry-run") {
		for _, j := range jobs {
			fmt.Printf("would publish  %s  (%s)\n", j.slug, j.path)
		}
		return nil
	}
	failed := 0
	for _, j := range jobs {
		var entry map[string]interface{}
		body, err := c.Do("PUT", "/api/v1/blog/posts/"+url.PathEscape(j.slug)+"/", nil, j.text, "text/markdown; charset=utf-8")
		if err == nil {
			err = json.Unmarshal(body, &entry)
		}
		if err != nil {
			failed++
			fmt.Printf("failed   %s: %v\n", j.path, err)
			continue
		}
		where := str(entry, "url")
		if where == "" {
			where = str(entry, "slug")
		}
		fmt.Printf("%-11s  %s\n", str(entry, "state"), where)
	}
	fmt.Printf("%d of %d posts sent to %s.\n", len(jobs)-failed, len(jobs), b.Title)
	if failed > 0 {
		return &CLIError{Message: fmt.Sprintf("%d post(s) failed.", failed)}
	}
	return nil
}

func cmdBlogPull(a Args) error {
	c, err := clientFor(a, true)
	if err != nil {
		return err
	}
	b, _, err := workspaceBlog(c)
	if err != nil {
		return err
	}
	root := a.Arg(0)
	if root == "" {
		root = "blog"
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	var list struct {
		Results []map[string]interface{} `json:"results"`
	}
	if err := c.JSON("GET", "/api/v1/blog/posts/", nil, nil, &list); err != nil {
		return err
	}
	for _, e := range list.Results {
		slug := str(e, "slug")
		if slug == "" || strings.ContainsAny(slug, `/\`) || strings.HasPrefix(slug, ".") {
			return fail("The server sent an unsafe address: %q", slug)
		}
		text, err := c.Do("GET", "/api/v1/blog/posts/"+url.PathEscape(slug)+"/", nil, nil, "")
		if err != nil {
			return err
		}
		target := filepath.Join(root, slug+".md")
		if err := os.WriteFile(target, text, 0o644); err != nil {
			return err
		}
		fmt.Println("wrote  " + target)
	}
	fmt.Printf("%d posts from %s in %s.\n", len(list.Results), b.Title, root)
	return nil
}

func printJSON(v interface{}) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(data))
	return nil
}
