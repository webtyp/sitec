// Root-level test (justified): exercises findSecrets with an injected secretSource — the
// real source reads the person's keyring, which a test must never touch.
package sitec

import (
	"strings"
	"testing"

	"webtyp.com/deploy"
)

type fakeSecrets map[string]string

func (f fakeSecrets) value(key string) (string, error) { return f[key], nil }

func TestFindSecrets(t *testing.T) {
	const token = "tok_9f8e7d6c5b4a3210" // throwaway, generated for this test
	pem := "-----BEGIN EC PRIVATE KEY-----\nMHcCAQEEIBx7kq2Zr0pW3nV8sT4yU6iO1aD5fG9hJ2kL4mN7bV0c\n-----END EC PRIVATE KEY-----\n"
	declared := []deploy.Secret{{Key: "API_TOKEN"}, {Key: "SIGNING_KEY"}, {Key: "SHORT"}, {Key: "UNSET"}}
	src := fakeSecrets{"API_TOKEN": token, "SIGNING_KEY": pem, "SHORT": "abc"}
	script := func(body string) []Artifact {
		return []Artifact{
			{Path: "/style.css", Mediatype: "text/css", Content: []byte(token)},
			{Path: "/script.1a2b.js", Mediatype: "text/javascript", Content: []byte(body)},
		}
	}
	var logged []string
	log := func(m ...any) {
		for _, x := range m {
			if s, ok := x.(string); ok {
				logged = append(logged, s)
			}
		}
	}

	cases := []struct {
		name, body, wantKey string
	}{
		{"clean script", `const a="abc";console.log("hello world")`, ""},
		{"token written in code", `const t="` + token + `";`, "API_TOKEN"},
		{"PEM key with escaped newlines", `const k="-----BEGIN EC PRIVATE KEY-----\nMHcCAQEEIBx7kq2Zr0pW3nV8sT4yU6iO1aD5fG9hJ2kL4mN7bV0c\n";`, "SIGNING_KEY"},
		{"only the shared armor", `const k="-----BEGIN EC PRIVATE KEY-----";`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			logged = nil
			err := findSecrets(declared, src, script(c.body), log)
			if c.wantKey == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			} else {
				if err == nil {
					t.Fatalf("want an error naming %s", c.wantKey)
				}
				msg := err.Error()
				if !strings.Contains(msg, c.wantKey) || !strings.Contains(msg, "/script.1a2b.js") {
					t.Errorf("error must name the key and the file: %s", msg)
				}
				if strings.Contains(msg, token) || strings.Contains(msg, "MHcCAQ") {
					t.Errorf("error must never print the value: %s", msg)
				}
			}
			if c.wantKey == "" && !strings.Contains(strings.Join(logged, " "), "SHORT") {
				t.Errorf("a value too short to search is logged by key, got %v", logged)
			}
		})
	}
}
