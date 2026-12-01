package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

func cmdLogin(a Args) error {
	saved := savedConfig()
	server := a.Get("server")
	if server == "" {
		server = withEnv(saved).Server
	}
	server, err := checkServer(server)
	if err != nil {
		return err
	}
	token := a.Get("token")
	if token == "" {
		token = os.Getenv("TILE_TOKEN")
	}
	if token == "" {
		fmt.Printf("Create a personal API token at %s/settings/tokens/ and paste it here.\n", server)
		token = readSecret("API token: ")
	}
	if token == "" {
		return fail("No token entered.")
	}
	client, err := newClient(server, token, "")
	if err != nil {
		return err
	}
	var me struct {
		Email               string                   `json:"email"`
		Organizations       []map[string]interface{} `json:"organizations"`
		CurrentOrganization map[string]interface{}   `json:"current_organization"`
	}
	if err := client.JSON("GET", "/api/v1/me/", nil, nil, &me); err != nil {
		return err
	}
	var slugs []string
	for _, o := range me.Organizations {
		slugs = append(slugs, str(o, "slug"))
	}
	org := a.Get("org")
	if org != "" && !contains(slugs, org) {
		return fail("You're not a member of a workspace called %s. Yours: %s.", org, orNone(slugs))
	}
	if org == "" {
		current := str(me.CurrentOrganization, "slug")
		switch {
		case current != "" && contains(slugs, current):
			org = current
		case len(slugs) == 1:
			org = slugs[0]
		}
	}
	if org == "" {
		return fail("Choose a workspace with --org: %s.", strings.Join(slugs, ", "))
	}
	file, err := saveConfig(Config{Server: server, Token: token, Organization: org, Email: me.Email})
	if err != nil {
		return err
	}
	fmt.Printf("Signed in to %s as %s in workspace %s.\n", server, me.Email, org)
	fmt.Printf("Saved to %s (readable only by you).\n", file)
	return nil
}

func orNone(list []string) string {
	if len(list) == 0 {
		return "none"
	}
	return strings.Join(list, ", ")
}

// readSecret reads a line without echo where the terminal allows it (stty on macOS/Linux).
func readSecret(prompt string) string {
	fmt.Print(prompt)
	hidden := false
	if runtime.GOOS != "windows" {
		if info, err := os.Stdin.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			cmd := exec.Command("stty", "-echo")
			cmd.Stdin = os.Stdin
			hidden = cmd.Run() == nil
		}
	}
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if hidden {
		cmd := exec.Command("stty", "echo")
		cmd.Stdin = os.Stdin
		_ = cmd.Run()
		fmt.Println()
	}
	return strings.TrimSpace(line)
}

func cmdLogout(a Args) error {
	c := savedConfig()
	if _, err := saveConfig(Config{Server: c.Server, Organization: c.Organization}); err != nil {
		return err
	}
	fmt.Println("Signed out. The token still works until you revoke it in Settings → API tokens.")
	return nil
}
