package inspect

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

func (e Explanation) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s ", strconv.Quote(e.Path))
	writeValue(&b, e.TypedValue)
	b.WriteString("\nwinner ")
	writeSource(&b, e.Winner)
	b.WriteByte('\n')
	for _, revision := range e.History {
		b.WriteString("history ")
		writeValue(&b, revision.TypedValue)
		b.WriteByte(' ')
		writeSource(&b, revision.Source)
		b.WriteByte('\n')
	}
	return b.String()
}

func (c Change) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s", c.Change, strconv.Quote(c.Path))
	if c.Old != nil {
		b.WriteString(" old ")
		writeValue(&b, *c.Old)
	}
	if c.New != nil {
		b.WriteString(" new ")
		writeValue(&b, *c.New)
	}
	b.WriteByte('\n')
	return b.String()
}

func writeSource(b *strings.Builder, source Source) {
	if source.Kind == "host" {
		fmt.Fprintf(b, "host %s", strconv.Quote(source.HostVariable))
		return
	}
	fmt.Fprintf(b, "file %s", strconv.Quote(source.File))
	if source.Line > 0 {
		fmt.Fprintf(b, ":%d", source.Line)
		if source.Column > 0 {
			fmt.Fprintf(b, ":%d", source.Column)
		}
	}
}

func writeValue(b *strings.Builder, v TypedValue) {
	b.WriteString(v.Kind)
	b.WriteByte(' ')
	if v.Sensitive {
		b.WriteString(redacted)
		return
	}
	switch value := v.Value.(type) {
	case nil:
		b.WriteString("null")
	case string:
		b.WriteString(strconv.Quote(value))
	case bool:
		b.WriteString(strconv.FormatBool(value))
	case int64:
		b.WriteString(strconv.FormatInt(value, 10))
	case float64:
		b.WriteString(strconv.FormatFloat(value, 'g', -1, 64))
	case []TypedValue:
		b.WriteByte('[')
		for i, child := range value {
			if i > 0 {
				b.WriteString(", ")
			}
			writeValue(b, child)
		}
		b.WriteByte(']')
	case map[string]TypedValue:
		b.WriteByte('{')
		for i, key := range slices.Sorted(maps.Keys(value)) {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(strconv.Quote(key))
			b.WriteString(": ")
			writeValue(b, value[key])
		}
		b.WriteByte('}')
	}
}
