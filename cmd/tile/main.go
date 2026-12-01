// Command tile is the command line for tile.md: publish a blog from Markdown files, sync
// documentation sites as Markdown, and publish OpenAPI files and integrations.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// Version is set at build time with -ldflags "-X main.Version=v1.2.3".
var Version = "dev"

type command struct {
	name, usage, help string
	spec              Spec
	run               func(Args) error
}

func commands() []command {
	return []command{
		{"login", "login [--token TOKEN]", "sign in with a personal API token",
			Spec{Values: []string{"token"}, MaxArgs: 0}, cmdLogin},
		{"logout", "logout", "forget the saved token", Spec{MaxArgs: 0}, cmdLogout},
		{"status", "status [DIR]", "sign-in, local changes and Git Sync status", Spec{MaxArgs: 1}, cmdStatus},
		{"blog info", "blog info [--json]", "the workspace blog's address and feed",
			Spec{Bools: []string{"json"}, MaxArgs: 0}, cmdBlogInfo},
		{"blog push", "blog push [DIR] [--dry-run]", "create or update a post for every .md file in DIR",
			Spec{Bools: []string{"dry-run"}, MaxArgs: 1}, cmdBlogPush},
		{"blog pull", "blog pull [DIR]", "download every post as Markdown with front matter (default ./blog)",
			Spec{MaxArgs: 1}, cmdBlogPull},
		{"sites", "sites [--json]", "list documentation sites", Spec{Bools: []string{"json"}, MaxArgs: 0}, cmdSites},
		{"pull", "pull SITE [DIR] [--section ID] [--force]", "download a site's sections as Markdown and SUMMARY.md",
			Spec{Bools: []string{"force"}, Values: []string{"section"}, MaxArgs: 2}, cmdPull},
		{"push", "push [DIR] [-m MESSAGE] [--merge|--draft]",
			"send local changes as a change request",
			Spec{Bools: []string{"merge", "draft"}, Values: []string{"message", "description", "section"},
				Aliases: map[string]string{"m": "message"}, MaxArgs: 1}, cmdPush},
		{"publish", "publish SITE [--label TEXT]", "publish a new release of a site",
			Spec{Values: []string{"label"}, MaxArgs: 1}, cmdPublish},
		{"openapi publish", "openapi publish NAME FILE", "publish an OpenAPI file under a name", Spec{MaxArgs: 2}, cmdOpenAPIPublish},
		{"integration publish", "integration publish [PATH] [--json]", "publish tile-integration.yaml as a new version",
			Spec{Bools: []string{"json"}, MaxArgs: 1}, cmdIntegrationPublish},
	}
}

func usage() string {
	var b strings.Builder
	b.WriteString("tile: the command line for tile.md\n\nUsage:\n")
	for _, c := range commands() {
		fmt.Fprintf(&b, "  tile %-44s %s\n", c.usage, c.help)
	}
	b.WriteString(`
Every command accepts --server URL (default: from ` + "`tile login`" + `, else https://tile.md)
and --org WORKSPACE. TILE_TOKEN, TILE_SERVER and TILE_ORG override the saved sign-in.

  tile help        this text
  tile version     the version
`)
	return b.String()
}

func run(argv []string) error {
	if len(argv) == 0 || argv[0] == "help" || argv[0] == "--help" || argv[0] == "-h" {
		fmt.Print(usage())
		return nil
	}
	if argv[0] == "version" || argv[0] == "--version" {
		fmt.Println("tile " + Version)
		return nil
	}
	for _, c := range commands() {
		words := strings.Fields(c.name)
		if len(argv) < len(words) || strings.Join(argv[:len(words)], " ") != c.name {
			continue
		}
		rest := argv[len(words):]
		for _, a := range rest {
			if a == "--help" || a == "-h" {
				fmt.Printf("Usage: tile %s\n\n%s\n", c.usage, c.help)
				return nil
			}
		}
		args, err := parseArgs(rest, c.spec)
		if err != nil {
			return err
		}
		return c.run(args)
	}
	if argv[0] == "blog" || argv[0] == "openapi" || argv[0] == "integration" {
		var b strings.Builder
		for _, c := range commands() {
			if strings.HasPrefix(c.name, argv[0]+" ") {
				fmt.Fprintf(&b, "  tile %-36s %s\n", c.usage, c.help)
			}
		}
		if len(argv) == 1 || argv[1] == "--help" || argv[1] == "-h" || argv[1] == "help" {
			fmt.Print("Usage:\n" + b.String())
			return nil
		}
		return fail("Unknown command %q. Usage:\n%s", strings.Join(argv, " "), strings.TrimRight(b.String(), "\n"))
	}
	return fail("Unknown command %q. Run `tile help`.", argv[0])
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		var c *CLIError
		if errors.As(err, &c) {
			fmt.Fprintln(os.Stderr, "tile: "+c.Message)
		} else {
			fmt.Fprintln(os.Stderr, "tile: "+err.Error())
		}
		os.Exit(1)
	}
}

// clientFor builds an API client from the saved sign-in and the --server/--org flags.
func clientFor(a Args, needToken bool) (*Client, error) {
	c := loadConfig()
	server, org := c.Server, c.Organization
	if v := a.Get("server"); v != "" {
		server = v
	}
	if v := a.Get("org"); v != "" {
		org = v
	}
	if needToken && c.Token == "" {
		return nil, fail("You're not signed in. Run `tile login` (or set TILE_TOKEN).")
	}
	return newClient(server, c.Token, org)
}

func str(m map[string]interface{}, key string) string {
	if v, ok := m[key]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}
