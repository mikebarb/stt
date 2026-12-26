package tags

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

type Genre struct {
	Code       string
	Name       string
	Definition string
}

// LoadGenres reads code|name|definition lines. Codes are opaque strings:
// nothing is inferred from their shape or order.
func LoadGenres(path string) ([]Genre, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []Genre
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0

	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "|", 3)
		if len(parts) != 3 {
			return nil, fmt.Errorf("%s:%d: want code|name|definition", path, lineNo)
		}
		code := strings.TrimSpace(parts[0])
		name := strings.TrimSpace(parts[1])
		def := strings.TrimSpace(parts[2])
		if code == "" || name == "" || def == "" {
			return nil, fmt.Errorf("%s:%d: empty code, name or definition", path, lineNo)
		}
		if seen[code] {
			return nil, fmt.Errorf("%s:%d: duplicate code %q", path, lineNo, code)
		}
		seen[code] = true
		out = append(out, Genre{Code: code, Name: name, Definition: def})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: no genres", path)
	}
	return out, nil
}

func GenreIndex(genres []Genre) map[string]Genre {
	m := make(map[string]Genre, len(genres))
	for _, g := range genres {
		m[g.Code] = g
	}
	return m
}
