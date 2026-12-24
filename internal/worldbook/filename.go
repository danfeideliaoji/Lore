package worldbook

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"
)

// The suffix, rather than the editable title, locates the immutable source index.
func namedEntryFile(index int, title string) string {
	title = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(title))
	var safe strings.Builder
	for _, r := range title {
		if safe.Len()+len(string(r)) > 120 {
			break
		}
		safe.WriteRune(r)
	}
	title = strings.Trim(safe.String(), " .")
	if title == "" {
		title = "未命名"
	}
	base := strings.ToUpper(strings.SplitN(title, ".", 2)[0])
	if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" ||
		deviceNumber(base) {
		title = "_" + title
	}
	return fmt.Sprintf("%s_%06d.md", title, index+1)
}

func deviceNumber(base string) bool {
	if !strings.HasPrefix(base, "COM") && !strings.HasPrefix(base, "LPT") {
		return false
	}
	suffix := strings.TrimPrefix(strings.TrimPrefix(base, "COM"), "LPT")
	return (len(suffix) == 1 && suffix[0] >= '1' && suffix[0] <= '9') || suffix == "¹" || suffix == "²" || suffix == "³"
}

func entryFiles(path string, count int) ([]string, error) {
	if err := checkDirectory(path); err != nil {
		return nil, err
	}
	directory, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	files, readErr := directory.ReadDir(count + 1)
	closeErr := directory.Close()
	if readErr != nil && readErr != io.EOF {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if len(files) != count {
		return nil, fmt.Errorf("entry directory is incomplete or contains unexpected files")
	}
	names := make([]string, count)
	for _, file := range files {
		name := file.Name()
		if !file.Type().IsRegular() || !strings.HasSuffix(name, ".md") || len(name) < 9 {
			return nil, fmt.Errorf("unexpected entry file %q", name)
		}
		stem := strings.TrimSuffix(name, ".md")
		if len(stem) != 6 && (len(stem) < 8 || stem[len(stem)-7] != '_') {
			return nil, fmt.Errorf("invalid entry filename %q", name)
		}
		digits := stem[len(stem)-6:]
		for _, digit := range digits {
			if digit < '0' || digit > '9' {
				return nil, fmt.Errorf("invalid entry filename %q", name)
			}
		}
		number, _ := strconv.Atoi(digits)
		if number < 1 || number > count || names[number-1] != "" {
			return nil, fmt.Errorf("duplicate or out-of-range entry number in %q", name)
		}
		names[number-1] = name
	}
	return names, nil
}
