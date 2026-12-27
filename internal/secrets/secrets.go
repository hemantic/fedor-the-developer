package secrets

import (
	"bufio"
	"os"
	"strings"

	"github.com/hemantic/fedor-the-developer/internal/ferr"
)

// File is the parsed instance secrets.env. Values are never printed by this
// package.
type File struct {
	Values map[string]string
}

// Load reads secrets from the instance file. A missing file is an empty set.
// The target checkout .env is never read.
func Load(path string) (File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return File{Values: map[string]string{}}, nil
		}
		return File{}, ferr.Wrap(ferr.KindIO, "read secrets.env", err)
	}
	values, err := parse(string(data))
	if err != nil {
		return File{}, err
	}
	return File{Values: values}, nil
}

// Get returns one secret. The boolean is false when the key is absent.
func (f File) Get(key string) (string, bool) {
	if f.Values == nil {
		return "", false
	}
	value, ok := f.Values[key]
	return value, ok
}

func parse(text string) (map[string]string, error) {
	values := map[string]string{}
	scanner := bufio.NewScanner(strings.NewReader(text))
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, ferr.Configf("secrets.env line %d is not KEY=VALUE", lineNo)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return nil, ferr.Configf("secrets.env line %d has an empty key", lineNo)
		}
		if _, exists := values[key]; exists {
			return nil, ferr.Configf("secrets.env repeats %q", key)
		}
		values[key] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, ferr.Wrap(ferr.KindIO, "scan secrets.env", err)
	}
	return values, nil
}

// CheckoutEnvPath is the target .env path. Load never opens it.
func CheckoutEnvPath(checkout string) string {
	return checkout + "/.env"
}
