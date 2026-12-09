package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/ph-s/liar/internal/server"
)

const (
	// specLimit is the largest fetched spec, in bytes. maxFound limits a spec found in a
	// folder in the same way. The largest public specs are a few MiB. A URL that streams
	// without end must not fill memory.
	specLimit = 16 << 20
	// fetchTimeout is the longest time the whole fetch may take, including the body. A server
	// that stops sending in the middle of a spec then fails the import instead of hanging it.
	fetchTimeout = 30 * time.Second
	// maxRedirects is the most redirects a fetch follows. It is enough for a link that moved,
	// or for a raw-file host that redirects to its CDN.
	maxRedirects = 5
)

// isSpecURL reports whether arg names a spec by http or https URL rather than by path.
func isSpecURL(arg string) bool {
	l := strings.ToLower(arg)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// otherScheme returns the scheme of arg if arg is a URL that liar does not fetch, such as
// ftp:// or file://. It returns "" for an http(s) URL or a path. A Windows path such as
// C:\spec.yaml has no "://".
func otherScheme(arg string) string {
	i := strings.Index(arg, "://")
	if i <= 0 || isSpecURL(arg) {
		return ""
	}
	scheme := arg[:i]
	// A scheme has only the characters that RFC 3986 allows. So "a b://c" is a path that
	// happens to contain "://".
	if strings.ContainsFunc(scheme, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '+' && r != '-' && r != '.'
	}) {
		return ""
	}
	return scheme
}

// newSpecClient returns the HTTP client that liar import fetches a spec with. The client
// goes through the proxy that the proxy function chooses.
//
// The client verifies the server's certificate. The transports of a proxy route and a send
// do not, because they name a server that the developer runs, often with a self-signed
// certificate. A spec comes from someone else's server, and what it says becomes code in the
// user's tree. Rejected alternative: reusing those transports, which would let a man in the
// middle write the mock.
func newSpecClient(proxy func(*http.Request) (*url.URL, error)) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone() //nolint:forcetypeassert // only the program itself replaces DefaultTransport, and then every import fails
	t.Proxy = proxy
	return &http.Client{
		Transport: t,
		Timeout:   fetchTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			if via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
				return fmt.Errorf("refused a redirect from https to %s", req.URL.Redacted())
			}
			return nil
		},
	}
}

// fetchSpec reads the spec at raw with client and returns its bytes. This is the only request
// that liar import makes, and it makes it only when it gets a URL.
//
// fetchSpec sends no credentials, and no flag adds them. A token on the command line stays in
// the shell history and in a CI log. For a spec behind a login, the user downloads it with
// their own credentials and imports the file. A 401 or 403 says so.
func fetchSpec(client *http.Client, raw string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/yaml, application/json;q=0.9, */*;q=0.5")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	at := req.URL.Redacted()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("GET %s: %s; liar sends no credentials: download the spec with yours and import the file", at, resp.Status)
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return nil, fmt.Errorf("GET %s: %s", at, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, specLimit+1))
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", at, err)
	}
	if len(data) > specLimit {
		return nil, fmt.Errorf("GET %s: the spec is larger than %d MiB, more than liar import reads", at, specLimit>>20)
	}
	return data, nil
}

// readSpec returns the spec that arg names. It fetches the spec if arg is a URL and reads it
// if arg is a path.
func readSpec(arg string) ([]byte, error) {
	if !isSpecURL(arg) {
		return os.ReadFile(arg)
	}
	return fetchSpec(newSpecClient(server.EnvironmentProxy), arg)
}

// savedName returns the file name for a spec that was fetched from raw. It is the file name in
// the URL if that is a spec file name of only the characters the import keeps in a file name.
// Otherwise it is openapi.json or openapi.yaml, chosen by the format that the spec is written in.
// The name is decoded from the URL: a \ in it is a separator on Windows, and a line break would
// end the comment in liar.jsonnet that names the file. Falling back, not replacing what is
// left out, keeps a name the server chose from becoming one it did not.
func savedName(raw string, data []byte) string {
	if u, err := url.Parse(raw); err == nil {
		base := path.Base(u.Path)
		switch strings.ToLower(path.Ext(base)) {
		case ".yaml", ".yml", ".json":
			if base != "" && !strings.HasPrefix(base, ".") && strings.TrimLeftFunc(base, stemRune) == "" {
				return base
			}
		}
	}
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return "openapi.json"
	}
	return "openapi.yaml"
}

// stemRune reports whether r is a character the import keeps in a file name: an ASCII letter
// or digit, '.', '-' or '_', as openapi's fileStem keeps.
func stemRune(r rune) bool {
	return r == '.' || r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}
