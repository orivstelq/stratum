package config

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var errPointer = errors.New("invalid JSON Pointer")

// DecodePointer decodes the RFC 6901 string form. The empty pointer denotes
// the root, while a slash alone denotes a map key whose name is empty.
func DecodePointer(pointer string) ([]string, error) {
	if pointer == "" {
		return nil, nil
	}
	if pointer[0] != '/' || !utf8.ValidString(pointer) {
		return nil, errPointer
	}
	parts := strings.Split(pointer[1:], "/")
	for i, part := range parts {
		start := strings.IndexByte(part, '~')
		if start < 0 {
			continue
		}
		var decoded strings.Builder
		decoded.WriteString(part[:start])
		for j := start; j < len(part); j++ {
			if part[j] != '~' {
				decoded.WriteByte(part[j])
				continue
			}
			j++
			if j >= len(part) {
				return nil, errPointer
			}
			switch part[j] {
			case '0':
				decoded.WriteByte('~')
			case '1':
				decoded.WriteByte('/')
			default:
				return nil, errPointer
			}
		}
		parts[i] = decoded.String()
	}
	return parts, nil
}
