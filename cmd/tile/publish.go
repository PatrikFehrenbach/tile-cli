package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

func openAPIRoutes(c *Client) (map[string]map[string]interface{}, error) {
	var schema struct {
		Paths map[string]map[string]interface{} `json:"paths"`
	}
	err := c.JSON("GET", "/api/schema/", url.Values{"format": {"json"}, "org": {""}}, nil, &schema)
	if err != nil {
		if s := statusOf(err); s == 404 || s == 406 {
			return nil, nil
		}
		return nil, err
	}
	routes := map[string]map[string]interface{}{}
	for p, ops := range schema.Paths {
		if strings.HasPrefix(p, "/api/v1/openapi") {
			routes[p] = ops
		}
	}
	return routes, nil
}

func cmdOpenAPIPublish(a Args) error {
	name, file := a.Arg(0), a.Arg(1)
	if name == "" || file == "" {
		return fail("Usage: tile openapi publish NAME FILE")
	}
	c, err := clientFor(a, true)
	if err != nil {
		return err
	}
	content, err := os.ReadFile(file)
	if err != nil {
		return fail("%s doesn't exist.", file)
	}
	routes, err := openAPIRoutes(c)
	if err != nil {
		return err
	}
	var targets []string
	for p, ops := range routes {
		if _, ok := ops["post"]; ok && !strings.Contains(p, "{") {
			targets = append(targets, p)
		}
	}
	if len(targets) == 0 {
		fmt.Println("OpenAPI publishing is not available on this server.")
		os.Exit(2)
	}
	sort.Slice(targets, func(i, j int) bool { return len(targets[i]) < len(targets[j]) })
	kind := "application/yaml"
	if strings.ToLower(filepath.Ext(file)) == ".json" {
		kind = "application/json"
	}
	var result map[string]interface{}
	if err := c.Multipart(targets[0], map[string]string{"name": name},
		map[string]FilePart{"file": {Name: filepath.Base(file), Content: content, Type: kind}}, &result); err != nil {
		return err
	}
	fmt.Printf("Published %s from %s.\n", name, filepath.Base(file))
	for _, key := range []string{"url", "public_url", "id"} {
		if v := str(result, key); v != "" {
			fmt.Println("  " + v)
			break
		}
	}
	return nil
}

var (
	manifestNames = []string{"tile-integration.yaml", "tile-integration.yml", "tile-integration.json"}
	iconLine      = regexp.MustCompile(`(?m)^icon:[ \t]*(.+?)[ \t]*(?:#.*)?$`)
)

const iconLimit = 256 * 1024

func manifestFile(value string) (string, error) {
	if value == "" {
		value = "."
	}
	info, err := os.Stat(value)
	if err != nil {
		return "", fail("%s doesn't exist.", value)
	}
	if info.IsDir() {
		for _, n := range manifestNames {
			if f, err := os.Stat(filepath.Join(value, n)); err == nil && !f.IsDir() {
				return filepath.Join(value, n), nil
			}
		}
		return "", fail("No tile-integration.yaml (or .json) in %s.", value)
	}
	return value, nil
}

func cmdIntegrationPublish(a Args) error {
	c, err := clientFor(a, true)
	if err != nil {
		return err
	}
	file, err := manifestFile(a.Arg(0))
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if !utf8.Valid(raw) {
		return fail("%s isn't UTF-8 text.", file)
	}
	text := string(raw)
	var data map[string]interface{}
	isJSON := strings.ToLower(filepath.Ext(file)) == ".json" || strings.HasPrefix(strings.TrimSpace(text), "{")
	if isJSON {
		if err := json.Unmarshal(raw, &data); err != nil {
			return fail("%s isn't valid JSON: %v.", file, err)
		}
	}
	body := map[string]interface{}{"manifest": text}
	icon := ""
	if data != nil {
		body["manifest"] = data
		if s, ok := data["icon"].(string); ok {
			icon = s
		}
	} else if m := iconLine.FindStringSubmatch(text); m != nil {
		icon = strings.Trim(strings.TrimSpace(m[1]), `'"`)
	}
	if icon != "" {
		rel := safeRel(icon)
		target := ""
		if rel != "" {
			target = filepath.Join(filepath.Dir(file), filepath.FromSlash(rel))
		}
		content, err := os.ReadFile(target)
		if target == "" || err != nil {
			return fail("The icon %s isn't a file next to the manifest.", icon)
		}
		if len(content) > iconLimit {
			return fail("The icon %s is larger than 256 KB.", icon)
		}
		body["icon"] = base64.StdEncoding.EncodeToString(content)
	}
	var result map[string]interface{}
	if err := c.JSON("POST", "/api/v1/platform/integrations/publish/", nil, body, &result); err != nil {
		return err
	}
	if a.Bool("json") {
		return printJSON(result)
	}
	name, slug, version := str(result, "name"), str(result, "slug"), str(result, "version")
	switch {
	case result["created"] == true:
		fmt.Printf("Registered %s (%s), version %s.\n", name, slug, version)
	case result["new_version"] == true:
		fmt.Printf("Published version %s of %s (%s).\n", version, name, slug)
	default:
		fmt.Printf("No changes. Version %s of %s (%s) is current.\n", version, name, slug)
	}
	if str(result, "visibility") == "public" && str(result, "review_state") == "pending" {
		fmt.Println("The marketplace lists it after a platform admin approves this version. Your workspace can install it now.")
	}
	if secrets, ok := result["secrets"].(map[string]interface{}); ok {
		fmt.Println("\nSave these now. They are not shown again.")
		fmt.Printf("  Client ID:      %s\n", str(secrets, "client_id"))
		fmt.Printf("  Client secret:  %s\n", str(secrets, "client_secret"))
		fmt.Printf("  Signing secret: %s\n", str(secrets, "signing_secret"))
	}
	if u := str(result, "url"); u != "" {
		fmt.Println("  " + u)
	}
	return nil
}
