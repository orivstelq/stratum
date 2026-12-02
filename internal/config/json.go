package config

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"unicode/utf8"
)

func parseJSON(l *layer, data []byte) (Value, error) {
	return parseJSONDocument(l, data, number)
}

func parseJSONDocument(l *layer, data []byte, parseNumber func(Value, string) (Value, error)) (Value, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	p := jsonParser{decoder: decoder, data: data, layer: l, parseNumber: parseNumber, line: 1, column: 1}
	v, err := p.value(nil, false, 1)
	if err != nil {
		return Value{}, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return Value{}, errSyntax
	}
	return v, nil
}

type jsonParser struct {
	decoder              *json.Decoder
	data                 []byte
	layer                *layer
	parseNumber          func(Value, string) (Value, error)
	offset, line, column int
}

func (p *jsonParser) token() (json.Token, error) {
	start := int(p.decoder.InputOffset())
	tok, err := p.decoder.Token()
	if err != nil {
		return nil, errSyntax
	}
	end := int(p.decoder.InputOffset())
	for start < end && bytes.IndexByte([]byte(" \t\r\n,:"), p.data[start]) >= 0 {
		start++
	}
	for p.offset < start {
		r, size := utf8.DecodeRune(p.data[p.offset:start])
		p.offset += size
		if r == '\n' {
			p.line++
			p.column = 1
		} else {
			p.column++
		}
	}
	if _, ok := tok.(string); ok && !pairedSurrogates(p.data[start:end]) {
		return nil, errSyntax
	}
	return tok, nil
}

// The decoder validates string syntax before this check. It otherwise
// substitutes U+FFFD for unpaired surrogates, hiding invalid input.
func pairedSurrogates(raw []byte) bool {
	for i := 1; i < len(raw)-1; i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if raw[i] != 'u' {
			continue
		}
		unit, _ := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		i += 4
		switch {
		case unit >= 0xDC00 && unit <= 0xDFFF:
			return false
		case unit >= 0xD800 && unit <= 0xDBFF:
			if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
				return false
			}
			next, err := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
			if err != nil || next < 0xDC00 || next > 0xDFFF {
				return false
			}
			i += 6
		}
	}
	return true
}

func (p *jsonParser) value(path *pathSegment, inArray bool, depth int) (Value, error) {
	if err := p.layer.count(depth); err != nil {
		return Value{}, err
	}
	tok, err := p.token()
	if err != nil {
		return Value{}, err
	}
	v := Value{Source: p.layer.source(path, p.line, p.column)}
	switch t := tok.(type) {
	case nil:
		v.Kind = Null
	case bool:
		v.Kind, v.Bool = Bool, t
	case string:
		v.Kind, v.String = String, t
	case json.Number:
		return p.parseNumber(v, string(t))
	case json.Delim:
		switch t {
		case '{':
			v.Kind, v.Map = Map, make(map[string]Value)
			for p.decoder.More() {
				keyToken, err := p.token()
				key, ok := keyToken.(string)
				if err != nil || !ok {
					return Value{}, errSyntax
				}
				if _, exists := v.Map[key]; exists {
					return Value{}, errDuplicate
				}
				child, err := p.value(childPath(path, key, inArray), inArray, depth+1)
				if err != nil {
					return Value{}, err
				}
				v.Map[key] = child
			}
		case '[':
			v.Kind = Array
			for p.decoder.More() {
				child, err := p.value(path, true, depth+1)
				if err != nil {
					return Value{}, err
				}
				v.Array = append(v.Array, child)
			}
		default:
			return Value{}, errSyntax
		}
		if _, err := p.token(); err != nil {
			return Value{}, err
		}
	}
	return v, nil
}
