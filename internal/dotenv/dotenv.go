// Package dotenv loads KEY=VALUE pairs from a .env file into the process
// environment, like the `dotenv` npm package: existing variables win, and a
// missing file is not an error.
package dotenv

import (
	"bufio"
	"errors"
	"io/fs"
	"os"
	"strings"
)

func Load(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		key, val, ok := parseLine(sc.Text())
		if !ok {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, val); err != nil {
			return err
		}
	}
	return sc.Err()
}

func parseLine(line string) (key, val string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	line = strings.TrimPrefix(line, "export ")
	key, val, found := strings.Cut(line, "=")
	if !found {
		return "", "", false
	}
	key = strings.TrimSpace(key)
	val = strings.TrimSpace(val)
	if key == "" {
		return "", "", false
	}

	if n := len(val); n >= 2 && (val[0] == '"' || val[0] == '\'' || val[0] == '`') && val[n-1] == val[0] {
		quote := val[0]
		val = val[1 : n-1]
		if quote == '"' {
			val = strings.NewReplacer(`\n`, "\n", `\r`, "\r", `\"`, `"`).Replace(val)
		}
		return key, val, true
	}
	// Unquoted: strip a trailing " # comment".
	if i := strings.Index(val, " #"); i >= 0 {
		val = strings.TrimSpace(val[:i])
	}
	return key, val, true
}
