package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// CLIError is a message for the person at the terminal.
type CLIError struct {
	Message string
	Status  int
}

func (e *CLIError) Error() string { return e.Message }

func fail(format string, args ...interface{}) error {
	return &CLIError{Message: fmt.Sprintf(format, args...)}
}

func statusOf(err error) int {
	var c *CLIError
	if errors.As(err, &c) {
		return c.Status
	}
	return 0
}

// checkServer accepts https:// addresses, and http:// only for this machine.
func checkServer(server string) (string, error) {
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return "", fail("Use the server's address, such as https://tile.md.")
	}
	if u.Scheme == "http" {
		switch u.Hostname() {
		case "localhost", "127.0.0.1", "::1":
		default:
			return "", fail("Use https:// so your token isn't sent unencrypted.")
		}
	}
	return strings.TrimRight(server, "/"), nil
}

// Client talks to tile.md's REST API with a personal API token.
type Client struct {
	Server       string
	Token        string
	Organization string
	http         *http.Client
}

func newClient(server, token, organization string) (*Client, error) {
	s, err := checkServer(server)
	if err != nil {
		return nil, err
	}
	return &Client{Server: s, Token: token, Organization: organization, http: &http.Client{
		Timeout: 120 * time.Second,
		// Never resend the token to another address.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *Client) url(path string, params url.Values) string {
	q := url.Values{}
	for k, v := range params {
		q[k] = v
	}
	if c.Organization != "" && q.Get("org") == "" && !q.Has("org") {
		q.Set("org", c.Organization)
	}
	if q.Get("org") == "" {
		q.Del("org")
	}
	if len(q) == 0 {
		return c.Server + path
	}
	return c.Server + path + "?" + q.Encode()
}

// Do sends a request and returns the raw body of a successful answer.
func (c *Client) Do(method, path string, params url.Values, body []byte, contentType string) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, c.url(path, params), reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "tile-cli/"+Version)
	if c.Token != "" {
		req.Header.Set("Authorization", "Token "+c.Token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fail("Can't reach %s (%v).", c.Server, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fail("Reading the answer from %s failed (%v).", c.Server, err)
	}
	if resp.StatusCode >= 300 {
		return nil, &CLIError{Message: errorMessage(resp, data), Status: resp.StatusCode}
	}
	return data, nil
}

// JSON sends an optional JSON body and decodes a JSON answer into out (when not nil).
func (c *Client) JSON(method, path string, params url.Values, in interface{}, out interface{}) error {
	var body []byte
	contentType := ""
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
		contentType = "application/json"
	}
	data, err := c.Do(method, path, params, body, contentType)
	if err != nil {
		return err
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fail("%s didn't answer with JSON. Is this a tile.md server?", c.Server)
	}
	return nil
}

// Pages returns every item of a paginated list.
func (c *Client) Pages(path string) ([]map[string]interface{}, error) {
	var items []map[string]interface{}
	for page := 1; ; page++ {
		var raw json.RawMessage
		params := url.Values{"page_size": {"100"}, "page": {fmt.Sprint(page)}}
		if err := c.JSON("GET", path, params, nil, &raw); err != nil {
			return nil, err
		}
		var list []map[string]interface{}
		if json.Unmarshal(raw, &list) == nil {
			return list, nil
		}
		var paged struct {
			Results []map[string]interface{} `json:"results"`
			Next    interface{}              `json:"next"`
		}
		if err := json.Unmarshal(raw, &paged); err != nil {
			return nil, fail("Unexpected answer from %s.", c.Server)
		}
		items = append(items, paged.Results...)
		if paged.Next == nil || paged.Next == "" {
			return items, nil
		}
	}
}

// Multipart posts form fields and files (name -> filename, content, type).
func (c *Client) Multipart(path string, fields map[string]string, files map[string]FilePart, out interface{}) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		_ = w.WriteField(k, fields[k])
	}
	for name, f := range files {
		h := make(map[string][]string)
		h["Content-Disposition"] = []string{fmt.Sprintf(`form-data; name="%s"; filename="%s"`, name, f.Name)}
		h["Content-Type"] = []string{f.Type}
		part, err := w.CreatePart(h)
		if err != nil {
			return err
		}
		if _, err := part.Write(f.Content); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	data, err := c.Do("POST", path, nil, buf.Bytes(), w.FormDataContentType())
	if err != nil {
		return err
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// FilePart is one uploaded file.
type FilePart struct {
	Name    string
	Content []byte
	Type    string
}

func errorMessage(resp *http.Response, data []byte) string {
	if resp.StatusCode == 401 {
		return "The server didn't accept your token. Run `tile login` again."
	}
	var any interface{}
	if json.Unmarshal(data, &any) == nil {
		switch v := any.(type) {
		case []interface{}:
			if len(v) > 0 {
				parts := make([]string, len(v))
				for i, p := range v {
					parts[i] = fmt.Sprint(p)
				}
				return strings.Join(parts, "; ")
			}
		case map[string]interface{}:
			if d, ok := v["detail"]; ok && d != nil && d != "" {
				return fmt.Sprint(d)
			}
			if len(v) > 0 {
				keys := make([]string, 0, len(v))
				for k := range v {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				parts := []string{}
				for _, k := range keys {
					value := v[k]
					if list, ok := value.([]interface{}); ok {
						s := make([]string, len(list))
						for i, x := range list {
							s[i] = fmt.Sprint(x)
						}
						value = strings.Join(s, "; ")
					}
					parts = append(parts, fmt.Sprintf("%s: %v", k, value))
				}
				return strings.Join(parts, " ")
			}
		}
	}
	return fmt.Sprintf("The server answered %s.", resp.Status)
}

// bundle zips files/<path> (local) and base/<path> (as last pulled) for a change request.
func bundle(local, base map[string][]byte) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, prefix := range []string{"files/", "base/"} {
		set := local
		if prefix == "base/" {
			set = base
		}
		for _, p := range sortedKeys(set) {
			w, err := z.Create(prefix + p)
			if err != nil {
				return nil, err
			}
			if _, err := w.Write(set[p]); err != nil {
				return nil, err
			}
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sortedKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
