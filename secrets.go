package sitec

import (
	"errors"
	"os"
	"strings"

	"webtyp.com/deploy"
	"webtyp.com/fmt"
	"webtyp.com/keyring"
	keyringauto "webtyp.com/keyring/auto"
)

const (
	msgSecretInScript    = "sitec: the downloaded script"
	msgContainsSecret    = "contains the value of the secret"
	msgSecretInScriptFix = "declared in config/deploy.go; a secret is read at run time by the server, never written in code the browser downloads (skill secrets)"
	msgSecretTooShort    = "sitec: not searched in the browser script, value shorter than"
	msgNoKeyring         = "sitec: no keyring on this machine; the browser script is searched only for secrets set as environment variables:"
)

// minSecretLen is the shortest value searched: a shorter one matches ordinary
// text of the script and would stop a release that leaks nothing.
const minSecretLen = 8

// secretSource returns the value this machine holds for a declared secret:
// "" when it holds none. err is only for a store that cannot be read.
type secretSource interface {
	value(key string) (string, error)
}

// machineSecrets reads a secret where this machine may hold it: an environment
// variable named as the Key (a CI job receives its ToCI secrets that way), else
// the project's keyring (the development values of each person).
type machineSecrets struct {
	keyring *keyring.Keyring // nil when the project has no go.mod
	log     func(...any)
	noStore bool // the keyring was unavailable once: logged, not asked again
}

func (m *machineSecrets) value(key string) (string, error) {
	if v := os.Getenv(key); v != "" {
		return v, nil
	}
	if m.keyring == nil || m.noStore {
		return "", nil
	}
	v, err := m.keyring.Get(key)
	switch {
	case err == nil:
		return v, nil
	case errors.Is(err, keyring.ErrNotFound):
		return "", nil
	case errors.Is(err, keyring.ErrUnavailable), errors.Is(err, keyring.ErrUnsupported):
		m.noStore = true
		m.log(msgNoKeyring, err)
		return "", nil
	}
	return "", err
}

// checkSecretsInScripts fails when a JavaScript artifact of the release holds
// the value of a secret the project declares in config/deploy.go, naming the
// Key and the file, never the value. A project without config/deploy.go
// declares no secret and has nothing to check.
func checkSecretsInScripts(rootDir string, arts []Artifact, log func(...any)) error {
	plan, err := deploy.Scan(rootDir)
	if errors.Is(err, deploy.ErrNoPlan) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(plan.Secrets) == 0 {
		return nil
	}
	src := &machineSecrets{log: log}
	if kr, err := keyringauto.OpenForModule(rootDir); err == nil {
		src.keyring = kr
	}
	return findSecrets(plan.Secrets, src, arts, log)
}

func findSecrets(secrets []deploy.Secret, src secretSource, arts []Artifact, log func(...any)) error {
	for _, s := range secrets {
		v, err := src.value(s.Key)
		if err != nil {
			return err
		}
		if v == "" {
			continue
		}
		pieces := searchPieces(v)
		if len(pieces) == 0 {
			log(msgSecretTooShort, minSecretLen, s.Key)
			continue
		}
		for _, a := range arts {
			if a.Mediatype != "text/javascript" {
				continue
			}
			for _, p := range pieces {
				if strings.Contains(string(a.Content), p) {
					return fmt.Err(msgSecretInScript, a.Path, msgContainsSecret, s.Key, msgSecretInScriptFix)
				}
			}
		}
	}
	return nil
}

// searchPieces is what the script would contain if the value were written in
// Go code: each line of it (a PEM key's newlines become \n escapes in a JS
// string), skipping the "-----BEGIN …-----" armor every key of a kind shares.
func searchPieces(v string) []string {
	var out []string
	for _, line := range strings.Split(v, "\n") {
		line = strings.TrimSpace(line)
		if len(line) < minSecretLen || strings.HasPrefix(line, "-----") {
			continue
		}
		out = append(out, line)
	}
	return out
}
