package plugin

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
)

// hidden stands for a secret in an error.
const hidden = "***"

// secrets are what no error may show, the longest first.
type secrets []string

// secretsOf lists the session, the settings that are not open and what else
// is to be hidden, as they are and as they look inside JSON.
func secretsOf(access Access) secrets {
	values := append([]string{access.Session}, access.Hidden...)
	for key, value := range access.Settings {
		if !slices.Contains(access.Open, key) {
			values = append(values, value)
		}
	}

	var out secrets
	for _, value := range values {
		if value == "" {
			continue
		}
		plain := quoted(value)
		inside := htmlSafe.Replace(plain)
		out = append(out, value, inside, ascii(inside), plain, ascii(plain), asPython.Replace(plain))
	}
	slices.SortFunc(out, func(a, b string) int { return len(b) - len(a) })
	return out
}

// htmlSafe escapes the signs of HTML, as Go does in JSON and others do not.
var htmlSafe = strings.NewReplacer("&", `\u0026`, "<", `\u003c`, ">", `\u003e`)

// asPython turns JSON's quotes into those of a printed Python string that
// holds both kinds: 'a\'b"c'.
var asPython = strings.NewReplacer(`\\`, `\\`, `\"`, `"`, `'`, `\'`)

// quoted is a value as it looks inside JSON.
func quoted(value string) string {
	var out strings.Builder
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(value) // a string always fits
	text := strings.TrimSuffix(out.String(), "\n")
	return text[1 : len(text)-1]
}

// ascii writes JSON as Python does: "p\u00e4ss" for "päss".
func ascii(text string) string {
	var out strings.Builder
	for _, r := range text {
		if r < 0x80 {
			out.WriteRune(r)
			continue
		}
		for _, unit := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&out, `\u%04x`, unit)
		}
	}
	return out.String()
}

func (s secrets) longest() int {
	if len(s) == 0 {
		return 0
	}
	return len(s[0])
}

// hide returns text from the byte from on, with *** for each secret. The
// part before from only tells where a secret begins that reaches over it:
//
//	…hunt|er22 is wrong  ─►  *** is wrong
func (s secrets) hide(text string, from int) string {
	var out strings.Builder
	for at := 0; at < len(text); {
		size := 0
		for _, secret := range s {
			if strings.HasPrefix(text[at:], secret) {
				size = len(secret)
				break
			}
		}
		switch {
		case size > 0 && at+size > from:
			out.WriteString(hidden)
		case size == 0 && at >= from:
			out.WriteByte(text[at])
		}
		at += max(size, 1)
	}
	return out.String()
}
