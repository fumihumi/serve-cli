package serve

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/net/html"
)

func sourceVersion(path string, data []byte) string {
	h := sha256.New()
	h.Write([]byte(path + "\x00"))
	h.Write(data)
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Byte offsets into the original HTML. Never serialize the browser DOM back to disk.
type checkbox struct{ tag, from, to int }

func (c checkbox) toggle(data []byte) []byte {
	out := append([]byte(nil), data[:c.from]...)
	if c.from == c.to {
		out = append(out, " checked"...)
	}
	return append(out, data[c.to:]...)
}

// Only scan attributes within a token identified as an input by the HTML tokenizer.
var inputAttr = regexp.MustCompile(`^[\t\n\f\r ]+([^\t\n\f\r />=]+)(?:[\t\n\f\r ]*=[\t\n\f\r ]*("[^"]*"|'[^']*'|[^\t\n\f\r >]+))?`)

func checkboxes(data []byte) []checkbox {
	if len(data) > editLimit || !bytes.Contains(bytes.ToLower(data), []byte("checkbox")) || !utf8.Valid(data) {
		return nil
	}
	z := html.NewTokenizer(bytes.NewReader(data))
	var result []checkbox
	offset := 0
	for {
		typ := z.Next()
		if typ == html.ErrorToken {
			return result
		}
		start := offset
		offset += len(z.Raw())
		if typ != html.StartTagToken && typ != html.SelfClosingTagToken {
			continue
		}
		tag, _ := z.TagName()
		if string(tag) != "input" {
			continue
		}
		pos := start + len("<input")
		c := checkbox{pos, pos, pos}
		enabled, box, hasType := true, false, false
		for pos < offset {
			match := inputAttr.FindSubmatchIndex(data[pos:offset])
			if match == nil {
				break
			}
			key := strings.ToLower(string(data[pos+match[2] : pos+match[3]]))
			switch key {
			case "type":
				if hasType {
					enabled = false
				}
				hasType = true
				box = match[4] >= 0 && strings.EqualFold(strings.Trim(string(data[pos+match[4]:pos+match[5]]), "'\""), "checkbox")
			case "disabled":
				enabled = false
			case "checked":
				if c.from != c.to {
					enabled = false
				}
				c.from, c.to = pos+match[2], pos+match[1]
				if data[c.from-1] == ' ' {
					c.from--
				}
			}
			pos += match[1]
		}
		tail := strings.TrimSpace(string(data[pos:offset]))
		if enabled && box && (tail == ">" || tail == "/>") {
			result = append(result, c)
		}
	}
}

// Mark only the response. CodeMirror uses UTF-16 offsets, Go uses bytes.
type checkRange struct{ From, To int }

func markChecks(data []byte, version string) ([]byte, []checkRange) {
	boxes := checkboxes(data)
	if len(boxes) == 0 {
		return data, nil
	}
	var out bytes.Buffer
	var ranges []checkRange
	prev, bytePos, units := 0, 0, 0
	advance := func(end int) int {
		for _, r := range string(data[bytePos:end]) {
			units += utf16.RuneLen(r)
		}
		bytePos = end
		return units
	}
	for i, c := range boxes {
		out.Write(data[prev:c.tag])
		fmt.Fprintf(&out, ` data-serve-check="%d"`, i)
		if i == 0 && version != "" {
			fmt.Fprintf(&out, ` data-serve-version="%s"`, version)
		}
		if version == "" {
			ranges = append(ranges, checkRange{advance(c.from), advance(c.to)})
		}
		prev = c.tag
	}
	out.Write(data[prev:])
	return out.Bytes(), ranges
}
